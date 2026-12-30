package call

import (
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/rtc"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type unmuted struct{}

func (unmuted) MicMuted() bool      { return false }
func (unmuted) Watch(func()) func() { return func() {} }

// slowLink holds up the first change it is given until let go.
type slowLink struct {
	reached chan struct{}
	letGo   chan struct{}
	muted   []bool
	blind   []bool
}

func (*slowLink) Send(string, any) error { return nil }
func (*slowLink) Muted() bool            { return false }
func (*slowLink) Sending() bool          { return false }
func (*slowLink) RequestKey()            {}
func (*slowLink) Stats() rtc.Stats       { return rtc.Stats{} }
func (*slowLink) Close() error           { return nil }
func (l *slowLink) CameraOff(on bool)    { l.blind = append(l.blind, on) }

func (l *slowLink) Mute(on bool) {
	if !on {
		close(l.reached)
		<-l.letGo
	}
	l.muted = append(l.muted, on)
}

func TestMutingAsTheCallConnectsIsNotUndone(t *testing.T) {
	c := New(Dependencies{
		Settings: &callSettings{value: schema.DefaultCall()},
		Privacy:  unmuted{},
	})
	t.Cleanup(c.Close)
	l := &slowLink{reached: make(chan struct{}), letGo: make(chan struct{})}
	s := &session{link: l}
	c.now = s

	connecting, choosing := make(chan struct{}), make(chan struct{})
	go func() { defer close(connecting); c.apply(s) }()
	<-l.reached
	go func() {
		defer close(choosing)
		c.mu.Lock()
		s.Muted, s.CameraOff = true, true
		c.mu.Unlock()
		c.apply(s)
	}()
	select {
	case <-choosing:
	case <-time.After(50 * time.Millisecond):
	}
	close(l.letGo)
	<-connecting
	<-choosing
	if !l.muted[len(l.muted)-1] || !l.blind[len(l.blind)-1] {
		t.Errorf("the call ended up with muted %v, camera off %v", l.muted, l.blind)
	}
	c.now = nil
}
