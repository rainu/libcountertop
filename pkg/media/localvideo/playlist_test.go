package localvideo

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"reflect"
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
	for _, mode := range []string{"stop", "native-stop", "handoff", "replace", "sync-failure", "pause", "seek"} {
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

func TestPlaylistStartupTimeoutSkipsEntry(t *testing.T) {
	f := &queueFake{}
	q := NewPlaylist(f)
	_ = q.LoadLinks([]string{"https://example.com/a", "https://example.com/b"})
	q.started = time.Now().Add(-101 * time.Second)
	q.Tick()
	if q.Snapshot().State != "loading" || len(f.urls) != 2 {
		t.Fatal("stalled load did not advance playlist")
	}
	_ = q.LoadLinks([]string{"https://example.com/new"})
	q.Tick()
	if q.Snapshot().State != "loading" {
		t.Fatal("timeout wedged next request")
	}
}

// The raw source and provider error deliberately contain secrets. Only the
// ordinal and a fixed failure category may reach queue logs or status.
type failingQueueFake struct {
	queueFake
	bad map[string]bool
}

func (f *failingQueueFake) Load(m cast.Media, at time.Duration, play bool) error {
	if f.bad[m.URL()] {
		f.urls = append(f.urls, m.URL())
		return errors.New("https://user:password@example.com/private?token=secret")
	}
	return f.queueFake.Load(m, at, play)
}
func TestPlaylistSkipsLoadAndRuntimeFailures(t *testing.T) {
	for _, mode := range []string{"mixed", "consecutive", "all", "last", "first", "runtime-consecutive", "runtime-last", "runtime-all", "timeout-last"} {
		t.Run(mode, func(t *testing.T) {
			links := []string{
				"https://example.com/a",
				"https://example.com/b",
				"https://example.com/c",
			}
			f := &failingQueueFake{bad: map[string]bool{}}
			switch mode {
			case "mixed":
				f.bad[links[1]] = true
			case "consecutive":
				f.bad[links[1]], f.bad[links[2]] = true, true
			case "all":
				for _, u := range links {
					f.bad[u] = true
				}
			case "last":
				f.bad[links[2]] = true
			case "first":
				f.bad[links[0]] = true
			}
			q := NewPlaylist(f)
			err := q.LoadLinks(links)
			if (err != nil) != (mode == "all") {
				t.Fatal("unexpected load result", err)
			}
			for tries := 0; q.active && tries < 10; tries++ {
				last := f.urls[len(f.urls)-1]
				failed := mode == "runtime-all" ||
					mode == "runtime-consecutive" && last != links[0] ||
					mode == "runtime-last" && last == links[2]
				switch {
				case mode == "timeout-last" && last == links[2]:
					f.snapshot = urlplayer.Snapshot{State: "loading"}
					q.started = time.Now().Add(-101 * time.Second)
				case failed:
					f.snapshot = urlplayer.Snapshot{
						State: "error",
						Ended: true,
						Error: "https://user:password@example.com/?token=secret",
					}
				default:
					f.snapshot = urlplayer.Snapshot{State: "idle", Ended: true}
				}
				q.Tick()
				q.Tick() // loading must not consume another item
			}
			for range 5 {
				q.Tick()
			}
			if q.active || !reflect.DeepEqual(f.urls, links) {
				t.Fatal("skipped/repeated/wedged", f.urls)
			}
			if s := q.Snapshot(); s.PlaylistLength != 0 || s.HasNext || s.HasPrevious ||
				strings.Contains(s.Error, "secret") ||
				strings.Contains(s.Error, "password") {
				t.Fatal(s)
			}
			if err := q.LoadLinks([]string{"https://example.com/recover"}); err != nil ||
				q.Snapshot().State != "loading" {
				t.Fatal("not recoverable", err)
			}
		})
	}
}
func TestPlaylistFailureDiagnosticsArePrivate(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)
	raw := "https://example.com/a?token=secret"
	f := &failingQueueFake{bad: map[string]bool{raw: true}}
	q := NewPlaylist(f)
	if err := q.LoadLinks([]string{raw}); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal(err)
	}
	_ = q.LoadLinks([]string{"https://example.com/b"})
	f.snapshot = urlplayer.Snapshot{
		State: "error",
		Error: "https://user:password@example.com/?token=secret",
	}
	if strings.Contains(q.Snapshot().Error, "secret") {
		t.Fatal("private pending error")
	}
	q.Tick()
	output := logs.String() + q.Snapshot().Error
	for _, private := range []string{"https://", "secret", "password", "example.com"} {
		if strings.Contains(output, private) {
			t.Fatal("private provider details escaped")
		}
	}
	if !strings.Contains(output, "reason=load") || !strings.Contains(output, "reason=playback") ||
		!strings.Contains(output, "item=1") {
		t.Fatal("missing safe diagnostics", output)
	}
}
func TestPlaylistStopAndReplacementAfterFailure(t *testing.T) {
	for _, mode := range []string{"stop", "replace", "native-stop", "handoff"} {
		t.Run(mode, func(t *testing.T) {
			f := &queueFake{}
			q := NewPlaylist(f)
			_ = q.LoadLinks(
				[]string{"https://example.com/a", "https://example.com/b", "https://example.com/c"},
			)
			f.snapshot = urlplayer.Snapshot{State: "error"}
			q.Tick()
			if len(f.urls) != 2 {
				t.Fatal("did not skip")
			}
			switch mode {
			case "stop":
				_ = q.Stop()
			case "replace":
				_ = q.LoadLinks([]string{"https://example.com/replacement"})
			case "native-stop":
				f.snapshot = urlplayer.Snapshot{State: "idle"}
			case "handoff":
				f.snapshot = urlplayer.Snapshot{State: "replaced", Ended: true}
			}
			q.Tick()
			count := len(f.urls)
			for range 4 {
				f.snapshot = urlplayer.Snapshot{State: "error", Ended: true}
				q.Tick()
			}
			if len(f.urls) != count {
				t.Fatal("old queue resumed", f.urls)
			}
		})
	}
}

