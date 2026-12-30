package musicassistant

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/homeassistant"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const waveformAsks = 2

type WaveformHA interface {
	MusicWaveform(ctx context.Context, player string) (homeassistant.Waveform, error)
}

type WaveformOptions struct {
	HA      WaveformHA
	Player  func() string
	Changed func()
}

type Waveforms struct {
	o WaveformOptions

	mu       sync.Mutex
	key      key
	item     string
	previous string
	bins     []float32
	asking   bool
	settled  bool
	asks     int
	fails    int
	until    time.Time
}

func NewWaveforms(o WaveformOptions) *Waveforms { return &Waveforms{o: o} }

// Waveform returns the loudness of the whole track in even steps, 0 to 1, or nil while unknown.
func (w *Waveforms) Waveform(now nowplaying.Now) []float32 {
	if now.Title == "" {
		return nil
	}
	k := key{now.Title, now.Artist, now.Album}
	w.mu.Lock()
	if k != w.key {
		if w.item != "" {
			w.previous = w.item
		}
		w.key, w.item, w.bins = k, "", nil
		w.asking, w.settled = false, false
		w.asks, w.fails, w.until = 0, 0, time.Time{}
	}
	ask := !w.settled && !w.asking && time.Now().After(w.until)
	if ask {
		w.asking = true
	}
	bins := w.bins
	w.mu.Unlock()
	if ask {
		safe.Go("music assistant waveform", func() { w.ask(k) })
	}
	return bins
}

func (w *Waveforms) ask(k key) {
	ctx, cancel := context.WithTimeout(context.Background(), askTime)
	defer cancel()
	got, err := w.o.HA.MusicWaveform(ctx, w.o.Player())
	slog.Debug("music assistant waveform",
		"title", k.title, "item", got.Item, "bins", len(got.Bins), "err", err)
	w.mu.Lock()
	if k != w.key {
		w.mu.Unlock()
		return
	}
	w.asking = false
	w.take(got, err)
	w.mu.Unlock()
	if w.o.Changed != nil {
		w.o.Changed()
	}
}

func (w *Waveforms) take(got homeassistant.Waveform, err error) {
	if err != nil {
		w.fails++
		w.until = time.Now().Add(backoff(w.fails, err))
		return
	}
	w.asks++
	unsure := len(got.Bins) == 0 || got.Item == w.previous
	if unsure && w.asks < waveformAsks {
		w.until = time.Now().Add(firstWait)
		return
	}
	w.settled, w.item, w.bins = true, got.Item, got.Bins
}
