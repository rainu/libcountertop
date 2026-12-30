package subtitles

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	readWait = 15 * time.Second
	liveKept = 64
)

type Playing struct {
	Captions *Captions
	Key      string
	At       time.Duration
}

type Captions struct {
	Read    func(ctx context.Context, t Track) ([]Cue, error)
	Changed func()
	Wanted  func() []string

	mu     sync.Mutex
	key    string
	tracks []Track
	chosen int
	cues   []Cue
	live   []Cue
	busy   bool
	failed bool
	turn   int
	off    bool
	given  given
}

type given struct {
	key  string
	cues []Cue
}

// Give shows cues read elsewhere in place of any chosen track, until given none.
func (c *Captions) Give(key string, cues []Cue) {
	cues = slices.Clone(cues)
	sortCues(cues)
	c.mu.Lock()
	c.given = given{key: key, cues: cues}
	c.mu.Unlock()
	c.changed()
}

func (c *Captions) Start(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.key == key {
		return
	}
	c.key, c.tracks, c.chosen, c.cues, c.live, c.busy, c.failed = key, nil, -1, nil, nil, false, false
	c.turn++
}

func (c *Captions) Offer(key string, tracks []Track) {
	c.mu.Lock()
	if c.key != key {
		c.mu.Unlock()
		return
	}
	before := c.tracks
	c.tracks = slices.Clone(tracks)
	if slices.ContainsFunc(before, Track.InVideo) &&
		!slices.ContainsFunc(c.tracks, Track.InVideo) {
		c.tracks = append(c.tracks, Track{})
	}
	if c.chosen >= 0 && c.chosen < len(before) {
		c.chosen = slices.Index(c.tracks, before[c.chosen])
		if c.chosen < 0 {
			c.cues, c.busy, c.failed = nil, false, false
			c.turn++
		}
	}
	auto := c.Wanted != nil && c.chosen < 0 && !c.off && len(tracks) > 0 && !tracks[0].InVideo() &&
		slices.ContainsFunc(
			c.Wanted(),
			func(w string) bool { return Language(w) == Language(tracks[0].Lang) },
		)
	c.mu.Unlock()
	if auto {
		c.choose(key, 0, false)
		return
	}
	c.changed()
}

func (c *Captions) Heard(key string, cue Cue) {
	c.mu.Lock()
	if c.key != key {
		c.mu.Unlock()
		return
	}
	offered := slices.ContainsFunc(c.tracks, Track.InVideo)
	if !offered {
		c.tracks = append(c.tracks, Track{})
	}
	if i := slices.IndexFunc(c.live, func(l Cue) bool { return l.Start == cue.Start }); i >= 0 {
		c.live[i] = cue
	} else {
		c.live = append(c.live, cue)
		sortCues(c.live)
	}
	if len(c.live) > liveKept {
		c.live = slices.Delete(c.live, 0, len(c.live)-liveKept)
	}
	shown := c.chosen >= 0 && c.tracks[c.chosen].InVideo()
	c.mu.Unlock()
	if !offered || shown {
		c.changed()
	}
}

func (c *Captions) Choose(key string, i int) { c.choose(key, i, true) }

func (c *Captions) choose(key string, i int, asked bool) {
	c.mu.Lock()
	if c.key != key || i >= len(c.tracks) {
		c.mu.Unlock()
		return
	}
	if asked {
		c.off = i < 0
	}
	c.turn++
	turn := c.turn
	c.chosen, c.cues, c.failed = i, nil, false
	c.busy = i >= 0 && !c.tracks[i].InVideo()
	var track Track
	if i >= 0 {
		track = c.tracks[i]
	}
	read := c.Read
	c.mu.Unlock()
	c.changed()
	if i < 0 || track.InVideo() {
		return
	}
	if read == nil {
		read = func(ctx context.Context, t Track) ([]Cue, error) { return Read(ctx, nil, t) }
	}
	safe.Go("subtitles read", func() {
		ctx, cancel := context.WithTimeout(context.Background(), readWait)
		defer cancel()
		cues, err := read(ctx, track)
		if err != nil {
			slog.Warn("subtitles read", "lang", track.Lang, "err", err)
		}
		c.mu.Lock()
		if c.turn == turn {
			c.cues, c.busy, c.failed = cues, false, err != nil
		}
		c.mu.Unlock()
		c.changed()
	})
}

func (c *Captions) State(key string) (tracks []Track, chosen int, busy bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.key != key {
		return nil, -1, false
	}
	return slices.Clone(c.tracks), c.chosen, c.busy
}

func (c *Captions) Failed(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.key == key && c.failed
}

func (c *Captions) Line(
	key string,
	at time.Duration,
) (text string, until time.Duration, changes bool) {
	cues := c.picked(key)
	if len(cues) == 0 {
		return "", 0, false
	}
	next, changes := nextChange(cues, at)
	return Showing(cues, at), next - at, changes
}

func (c *Captions) picked(key string) []Cue {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.given.cues) > 0 && c.given.key == key {
		return c.given.cues
	}
	if c.key != key || c.chosen < 0 || c.chosen >= len(c.tracks) {
		return nil
	}
	if c.tracks[c.chosen].InVideo() {
		return slices.Clone(c.live)
	}
	return c.cues
}

func (c *Captions) changed() {
	c.mu.Lock()
	f := c.Changed
	c.mu.Unlock()
	if f != nil {
		f()
	}
}
