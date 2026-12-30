package stremio

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	hlsType     = "application/vnd.apple.mpegurl"
	watchEvery  = time.Second
	startWait   = time.Minute
	endSlack    = 90 * time.Second
	resumeLeast = 2 * time.Minute
)

var (
	errNoPicture = errors.New("stremio: no picture from the stream")
	errTooShort  = errors.New("stremio: the stream ends before the resume point")
)

type PlayerOptions struct {
	Agent    string
	Output   playback.Output
	Target   func() playback.Target
	Resample func(from int) func(stereo []int16) []int16
	HTTP     *http.Client
	Changed  func()
}

type Player struct {
	o       PlayerOptions
	headers atomic.Pointer[map[string]string]

	mu      sync.Mutex
	player  *urlplayer.Player
	playing *playing
	place   func(key string) (at, length time.Duration)
	onEnd   func(m Meta, v Video, c Choice)
	onKeep  func(key string, m Meta, v *Video, at, length time.Duration)

	captions captions
}

type playing struct {
	key     string
	cancel  context.CancelFunc
	choice  Choice
	meta    Meta
	video   *Video
	backups []Choice
	began   time.Time
	from    time.Duration

	mu         sync.Mutex
	at, length time.Duration
}

func (n *playing) startsPastEnd(player *urlplayer.Player) bool {
	sh, ok := player.Shown()
	return ok && n.from > 0 && sh.Length > 0 && n.from >= sh.Length
}

func (n *playing) nearEnd() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.length > 0 && n.at >= n.length-endSlack
}

func NewPlayer(o PlayerOptions) *Player {
	p := &Player{o: o}
	client := o.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	out := *client
	base := out.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	out.Transport = headed{base: base, agent: o.Agent, headers: &p.headers}
	p.o.HTTP = &out
	return p
}

func Key(m Meta, v *Video) string {
	if v != nil {
		return v.ID
	}
	return m.ID
}

func (p *Player) Play(c Choice, m Meta, v *Video) error { return p.play(c, m, v, nil) }

func (p *Player) play(c Choice, m Meta, v *Video, backups []Choice) error {
	md := cast.Metadata{Title: m.Name}
	if v != nil {
		md.Title, md.Subtitle = episodeTitle(*v), m.Name
	}
	if m.Poster != "" {
		md.Images = []cast.Image{{URL: m.Poster}}
	}
	var h map[string]string
	if ph := c.Stream.BehaviorHints.ProxyHeaders; ph != nil {
		h = ph.Request
	}
	p.headers.Store(&h)
	slog.Info("stremio play", "addon", c.Addon, "height", c.Height, "codec", c.Codec,
		"ten_bit", c.TenBit, "host", Hide(c.Stream.URL))
	now := &playing{
		key:     Key(m, v),
		choice:  c,
		meta:    m,
		video:   v,
		backups: backups,
		began:   time.Now(),
	}
	return p.load(now, cast.Media{
		ContentID:   c.Stream.URL,
		ContentURL:  c.Stream.URL,
		ContentType: contentType(c.Stream),
		StreamType:  "BUFFERED",
		Metadata:    md,
	})
}

func episodeTitle(v Video) string {
	title := v.Label()
	if v.Season > 0 && v.Episode > 0 {
		prefix := "S" + pad(int(v.Season)) + "E" + pad(int(v.Episode))
		if title == "" {
			return prefix
		}
		return prefix + " · " + title
	}
	return title
}

func pad(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}

func contentType(s Stream) string {
	name := s.BehaviorHints.Filename
	if u, err := url.Parse(s.URL); err == nil && name == "" {
		name = u.Path
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".m3u8":
		return hlsType
	case ".mkv":
		return "video/x-matroska"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".avi":
		return "video/x-msvideo"
	}
	if t := mime.TypeByExtension(path.Ext(name)); strings.HasPrefix(t, "video/") {
		return t
	}
	return ""
}

func (p *Player) load(now *playing, media cast.Media) error {
	at, length := p.kept(now.key)
	now.from, now.at, now.length = at, at, length
	p.mu.Lock()
	if p.player == nil {
		p.player = urlplayer.New(urlplayer.Options{
			HTTP:     p.o.HTTP,
			Output:   p.o.Output,
			Resample: p.o.Resample,
			Screen:   true,
			Target:   p.o.Target,
			Ready:    p.changed,
			Finished: p.finished,
		})
		setupCaptions(p.player, p.o.HTTP)
	}
	player := p.player
	before := p.playing
	ctx, cancel := context.WithCancel(context.Background())
	now.cancel = cancel
	p.playing = now
	p.mu.Unlock()
	p.started(player, now.key, media.URL())
	if before != nil {
		before.cancel()
	}
	if at > 0 {
		slog.Info("stremio resumes", "at", at.Round(time.Second))
	}
	if err := player.Load(media, at, true); err != nil {
		if p.failover(now, err) {
			return nil
		}
		p.end(now, false)
		if p.o.Output != nil {
			p.o.Output.Failed(err)
		}
		return err
	}
	safe.Go("stremio follow", func() { p.follow(ctx, player, now) })
	p.changed()
	return nil
}

