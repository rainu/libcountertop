package widevine

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ygelfand/libcountertop/pkg/runtime/startup"
)

type fakeClock struct {
	valid bool
	set   chan struct{}
}

func (c *fakeClock) Valid() bool { return c.valid }

func (c *fakeClock) WaitSet(ctx context.Context, most time.Duration) bool {
	t := time.NewTimer(most)
	defer t.Stop()
	select {
	case <-c.set:
		return true
	case <-t.C:
	case <-ctx.Done():
	}
	return false
}

func TestValidClockIsNotWaitedFor(t *testing.T) {
	d := New(nil, nil, &fakeClock{valid: true}, L3)
	if !d.waitClock(t.Context()) {
		t.Fatal("a valid clock was refused")
	}
	if got := d.Startup().Doing; got != "checking" {
		t.Errorf("row = %q, want it untouched", got)
	}
}

func TestUnsetClockLetsBootFinishAndKeepsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		clock := &fakeClock{set: make(chan struct{})}
		d := New(nil, nil, clock, L3)
		got := make(chan bool, 1)
		go func() { got <- d.waitClock(t.Context()) }()

		synctest.Wait()
		if p := d.Startup(); p != (startup.Progress{Doing: "waiting for the clock"}) {
			t.Fatalf("while waiting, row = %+v", p)
		}

		time.Sleep(clockWait + time.Second)
		synctest.Wait()
		if p := d.Startup(); p != (startup.Progress{Failed: true, Doing: "clock not set"}) {
			t.Fatalf("past the limit, row = %+v", p)
		}

		time.Sleep(24 * time.Hour)
		close(clock.set)
		if !<-got {
			t.Error("the clock was set but the wait gave up")
		}
	})
}

func TestClockWaitEndsWithTheContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		d := New(nil, nil, &fakeClock{set: make(chan struct{})}, L3)
		got := make(chan bool, 1)
		go func() { got <- d.waitClock(ctx) }()

		time.Sleep(clockWait + time.Second)
		cancel()
		if <-got {
			t.Error("a cancelled wait reported the clock as set")
		}
	})
}
