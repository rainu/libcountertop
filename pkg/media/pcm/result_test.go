package pcm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func resultFor(t *testing.T, m *Stream, id, state string) Result {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for {
		for _, r := range m.Snapshot().Recent {
			if r.RequestID == id && r.State == state {
				return r
			}
		}
		if time.Now().After(until) {
			t.Fatalf("request %s never reached %s: %+v", id, state, m.Snapshot())
		}
		time.Sleep(time.Millisecond)
	}
}
func TestDelayedFailureHasReceiptAndNoPrivateURL(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(404)
		if _, err := fmt.Fprint(w, "private response body"); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
	}))
	defer srv.Close()
	m := New(Options{Sink: &testSink{}, Arbitration: testArb{}})
	defer m.Close()
	id := m.PlayRequest(srv.URL + "/private-secret?token=credential")
	<-entered
	resultFor(t, m, id, "starting")
	close(release)
	r := resultFor(t, m, id, "failed")
	if r.Error == nil || r.Error.Code != "http_error" || r.Error.HTTPStatus != 404 {
		t.Fatal(r)
	}
	raw, _ := json.Marshal(m.Snapshot())
	for _, secret := range []string{srv.URL, "private-secret", "credential", "private response body"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private source leaked")
		}
	}
	// Stop must not hide an asynchronous failure.
	m.Stop()
	resultFor(t, m, id, "failed")
}
func TestBufferingPlayingPauseCompletion(t *testing.T) {
	header := make(chan struct{})
	data := make(chan struct{})
	end := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(end)
		raw := wave(fmtChunk(2, 48000, 16), bytes.Repeat([]byte{1, 2, 3, 4}, chunk/4))
		if _, err := w.Write(raw[:44]); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
		w.(http.Flusher).Flush()
		close(header)
		select {
		case <-data:
		case <-r.Context().Done():
			return
		}
		if _, err := w.Write(raw[44:]); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	m := New(Options{Sink: &testSink{}, Arbitration: testArb{}})
	defer m.Close()
	id := m.PlayRequest(srv.URL)
	<-header
	resultFor(t, m, id, "buffering")
	close(data)
	r := resultFor(t, m, id, "playing")
	if r.Frames == 0 {
		t.Fatal(r)
	}
	m.Pause()
	resultFor(t, m, id, "paused")
	m.Unpause()
	resultFor(t, m, id, "playing")
	m.Stop()
	r = resultFor(t, m, id, "stopped")
	if r.Reason != "stopped" {
		t.Fatal(r)
	}
	<-end
	// Successful finite WAV retains evidence that output was submitted.
	finite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write(wave(fmtChunk(2, 48000, 16), []byte{1, 2, 3, 4})); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
	}))
	defer finite.Close()
	id = m.PlayRequest(finite.URL)
	r = resultFor(t, m, id, "stopped")
	if r.Reason != "completed" || r.Frames != 1 {
		t.Fatal(r)
	}
}
func TestReplacementCannotClobberNewRequest(t *testing.T) {
	started := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
	}))
	defer srv.Close()
	m := New(Options{Sink: &testSink{}, Arbitration: testArb{}})
	defer m.Close()
	first := m.PlayRequest(srv.URL)
	<-started
	second := m.PlayRequest(srv.URL)
	<-started
	if first == second || first == "" {
		t.Fatal("missing unique receipts")
	}
	r := resultFor(t, m, first, "stopped")
	if r.Reason != "superseded" {
		t.Fatal(r)
	}
	resultFor(t, m, second, "starting")
	m.Stop()
	resultFor(t, m, second, "stopped")
	resultFor(t, m, first, "stopped")
}
func TestDecodeFailureEmptyAndNetworkAreSafe(t *testing.T) {
	for _, body := range [][]byte{[]byte("ID3 secret unsupported source"), wave(fmtChunk(2, 48000, 16), nil)} {
		srv := httptest.NewServer(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, err := w.Write(body); err != nil {
					t.Errorf("fixture operation failed: %v", err)
				}
			}),
		)
		m := New(Options{Sink: &testSink{}, Arbitration: testArb{}})
		id := m.PlayRequest(srv.URL)
		r := resultFor(t, m, id, "failed")
		if r.Error == nil || r.Frames != 0 {
			t.Fatal(r)
		}
		if err := m.Close(); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
		srv.Close()
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	u := srv.URL
	srv.Close()
	m := New(Options{Sink: &testSink{}, Arbitration: testArb{}})
	defer m.Close()
	id := m.PlayRequest(u + "/secret")
	r := resultFor(t, m, id, "failed")
	if r.Error.Code != "network_error" {
		t.Fatal(r)
	}
}
func TestResultHistoryBoundedCopiedAndShutdown(t *testing.T) {
	m := New(Options{Sink: &testSink{}, Arbitration: testArb{}})
	ctx, cancel := context.WithCancel(context.Background())
	m.Start(ctx)
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }),
	)
	defer srv.Close()
	var id string
	for i := 0; i < resultLimit+5; i++ {
		id = m.PlayRequest(srv.URL)
	}
	if len(m.Snapshot().Recent) != resultLimit {
		t.Fatal("unbounded history")
	}
	cancel()
	r := resultFor(t, m, id, "stopped")
	if r.Reason != "cancelled" {
		t.Fatal(r)
	}
	if err := m.Close(); err != nil {
		t.Errorf("fixture operation failed: %v", err)
	}
	if m.PlayRequest(srv.URL) != "" {
		t.Fatal("closed stream accepted request")
	}
}

func TestTruncatedHTTPBodyFailsAfterPlayback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := wave(fmtChunk(2, 48000, 16), bytes.Repeat([]byte{1, 2, 3, 4}, chunk/4))
		w.Header().Set("Content-Length", fmt.Sprint(len(raw)+chunk))
		if _, err := w.Write(raw); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
	}))
	defer srv.Close()
	m := New(Options{Sink: &testSink{}, Arbitration: testArb{}})
	defer m.Close()
	id := m.PlayRequest(srv.URL)
	r := resultFor(t, m, id, "failed")
	if r.Frames == 0 || r.Error.Code != "network_error" {
		t.Fatal(r)
	}
}
