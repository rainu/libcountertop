package pcm

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestRegularAudioPlayerIdentityThroughRedirects(t *testing.T) {
	for _, path := range []string{"/audio", "/redirect"} {
		t.Run(path, func(t *testing.T) {
			var requests atomic.Int32
			pcm := bytes.Repeat([]byte{1, 2, 3, 4}, 3*chunk/4)
			raw := wave(fmtChunk(2, 48000, 16), pcm)
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requests.Add(1)
					// Some stations stall after a short clip for Go's default agent.
					// Identify this player honestly, without platform or device details.
					if got := r.UserAgent(); got != "libcountertop" {
						t.Errorf("User-Agent = %q, want libcountertop", got)
						w.WriteHeader(http.StatusForbidden)
						return
					}
					if got := r.Header.Get("Icy-MetaData"); got != "0" {
						t.Errorf("Icy-MetaData = %q, want 0", got)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					if r.URL.Path == "/redirect" {
						http.Redirect(w, r, "/audio", http.StatusFound)
						return
					}
					w.Header().Set("Content-Type", "application/octet-stream")
					// Keep the response chunked and flush several batches, not just a
					// prefetched initial clip. The MIME must not select the decoder.
					for len(raw) > 0 {
						n := min(chunk, len(raw))
						if _, err := w.Write(raw[:n]); err != nil {
							return
						}
						w.(http.Flusher).Flush()
						raw = raw[n:]
					}
				}),
			)
			defer srv.Close()
			out := &testSink{}
			m := New(Options{Sink: out, Arbitration: testArb{}})
			if err := runTest(m, t.Context(), srv.URL+path); err != nil {
				t.Fatal(err)
			}
			if got := out.count(); got != len(pcm)/2 {
				t.Fatalf("samples = %d, want %d", got, len(pcm)/2)
			}
			wantRequests := int32(1)
			if path == "/redirect" {
				wantRequests = 2
			}
			if got := requests.Load(); got != wantRequests {
				t.Fatalf("requests = %d, want %d", got, wantRequests)
			}
		})
	}
}