func (p *Player) follow(ctx context.Context, player *urlplayer.Player, now *playing) {
	watch := time.NewTicker(watchEvery)
	defer watch.Stop()
	var seen, ready, waited bool
	for {
		select {
		case <-ctx.Done():
			return
		case <-watch.C:
		}
		if err := player.Failed(); err != nil {
			slog.Warn("stremio play", "video", now.key, "err", fetch.Bare(err))
			if !p.failover(now, err) {
				p.end(now, false)
			}
			return
		}
		if now.startsPastEnd(player) {
			slog.Warn("stremio play", "video", now.key, "err", errTooShort)
			if !p.failover(now, errTooShort) {
				p.end(now, false)
				_ = player.Stop()
				if p.o.Output != nil {
					p.o.Output.Failed(errTooShort)
				}
			}
			return
		}
		sh, shown := player.Shown()
		if shown {
			seen = true
		}
		if player.Ready() {
			ready = true
			now.mu.Lock()
			now.at = player.Elapsed()
			if sh.Length > 0 {
				now.length = sh.Length
			}
			now.mu.Unlock()
		}
		if !ready && !waited && time.Since(now.began) > startWait {
			waited = true
			slog.Warn("stremio play", "video", now.key, "err", errNoPicture)
			if p.failover(now, errNoPicture) {
				return
			}
		}
		if seen && !shown {
			p.end(now, now.nearEnd())
			return
		}
	}
}

func (p *Player) failover(now *playing, err error) bool {
	p.mu.Lock()
	if p.playing != now || len(now.backups) == 0 {
		p.mu.Unlock()
		return false
	}
	next, rest := now.backups[0], now.backups[1:]
	p.mu.Unlock()
	slog.Info("stremio tries the next stream", "after", fetch.Bare(err), "addon", next.Addon,
		"height", next.Height, "left", len(rest))
	safe.Go("stremio next stream", func() {
		if err := p.play(next, now.meta, now.video, rest); err != nil {
			slog.Warn("stremio next stream", "err", fetch.Bare(err))
		}
	})
	return true
}

func (p *Player) end(now *playing, natural bool) {
	p.mu.Lock()
	if p.playing != now {
		p.mu.Unlock()
		return
	}
	p.playing = nil
	now.mu.Lock()
	at, length := now.at, now.length
	now.mu.Unlock()
	if natural || at < resumeLeast || (length > 0 && at > length-endSlack) {
		at = 0
	}
	onEnd, onKeep := p.onEnd, p.onKeep
	p.mu.Unlock()
	now.cancel()
	if onKeep != nil {
		onKeep(now.key, now.meta, now.video, at, length)
	}
	p.changed()
	if natural && now.video != nil && onEnd != nil {
		safe.Go("stremio next episode", func() { onEnd(now.meta, *now.video, now.choice) })
	}
}

func (p *Player) Forget(key string) {
	if p.onKeep != nil {
		p.onKeep(key, Meta{}, nil, 0, 0)
	}
}

func (p *Player) kept(key string) (at, length time.Duration) {
	if p.place == nil {
		return 0, 0
	}
	return p.place(key)
}

func (p *Player) Resume(key string) time.Duration {
	at, _ := p.kept(key)
	return at
}

func (p *Player) Stop() {
	p.mu.Lock()
	player, now := p.player, p.playing
	p.mu.Unlock()
	if player != nil {
		_ = player.Stop()
	}
	if now != nil {
		p.end(now, false)
	}
}

func (p *Player) Starting() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.playing == nil || p.player == nil || p.player.Ready() {
		return ""
	}
	return p.playing.choice.Stream.URL
}

func (p *Player) finished() {
	p.mu.Lock()
	now, player := p.playing, p.player
	p.mu.Unlock()
	if now != nil && !now.startsPastEnd(player) {
		p.end(now, true)
	}
}

func (p *Player) changed() {
	if p.o.Changed != nil {
		p.o.Changed()
	}
}

type headed struct {
	base    http.RoundTripper
	agent   string
	headers *atomic.Pointer[map[string]string]
}

func (h headed) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if h.agent != "" && r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", h.agent)
	}
	m := h.headers.Load()
	if m == nil {
		return h.base.RoundTrip(r)
	}
	for k, v := range *m {
		switch textproto.CanonicalMIMEHeaderKey(k) {
		case "Host", "Range", "Connection", "Content-Length", "Transfer-Encoding":
			continue
		}
		r.Header.Set(k, v)
	}
	return h.base.RoundTrip(r)
}
