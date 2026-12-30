package stremio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/hook"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

const (
	callTime    = 20 * time.Second
	streamWait  = 15 * time.Second
	stale       = 30 * time.Minute
	pictureMost = 4 << 20
)

type Status int

const (
	NoAddons Status = iota
	Loading
	Ready
	Unreachable
)

type Options struct {
	Settings            storage.Section[schema.Stremio]
	Device              uint32
	HTTP                *http.Client
	Agent               string
	Player              PlayerOptions
	Fallback            string
	Subtitles           string
	LinkAPI, AccountAPI string
	Limits              func() Limits
	Redraw              func()
}

type Row struct {
	Addon   Addon
	Catalog Catalog
	Genre   string
}

func (r Row) Key() string {
	return r.Addon.Base + "|" + r.Catalog.Type + "|" + r.Catalog.ID + "|" + r.Genre
}

func (r Row) Genres() []string {
	for _, e := range r.Catalog.Extra {
		if e.Name == "genre" {
			return e.Options
		}
	}
	return nil
}

type Hit struct {
	Row   Row
	Items []Preview
}

type Picked struct {
	Kept   []Choice
	Left   []Choice
	Asked  int
	Failed int
}

type shelf[T any] struct {
	items  []T
	err    error
	at     time.Time
	busy   bool
	loaded bool
	end    bool
}

type Service struct {
	Asked hook.Hook[Show]

	o      Options
	client Client
	player *Player
	knobs  *setting.Controls[schema.Stremio]

	mu          sync.Mutex
	status      Status
	problem     error
	generation  int
	wanted      []string
	addons      []Addon
	broken      []string
	at          time.Time
	rows        map[string]*shelf[Preview]
	searches    map[string]*shelf[Hit]
	metas       map[string]*shelf[Meta]
	streams     map[string]*shelf[Picked]
	subsAddon   *Addon
	sign        signing
	synced      syncing
	badPictures map[string]bool
}

func New(o Options) *Service {
	if o.HTTP == nil {
		o.HTTP = http.DefaultClient
	}
	o.Player.Agent = o.Agent
	s := &Service{
		o: o,
		client: Client{
			HTTP: o.HTTP, Agent: o.Agent, LinkURL: o.LinkAPI, AccountURL: o.AccountAPI,
		},
		player: NewPlayer(o.Player),
	}
	s.player.onEnd = s.playNext
	s.player.onKeep = s.keep
	s.player.place = s.place
	s.knobs = &setting.Controls[schema.Stremio]{
		Table:  NewTable(),
		Device: o.Device,
		Read:   o.Settings.Read,
		Save:   s.save,
	}
	s.clear()
	return s
}

func (s *Service) Name() string { return "stremio" }

func (s *Service) Settings() *setting.Controls[schema.Stremio] { return s.knobs }

func (s *Service) Entities() []esphome.Entity { return s.knobs.Entities() }

func (s *Service) Restore(c schema.Stremio) { s.knobs.PublishFrom(c) }

func (s *Service) Player() *Player { return s.player }

func (s *Service) save(st Setting, v string) error {
	before := s.o.Settings.Read().Addons
	if err := setting.Store(s.o.Settings, st, v); err != nil {
		return err
	}
	if !slices.Equal(before, s.o.Settings.Read().Addons) {
		s.forget()
		s.Open()
	}
	return nil
}

func (s *Service) clear() {
	s.rows = map[string]*shelf[Preview]{}
	s.searches = map[string]*shelf[Hit]{}
	s.metas = map[string]*shelf[Meta]{}
	s.streams = map[string]*shelf[Picked]{}
}

func (s *Service) forget() {
	s.mu.Lock()
	s.generation++
	s.status, s.problem, s.addons, s.broken, s.wanted = NoAddons, nil, nil, nil, nil
	s.clear()
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) Status() Status {
	if len(s.o.Settings.Read().Addons) == 0 {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.synced.busy {
			return Loading
		}
		return NoAddons
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Service) Problem() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.problem
}

func (s *Service) Addons() []Addon {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.addons)
}

func (s *Service) Broken() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.broken)
}

func (s *Service) RetryFailed() {
	s.dropFailed()
	s.redraw()
}

