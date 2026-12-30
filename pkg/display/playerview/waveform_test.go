package playerview

import (
	"testing"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/appearance"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type seekable struct {
	quiet
	to chan time.Duration
}

func (s seekable) CanSeek() bool         { return true }
func (s seekable) Seek(to time.Duration) { s.to <- to }

type seekablePlayer struct {
	playing
	transport seekable
}

func (p seekablePlayer) Transport() nowplaying.Controller { return p.transport }

func TestThePlayerStaysOnASmallScreen(t *testing.T) {
	before := gogui.CurrentTheme()
	defer gogui.SetTheme(before)
	for _, size := range []string{
		appearance.SizeMini, appearance.SizeCompact, appearance.SizeMedium, appearance.SizeLarge,
	} {
		theme := appearance.Look("", "", size, schema.FontStyle, theme.Custom{})
		gogui.SetTheme(theme)
		presentation := widgets.NewUI(&screenSection{s: schema.DefaultScreen()})
		presentation.Reset()
		p := New(Dependencies{
			Player: playing{now: nowplaying.Now{
				Playing: true, Title: "Night Shift", Length: 196 * time.Second,
				Can: nowplaying.CanPause | nowplaying.CanNext | nowplaying.CanPrevious,
			}},
			Shell: shell.New(),
			UI:    presentation,
		})
		const vw = 800
		w := gogui.SimpleWindow("player", vw, 480, &struct{}{}, func(*gogui.Window) {})
		w.SetTheme(theme)
		var visit func(l *gogui.Layout)
		visit = func(l *gogui.Layout) {
			if s := l.Shape; s != nil && s.X+s.Width > vw+0.5 {
				t.Errorf("%s: %q ends at %v on a %d wide screen", size, s.ID, s.X+s.Width, vw)
			}
			for i := range l.Children {
				visit(&l.Children[i])
			}
		}
		visit(w.TestRender(p.Body))
	}
}

func TestATapOnTheWaveformSeeks(t *testing.T) {
	bar := seekable{to: make(chan time.Duration, 1)}
	presentation := widgets.NewUI(&screenSection{s: schema.DefaultScreen()})
	presentation.Reset()
	p := New(Dependencies{
		Player: seekablePlayer{
			playing: playing{now: nowplaying.Now{
				Playing:  true,
				Title:    "Night Shift",
				Elapsed:  10 * time.Second,
				Length:   400 * time.Second,
				Waveform: []float32{0.2, 0.9, 0.4, 0.7},
			}},
			transport: bar,
		},
		Shell: shell.New(),
		UI:    presentation,
	})
	w := gogui.SimpleWindow("player", 1280, 800, &struct{}{}, func(*gogui.Window) {})
	w.TestRender(p.Body)
	if err := w.TestClick("seek"); err != nil {
		t.Fatal(err)
	}
	select {
	case to := <-bar.to:
		if off := (to - 200*time.Second).Abs(); off > 2*time.Second {
			t.Errorf("a tap in the middle seeks to %v, want about 200s", to)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the tap did not seek")
	}
}
