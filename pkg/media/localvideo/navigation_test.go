package localvideo

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
)

func TestNavigationHistoryBoundsAndEOF(t *testing.T) {
	f := &queueFake{}
	q := NewPlaylist(f)
	links := []string{"smb://media/a.mp4", "https://example.com/b.mp4", "smb://media/c.mp4"}
	if err := q.LoadLinks(links); err != nil {
		t.Fatal(err)
	}
	if err := q.Previous(); !errors.Is(err, ErrNavigation) || len(f.urls) != 1 {
		t.Fatal("first boundary changed playback")
	}
	for _, step := range []func() error{q.Next, q.Previous, q.Next, q.Next} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if s := q.Snapshot(); s.PlaylistIndex != 3 || s.PlaylistLength != 3 || s.HasNext ||
		!s.HasPrevious {
		t.Fatal(s)
	}
	if err := q.Next(); !errors.Is(err, ErrNavigation) || len(f.urls) != 5 {
		t.Fatal("last boundary changed playback")
	}
	if err := q.Previous(); err != nil {
		t.Fatal(err)
	}
	f.snapshot = urlplayer.Snapshot{State: "idle", Ended: true}
	q.Tick()
	q.Tick()
	if f.urls[len(f.urls)-1] != links[2] || len(f.urls) != 7 {
		t.Fatal("EOF after reverse skipped or duplicated an item", f.urls)
	}
	f.snapshot.Ended = true
	q.Tick()
	if s := q.Snapshot(); s.PlaylistLength != 0 || s.HasPrevious || s.HasNext {
		t.Fatal("finished queue retained navigation", s)
	}
	if err := q.Previous(); !errors.Is(err, ErrNavigation) {
		t.Fatal("finished list resurrected")
	}
}

func TestNavigationCancellationAndReplacement(t *testing.T) {
	for _, mode := range []string{"stop", "native-stop", "handoff", "error", "replace", "failed-skip"} {
		t.Run(mode, func(t *testing.T) {
			f := &queueFake{}
			q := NewPlaylist(f)
			if err := q.LoadLinks(
				[]string{"https://example.com/a", "https://example.com/b"},
			); err != nil {
				t.Fatal(err)
			}
			if err := q.Next(); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "stop":
				if err := q.Stop(); err != nil {
					t.Fatal(err)
				}
			case "native-stop":
				f.snapshot = urlplayer.Snapshot{State: "idle"}
			case "handoff":
				f.snapshot = urlplayer.Snapshot{State: "replaced"}
			case "error":
				f.snapshot = urlplayer.Snapshot{State: "error", Error: "safe"}
			case "replace":
				if err := q.LoadLinks([]string{"https://example.com/new"}); err != nil {
					t.Fatal(err)
				}
			case "failed-skip":
				f.fail = true
				if err := q.Previous(); err == nil {
					t.Fatal("failure lost")
				}
			}
			count := len(f.urls)
			if err := q.Previous(); !errors.Is(err, ErrNavigation) || len(f.urls) != count {
				t.Fatal("old history resurrected", err)
			}
			if err := q.Next(); !errors.Is(err, ErrNavigation) {
				t.Fatal("cancelled future resurrected")
			}
		})
	}
}

func TestNavigationHTTPContract(t *testing.T) {
	f := &queueFake{}
	q := NewPlaylist(f)
	h := New(q)
	request := func(body string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		return w.Code
	}
	if request(`{"action":"next"}`) != 409 {
		t.Fatal("idle navigation accepted")
	}
	if request(`{"action":"load","urls":["https://example.com/a","smb://media/b"]}`) != 204 {
		t.Fatal("load failed")
	}
	if request(`{"action":"previous"}`) != 409 {
		t.Fatal("wrapped at start")
	}
	if request(`{"action":"pause"}`) != 204 || request(`{"action":"next"}`) != 204 {
		t.Fatal("paused step failed")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	var s urlplayer.Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if s.PlaylistIndex != 2 || !s.HasPrevious || s.HasNext || s.State == "paused" {
		t.Fatal(s)
	}
	if strings.Contains(w.Body.String(), "example.com") ||
		strings.Contains(w.Body.String(), "smb://") {
		t.Fatal("private links in status")
	}
	if request(`{"action":"next"}`) != 409 || request(`{"action":"previous"}`) != 204 {
		t.Fatal("navigation failed")
	}
}

func TestNavigationConcurrentCommands(t *testing.T) {
	q := NewPlaylist(&queueFake{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 30 {
				_ = q.LoadLinks([]string{"https://example.com/a", "https://example.com/b"})
				_ = q.Next()
				_ = q.Previous()
				q.Tick()
				_ = q.Stop()
				_ = q.Snapshot()
			}
		}()
	}
	wg.Wait()
}

// The real player Stop joins the video-page worker. That worker can be inside
// navigation rendering, so a queue capability read must not wait for Stop's lock.
type boundsDuringStop struct {
	queueFake
	bounds func() (bool, bool)
}

func (f *boundsDuringStop) Stop() error {
	if f.bounds != nil {
		next, previous := f.bounds()
		if next || previous {
			return errors.New("navigation available during transition")
		}
	}
	return f.queueFake.Stop()
}
func TestNavigationBoundsCannotDeadlockPlayerTeardown(t *testing.T) {
	for _, action := range []string{"stop", "replace", "next"} {
		t.Run(action, func(t *testing.T) {
			f := &boundsDuringStop{}
			q := NewPlaylist(f)
			if err := q.LoadLinks(
				[]string{"https://example.com/a", "https://example.com/b"},
			); err != nil {
				t.Fatal(err)
			}
			if next, previous := q.Bounds(); !next || previous {
				t.Fatal("initial bounds", next, previous)
			}
			f.bounds = q.Bounds
			done := make(chan error, 1)
			go func() {
				switch action {
				case "stop":
					done <- q.Stop()
				case "replace":
					done <- q.LoadLinks([]string{"https://example.com/new"})
				case "next":
					done <- q.Next()
				}
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("navigation read deadlocked player teardown")
			}
		})
	}
}
