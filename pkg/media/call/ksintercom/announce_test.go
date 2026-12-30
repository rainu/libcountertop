package ksintercom

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/broadcast"
)

// ears records what an announcement plays, until its context is ended with stop.
type ears struct {
	refuse error

	mu   sync.Mutex
	from string
	got  []int16
	over bool
	stop context.CancelFunc

	last, ended time.Time
}

func (e *ears) Announced(
	from string,
	voice func(ctx context.Context, play func([]int16)),
) error {
	if e.refuse != nil {
		return e.refuse
	}
	ctx, stop := context.WithCancel(context.Background())
	e.mu.Lock()
	e.from, e.stop = from, stop
	e.mu.Unlock()
	go func() {
		defer stop()
		voice(ctx, func(pcm []int16) {
			e.mu.Lock()
			e.got, e.last = append(e.got, pcm...), time.Now()
			e.mu.Unlock()
		})
		e.mu.Lock()
		e.over, e.ended = true, time.Now()
		e.mu.Unlock()
	}()
	return nil
}

func (e *ears) loud() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, s := range e.got {
		if s != 0 {
			n++
		}
	}
	return n
}

func (e *ears) done() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.over }

func tonal(length time.Duration) []int16 {
	return slices.Repeat([]int16{4000}, int(length*voiceRate/time.Second))
}

func TestAnAnnouncementPlaysWholeOnTheKiosk(t *testing.T) {
	for _, secure := range []bool{false, true} {
		ours, kiosk, _, _ := home(t, secure)
		heard := &ears{}
		kiosk.x.i.Hear(heard)
		clip := tonal(200 * time.Millisecond)
		if n := ours.x.i.Announce(clip); n != 1 {
			t.Fatalf("secure %v: %d kiosks took it", secure, n)
		}
		wait(t, "the announcement is over", heard.done)
		if got := heard.loud(); got != len(clip) {
			t.Errorf("secure %v: heard %d of %d samples", secure, got, len(clip))
		}
		heard.mu.Lock()
		quiet := slices.IndexFunc(heard.got, func(s int16) bool { return s != 0 })
		held := heard.ended.Sub(heard.last)
		heard.mu.Unlock()
		if quiet != 2*frameSamples || held < ours.x.tail {
			t.Errorf("secure %v: %d quiet samples before, ended %v after", secure, quiet, held)
		}
		if heard.from != "display" {
			t.Errorf("announced by %q", heard.from)
		}
	}
}

func TestAKioskThatRefusesOrHasAnotherKeyIsNotCounted(t *testing.T) {
	ours, kiosk, _, _ := home(t, false)
	for _, why := range []error{broadcast.ErrOff, broadcast.ErrBusy} {
		kiosk.x.i.Hear(&ears{refuse: why})
		if n := ours.x.i.Announce(tonal(time.Second)); n != 0 {
			t.Errorf("%v still counted %d", why, n)
		}
	}
	heard := &ears{}
	kiosk.x.i.Hear(heard)
	kiosk.x.sign = newSigner("another key")
	if n := ours.x.i.Announce(tonal(time.Second)); n != 0 || heard.from != "" {
		t.Errorf("with another key %d took it, from %q", n, heard.from)
	}
}

func TestAnAnnouncementStopsWhenTheListenerIsNeededElsewhere(t *testing.T) {
	ours, kiosk, _, _ := home(t, false)
	heard := &ears{}
	kiosk.x.i.Hear(heard)
	if n := ours.x.i.Announce(tonal(20 * time.Second)); n != 1 {
		t.Fatalf("%d kiosks took it", n)
	}
	wait(
		t,
		"sound",
		func() bool { heard.mu.Lock(); defer heard.mu.Unlock(); return len(heard.got) > 0 },
	)
	heard.stop()
	wait(t, "over", heard.done)
}

func TestWithKioskCallsOffNobodyIsAnnouncedTo(t *testing.T) {
	ours, _, _, _ := home(t, false)
	ours.x.i.now = nil
	if n := ours.x.i.Announce(tonal(time.Second)); n != 0 || len(ours.x.i.Listeners()) != 0 {
		t.Errorf("announced to %d", n)
	}
}
