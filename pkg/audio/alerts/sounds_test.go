package alerts

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/tone"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type kept struct{ at schema.Alerts }

type fakeSpeaker struct {
	played  []tone.Sound
	cleared chan schema.Stream
}

func newFakeSpeaker() *fakeSpeaker { return &fakeSpeaker{cleared: make(chan schema.Stream, 4)} }

func (f *fakeSpeaker) Sound(_ schema.Stream, _ float64, s tone.Sound) {
	f.played = append(f.played, s)
}
func (f *fakeSpeaker) ClearStream(s schema.Stream) { f.cleared <- s }

func (k *kept) Read() schema.Alerts { return k.at }
func (k *kept) Update(change func(*schema.Alerts)) error {
	change(&k.at)
	return nil
}

func TestOnlyTheToneRowsHaveSounds(t *testing.T) {
	at := schema.DefaultAlerts()
	speaker := newFakeSpeaker()
	a := New(&kept{at: at}, 0, nil, speaker)

	snd, ok := a.SettingSound("timer")
	if !ok || !slices.Equal(snd.Notes, tone.Wake(at.Timer)) {
		t.Errorf("timer sounds %v, %v; want the %s notes", snd.Notes, ok, at.Timer)
	}
	for _, name := range []string{"ring_for", "wake", "nothing"} {
		if _, ok := a.SettingSound(name); ok {
			t.Errorf("%s has a sound", name)
		}
		a.PreviewSetting(name)
	}
	if len(speaker.played) != 0 {
		t.Errorf("rows without sounds played %d", len(speaker.played))
	}
	a.PreviewSetting("alert")
	if len(speaker.played) != 1 {
		t.Errorf("previewing alert played %d sounds, want one", len(speaker.played))
	}
}

func TestAStoppedRingClearsTheAlertsStream(t *testing.T) {
	speaker := newFakeSpeaker()
	a := New(&kept{at: schema.DefaultAlerts()}, 0, nil, speaker)
	ctx, stop := context.WithCancel(context.Background())
	a.RingTimer(ctx)
	a.RingTimer(ctx)
	if len(speaker.played) != 2 || len(speaker.cleared) != 0 {
		t.Fatalf("while ringing: played %d, cleared %d", len(speaker.played), len(speaker.cleared))
	}
	stop()
	select {
	case s := <-speaker.cleared:
		if s != schema.StreamAlerts {
			t.Errorf("cleared %s, want the alerts stream", s)
		}
	case <-time.After(time.Second):
		t.Fatal("stopping the ring did not clear the alerts stream")
	}
	select {
	case <-speaker.cleared:
		t.Error("the alerts stream was cleared twice for one ring")
	case <-time.After(50 * time.Millisecond):
	}
}
