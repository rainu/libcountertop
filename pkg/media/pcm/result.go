package pcm

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
)

// Results are volatile, URL-free receipts. The last 32 requests survive stop,
// failure and replacement, but not a process restart.
const resultLimit = 32

type Failure struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
}

func (f *Failure) Error() string { return f.Message }

type Result struct {
	RequestID string   `json:"requestId"`
	State     string   `json:"state"`
	Frames    int64    `json:"frames"` // PCM frames handed to the output, not proof of audibility.
	Reason    string   `json:"reason,omitempty"`
	Error     *Failure `json:"error,omitempty"`
}
type Snapshot struct {
	Current *Result  `json:"current,omitempty"`
	Recent  []Result `json:"recent"` // oldest first, including the current request
}

// Snapshot returns copies, so callers cannot mutate retained results.
func (m *Stream) Snapshot() Snapshot {
	out := Snapshot{Recent: []Result{}}
	if m == nil {
		return out
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	copyResult := func(t *track) Result {
		r := t.result
		if r.Error != nil {
			f := *r.Error
			r.Error = &f
		}
		if m.track == t {
			if m.paused {
				r.State = "paused"
			} else if m.down {
				r.State = "buffering"
			}
		}
		return r
	}
	for _, t := range m.history {
		out.Recent = append(out.Recent, copyResult(t))
	}
	if m.track != nil && m.track.result.RequestID != "" {
		r := copyResult(m.track)
		out.Current = &r
	}
	return out
}
func (m *Stream) stage(t *track, state string) {
	m.mu.Lock()
	if m.track == t {
		t.result.State = state
	}
	m.mu.Unlock()
	m.changed()
}

// Caller holds m.mu. Never rewrite a terminal result from a stale worker.
func (m *Stream) endResult(t *track, state, reason string, failure *Failure) {
	if t.result.RequestID == "" {
		return
	}
	switch t.result.State {
	case "failed", "stopped":
		return
	}
	t.result.State, t.result.Reason, t.result.Error = state, reason, failure
}
func failureOf(err error) *Failure {
	var f *Failure
	if errors.As(err, &f) {
		copy := *f
		return &copy
	}
	var n net.Error
	if errors.As(err, &n) || errors.Is(err, context.DeadlineExceeded) {
		return &Failure{
			Code:    "network_error",
			Message: "Media network request failed or timed out.",
		}
	}
	return &Failure{
		Code:    "decode_error",
		Message: "Unsupported or damaged media, or audio decoder failure.",
	}
}

// Preserve an HTTP body failure across the decoder subprocess boundary.
type mediaReader struct {
	io.ReadCloser
	mu     sync.Mutex
	err    *Failure
	closed bool
}

func (r *mediaReader) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if err != nil && err != io.EOF {
		r.mu.Lock()
		if !r.closed {
			r.err = &Failure{
				Code:    "network_error",
				Message: "Media stream was interrupted or timed out.",
			}
		}
		r.mu.Unlock()
	}
	return n, err
}
func (r *mediaReader) failure() *Failure {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

func (r *mediaReader) Close() error {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
	return r.ReadCloser.Close()
}
