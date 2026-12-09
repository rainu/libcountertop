package localvideo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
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

type navigationFake struct {
	queueFake
	bad     map[string]bool
	mode    string
	current string
	at      time.Duration
	play    bool
}

func (f *navigationFake) Load(m cast.Media, at time.Duration, play bool) error {
	f.urls = append(f.urls, m.URL())
	f.current, f.at, f.play = m.URL(), at, play
	if f.bad[f.current] {
		switch f.mode {
		case "sync":
			return errors.New("private token=secret")
		case "async":
			f.snapshot = urlplayer.Snapshot{State: "error", Error: "private token=secret"}
		default:
			f.snapshot = urlplayer.Snapshot{State: "loading"}
		}
	} else {
		state := "playing"
		if !play {
			state = "paused"
		}
		f.snapshot = urlplayer.Snapshot{State: state, Position: at.Seconds()}
	}
	return nil
}
func TestNavigationFailureTransaction(t *testing.T) {
	links := []string{"https://example.com/a", "https://example.com/b", "https://example.com/c"}
	for _, delta := range []int{-1, 1} {
		for _, mode := range []string{"sync", "async", "timeout"} {
			for _, exhaust := range []bool{false, true} {
				for _, paused := range []bool{false, true} {
					t.Run(fmt.Sprint(delta, mode, exhaust, paused), func(t *testing.T) {
						f := &navigationFake{mode: mode, bad: map[string]bool{}}
						q := NewPlaylist(f)
						if err := q.LoadLinks(links); err != nil {
							t.Fatal(err)
						}
						origin := 0
						target := 2
						if delta < 0 {
							if err := q.Next(); err != nil {
								t.Fatal(err)
							}
							if err := q.Next(); err != nil {
								t.Fatal(err)
							}
							origin, target = 2, 0
						}
						f.snapshot.Position = 17.25
						f.snapshot.Seekable = true
						if paused {
							f.snapshot.State = "paused"
						}
						f.bad[links[1]] = true
						if exhaust {
							f.bad[links[target]] = true
						}
						before := len(f.urls)
						done := make(chan error, 1)
						go func() { done <- q.step(delta) }()
						deadline := time.After(2 * time.Second)
						ticker := time.NewTicker(time.Millisecond)
						defer ticker.Stop()
						var result error
					wait:
						for {
							select {
							case result = <-done:
								break wait
							case <-ticker.C:
								q.mu.Lock()
								if q.navigation != nil && mode == "timeout" {
									q.started = time.Now().Add(-101 * time.Second)
								}
								q.mu.Unlock()
							case <-deadline:
								t.Fatal("navigation stuck")
							}
						}
						expected := []string{links[1], links[target]}
						if exhaust {
							expected = append(expected, links[origin])
							if !errors.Is(result, ErrNavigation) {
								t.Fatal("missing boundary", result)
							}
							if s := q.Snapshot(); s.PlaylistIndex != origin+1 ||
								s.PlaylistLength != 3 ||
								s.State == "error" {
								t.Fatal(s)
							}
							if f.at != 17250*time.Millisecond || f.play == paused {
								t.Fatal("position/pause not restored", f.at, f.play)
							}
						} else if result != nil || q.Snapshot().PlaylistIndex != target+1 {
							t.Fatal(result, q.Snapshot())
						}
						if !reflect.DeepEqual(f.urls[before:], expected) {
							t.Fatal("wrong direction/retry", f.urls[before:])
						}
						count := len(f.urls)
						for range 4 {
							q.Tick()
						}
						if len(f.urls) != count {
							t.Fatal("resumed failed navigation")
						}
					})
				}
			}
		}
	}
}
func TestNavigationHTTPFailureAndCancellation(t *testing.T) {
	for _, mode := range []string{"sync", "async", "timeout", "stop", "replace", "handoff", "native-stop"} {
		t.Run(mode, func(t *testing.T) {
			f := &navigationFake{mode: mode, bad: map[string]bool{"https://example.com/b": true}}
			q := NewPlaylist(f)
			_ = q.LoadLinks([]string{"https://example.com/a", "https://example.com/b"})
			h := New(q)
			done := make(chan int, 1)
			go func() {
				w := httptest.NewRecorder()
				h.ServeHTTP(
					w,
					httptest.NewRequest("POST", "/", strings.NewReader(`{"action":"next"}`)),
				)
				done <- w.Code
			}()
			deadline := time.After(2 * time.Second)
			ticker := time.NewTicker(time.Millisecond)
			defer ticker.Stop()
			acted := false
		wait:
			for {
				select {
				case code := <-done:
					if code != 409 {
						t.Fatal(code)
					}
					break wait
				case <-ticker.C:
					q.mu.Lock()
					pending := q.navigation != nil
					if pending && mode == "timeout" {
						q.started = time.Now().Add(-101 * time.Second)
					}
					q.mu.Unlock()
					if pending && !acted && (mode == "stop" || mode == "replace") {
						// HTTP GET/stop/replacement must not block behind a pending navigation.
						w := httptest.NewRecorder()
						h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
						body := `{"action":"stop"}`
						if mode == "replace" {
							body = `{"action":"load","url":"https://example.com/new"}`
						}
						w = httptest.NewRecorder()
						h.ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
						if w.Code != 204 {
							t.Fatal(w.Code)
						}
						acted = true
					}
					if pending && !acted && (mode == "handoff" || mode == "native-stop") {
						q.mu.Lock()
						f.snapshot.State = "replaced"
						if mode == "native-stop" {
							f.snapshot.State = "idle"
						}
						q.mu.Unlock()
						acted = true
					}
				case <-deadline:
					t.Fatal("HTTP navigation stuck")
				}
			}
			if mode == "sync" || mode == "async" || mode == "timeout" {
				if s := q.Snapshot(); s.PlaylistIndex != 1 || s.State != "playing" {
					t.Fatal(s)
				}
			} else {
				count := len(f.urls)
				for range 3 {
					q.Tick()
				}
				if len(f.urls) != count {
					t.Fatal("old queue resurrected")
				}
			}
		})
	}
}

