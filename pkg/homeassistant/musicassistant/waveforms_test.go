package musicassistant

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/homeassistant"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
)

type fakeWaveforms struct {
	mu      sync.Mutex
	answers []homeassistant.Waveform
	err     error
	asks    int
}

func (f *fakeWaveforms) MusicWaveform(context.Context, string) (homeassistant.Waveform, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	got := f.answers[min(f.asks, len(f.answers)-1)]
	f.asks++
	return got, f.err
}

func (f *fakeWaveforms) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asks
}

func waveforms(ha WaveformHA) (*Waveforms, chan struct{}) {
	changed := make(chan struct{}, 8)
	return NewWaveforms(WaveformOptions{
		HA:      ha,
		Player:  func() string { return "p1" },
		Changed: func() { changed <- struct{}{} },
	}), changed
}

func (w *Waveforms) waited() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.until = time.Time{}
}

func wave(item string, bins ...float32) homeassistant.Waveform {
	return homeassistant.Waveform{Item: item, Bins: bins}
}

func TestAWaveformIsReadOncePerTrack(t *testing.T) {
	ha := &fakeWaveforms{answers: []homeassistant.Waveform{wave("q1", 0.5, 1)}}
	w, changed := waveforms(ha)
	if w.Waveform(song) != nil {
		t.Fatal("a waveform before Home Assistant answered")
	}
	settle(t, changed)
	if got := w.Waveform(song); len(got) != 2 {
		t.Fatalf("got %v, want two bins", got)
	}
	w.Waveform(song)
	if n := ha.asked(); n != 1 {
		t.Errorf("asked %d times for one track", n)
	}
}

func TestAnEmptyWaveformIsAskedForOnceMore(t *testing.T) {
	ha := &fakeWaveforms{answers: []homeassistant.Waveform{wave("q1")}}
	w, changed := waveforms(ha)
	w.Waveform(song)
	settle(t, changed)
	w.Waveform(song)
	if n := ha.asked(); n != 1 {
		t.Fatalf("asked %d times without waiting", n)
	}
	w.waited()
	w.Waveform(song)
	settle(t, changed)
	w.waited()
	w.Waveform(song)
	if n := ha.asked(); n != 2 {
		t.Errorf("asked %d times, want 2", n)
	}
}

func TestThePreviousTracksWaveformIsNotShown(t *testing.T) {
	ha := &fakeWaveforms{answers: []homeassistant.Waveform{
		wave("q1", 0.1), wave("q1", 0.1), wave("q2", 0.2),
	}}
	w, changed := waveforms(ha)
	w.Waveform(song)
	settle(t, changed)
	next := nowplaying.Now{Title: "Next", Artist: "Band"}
	if got := w.Waveform(next); got != nil {
		t.Fatalf("the new track shows %v", got)
	}
	settle(t, changed)
	if got := w.Waveform(next); got != nil {
		t.Fatalf("the new track shows the previous one's %v", got)
	}
	w.waited()
	w.Waveform(next)
	settle(t, changed)
	if got := w.Waveform(next); len(got) != 1 || got[0] != 0.2 {
		t.Errorf("got %v, want the new track's", got)
	}
}

func TestAFailedWaveformWaitsBeforeAskingAgain(t *testing.T) {
	ha := &fakeWaveforms{
		answers: []homeassistant.Waveform{{}},
		err:     errors.New("action not found"),
	}
	w, changed := waveforms(ha)
	w.Waveform(song)
	settle(t, changed)
	w.Waveform(song)
	if n := ha.asked(); n != 1 {
		t.Errorf("asked %d times right after a failure", n)
	}
}
