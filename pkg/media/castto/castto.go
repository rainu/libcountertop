package castto

import (
	"cmp"
	"context"
	"fmt"
	"hash/maphash"
	"log/slog"
	"math"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/volume"
	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/castsender"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

type Target struct {
	ID           string
	Name         string
	Model        string
	Addr         netip.AddrPort
	Capabilities int
	Busy         bool
	Status       string
}

func (t Target) ShowsVideo() bool { return t.Capabilities&cast.CapabilityVideoOut != 0 }

func Merge(shown, found []Target) []Target {
	out := slices.Clone(shown)
	for i, t := range out {
		if j := slices.IndexFunc(found, func(f Target) bool { return f.ID == t.ID }); j >= 0 {
			out[i] = found[j]
		}
	}
	for _, f := range found {
		if !slices.ContainsFunc(out, func(t Target) bool { return t.ID == f.ID }) {
			out = append(out, f)
		}
	}
	return out
}

type Media interface {
	Began(nowplaying.Source)
	Ended(nowplaying.Source)
	Release(nowplaying.Source)
	Changed()
}

type Options struct {
	Self   func() string
	Media  func() Media
	Volume volume.Mutable
}

type Caster struct {
	o       Options
	devices *mdnswatch.Watcher

	mu     sync.Mutex
	remote *Remote
	before sound
}

type sound struct {
	level int
	muted bool
}

func (c *Caster) remember() {
	if c.o.Volume != nil {
		c.before = sound{level: c.o.Volume.Level(), muted: c.o.Volume.Muted()}
	}
}

func New(o Options) *Caster {
	return &Caster{o: o, devices: mdnswatch.New(cast.ServiceType)}
}

func (c *Caster) Look(ctx context.Context) { c.devices.Sweep(ctx) }

func (c *Caster) Current() (Target, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.remote == nil {
		return Target{}, false
	}
	return c.remote.target, true
}

func (c *Caster) Targets() []Target {
	self := ""
	if c.o.Self != nil {
		self = c.o.Self()
	}
	var out []Target
	for _, e := range c.devices.Entries() {
		t, ok := target(e)
		if ok && t.ID != self {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b Target) int {
		return cmp.Or(
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return out
}

func target(e mdnswatch.Entry) (Target, bool) {
	t := Target{ID: e.Instance}
	for _, record := range e.Text {
		key, value, _ := strings.Cut(record, "=")
		switch key {
		case "id":
			t.ID = value
		case "fn":
			t.Name = value
		case "md":
			t.Model = value
		case "ca":
			t.Capabilities, _ = strconv.Atoi(value)
		case "st":
			t.Busy = value == "1"
		case "rs":
			t.Status = value
		}
	}
	for _, a := range e.Addrs {
		if a.Is4() {
			t.Addr = netip.AddrPortFrom(a, uint16(e.Port))
			break
		}
	}
	if t.Name == "" {
		t.Name = t.ID
	}
	return t, t.Addr.IsValid()
}

type Handoff struct {
	Media    cast.Media
	At       time.Duration
	Pictured bool
	Shown    func()
}

func (c *Caster) Cast(ctx context.Context, t Target, h Handoff) error {
	r := &Remote{caster: c, target: t, handed: h}
	s, err := castsender.Cast(ctx, t.Addr.String(), h.Media, h.At, r.options())
	if err != nil {
		return fmt.Errorf("castto: casting to %s: %w", t.Name, err)
	}
	old := c.take(r)
	if !r.begin(s) {
		c.forget(r)
		return fmt.Errorf("castto: %s ended the cast as it started", t.Name)
	}
	if old != nil {
		old.do(func(s *castsender.Session) { s.Stop(ctx) })
	}
	if h.Shown != nil {
		h.Shown()
	}
	c.o.Media().Changed()
	return nil
}

func (c *Caster) take(r *Remote) *Remote {
	c.mu.Lock()
	old := c.remote
	c.remote = r
	if old == nil {
		c.remember()
	}
	c.mu.Unlock()
	c.o.Media().Began(r)
	if images := r.handed.Media.Metadata.Images; len(images) > 0 {
		safe.Go("cast picture", func() { r.picture(images[0].URL) })
	}
	return old
}

func (c *Caster) Playing(ctx context.Context, t Target) (cast.MediaStatus, bool) {
	s, err := castsender.Join(ctx, t.Addr.String(), castsender.Options{})
	if err != nil {
		return cast.MediaStatus{}, false
	}
	defer s.Close()
	st := s.State().Media
	return st, st.Media != nil
}

func (c *Caster) Join(ctx context.Context, t Target) error {
	r := &Remote{caster: c, target: t}
	s, err := castsender.Join(ctx, t.Addr.String(), r.options())
	if err != nil {
		return fmt.Errorf("castto: joining %s: %w", t.Name, err)
	}
	if st := s.State().Media; st.Media != nil {
		r.handed = Handoff{
			Media:    *st.Media,
			At:       st.Elapsed(),
			Pictured: t.ShowsVideo() && st.Media.Category() != "AUDIO",
		}
	}
	return c.adopt(r, s)
}

func (r *Remote) options() castsender.Options {
	return castsender.Options{Changed: r.changed, Ended: r.ended}
}

func (c *Caster) adopt(r *Remote, s *castsender.Session) error {
	old := c.take(r)
	if old != nil {
		old.do(func(s *castsender.Session) { s.Close() })
	}
	if !r.begin(s) {
		c.forget(r)
		return fmt.Errorf("castto: %s ended the cast as it started", r.target.Name)
	}
	return nil
}

func (c *Caster) forget(r *Remote) {
	c.mu.Lock()
	last := c.remote == r
	if last {
		c.remote = nil
	}
	before := c.before
	c.mu.Unlock()
	r.unwatch()
	if last && c.o.Volume != nil {
		c.o.Volume.Set(before.level)
		c.o.Volume.Mute(before.muted)
	}
	media := c.o.Media()
	media.Ended(r)
	media.Release(r)
}

func percent(v cast.Volume) (int, bool) {
	if v.Level == nil {
		return 0, false
	}
	return volume.Clamp(int(math.Round(*v.Level * 100))), true
}

type phase int

const (
	starting phase = iota
	live
	over
)

type Remote struct {
	caster *Caster
	target Target
	handed Handoff

	mu      sync.Mutex
	session *castsender.Session
	phase   phase
	state   castsender.State
	at      time.Time
	quiet   func()
	art     []byte
	artID   uint64
}

var (
	_ nowplaying.Source = (*Remote)(nil)
	_ nowplaying.Seeker = (*Remote)(nil)
)

var artSeed = maphash.MakeSeed()

func (r *Remote) picture(src string) {
	raw, err := fetch.Picture(context.Background(), src)
	if err != nil {
		slog.Debug("cast picture", "err", err)
		return
	}
	r.mu.Lock()
	images := r.handed.Media.Metadata.Images
	if len(images) == 0 || images[0].URL != src {
		r.mu.Unlock()
		return
	}
	r.art, r.artID = raw, maphash.Bytes(artSeed, raw)
	shown := r.phase == live
	r.mu.Unlock()
	if shown {
		r.caster.o.Media().Changed()
	}
}

func (r *Remote) Load(ctx context.Context, h Handoff) error {
	r.mu.Lock()
	s := r.session
	r.mu.Unlock()
	if s == nil {
		return castsender.ErrStopped
	}
	if err := s.Load(ctx, h.Media); err != nil {
		return fmt.Errorf("castto: switching %s: %w", r.target.Name, err)
	}
	r.mu.Lock()
	r.handed, r.art, r.artID = h, nil, 0
	r.mu.Unlock()
	r.caster.o.Media().Changed()
	if images := h.Media.Metadata.Images; len(images) > 0 {
		safe.Go("cast picture", func() { r.picture(images[0].URL) })
	}
	return nil
}

func (r *Remote) Cast() (Handoff, bool) {
	r.mu.Lock()
	h := r.handed
	r.mu.Unlock()
	u, err := url.Parse(h.Media.URL())
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return Handoff{}, false
	}
	h.At = r.Now().Elapsed
	return h, true
}

func (r *Remote) begin(s *castsender.Session) bool {
	r.mu.Lock()
	if r.phase == over {
		r.mu.Unlock()
		return false
	}
	r.session, r.phase = s, live
	if r.at.IsZero() {
		r.state, r.at = s.State(), time.Now()
	}
	vol := r.state.Volume
	r.mu.Unlock()
	if ch := r.caster.o.Volume; ch != nil {
		r.follow(vol)
		quiet := ch.Watch(r.leveled)
		r.mu.Lock()
		r.quiet = quiet
		r.mu.Unlock()
	}
	return true
}

func (r *Remote) changed(s castsender.State) {
	r.mu.Lock()
	r.state, r.at = s, time.Now()
	shown := r.phase == live
	r.mu.Unlock()
	if shown {
		r.follow(s.Volume)
		r.caster.o.Media().Changed()
	}
}

func (r *Remote) follow(v cast.Volume) {
	ch := r.caster.o.Volume
	if ch == nil {
		return
	}
	if level, ok := percent(v); ok && ch.Level() != level {
		ch.Set(level)
	}
	if v.Muted != nil && ch.Muted() != *v.Muted {
		ch.Mute(*v.Muted)
	}
}

func (r *Remote) leveled(level int) {
	r.mu.Lock()
	s, at := r.session, r.state.Volume
	r.mu.Unlock()
	if s == nil {
		return
	}
	if known, ok := percent(at); !ok || known != level {
		if err := s.SetVolume(float64(level) / 100); err != nil {
			slog.Debug("cast target volume not set", "to", r.target.Name, "err", err)
		}
	}
	if muted := r.caster.o.Volume.Muted(); at.Muted == nil || *at.Muted != muted {
		if err := s.Mute(muted); err != nil {
			slog.Debug("cast target mute not set", "to", r.target.Name, "err", err)
		}
	}
}

func (r *Remote) unwatch() {
	r.mu.Lock()
	quiet := r.quiet
	r.quiet = nil
	r.mu.Unlock()
	if quiet != nil {
		quiet()
	}
}

func (r *Remote) ended(castsender.End) {
	r.mu.Lock()
	shown := r.phase == live
	r.phase = over
	r.mu.Unlock()
	if shown {
		r.caster.forget(r)
	}
}

func (r *Remote) Target() Target { return r.target }

func (r *Remote) Now() nowplaying.Now {
	r.mu.Lock()
	st, at, art, artID, handed := r.state, r.at, r.art, r.artID, r.handed.Media
	r.mu.Unlock()

	m := st.Media
	if m.Media == nil {
		m.Media = &handed
	}
	now := nowplaying.Now{
		Art:     art,
		ArtID:   artID,
		Playing: m.PlayerState == cast.StatePlaying || m.PlayerState == cast.StateBuffering,
		Paused:  m.PlayerState == cast.StatePaused,
		Elapsed: m.Elapsed(),
		Can:     nowplaying.CanPause | nowplaying.CanStop,
	}
	if m.PlayerState == cast.StatePlaying {
		rate := cmp.Or(m.PlaybackRate, 1)
		now.Elapsed += time.Duration(float64(time.Since(at)) * rate)
	}
	if media := m.Media; media != nil {
		now.Title = media.Title()
		now.Artist = media.Metadata.Subtitle
		now.Length = media.Length()
	}
	return now
}

func (r *Remote) Kind() nowplaying.Kind { return nowplaying.FromCast }
func (r *Remote) Label() string         { return r.target.Name }

func (r *Remote) Play()     { r.do(func(s *castsender.Session) { _ = s.Play() }) }
func (r *Remote) Pause()    { r.do(func(s *castsender.Session) { _ = s.Pause() }) }
func (r *Remote) Next()     {}
func (r *Remote) Previous() {}

func (r *Remote) Stop() {
	r.do(func(s *castsender.Session) {
		safe.Go("cast stop", func() { s.Stop(context.Background()) })
	})
}

func (r *Remote) Seek(to time.Duration) { r.do(func(s *castsender.Session) { _ = s.Seek(to) }) }

func (r *Remote) CanSeek() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.state.Media.Media
	return m != nil && !m.Streaming() && m.Duration > 0
}

func (r *Remote) do(fn func(*castsender.Session)) {
	r.mu.Lock()
	s := r.session
	r.mu.Unlock()
	if s != nil {
		fn(s)
	}
}
