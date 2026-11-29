package playout

import (
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type completedSource struct {
	endless
	completions atomic.Int32
}

func (s *completedSource) Completed() { s.completions.Add(1) }

func TestCompletionOnlyReportsDrainedNaturalEOF(t *testing.T) {
	for _, mode := range []string{"eof", "stop", "error", "replaced"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				o := newOutput()
				source := &completedSource{}
				o.Play(source)
				o.mu.Lock()
				playing := o.cur
				o.mu.Unlock()
				switch mode {
				case "eof":
					o.completed(playing, nil, false)
				case "stop":
					o.Stop(source)
				case "error":
					o.completed(playing, errors.New("decode failed"), false)
				case "replaced":
					o.Play(&endless{})
					o.completed(playing, nil, false)
				}
				synctest.Wait()
				want := int32(0)
				if mode == "eof" {
					want = 1
				}
				if source.completions.Load() != want {
					t.Fatal("wrong completion reason")
				}
				o.Stop(nil)
			})
		})
	}
}
func TestDismissingIdleVideoDoesNotTakeAnActivePlayerDown(t *testing.T) {
	o, screen := counted()
	source := &endless{}
	o.Play(source)
	before := screen.leaves.Load()
	o.DismissIdle()
	if screen.leaves.Load() != before {
		t.Fatal("dismissed active playback")
	}
	o.Stop(source)
	before = screen.leaves.Load()
	o.DismissIdle()
	if screen.leaves.Load() != before+1 {
		t.Fatal("idle page was not dismissed")
	}
}

func TestCompletionWaitsForTheActualEOFTailToDrain(t *testing.T) {
	source := &naturalCompletion{done: make(chan struct{})}
	q := &fakeQueue{}
	o := newOutput()
	o.q = q
	o.Play(source)
	defer o.Stop(source)
	until := time.Now().Add(2 * time.Second)
	for q.Queued() == 0 && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	if q.Queued() == 0 {
		t.Fatal("audio tail was not queued")
	}
	select {
	case <-source.done:
		t.Fatal("completed before queued tail drained")
	default:
	}
	q.Drain()
	select {
	case <-source.done:
	case <-time.After(2 * time.Second):
		t.Fatal("natural EOF not delivered")
	}
}

type naturalCompletion struct {
	ending
	done chan struct{}
}

func (s *naturalCompletion) Completed() { close(s.done) }
