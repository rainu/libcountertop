package localvideo

import (
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
)

type queueFake struct {
	snapshot urlplayer.Snapshot
	urls     []string
	fail     bool
}

func (f *queueFake) Load(m cast.Media, _ time.Duration, _ bool) error {
	f.urls = append(f.urls, m.URL())
	if f.fail {
		return errors.New("private upstream error")
	}
	f.snapshot = urlplayer.Snapshot{State: "loading"}
	return nil
}

func (f *queueFake) Stop() error                  { f.snapshot = urlplayer.Snapshot{State: "idle"}; return nil }
func (f *queueFake) Play() error                  { f.snapshot.State = "playing"; return nil }
func (f *queueFake) Pause() error                 { f.snapshot.State = "paused"; return nil }
func (f *queueFake) Seek(time.Duration) error     { f.snapshot.Ended = false; return nil }
func (f *queueFake) Snapshot() urlplayer.Snapshot { return f.snapshot }
func TestPlaylistOrderEndOnceAndSMB(t *testing.T) {
	f := &queueFake{}
	q := NewPlaylist(f)
	links := []string{"smb://media/a.mp4", "smb://media/b.mp4", "https://example.com/c.mp4"}
	if err := q.LoadLinks(links); err != nil {
		t.Fatal(err)
	}
	links[1] = "https://example.com/mutated.mp4"
	for i := 0; i < 3; i++ {
		q.Tick()
		q.Tick()
		if len(f.urls) != i+1 {
			t.Fatal("advanced without EOF", f.urls)
		}
		f.snapshot = urlplayer.Snapshot{State: "idle", Ended: true}
		q.Tick()
	}
	for range 4 {
		q.Tick()
	}
	if strings.Join(
		f.urls,
		",",
	) != "smb://media/a.mp4,smb://media/b.mp4,https://example.com/c.mp4" ||
		q.Snapshot().State != "idle" {
		t.Fatal("wrong ordering or stale EOF", f.urls, q.Snapshot())
	}
}
func TestPlaylistStopReplacementPauseAndFailure(t *testing.T) {
	for _, mode := range []string{"stop", "native-stop", "handoff", "replace", "failure", "sync-failure", "pause", "seek"} {
		t.Run(mode, func(t *testing.T) {
			f := &queueFake{}
			q := NewPlaylist(f)
			_ = q.LoadLinks([]string{"https://example.com/a.mp4", "https://example.com/b.mp4"})
			switch mode {
			case "stop":
				_ = q.Stop()
			case "native-stop", "handoff":
				f.snapshot = urlplayer.Snapshot{State: "idle"}
			case "replace":
				_ = q.Load(cast.Media{ContentID: "https://example.com/new.mp4"}, 0, true)
			case "failure":
				f.snapshot = urlplayer.Snapshot{State: "error", Error: "Could not open video"}
			case "sync-failure":
				f.fail = true
				f.snapshot.Ended = true
			case "pause":
				_ = q.Pause()
			case "seek":
				_ = q.Seek(time.Second)
			}
			q.Tick()
			q.Tick()
			if mode == "pause" || mode == "seek" {
				if len(f.urls) != 1 {
					t.Fatal("pause/seek advanced")
				}
				f.snapshot.Ended = true
				q.Tick()
				if len(f.urls) != 2 {
					t.Fatal("pause/seek lost queue")
				}
				return
			}
			if mode == "failure" || mode == "sync-failure" {
				if q.Snapshot().State != "error" || q.Snapshot().Error == "" {
					t.Fatal("missing failure")
				}
			}
			count := len(f.urls)
			f.snapshot.Ended = true
			q.Tick()
			if len(f.urls) != count {
				t.Fatal("cancelled queue resumed")
			}
			f.fail = false
			if err := q.LoadLinks([]string{"https://example.com/recover.mp4"}); err != nil ||
				q.Snapshot().State == "error" {
				t.Fatal("wedged after cancellation", err)
			}
		})
	}
}
func TestPlaylistValidationIsAtomic(t *testing.T) {
	f := &queueFake{}
	q := NewPlaylist(f)
	_ = q.LoadLinks([]string{"https://example.com/a.mp4", "https://example.com/b.mp4"})
	for _, raw := range []string{"[]", "[null]", "[1]", "[", "null", "[\"file:///bad\"]", "[\"https://example.com/a\",\"https://youtube.com/playlist?list=x\"]"} {
		if _, err := ParseLinks(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, links := range [][]string{nil, {}, {" "}, {"https://example.com/a", "smb://private/a"}, make([]string, 101)} {
		if err := q.LoadLinks(links); err == nil {
			t.Fatal("accepted invalid queue")
		}
	}
	f.snapshot.Ended = true
	q.Tick()
	if len(f.urls) != 2 || f.urls[1] != "https://example.com/b.mp4" {
		t.Fatal("invalid request disrupted existing queue")
	}
}
func TestPlaylistHTTPBothFormsAndMalformedLists(t *testing.T) {
	f := &queueFake{}
	q := NewPlaylist(f)
	h := New(q)
	for _, body := range []string{
		`{"action":"load","url":"https://example.com/a.mp4"}`,
		`{"action":"load","urls":["smb://media/a.mp4","smb://media/b.mp4"]}`,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != 204 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	count := len(f.urls)
	for _, body := range []string{
		`{"action":"load","urls":[]}`, `{"action":"load","urls":null}`, `{"action":"load","urls":[null]}`,
		`{"action":"load","urls":"bad"}`, `{"action":"load","urls":[1]}`,
		`{"action":"load","url":"https://example.com/a","urls":["https://example.com/b"]}`,
		`{"action":"load","urls":["https://example.com/a","file:///bad"]}`,
		`{"action":"load","url":null}`, `{"action":"load"}`,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatal(body, w.Code)
		}
	}
	if len(f.urls) != count {
		t.Fatal("malformed request changed player")
	}
	f.snapshot.Ended = true
	q.Tick()
	if f.urls[len(f.urls)-1] != "smb://media/b.mp4" {
		t.Fatal("HTTP playlist did not advance")
	}
}
func TestPlaylistConcurrentCommands(t *testing.T) {
	q := NewPlaylist(&queueFake{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			for range 20 {
				_ = q.LoadLinks([]string{"https://example.com/a", "https://example.com/b"})
				q.Tick()
				_ = q.Pause()
				_ = q.Play()
				_ = q.Seek(time.Second)
				q.Snapshot()
				_ = q.Stop()
			}
		})
	}
	wg.Wait()
}

func TestPlaylistStartupTimeoutCancelsRemaining(t *testing.T) {
	f := &queueFake{}
	q := NewPlaylist(f)
	_ = q.LoadLinks([]string{"https://example.com/a", "https://example.com/b"})
	q.started = time.Now().Add(-101 * time.Second)
	q.Tick()
	if q.Snapshot().State != "error" || len(f.urls) != 1 {
		t.Fatal("stalled load did not cancel playlist")
	}
	_ = q.LoadLinks([]string{"https://example.com/new"})
	q.Tick()
	if q.Snapshot().State != "loading" {
		t.Fatal("timeout wedged next request")
	}
}
