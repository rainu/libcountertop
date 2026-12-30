package musicassistant

import (
	"context"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/homeassistant"
)

type sentSeek struct {
	action          string
	data, templates map[string]string
}

type fakeSeek struct {
	speakers []homeassistant.MusicSpeaker
	lookups  chan struct{}
	sent     chan sentSeek
}

func (f *fakeSeek) MusicPlayers(
	context.Context,
	string,
) ([]homeassistant.MusicSpeaker, error) {
	f.lookups <- struct{}{}
	return f.speakers, nil
}

func (f *fakeSeek) Perform(
	_ context.Context,
	action string,
	data, templates map[string]string,
) error {
	f.sent <- sentSeek{action, data, templates}
	return nil
}

func seeker(speakers ...homeassistant.MusicSpeaker) (*Seeker, *fakeSeek, chan struct{}) {
	ha := &fakeSeek{
		speakers: speakers,
		lookups:  make(chan struct{}, 8),
		sent:     make(chan sentSeek, 8),
	}
	changed := make(chan struct{}, 8)
	return NewSeeker(SeekerOptions{
		HA:      ha,
		Player:  func() string { return "p1" },
		Changed: func() { changed <- struct{}{} },
	}), ha, changed
}

func TestASeekGoesToThisDevicesPlayer(t *testing.T) {
	s, ha, changed := seeker(
		homeassistant.MusicSpeaker{Entity: "media_player.other"},
		homeassistant.MusicSpeaker{Entity: "media_player.mine", Mine: true},
	)
	if s.Ready() {
		t.Fatal("ready before Home Assistant answered")
	}
	settle(t, changed)
	if !s.Ready() {
		t.Fatal("not ready once the player is known")
	}
	s.Seek(83*time.Second + 700*time.Millisecond)
	select {
	case got := <-ha.sent:
		if got.action != seekAction || got.data["entity_id"] != "media_player.mine" ||
			got.templates["seek_position"] != "{{ 83 }}" {
			t.Errorf("sent %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no seek was sent")
	}
	if n := len(ha.lookups); n != 1 {
		t.Errorf("looked the player up %d times", n)
	}
}

func TestWithoutAPlayerThereIsNoSeeking(t *testing.T) {
	s, ha, changed := seeker(homeassistant.MusicSpeaker{Entity: "media_player.other"})
	s.Ready()
	settle(t, changed)
	if s.Ready() {
		t.Error("ready with another device's player")
	}
	s.Seek(time.Second)
	if n := len(ha.lookups); n != 1 {
		t.Errorf("looked the player up %d times without waiting", n)
	}
}
