// Package localvideo exposes a local URL player behind the host's authenticated web API.
package localvideo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/smburl"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
	"github.com/ygelfand/libcountertop/pkg/media/youtubeurl"
)

type Player interface {
	Load(cast.Media, time.Duration, bool) error
	Play() error
	Pause() error
	Stop() error
	Seek(time.Duration) error
	Snapshot() urlplayer.Snapshot
}
type Handler struct {
	mu     sync.Mutex
	player Player
}

func New(p Player) *Handler { return &Handler{player: p} }

func ValidURL(raw string) bool {
	if strings.HasPrefix(raw, "smb:") {
		_, err := smburl.Parse(raw)
		return err == nil
	}
	if len(raw) > 8192 {
		return false
	}
	u, err := url.Parse(raw)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil {
		if _, youtube, _ := youtubeurl.Parse(raw); youtube {
			// Let the common router produce the actionable YouTube validation error.
			return true
		}
	}
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" &&
		u.User == nil &&
		u.Fragment == ""
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path != "/" && r.URL.Path != "" {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet {
		h.mu.Lock()
		s := h.player.Snapshot()
		h.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var cmd struct {
		Action   string          `json:"action"`
		URL      json.RawMessage `json:"url"`
		URLs     json.RawMessage `json:"urls"`
		Position float64         `json:"position"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if d.Decode(&cmd) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "Invalid playback request", 400)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	var err error
	switch cmd.Action {
	case "load":
		var links []string
		if len(cmd.URL) > 0 && len(cmd.URLs) > 0 {
			http.Error(w, "Supply url or urls, not both", 400)
			return
		}
		if len(cmd.URLs) > 0 {
			if json.Unmarshal(cmd.URLs, &links) != nil {
				http.Error(w, ErrPlaylist.Error(), 400)
				return
			}
		} else {
			var raw string
			if json.Unmarshal(cmd.URL, &raw) != nil {
				http.Error(w, ErrPlaylist.Error(), 400)
				return
			}
			links = []string{raw}
		}
		links, err = ValidateLinks(links)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		err = LoadLinks(h.player, links)
	case "next", "previous":
		h.mu.Unlock()
		err = NavigateContext(r.Context(), h.player, cmd.Action == "previous")
		h.mu.Lock()
	case "play":
		err = h.player.Play()
	case "pause":
		err = h.player.Pause()
	case "stop":
		err = h.player.Stop()
	case "seek":
		if math.IsNaN(cmd.Position) || math.IsInf(cmd.Position, 0) || cmd.Position < 0 ||
			cmd.Position > float64((1<<63-1)/int64(time.Second)) {
			http.Error(w, "Invalid playback position", 400)
			return
		}
		if !h.player.Snapshot().Seekable {
			http.Error(
				w,
				"This source does not support seeking. Playback can continue; restart from the beginning or select another video.",
				http.StatusConflict,
			)
			return
		} else {
			err = h.player.Seek(time.Duration(cmd.Position * float64(time.Second)))
		}
	default:
		http.Error(w, "Unknown playback action", 400)
		return
	}
	if errors.Is(err, ErrNavigationPending) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"accepted":true,"pending":true}`))
		return
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		http.Error(w, "Navigation request cancelled before acceptance", http.StatusRequestTimeout)
		return
	}
	if errors.Is(err, ErrNavigation) {
		http.Error(w, ErrNavigation.Error(), http.StatusConflict)
		return
	}
	var terminal terminalPlaybackError
	if errors.As(err, &terminal) {
		http.Error(w, terminal.PlaybackError(), http.StatusConflict)
		return
	}
	var public interface{ PlaybackError() string }
	if errors.As(err, &public) {
		http.Error(w, public.PlaybackError(), http.StatusBadRequest)
		return
	}
	if errors.Is(err, ErrPlaylist) {
		http.Error(w, ErrPlaylist.Error(), http.StatusBadRequest)
		return
	}
	if errors.Is(err, smburl.ErrURL) {
		http.Error(w, smburl.ErrURL.Error(), http.StatusBadRequest)
		return
	}
	if errors.Is(err, youtubeurl.ErrURL) {
		http.Error(w, youtubeurl.ErrURL.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(
			w,
			"Playback command is not available for the current media",
			http.StatusConflict,
		)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
