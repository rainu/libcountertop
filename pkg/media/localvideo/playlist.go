package localvideo

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
// without HTTP clients. Natural EOF and failed entries advance once; idle
// (native stop or output handoff) cancels remaining items.
type Playlist struct {
	mu        sync.Mutex
	player    Player
	items     []string
	index     int
	active    bool
	failure   error
	itemError error
	direction int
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
	p.items = nil
	p.index = 0
	p.active = false
	p.failure = nil
	p.itemError = nil
	p.direction = 1
	if err = p.player.Stop(); err != nil {
		return err
	}
	p.items = valid
	p.index = 0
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

// start attempts each remaining entry at most once, without recursion. The
// mutex also serializes retries with stop/replacement and manual navigation.
func (p *Playlist) start(m cast.Media, at time.Duration, play bool) error {
	for {
		p.started = time.Now()
		err := p.player.Load(m, at, play)
		if err == nil {
			p.itemError = nil
			p.active = true
			return nil
		}
		p.itemError = publicPlaybackError(err)
		p.reportFailure("load")
		if err := p.player.Stop(); err != nil {
			return p.finishFailure()
		}
		if p.index+p.direction < 0 || p.index+p.direction >= len(p.items) {
			return p.finishFailure()
		}
		p.index += p.direction
		m, at, play = playlistMedia(p.items[p.index]), 0, true
	}
}

func playlistMedia(raw string) cast.Media {
	return cast.Media{
		ContentID:  raw,
		StreamType: cast.StreamBuffered,
		Metadata:   cast.Metadata{Title: "Video"},
	}
}

// Never log provider errors or URLs: even decoder errors may contain signed
// URLs, userinfo, file paths or credentials.
func (p *Playlist) reportFailure(reason string) {
	if len(p.items) == 0 {
		slog.Warn("video load failed", "reason", reason)
		return
	}
	slog.Warn(
		"video playlist item failed",
		"item",
		p.index+1,
		"items",
		len(p.items),
		"reason",
		reason,
	)
}
func (p *Playlist) finishFailure() error {
	p.items, p.index, p.active = nil, 0, false
	p.failure = p.itemError
	if p.failure == nil {
		p.failure = errors.New("Video playback failed: no playable entries remain.")
	}
	return p.failure
}
func (p *Playlist) advance(failed bool) {
	if !failed {
		p.direction = 1
	}
	if err := p.player.Stop(); err != nil {
		_ = p.finishFailure()
		return
	}
	if p.index+p.direction < 0 || p.index+p.direction >= len(p.items) {
		if failed {
			_ = p.finishFailure()
		} else {
			p.items, p.index, p.active = nil, 0, false
		}
		return
	}
	p.index += p.direction
	_ = p.start(playlistMedia(p.items[p.index]), 0, true)
}
func (p *Playlist) Load(m cast.Media, at time.Duration, play bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.items = nil
	p.index = 0
	p.active = false
	p.failure = nil
	p.itemError = nil
	p.direction = 1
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
	// Loading failures skip in the requested navigation direction. Once the
	// selected item plays, natural progression is forward again.
	if s.State == "playing" || s.State == "paused" {
		p.direction = 1
	}
	switch {
	case s.State == "loading" && time.Since(p.started) > 100*time.Second:
		p.itemError = nil
		p.reportFailure("loading timeout")
		p.advance(true)
	case s.State == "error":
		p.itemError = snapshotPlaybackError(s)
		p.reportFailure("playback")
		p.advance(true)
	case s.State == "replaced":
		p.items, p.index, p.active = nil, 0, false
	case s.Ended:
		p.advance(false)
	case s.State == "idle":
		p.items = nil
		p.index = 0
		p.active = false
	}
}
func (p *Playlist) Snapshot() urlplayer.Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.player.Snapshot()
	if s.State == "error" {
		s.Error = "Video item could not be played."
		if s.PublicError != "" {
			s.Error = s.PublicError
		}
	}
	if p.navigable(s) {
		s.PlaylistIndex, s.PlaylistLength = p.index+1, len(p.items)
		s.HasNext, s.HasPrevious = p.index+1 < len(p.items), p.index > 0
	}
	if p.failure != nil {
		s.State = "error"
		s.Error = p.failure.Error()
		s.PublicError = ""
		if e := publicPlaybackError(p.failure); e != nil {
			s.PublicError = e.Error()
		}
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
	p.items = nil
	p.index = 0
	p.active = false
	p.failure = nil
	p.itemError = nil
	p.direction = 1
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

// ErrNavigation does not alter current playback or wrap at playlist boundaries.
var ErrNavigation = errors.New("no adjacent video in the active playlist")

func (p *Playlist) navigable(s urlplayer.Snapshot) bool {
	return p.active && len(p.items) > 0 && s.State != "error" && s.State != "replaced" &&
		(s.State != "idle" || s.Ended)
}

// Bounds reports capabilities without exposing media URLs. Next is returned first.
// UI reads must not wait for a queue mutation: player teardown can itself wait
// for the video-page worker to exit. Disable navigation during that transition.
func (p *Playlist) Bounds() (bool, bool) {
	if !p.mu.TryLock() {
		return false, false
	}
	defer p.mu.Unlock()
	if p.failure != nil || !p.navigable(p.player.Snapshot()) {
		return false, false
	}
	return p.index+1 < len(p.items), p.index > 0
}

// A manual step starts the adjacent item at its beginning, playing. Failed
// starts skip in the requested direction, bounded without wrapping. Once an
// item plays, natural EOF and subsequent playback errors progress forward.
// Stop/load and EOF/step races are serialized by the same queue mutex.
func (p *Playlist) step(delta int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.navigable(p.player.Snapshot()) || p.index+delta < 0 || p.index+delta >= len(p.items) {
		return ErrNavigation
	}
	if err := p.player.Stop(); err != nil {
		p.items, p.active = nil, false
		return err
	}
	p.index += delta
	p.direction = delta
	return p.start(
		cast.Media{
			ContentID:  p.items[p.index],
			StreamType: cast.StreamBuffered,
			Metadata:   cast.Metadata{Title: "Video"},
		},
		0,
		true,
	)
}
func (p *Playlist) Next() error     { return p.step(1) }
func (p *Playlist) Previous() error { return p.step(-1) }

// Navigate keeps the original Player interface compatible with non-queue players.
func Navigate(p Player, previous bool) error {
	q, ok := p.(interface {
		Next() error
		Previous() error
	})
	if !ok {
		return ErrNavigation
	}
	if previous {
		return q.Previous()
	}
	return q.Next()
}

// Preserve only explicitly public diagnostic text, never an outer error string.
type playbackError string

func (e playbackError) Error() string         { return string(e) }
func (e playbackError) PlaybackError() string { return string(e) }
func publicPlaybackError(err error) error {
	var public interface{ PlaybackError() string }
	if errors.As(err, &public) && public.PlaybackError() != "" {
		return playbackError(public.PlaybackError())
	}
	return nil
}
func snapshotPlaybackError(s urlplayer.Snapshot) error {
	if s.PublicError != "" {
		return playbackError(s.PublicError)
	}
	return nil
}