func (s *Service) dropFailed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.rows, failed[Preview])
	maps.DeleteFunc(s.searches, failed[Hit])
	maps.DeleteFunc(s.metas, failed[Meta])
}

func failed[T any](_ string, sh *shelf[T]) bool { return sh.err != nil && !sh.busy }

func (s *Service) Open() {
	s.dropFailed()
	if s.due() {
		s.Sync()
	}
	wanted := s.o.Settings.Read().Addons
	if len(wanted) == 0 {
		return
	}
	s.mu.Lock()
	fresh := slices.Equal(wanted, s.wanted) && time.Since(s.at) < stale
	if s.status == Loading || (s.status == Ready && fresh) {
		s.mu.Unlock()
		return
	}
	s.status, s.wanted = Loading, slices.Clone(wanted)
	generation := s.generation
	s.mu.Unlock()
	s.redraw()
	safe.Go("stremio manifests", func() { s.read(wanted, generation) })
}

func (s *Service) Retry() {
	s.mu.Lock()
	if s.status == Loading {
		s.mu.Unlock()
		return
	}
	s.status, s.at = NoAddons, time.Time{}
	s.mu.Unlock()
	s.Open()
}

func (s *Service) read(wanted []string, generation int) {
	got := make([]Addon, len(wanted))
	errs := make([]error, len(wanted))
	var wg sync.WaitGroup
	for i, address := range wanted {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), callTime)
			defer cancel()
			got[i], errs[i] = s.client.Manifest(ctx, address)
		})
	}
	wg.Wait()
	var addons []Addon
	var broken []string
	if s.o.Fallback != "" && !browsable(got, errs) {
		ctx, cancel := context.WithTimeout(context.Background(), callTime)
		if a, err := s.client.Manifest(ctx, s.o.Fallback); err == nil {
			got, errs = append([]Addon{a}, got...), append([]error{nil}, errs...)
			wanted = append([]string{s.o.Fallback}, wanted...)
		} else {
			slog.Warn("stremio fallback addon", "addon", Hide(s.o.Fallback), "err", err)
		}
		cancel()
	}
	for i, a := range got {
		if errs[i] != nil {
			slog.Warn("stremio addon", "addon", Hide(wanted[i]), "err", errs[i])
			broken = append(broken, Hide(wanted[i]))
			continue
		}
		addons = append(addons, a)
	}
	s.mu.Lock()
	defer s.redraw()
	defer s.mu.Unlock()
	if generation != s.generation {
		return
	}
	s.addons, s.broken, s.at = addons, broken, time.Now()
	s.clear()
	if len(addons) == 0 {
		s.status, s.problem = Unreachable, errors.Join(errs...)
		return
	}
	s.status, s.problem = Ready, nil
	slog.Info("stremio addons read", "addons", len(addons), "broken", len(broken))
}

func browsable(got []Addon, errs []error) bool {
	for i, a := range got {
		if errs[i] != nil {
			continue
		}
		for _, c := range a.Rows() {
			if c.Type == "movie" || c.Type == "series" {
				return true
			}
		}
	}
	return false
}

func (s *Service) Rows() []Row {
	var out []Row
	for _, a := range s.Addons() {
		for _, c := range a.Rows() {
			out = append(out, Row{Addon: a, Catalog: c})
		}
	}
	return out
}

func (s *Service) Row(r Row) ([]Preview, bool, error) {
	return load(
		s,
		func() map[string]*shelf[Preview] { return s.rows },
		r.Key(),
		func(ctx context.Context) ([]Preview, error) {
			return s.client.Page(ctx, r.Addon, r.Catalog, Page{Genre: r.Genre})
		},
	)
}

func (s *Service) Search(query string) ([]Hit, bool, error) {
	return load(
		s,
		func() map[string]*shelf[Hit] { return s.searches },
		query,
		func(ctx context.Context) ([]Hit, error) { return s.searchAll(ctx, query) },
	)
}

