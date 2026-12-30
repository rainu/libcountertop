package broadcast

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/network/peer"
)

// microphone hands out frames while somebody listens to it.
type microphone struct {
	*sound
	frames chan []int16
}

func (m microphone) Frames() (<-chan []int16, func()) { return m.frames, func() {} }

type tablet struct {
	mu     sync.Mutex
	got    []int16
	left   chan struct{}
	closed chan struct{}
}

func (k *tablet) Say(pcm []int16) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.got = append(k.got, pcm...)
	return nil
}
func (k *tablet) Left() <-chan struct{} { return k.left }
func (k *tablet) Close()                { close(k.closed) }
func (k *tablet) loud() int             { k.mu.Lock(); defer k.mu.Unlock(); return loud(k.got) }

type wall struct {
	kiosks
	tablet *tablet
}

func (w *wall) Open(string, peer.Peer) (Listener, error) { return w.tablet, nil }

func loud(pcm []int16) int {
	n := 0
	for _, s := range pcm {
		if s != 0 {
			n++
		}
	}
	return n
}

func (s *sound) loud() int { s.mu.Lock(); defer s.mu.Unlock(); return loud(s.played) }

func soon(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("never: %s", what)
}

func speaker(targets ...peer.Peer) (*Broadcaster, microphone) {
	mic := microphone{sound: &sound{}, frames: make(chan []int16, 64)}
	b := sender(targets...)
	b.o.Sound = mic
	return b, mic
}

func states(l *Live) []Hearing {
	var out []Hearing
	for _, e := range l.Ears() {
		out = append(out, e.State)
	}
	return out
}

func TestALiveBroadcastIsHeardWhileItIsSpoken(t *testing.T) {
	_, office, _, kitchen := receiver(t, true, false)
	b, mic := speaker(kitchen)
	w := &wall{tablet: &tablet{left: make(chan struct{}), closed: make(chan struct{})}}
	w.ready = []peer.Peer{{ID: "tablet", Name: "Tablet"}}
	b.o.Kiosks = w
	l := b.Live(func() {})
	soon(t, "both listening", func() bool {
		return slices.Equal(states(l), []Hearing{Listening, Listening})
	})

	voice := slices.Repeat([]int16{900}, Frame)
	mic.frames <- voice
	time.Sleep(50 * time.Millisecond)
	if office.loud() != 0 {
		t.Error("it was heard without the button held")
	}
	<-mic.frames
	l.Talk(true)
	mic.frames <- voice
	mic.frames <- voice
	soon(t, "heard while the button is held", func() bool {
		return office.loud() == 2*Frame && w.tablet.loud() == 2*Frame
	})
	l.Talk(false)
	mic.frames <- voice[:100]
	soon(t, "the last word after letting go", func() bool { return office.loud() == 2*Frame+100 })

	l.Close()
	l.Close()
	select {
	case <-w.tablet.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the tablet was never told it is over")
	}
	soon(t, "the kitchen is let go", func() bool {
		return slices.Equal(states(l), []Hearing{Away, Away})
	})
	l.Talk(true)
	if l.Talking() {
		t.Error("it could be spoken into after it was closed")
	}
}

func TestADeviceThatRefusesALiveBroadcastIsShownAway(t *testing.T) {
	for _, c := range []struct{ on, busy bool }{{false, false}, {true, true}} {
		_, snd, _, kitchen := receiver(t, c.on, c.busy)
		b, _ := speaker(kitchen)
		l := b.Live(func() {})
		soon(t, "away", func() bool { return slices.Equal(states(l), []Hearing{Away}) })
		l.Close()
		if len(snd.played) != 0 {
			t.Errorf("on %v, busy %v: it played", c.on, c.busy)
		}
	}
}

func TestADeviceThatCannotPlayLiveIsLeftOut(t *testing.T) {
	_, snd, msgs, kitchen := receiver(t, true, false)
	kitchen.Caps = []string{Cap}
	b, mic := speaker(kitchen)
	if b.CanLive() {
		t.Error("a live broadcast is offered with nobody to play it")
	}
	l := b.Live(func() {})
	if !slices.Equal(states(l), []Hearing{Away}) {
		t.Errorf("it is shown as %v", states(l))
	}
	l.Talk(true)
	mic.frames <- slices.Repeat([]int16{900}, Frame)
	l.Close()
	soon(t, "over", func() bool { return l.ctx.Err() != nil })
	snd.mu.Lock()
	defer snd.mu.Unlock()
	if len(snd.played) != 0 || snd.tones != 0 || len(msgs.titles) != 0 {
		t.Error("it chimed or played the broadcast")
	}
}

func TestAListenerNeededElsewhereLetsGoAtOnce(t *testing.T) {
	r, _, _, kitchen := receiver(t, true, false)
	needed := &taken{sound: &sound{}}
	r.o.Sound = needed
	b, _ := speaker(kitchen)
	l := b.Live(func() {})
	defer l.Close()
	soon(t, "listening", func() bool { return slices.Equal(states(l), []Hearing{Listening}) })
	needed.mu.Lock()
	stop := needed.stop
	needed.mu.Unlock()
	stop()
	soon(t, "away", func() bool { return slices.Equal(states(l), []Hearing{Away}) })
}

// taken is a speaker something else can claim.
type taken struct {
	*sound
	stop context.CancelFunc
}

func (s *taken) Claim(_ string, run func(context.Context) error) {
	ctx, stop := context.WithCancel(context.Background())
	s.mu.Lock()
	s.stop = stop
	s.mu.Unlock()
	go func() { _ = run(ctx) }()
}
