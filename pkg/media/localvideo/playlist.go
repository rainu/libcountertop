package localvideo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/smburl"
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
	mu         sync.Mutex
	player     Player
	items      []string
	index      int
	active     bool
	failure    error
	itemError  error
	direction  int
	started    time.Time
	navigation *navigation
}

type navigation struct {
	index  int
	at     time.Duration
	play   bool
	done   chan struct{}
	result error
}

func (p *Playlist) cancelNavigation() {
	if p.navigation != nil {
		p.navigation.result = ErrNavigation
		close(p.navigation.done)
		p.navigation = nil
	}
}
func NewPlaylist(p Player) *Playlist { return &Playlist{player: p} }
func (p *Playlist) LoadLinks(links []string) error {
	valid, err := ValidateLinks(links)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cancelNavigation()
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
		p.itemError = safeLoadError(err)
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
	if p.navigation != nil {
		n := p.navigation
		p.navigation = nil
		p.index, p.direction, p.failure, p.itemError = n.index, 1, nil, nil
		p.started = time.Now()
		// Restore exactly once, at the saved position and pause state.
		err := p.player.Load(playlistMedia(p.items[p.index]), n.at, n.play)
		if err == nil {
			p.active = true
			n.result = ErrNavigation
			close(n.done)
			return ErrNavigation
		}
		p.itemError = safeLoadError(err)
		_ = p.player.Stop()
		n.result = ErrNavigation
		close(n.done)
	}
	p.items, p.index, p.active = nil, 0, false
	p.failure = p.itemError
	if p.failure == nil {
		p.failure = terminalPlaybackError{}
	}
	return p.failure
}
func (p *Playlist) advance(failed bool) {
	if !failed {
		p.direction = 1
		if p.navigation != nil {
			close(p.navigation.done)
			p.navigation = nil
		}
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
	p.cancelNavigation()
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
		if p.navigation != nil {
			close(p.navigation.done)
			p.navigation = nil
		}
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
		p.cancelNavigation()
		p.items, p.index, p.active = nil, 0, false
	case s.Ended:
		p.advance(false)
	case s.State == "idle":
		p.cancelNavigation()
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
		if public := publicPlaybackError(p.failure); public != nil {
			s.Error = public.Error()
			s.PublicError = s.Error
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
	p.cancelNavigation()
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

// ErrNavigation identifies a direct boundary or exhausted manual search.
// An exhausted search restores the original position/pause state without wrapping.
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

// NavigationWait bounds caller waiting, not the queue's per-item loading policy.
const NavigationWait = 2 * time.Second

// ErrNavigationPending means navigation was accepted and continues after the
// caller stopped waiting. Stop, replacement and handoff still cancel it.
var ErrNavigationPending = errors.New("video navigation accepted and still pending")

// A manual step starts the adjacent item at its beginning, playing. Failed
// starts skip in the requested direction, bounded without wrapping. Exhaustion
// restores the original item and returns ErrNavigation. Once an
// item plays, natural EOF and subsequent playback errors progress forward.
// Stop/load and EOF/step races are serialized by the same queue mutex.
func (p *Playlist) step(delta int) error {
	return p.stepContext(context.Background(), delta)
}
func (p *Playlist) stepContext(ctx context.Context, delta int) error {
	ctx, cancel := context.WithTimeout(ctx, NavigationWait)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	s := p.player.Snapshot()
	if p.navigation != nil || !p.navigable(s) || p.index+delta < 0 ||
		p.index+delta >= len(p.items) {
		p.mu.Unlock()
		return ErrNavigation
	}
	if err := ctx.Err(); err != nil {
		p.mu.Unlock()
		return err
	}
	if err := p.player.Stop(); err != nil {
		// A failed teardown cannot promise that the original item still plays.
		// Invalidate immediately instead of waiting for a later idle Tick.
		p.items, p.index, p.active = nil, 0, false
		p.failure, p.itemError, p.direction = nil, nil, 1
		p.mu.Unlock()
		return err
	}
	at := time.Duration(s.Position * float64(time.Second))
	if !s.Seekable {
		at = 0
	}
	n := &navigation{index: p.index, at: at,
		play: s.State != "paused", done: make(chan struct{})}
	p.navigation = n
	p.index += delta
	p.direction = delta
	err := p.start(playlistMedia(p.items[p.index]), 0, true)
	p.mu.Unlock()
	if err != nil {
		return err
	}
	// Queue progression belongs to the navigation, not the waiting request.
	// Closing done broadcasts completion to both the driver and the caller.
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-n.done:
				return
			case <-ticker.C:
				p.Tick()
			}
		}
	}()
	select {
	case <-n.done:
		return n.result
	case <-ctx.Done():
		// Prefer a completed result if completion raced the caller's deadline.
		select {
		case <-n.done:
			return n.result
		default:
			return errors.Join(ErrNavigationPending, ctx.Err())
		}
	}
}
func (p *Playlist) NextContext(ctx context.Context) error     { return p.stepContext(ctx, 1) }
func (p *Playlist) PreviousContext(ctx context.Context) error { return p.stepContext(ctx, -1) }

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

// NavigateContext uses context-aware queues without changing Player.
func NavigateContext(ctx context.Context, p Player, previous bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	q, ok := p.(interface {
		NextContext(context.Context) error
		PreviousContext(context.Context) error
	})
	if !ok {
		return ErrNavigation
	}
	if previous {
		return q.PreviousContext(ctx)
	}
	return q.NextContext(ctx)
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

// Preserve classification without retaining private outer error text.
func safeLoadError(err error) error {
	public := publicPlaybackError(err)
	for _, sentinel := range []error{smburl.ErrURL, youtubeurl.ErrURL, ErrPlaylist} {
		if errors.Is(err, sentinel) {
			if public != nil {
				return classifiedPlaybackError{sentinel, public.Error()}
			}
			return sentinel
		}
	}
	return public
}

type classifiedPlaybackError struct {
	cause   error
	message string
}

func (e classifiedPlaybackError) Error() string         { return e.message }
func (e classifiedPlaybackError) PlaybackError() string { return e.message }
func (e classifiedPlaybackError) Unwrap() error         { return e.cause }

type terminalPlaybackError struct{}

func (terminalPlaybackError) Error() string {
	return "video playback failed: no playable entries remain"
}
func (terminalPlaybackError) PlaybackError() string {
	return "Video playback failed: no playable entries remain."
}