func TestNavigationRestoresUnseekableSourceFromBeginning(t *testing.T) {
	f := &navigationFake{mode: "sync", bad: map[string]bool{"https://example.com/b": true}}
	q := NewPlaylist(f)
	_ = q.LoadLinks([]string{"https://example.com/a", "https://example.com/b"})
	f.snapshot.Position = 31
	f.snapshot.State = "paused"
	if err := q.Next(); !errors.Is(err, ErrNavigation) {
		t.Fatal(err)
	}
	if f.at != 0 || f.play || q.Snapshot().PlaylistIndex != 1 || q.Snapshot().State != "paused" {
		t.Fatal("unseekable source was not restored safely", f.at, f.play, q.Snapshot())
	}
}

func TestNavigationContextPendingAndDriverLifetime(t *testing.T) {
	for _, previous := range []bool{false, true} {
		for _, cancelWith := range []string{"stop", "replace", "handoff", "success", "exhaust"} {
			t.Run(fmt.Sprint(previous, cancelWith), func(t *testing.T) {
				f := &navigationFake{mode: "timeout", bad: map[string]bool{}}
				q := NewPlaylist(f)
				links := []string{"https://example.com/a", "https://example.com/b"}
				_ = q.LoadLinks(links)
				target := 1
				if previous {
					if err := q.Next(); err != nil {
						t.Fatal(err)
					}
					target = 0
				}
				f.bad[links[target]] = true
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
				defer cancel()
				start := time.Now()
				err := NavigateContext(ctx, q, previous)
				if !errors.Is(err, ErrNavigationPending) ||
					!errors.Is(err, context.DeadlineExceeded) ||
					time.Since(start) > time.Second {
					t.Fatal("wait not bounded/pending", err)
				}
				q.mu.Lock()
				n := q.navigation
				q.mu.Unlock()
				if n == nil {
					t.Fatal("deadline cancelled accepted navigation")
				}
				switch cancelWith {
				case "stop":
					_ = q.Stop()
				case "replace":
					_ = q.LoadLinks([]string{"https://example.com/new"})
				default:
					q.mu.Lock()
					f.snapshot.State = "replaced"
					if cancelWith == "success" {
						f.snapshot.State = "playing"
					}
					if cancelWith == "exhaust" {
						f.snapshot.State = "loading"
						q.started = time.Now().Add(-101 * time.Second)
					}
					q.mu.Unlock()
				}
				// No external lifecycle Tick: the detached driver must finish itself.
				select {
				case <-n.done:
				case <-time.After(time.Second):
					t.Fatal("driver did not finish")
				}
				q.mu.Lock()
				count := len(f.urls)
				q.mu.Unlock()
				for range 3 {
					q.Tick()
				}
				q.mu.Lock()
				defer q.mu.Unlock()
				if q.navigation != nil || len(f.urls) != count {
					t.Fatal("navigation resurrected")
				}
			})
		}
	}
}
func TestNavigationPreCancelledDoesNotStart(t *testing.T) {
	f := &navigationFake{bad: map[string]bool{}}
	q := NewPlaylist(f)
	_ = q.LoadLinks([]string{"https://example.com/a", "https://example.com/b"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := q.NextContext(ctx); !errors.Is(err, context.Canceled) || len(f.urls) != 1 {
		t.Fatal("cancelled request changed playback", err)
	}
}
func TestNavigationDefaultWaitAndHTTPPending(t *testing.T) {
	f := &navigationFake{mode: "timeout", bad: map[string]bool{"https://example.com/b": true}}
	q := NewPlaylist(f)
	_ = q.LoadLinks([]string{"https://example.com/a", "https://example.com/b"})
	defer q.Stop()
	w := httptest.NewRecorder()
	start := time.Now()
	New(q).ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"action":"next"}`)))
	if w.Code != 202 || w.Body.String() != `{"accepted":true,"pending":true}` ||
		time.Since(start) > NavigationWait+time.Second {
		t.Fatal("default HTTP wait not bounded", w.Code, w.Body.String())
	}
	if q.Snapshot().State != "loading" {
		t.Fatal("pending queue lost")
	}
}

type failedStopNavigation struct{ navigationFake }

func (f *failedStopNavigation) Stop() error {
	f.snapshot.State = "idle"
	return errors.New("stop failed")
}
func TestNavigationFailedStopImmediatelyInvalidatesQueue(t *testing.T) {
	f := &failedStopNavigation{navigationFake{bad: map[string]bool{}}}
	q := NewPlaylist(f)
	// LoadLinks also stops first: seed the active state without invoking it.
	q.items = []string{"https://example.com/a", "https://example.com/b"}
	q.active = true
	f.snapshot.State = "playing"
	if err := q.Next(); err == nil {
		t.Fatal("stop failure ignored")
	}
	if s := q.Snapshot(); s.PlaylistLength != 0 || q.active || q.navigation != nil {
		t.Fatal("stale queue retained", s)
	}
}
