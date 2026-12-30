package pcm

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testSink struct {
	mu      sync.Mutex
	samples int
	nonzero bool
}

func (s *testSink) Play(b []int16) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.samples += len(b)
	for _, v := range b {
		if v != 0 {
			s.nonzero = true
		}
	}
}
func (s *testSink) Take() []int16          { return nil }
func (s *testSink) Adjust(f func([]int16)) {}
func (s *testSink) Drain()                 {}
func (s *testSink) Queued() int            { return 0 }

type testArb struct{}

func (testArb) Took(Producer)      {}
func (testArb) Gave(Producer)      {}
func (testArb) Owns(Producer) bool { return true }

func TestICYStripsMetadataAcrossShortReads(t *testing.T) {
	raw := append([]byte("abcd\x01"), bytes.Repeat([]byte("x"), 16)...)
	raw = append(raw, []byte("efgh\x00ijkl")...)
	r, err := icy(bytes.NewReader(raw), "4")
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	b := make([]byte, 3)
	for {
		n, err := r.Read(b)
		got.Write(b[:n])
		if err != nil {
			if err != io.EOF {
				t.Fatal(err)
			}
			break
		}
	}
	if got.String() != "abcdefghijkl" {
		t.Fatal(got.String())
	}
	for _, h := range []string{"-1", "0", "foo", "16777217"} {
		if _, e := icy(strings.NewReader(""), h); e == nil {
			t.Fatal(h)
		}
	}
	r, _ = icy(strings.NewReader("abcd\x02short"), "4")
	if _, err := io.ReadAll(r); err == nil {
		t.Fatal("truncated metadata accepted")
	}
}

func TestRegularWAVRedirectAndMisleadingMIME(t *testing.T) {
	raw := wave(fmtChunk(2, 48000, 16), bytes.Repeat([]byte{1, 2, 3, 4}, 1000))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/audio", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(raw)
	}))
	defer srv.Close()
	out := &testSink{}
	m := New(Options{Sink: out, Arbitration: testArb{}})
	if err := runTest(m, t.Context(), srv.URL+"/redirect"); err != nil {
		t.Fatal(err)
	}
	if out.samples != 2000 || !out.nonzero {
		t.Fatalf("samples %d", out.samples)
	}
}

func TestStopAndReplacementCancelPendingHTTP(t *testing.T) {
	started := make(chan struct{}, 2)
	ended := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
		ended <- struct{}{}
	}))
	defer srv.Close()
	m := New(Options{Sink: &testSink{}, Arbitration: testArb{}})
	m.Play(srv.URL)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("not started")
	}
	m.Play(srv.URL)
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("replacement did not cancel")
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("replacement not started")
	}
	m.Stop()
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("stop did not cancel")
	}
	_ = m.Close()
}

func TestNativeAudioMatrix(t *testing.T) {
	helper, dir := os.Getenv("PCM_NATIVE_HELPER"), os.Getenv("PCM_FIXTURES")
	if helper == "" || dir == "" {
		t.Skip("set PCM_NATIVE_HELPER and PCM_FIXTURES")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "tone.*"))
	if err != nil || len(paths) < 10 {
		t.Fatal("missing fixture matrix", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// Missing and misleading MIME must not determine compressed format.
			for _, mime := range []string{"", "application/octet-stream", "audio/wav"} {
				srv := httptest.NewServer(
					http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if r.URL.Path == "/redirect" {
							http.Redirect(w, r, "/audio", http.StatusFound)
							return
						}
						w.Header()["Content-Type"] = []string{mime}
						_, _ = w.Write(raw)
					}),
				)
				out := &testSink{}
				m := New(Options{Sink: out, Arbitration: testArb{}, NativeAudio: helper})
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
				err = runTest(m, ctx, srv.URL+"/redirect")
				cancel()
				srv.Close()
				if err != nil {
					t.Fatalf("mime %q: %v", mime, err)
				}
				if out.samples < 48000 || !out.nonzero {
					t.Fatalf("silent/short output: %d", out.samples)
				}
			}
		})
	}
}

func TestNativeAudioRejectsDamageAndReaps(t *testing.T) {
	helper := os.Getenv("PCM_NATIVE_HELPER")
	if helper == "" {
		t.Skip("set PCM_NATIVE_HELPER")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	d, err := openNativePCM(ctx, helper, io.NopCloser(strings.NewReader("not a media file")))
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(d)
	_ = d.Close()
	if err == nil {
		t.Fatal("damaged media accepted")
	}
}

func TestWAVHeaderBounded(t *testing.T) {
	if err := Header(
		bufio.NewReader(bytes.NewReader(wave(fmtChunk(2, 48000, 16), nil))),
		Format{48000, 2},
	); err != nil {
		t.Fatal(err)
	}
}

func runTest(m *Stream, ctx context.Context, url string) error {
	tr := &track{}
	m.track = tr
	return m.run(ctx, tr, url)
}

func (s *testSink) count() int { s.mu.Lock(); defer s.mu.Unlock(); return s.samples }

func TestNativeAudioPauseStopReplaceAndReload(t *testing.T) {
	helper, dir := os.Getenv("PCM_NATIVE_HELPER"), os.Getenv("PCM_FIXTURES")
	if helper == "" || dir == "" {
		t.Skip("set PCM_NATIVE_HELPER and PCM_FIXTURES")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "tone.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		f := w.(http.Flusher)
		for {
			if _, err := w.Write(raw); err != nil {
				return
			}
			f.Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(25 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()
	out := &testSink{}
	m := New(Options{Sink: out, Arbitration: testArb{}, NativeAudio: helper})
	defer m.Close()
	waitFor := func(f func() bool) {
		t.Helper()
		until := time.Now().Add(4 * time.Second)
		for time.Now().Before(until) {
			if f() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("playback did not advance")
	}
	m.Play(srv.URL)
	waitFor(func() bool { return out.count() > 48000 })
	m.Pause()
	time.Sleep(100 * time.Millisecond)
	before := out.count()
	time.Sleep(100 * time.Millisecond)
	if out.count() != before {
		t.Fatal("audio advanced while paused")
	}
	m.Unpause()
	waitFor(func() bool { return out.count() > before })
	m.Play(srv.URL)
	before = out.count()
	waitFor(func() bool { return out.count() > before })
	m.Stop()
	m.workers.Wait()
	if playing, paused := m.Playing(); playing || paused {
		t.Fatal("not stopped")
	}
	before = out.count()
	time.Sleep(100 * time.Millisecond)
	if out.count() != before {
		t.Fatal("audio survived stop")
	}
	m.Play(srv.URL)
	waitFor(func() bool { return out.count() > before })
	m.Stop()
	m.workers.Wait()
}

func TestNativeAudioStallFailsWithoutRetry(t *testing.T) {
	helper := os.Getenv("PCM_NATIVE_HELPER")
	if helper == "" {
		t.Skip("set PCM_NATIVE_HELPER")
	}
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("ID3 followed by a stalled stream"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	out := &testSink{}
	m := New(Options{Sink: out, Arbitration: testArb{}, NativeAudio: helper})
	ctx, cancel := context.WithTimeout(t.Context(), stall+5*time.Second)
	defer cancel()
	start := time.Now()
	err := runTest(m, ctx, srv.URL)
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "network_error" {
		t.Fatalf("stall: %v", err)
	}
	if time.Since(start) > stall+3*time.Second {
		t.Fatal("slow cancellation")
	}
	if requests.Load() != 1 {
		t.Fatalf("unexpected retries: %d", requests.Load())
	}
}

func (testArb) Paused(Producer, bool) {}
