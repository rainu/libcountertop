package localvideo

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
	"github.com/ygelfand/libcountertop/pkg/media/youtubeurl"
)

const MaxPlaylistItems = 100

var ErrPlaylist = errors.New("use one video URL or a nonempty list of at most 100 valid video URLs")

// ParseLinks accepts an ordinary URL or the JSON-array string carried by the
// existing Home Assistant media URL field. No URLs are persisted or reported.
func ParseLinks(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	links := []string{raw}
	if strings.HasPrefix(raw, "[") {
		if len(raw) > 1<<20 || json.Unmarshal([]byte(raw), &links) != nil {
			return nil, ErrPlaylist
		}
	}
	return ValidateLinks(links)
}
func ValidateLinks(links []string) ([]string, error) {
	if len(links) == 0 || len(links) > MaxPlaylistItems {
		return nil, ErrPlaylist
	}
	out := make([]string, len(links))
	for i, raw := range links {
		raw = strings.TrimSpace(raw)
		if !ValidURL(raw) {
			return nil, ErrPlaylist
		}
		if _, _, err := youtubeurl.Parse(raw); err != nil {
			return nil, err
		}
		out[i] = raw
	}
	return out, nil
}

// Playlist serializes queue changes and commands. The owner calls Tick even
// without HTTP clients. Only explicit natural EOF advances; idle (native stop
// or output handoff) and errors cancel remaining items.
type Playlist struct {
	mu        sync.Mutex
	player    Player
	remaining []string
	active    bool
	failure   string
	started   time.Time
}

func NewPlaylist(p Player) *Playlist { return &Playlist{player: p} }
func (p *Playlist) LoadLinks(links []string) error {
	valid, err := ValidateLinks(links)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.remaining = nil
	p.active = false
	p.failure = ""
	if err = p.player.Stop(); err != nil {
		return err
	}
	p.remaining = valid[1:]
	return p.start(
		cast.Media{
			ContentID:  valid[0],
			StreamType: cast.StreamBuffered,
			Metadata:   cast.Metadata{Title: "Video"},
		},
		0,
		true,
	)
}
func (p *Playlist) start(m cast.Media, at time.Duration, play bool) error {
	p.started = time.Now()
	err := p.player.Load(m, at, play)
	p.active = err == nil
	if err != nil {
		p.remaining = nil
		_ = p.player.Stop()
		p.failure = "Video playlist stopped: an item could not be played."
	}
	return err
}
func (p *Playlist) Load(m cast.Media, at time.Duration, play bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.remaining = nil
	p.active = false
	p.failure = ""
	if err := p.player.Stop(); err != nil {
		return err
	}
	return p.start(m, at, play)
}
func (p *Playlist) Tick() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.active {
		return
	}
	s := p.player.Snapshot()
	if s.State != "loading" {
		p.started = time.Now()
	}
	switch {
	case s.State == "loading" && time.Since(p.started) > 100*time.Second:
		p.failure = "Video playlist stopped: an item remained loading for 100 seconds."
		p.remaining = nil
		p.active = false
		_ = p.player.Stop()
	case s.State == "error":
		p.failure = "Video playlist stopped: " + s.Error
		p.remaining = nil
		p.active = false
		_ = p.player.Stop()
	case s.Ended:
		if len(p.remaining) == 0 {
			p.active = false
			_ = p.player.Stop()
			return
		}
		next := p.remaining[0]
		p.remaining = p.remaining[1:]
		_ = p.start(
			cast.Media{
				ContentID:  next,
				StreamType: cast.StreamBuffered,
				Metadata:   cast.Metadata{Title: "Video"},
			},
			0,
			true,
		)
	case s.State == "idle" || s.State == "replaced":
		p.remaining = nil
		p.active = false
	}
}
func (p *Playlist) Snapshot() urlplayer.Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.player.Snapshot()
	if p.failure != "" {
		s.State = "error"
		s.Error = p.failure
	}
	return s
}
func (p *Playlist) Play() error  { p.mu.Lock(); defer p.mu.Unlock(); return p.player.Play() }
func (p *Playlist) Pause() error { p.mu.Lock(); defer p.mu.Unlock(); return p.player.Pause() }
func (p *Playlist) Seek(at time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.player.Seek(at)
}
func (p *Playlist) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.remaining = nil
	p.active = false
	p.failure = ""
	return p.player.Stop()
}

// LoadLinks preserves single-URL compatibility for callers without a queue;
// multiple links require the host-owned playlist lifecycle.
func LoadLinks(p Player, links []string) error {
	if q, ok := p.(interface{ LoadLinks([]string) error }); ok {
		return q.LoadLinks(links)
	}
	if len(links) != 1 {
		return fmt.Errorf("playlist playback unavailable")
	}
	return p.Load(
		cast.Media{
			ContentID:  links[0],
			StreamType: cast.StreamBuffered,
			Metadata:   cast.Metadata{Title: "Video"},
		},
		0,
		true,
	)
}