func (s *Service) searchAll(ctx context.Context, query string) ([]Hit, error) {
	var asked []Row
	for _, a := range s.Addons() {
		for _, c := range a.Searches() {
			asked = append(asked, Row{Addon: a, Catalog: c})
		}
	}
	hits := make([]Hit, len(asked))
	errs := make([]error, len(asked))
	var wg sync.WaitGroup
	for i, r := range asked {
		wg.Go(func() {
			items, err := s.client.Catalog(ctx, r.Addon, r.Catalog, 0, query)
			hits[i], errs[i] = Hit{Row: r, Items: items}, err
		})
	}
	wg.Wait()
	var out []Hit
	for _, h := range hits {
		if len(h.Items) > 0 {
			out = append(out, h)
		}
	}
	if len(out) == 0 && len(asked) > 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

func (s *Service) Meta(p Preview) (Meta, bool, error) {
	got, loaded, err := load(
		s,
		func() map[string]*shelf[Meta] { return s.metas },
		p.Type+"|"+p.ID,
		func(ctx context.Context) ([]Meta, error) {
			for _, a := range s.Addons() {
				if !a.Serves(ResourceMeta, p.Type, p.ID) {
					continue
				}
				m, err := s.client.Meta(ctx, a, p.Type, p.ID)
				if errors.Is(err, ErrNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				return []Meta{m}, nil
			}
			return []Meta{{Preview: p}}, nil
		},
	)
	if len(got) == 0 {
		return Meta{Preview: p}, loaded, err
	}
	return got[0], loaded, err
}

func (s *Service) Streams(kind, id string) (Picked, bool) {
	got, loaded, _ := load(
		s,
		func() map[string]*shelf[Picked] { return s.streams },
		kind+"|"+id,
		func(ctx context.Context) ([]Picked, error) {
			found := s.client.AllStreams(ctx, s.Addons(), kind, id, streamWait)
			var l Limits
			if s.o.Limits != nil {
				l = s.o.Limits()
			}
			p := Picked{Asked: len(found)}
			for _, f := range found {
				if f.Err != nil {
					p.Failed++
					slog.Warn("stremio streams", "addon", f.Addon.Name(), "err", f.Err)
				}
			}
			p.Kept, p.Left = Pick(found, l, wanted())
			logPicked(kind, id, p)
			return []Picked{p}, nil
		},
	)
	if len(got) == 0 {
		return Picked{}, loaded
	}
	return got[0], loaded
}

func (s *Service) Forget(kind, id string) {
	s.mu.Lock()
	delete(s.streams, kind+"|"+id)
	s.mu.Unlock()
}

func (s *Service) Play(c Choice, m Meta, v *Video) error {
	return s.start(c, m, v, s.backups(m, v, c))
}

func (s *Service) start(c Choice, m Meta, v *Video, backups []Choice) error {
	if err := s.player.play(c, m, v, backups); err != nil {
		return err
	}
	safe.Go("stremio subtitles", func() { s.subtitles(c, m, v) })
	return nil
}

func (s *Service) subtitles(c Choice, m Meta, v *Video) {
	key := Key(m, v)
	kind := m.Type
	if kind == "" {
		kind = "movie"
	}
	ctx, cancel := context.WithTimeout(context.Background(), subtitleTime)
	defer cancel()
	var from []Addon
	for _, a := range s.Addons() {
		if a.Serves(ResourceSubtitles, kind, key) {
			from = append(from, a)
		}
	}
	if len(from) == 0 && s.o.Subtitles != "" {
		if a, err := s.subtitleAddon(ctx); err == nil {
			from = append(from, a)
		} else {
			slog.Warn("stremio subtitles addon", "addon", Hide(s.o.Subtitles), "err", err)
		}
	}
	found := make([][]Subtitle, len(from))
	var wg sync.WaitGroup
	for i, a := range from {
		wg.Go(func() {
			subs, err := s.client.Subtitles(
				ctx,
				a,
				kind,
				key,
				c.Size,
				c.Stream.BehaviorHints.Filename,
			)
			if err != nil {
				slog.Warn("stremio subtitles", "addon", a.Name(), "err", err)
			}
			found[i] = subs
		})
	}
	wg.Wait()
	all := append([]Subtitle(nil), c.Stream.Subtitles...)
	for _, f := range found {
		all = append(all, f...)
	}
	s.player.offer(key, Tracks(all))
}

func (s *Service) subtitleAddon(ctx context.Context) (Addon, error) {
	s.mu.Lock()
	a := s.subsAddon
	s.mu.Unlock()
	if a != nil {
		return *a, nil
	}
	got, err := s.client.Manifest(ctx, s.o.Subtitles)
	if err != nil {
		return Addon{}, err
	}
	s.mu.Lock()
	s.subsAddon = &got
	s.mu.Unlock()
	return got, nil
}

func (s *Service) Fetch(ctx context.Context, picture string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, picture, nil)
	if err != nil {
		return nil, err
	}
	if s.o.Agent != "" {
		req.Header.Set("User-Agent", s.o.Agent)
	}
	req.Header.Set("Accept", "image/*")
	res, err := s.o.HTTP.Do(req)
	if err != nil {
		err = fetch.Bare(err)
		if ctx.Err() == nil {
			s.pictureFailed(req.URL.Host, err)
		}
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		err := fmt.Errorf("stremio: picture: HTTP %d", res.StatusCode)
		s.pictureFailed(req.URL.Host, err)
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, pictureMost))
	if err != nil {
		return nil, err
	}
	switch kind := http.DetectContentType(b); kind {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
	default:
		err := fmt.Errorf("stremio: picture: %s, not a picture the display reads", kind)
		s.pictureFailed(req.URL.Host, err)
		return nil, err
	}
	return b, nil
}

