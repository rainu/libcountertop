package playerview

import (
	"slices"
	"testing"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type everything struct{ quiet }

func (everything) SetShuffle(bool)             {}
func (everything) SetRepeat(nowplaying.Repeat) {}
func (everything) SetLiked(bool)               {}

type fullPlayer struct{ playing }

func (fullPlayer) Transport() nowplaying.Controller { return everything{} }

var rowButtons = []string{
	"player-volume", "player-shuffle", "transport-0", "transport-1", "transport-2",
	"player-repeat", "player-like", "player-stop", "player-more",
}

func buttonsIn(l *gogui.Layout) []*gogui.Shape {
	var out []*gogui.Shape
	if l.Shape != nil && slices.Contains(rowButtons, l.Shape.ID) {
		out = append(out, l.Shape)
	}
	for i := range l.Children {
		out = append(out, buttonsIn(&l.Children[i])...)
	}
	return out
}

func names(shapes []*gogui.Shape) []string {
	out := make([]string, len(shapes))
	for i, s := range shapes {
		out[i] = s.ID
	}
	return out
}

func playerWindow(
	vw, vh int,
	can nowplaying.Controls,
) (*widgets.UI, *gogui.Window, *gogui.Layout) {
	presentation := widgets.NewUI(&screenSection{s: schema.DefaultScreen()})
	presentation.Reset()
	p := New(Dependencies{
		Player: fullPlayer{
			playing{now: nowplaying.Now{Playing: true, Title: "Night Shift", Can: can}},
		},
		Shell: shell.New(),
		UI:    presentation,
		Loud:  func() {},
	})
	w := gogui.SimpleWindow("player", vw, vh, &struct{}{}, func(*gogui.Window) {})
	return presentation, w, w.TestRender(p.Body)
}

const (
	basic = nowplaying.CanPause | nowplaying.CanNext | nowplaying.CanPrevious | nowplaying.CanStop
	every = basic | nowplaying.CanShuffle | nowplaying.CanRepeat | nowplaying.CanLike
)

func TestASmallScreenSplitsManyButtons(t *testing.T) {
	first := []string{"player-like", "transport-0", "transport-1", "transport-2", "player-more"}
	second := []string{
		"player-volume", "player-shuffle", "player-repeat", "player-stop", "player-more",
	}
	presentation, w, layout := playerWindow(800, 480, every)
	for _, want := range [][]string{first, second, first} {
		shapes := buttonsIn(layout)
		if got := names(shapes); !slices.Equal(got, want) {
			t.Fatalf("buttons %q, want %q", got, want)
		}
		for _, s := range shapes {
			if s.ID != "transport-1" && s.Width < 60 {
				t.Errorf("%s is %v wide", s.ID, s.Width)
			}
		}
		if err := w.TestClick("player-more"); err != nil {
			t.Fatal(err)
		}
		presentation.Presses.Lift(w)
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
			w.TestStep(time.Millisecond)
			layout = w.TestRender(nil)
			if !slices.Equal(names(buttonsIn(layout)), want) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func TestASmallScreenKeepsFewButtonsTogether(t *testing.T) {
	_, _, layout := playerWindow(800, 480, basic)
	want := []string{"player-volume", "transport-0", "transport-1", "transport-2", "player-stop"}
	if got := names(buttonsIn(layout)); !slices.Equal(got, want) {
		t.Errorf("buttons %q, want %q", got, want)
	}
}

func TestBiggerScreensKeepEveryButton(t *testing.T) {
	for _, size := range [][2]int{{1024, 600}, {600, 1024}, {1280, 800}, {800, 1280}} {
		_, _, layout := playerWindow(size[0], size[1], every)
		if got := names(buttonsIn(layout)); !slices.Equal(got, rowButtons[:8]) {
			t.Errorf("%v: buttons %q", size, got)
		}
	}
}