func TestPlaylistHTTPPartialFailureAndExhaustion(t *testing.T) {
	f := &failingQueueFake{bad: map[string]bool{"https://example.com/bad": true}}
	q := NewPlaylist(f)
	h := New(q)
	for _, tc := range []struct {
		body string
		code int
	}{
		{`{"action":"load","urls":["https://example.com/bad","https://example.com/good"]}`, 204},
		{`{"action":"load","urls":["https://example.com/bad","https://example.com/bad"]}`, 409},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(tc.body)))
		if w.Code != tc.code || strings.Contains(w.Body.String(), "secret") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

// A tick may already be loading the next entry when Stop/replacement arrives.
// Once the command returns, no old entry may be started by a later tick.
type blockedQueueFake struct {
	queueFake
	entered, release chan struct{}
}

func (f *blockedQueueFake) Load(m cast.Media, at time.Duration, play bool) error {
	if strings.HasSuffix(m.URL(), "/b") {
		close(f.entered)
		<-f.release
	}
	return f.queueFake.Load(m, at, play)
}
func TestPlaylistConcurrentFailureAndCancellation(t *testing.T) {
	for _, replace := range []bool{false, true} {
		f := &blockedQueueFake{entered: make(chan struct{}), release: make(chan struct{})}
		q := NewPlaylist(f)
		_ = q.LoadLinks(
			[]string{"https://example.com/a", "https://example.com/b", "https://example.com/c"},
		)
		f.snapshot = urlplayer.Snapshot{State: "error"}
		tickDone := make(chan struct{})
		go func() { q.Tick(); close(tickDone) }()
		select {
		case <-f.entered:
		case <-time.After(time.Second):
			t.Fatal("tick stuck")
		}
		commandDone := make(chan error, 1)
		go func() {
			if replace {
				commandDone <- q.LoadLinks([]string{"https://example.com/new"})
			} else {
				commandDone <- q.Stop()
			}
		}()
		close(f.release)
		select {
		case <-tickDone:
		case <-time.After(time.Second):
			t.Fatal("tick stuck")
		}
		select {
		case err := <-commandDone:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("command stuck")
		}
		count := len(f.urls)
		f.snapshot = urlplayer.Snapshot{State: "error", Ended: true}
		for range 4 {
			q.Tick()
		}
		if len(f.urls) != count {
			t.Fatal("cancelled queue resumed", f.urls)
		}
	}
}

func TestPlaylistMaximumFailuresAreBounded(t *testing.T) {
	f := &queueFake{fail: true}
	q := NewPlaylist(f)
	links := make([]string, MaxPlaylistItems)
	for i := range links {
		links[i] = "https://example.com/bad"
	}
	if err := q.LoadLinks(links); err == nil {
		t.Fatal("all failures accepted")
	}
	for range 4 {
		q.Tick()
	}
	if len(f.urls) != MaxPlaylistItems || q.active {
		t.Fatal("repeated or active", len(f.urls))
	}
}