func (s *Service) pictureFailed(host string, err error) {
	s.mu.Lock()
	if s.badPictures == nil {
		s.badPictures = map[string]bool{}
	}
	seen := s.badPictures[host]
	s.badPictures[host] = true
	s.mu.Unlock()
	if !seen {
		slog.Warn("stremio picture", "host", host, "err", err)
	}
}

func load[T any](
	s *Service,
	which func() map[string]*shelf[T],
	key string,
	get func(context.Context) ([]T, error),
) ([]T, bool, error) {
	s.mu.Lock()
	shelves := which()
	sh, ok := shelves[key]
	if !ok {
		sh = &shelf[T]{}
		shelves[key] = sh
	}
	due := s.status == Ready && !sh.busy && !sh.loaded
	if due {
		sh.busy = true
	}
	generation := s.generation
	items, loaded, err := sh.items, sh.loaded, sh.err
	s.mu.Unlock()
	if due {
		safe.Go("stremio load", func() {
			ctx, cancel := context.WithTimeout(context.Background(), callTime)
			defer cancel()
			got, err := get(ctx)
			s.mu.Lock()
			if generation == s.generation {
				sh.items, sh.err, sh.at, sh.busy, sh.loaded = got, err, time.Now(), false, true
			}
			s.mu.Unlock()
			if err != nil {
				slog.Warn("stremio load", "err", err)
			}
			s.redraw()
		})
	}
	return items, loaded, err
}

func (s *Service) redraw() {
	if s.o.Redraw != nil {
		s.o.Redraw()
	}
}

const loggedChoices = 8

func logPicked(kind, id string, p Picked) {
	why := map[string]int{}
	for _, c := range p.Left {
		why[c.Addon+":"+string(c.Why)]++
	}
	var left []string
	for w, n := range why {
		left = append(left, w+"="+itoa(n))
	}
	slices.Sort(left)
	heights := map[int]int{}
	for _, c := range p.Kept {
		heights[c.Height]++
	}
	var kept []string
	for h, n := range heights {
		kept = append(kept, itoa(h)+"p="+itoa(n))
	}
	slices.Sort(kept)
	var top []string
	for _, c := range p.Kept[:min(len(p.Kept), loggedChoices)] {
		top = append(
			top,
			fmt.Sprintf("%d %dp %s %s", c.Score, c.Height, c.Codec, release(c.Stream)),
		)
	}
	slog.Info("stremio streams picked", "kind", kind, "id", id, "kept", len(p.Kept),
		"heights", strings.Join(kept, " "), "left", left, "top", top)
}

func release(s Stream) string {
	t := s.Title
	if t == "" {
		t = s.Description
	}
	t, _, _ = strings.Cut(t, "\n")
	if r := []rune(t); len(r) > 60 {
		t = string(r[:60])
	}
	return t
}
