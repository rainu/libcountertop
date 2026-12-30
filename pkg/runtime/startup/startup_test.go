package startup

import (
	"context"
	"testing"
	"time"
)

func TestSkipEndsWhileStillWaiting(t *testing.T) {
	var c Controller
	p := []Progress{{Name: "network"}}
	for at := Frame; at < 4*time.Second; at += Frame {
		c.Tick(at, p, false, false)
	}
	c.Tick(4*time.Second, p, false, true)
	if c.Ready != 1 {
		t.Fatalf("skip while waiting gave finish=%v, want 1", c.Ready)
	}
}

func TestSkipEndsAtOnce(t *testing.T) {
	var c Controller
	p := []Progress{{Name: "network"}, {Name: "display", Done: true}}
	for at := Frame; at < 4*time.Second; at += Frame {
		c.Tick(at, p, true, false)
	}
	c.Tick(4*time.Second, p, true, true)
	if c.Ready != 1 || c.Trace != 1 {
		t.Fatalf("skip gave finish=%v trace=%v, want 1 and 1", c.Ready, c.Trace)
	}
}
func TestReadinessLossStopsHandover(t *testing.T) {
	var c Controller
	p := []Progress{{Done: true}}
	for at := Frame; at < 8*time.Second; at += Frame {
		c.Tick(at, p, true, false)
	}
	if c.finishing == 0 {
		t.Fatal("ready components never began handover")
	}
	c.Tick(8*time.Second, p, false, false)
	if c.finishing != 0 || c.done != 0 {
		t.Fatal("lost readiness retained handover")
	}
}
func TestSummaryTracksFailureAndCompletion(t *testing.T) {
	p := []Progress{{Name: "audio", Doing: "open"}}
	before := Summary(p)
	p[0].Failed = true
	if Summary(p) == before {
		t.Fatal("failure did not invalidate progress")
	}
	before = Summary(p)
	p[0].Failed = false
	p[0].Done = true
	if Summary(p) == before {
		t.Fatal("completion did not invalidate progress")
	}
}

func TestDisplayUnifiesBoardNamesWithoutChangingReadiness(t *testing.T) {
	p := []Progress{
		{Name: "wifi", Doing: "joining"},
		{Name: "capture", Failed: true},
		{Name: "display", Done: true},
	}
	rows := Display(p)
	if rows[0].Name != "Display" || rows[1].Name != "Microphones" || rows[2].Name != "Wi-Fi" {
		t.Fatalf("Display order = %+v", rows)
	}
	if p[1].Name != "capture" || !rows[1].Failed || rows[2].Doing != "joining" {
		t.Fatal("Display changed source or status")
	}
}

func TestALateFramePausesTheAnimationInsteadOfSkippingIt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var seen []time.Duration
	Run(ctx, Hooks{
		Progress: func() []Progress { return nil },
		Ready:    func() bool { return false }, Skipped: func() bool { return false },
		OfferSkip: func(bool) {}, Draw: func([]Progress) {},
		Animate: func(m Moment) bool {
			seen = append(seen, m.At)
			if len(seen) == 1 {
				time.Sleep(400 * time.Millisecond)
			}
			if len(seen) == 4 {
				cancel()
			}
			return true
		},
	})
	for i := 1; i < len(seen); i++ {
		if step := seen[i] - seen[i-1]; step > longStep {
			t.Errorf("frame %d moved the animation on by %v, want at most %v", i, step, longStep)
		}
	}
}