type publicQueueFake struct {
	queueFake
	err error
}

func (f *publicQueueFake) Load(m cast.Media, at time.Duration, play bool) error {
	if f.err != nil {
		return f.err
	}
	return f.queueFake.Load(m, at, play)
}
func TestPlaylistPreservesOnlyExplicitPublicDiagnostics(t *testing.T) {
	const diagnostic = "Source disabled [ SOURCE_DISABLED ]"
	for _, links := range []bool{false, true} {
		f := &publicQueueFake{
			err: fmt.Errorf("private URL token=secret: %w", playbackError(diagnostic)),
		}
		q := NewPlaylist(f)
		var err error
		if links {
			err = q.LoadLinks([]string{"smb://media/a.mp4"})
		} else {
			err = q.Load(playlistMedia("smb://media/a.mp4"), 0, true)
		}
		if err == nil || err.Error() != diagnostic || q.Snapshot().Error != diagnostic {
			t.Fatal("lost public load diagnostic", err, q.Snapshot())
		}
		w := httptest.NewRecorder()
		New(q).ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(
			`{"action":"load","url":"smb://media/a.mp4"}`)))
		if w.Code != 400 || !strings.Contains(w.Body.String(), diagnostic) ||
			strings.Contains(w.Body.String(), "secret") {
			t.Fatal("public HTTP contract lost", w.Code, w.Body.String())
		}
		f.err = nil
		if err := q.LoadLinks([]string{"smb://media/a.mp4"}); err != nil {
			t.Fatal(err)
		}
		f.snapshot = urlplayer.Snapshot{
			State:       "error",
			Error:       "private token=secret",
			PublicError: diagnostic,
		}
		if q.Snapshot().Error != diagnostic {
			t.Fatal("pending diagnostic lost")
		}
		q.Tick()
		if q.Snapshot().Error != diagnostic {
			t.Fatal("terminal diagnostic lost")
		}
		if err := q.LoadLinks([]string{"https://example.com/good"}); err != nil ||
			q.Snapshot().Error != "" {
			t.Fatal("diagnostic stuck after recovery", err)
		}
	}
}
func TestPlaylistFailedNavigationSkipsInRequestedDirection(t *testing.T) {
	links := []string{"https://example.com/a", "https://example.com/b", "https://example.com/c"}
	for _, delta := range []int{-1, 1} {
		for _, mode := range []string{"load", "runtime", "timeout", "boundary"} {
			t.Run(fmt.Sprint(delta, mode), func(t *testing.T) {
				f := &failingQueueFake{bad: map[string]bool{}}
				q := NewPlaylist(f)
				if err := q.LoadLinks(links); err != nil {
					t.Fatal(err)
				}
				if delta < 0 {
					if err := q.Next(); err != nil {
						t.Fatal(err)
					}
					if err := q.Next(); err != nil {
						t.Fatal(err)
					}
				}
				before := len(f.urls)
				if mode == "load" || mode == "boundary" {
					f.bad[links[1]] = true
				}
				if mode == "boundary" {
					if delta < 0 {
						f.bad[links[0]] = true
					} else {
						f.bad[links[2]] = true
					}
				}
				err := q.step(delta)
				if mode == "runtime" {
					f.snapshot = urlplayer.Snapshot{State: "error", Error: "private"}
					q.Tick()
				}
				if mode == "timeout" {
					f.snapshot = urlplayer.Snapshot{State: "loading"}
					q.started = time.Now().Add(-101 * time.Second)
					q.Tick()
				}
				expected := []string{links[1], links[2]}
				if delta < 0 {
					expected = []string{links[1], links[0]}
				}
				if !reflect.DeepEqual(f.urls[before:], expected) {
					t.Fatal("wrong direction", f.urls[before:])
				}
				if mode == "boundary" {
					if err == nil || q.Snapshot().State != "error" {
						t.Fatal("boundary failure not terminal", err)
					}
					count := len(f.urls)
					for range 3 {
						q.Tick()
					}
					if len(f.urls) != count {
						t.Fatal("wrapped after exhaustion")
					}
				} else if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
func TestPlaylistSingleFailureLogDoesNotClaimSkip(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)
	q := NewPlaylist(&queueFake{fail: true})
	_ = q.Load(playlistMedia("https://example.com/a"), 0, true)
	if !strings.Contains(logs.String(), "video load failed") ||
		strings.Contains(logs.String(), "items=0") ||
		strings.Contains(logs.String(), "skipped") {
		t.Fatal(logs.String())
	}
}
