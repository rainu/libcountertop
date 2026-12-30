package callview

import (
	"slices"
	"strings"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/broadcast"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const longestHold = 10 * time.Minute

// Announcing is the page a live broadcast is spoken from; the broadcast lasts as long as the page.
type Announcing struct {
	cv    *View
	live  *broadcast.Live
	press widgets.Drag
}

func (*Announcing) Covers() bool { return true }

func (*Announcing) Keeps() bool { return true }

func (a *Announcing) Timeout() time.Duration {
	if a.live.Talking() {
		return longestHold
	}
	return shell.AppTimeout
}

func (a *Announcing) Close() {
	a.live.Close()
	a.cv.o.Shell.Remove(a)
}

func (cv *View) announce() {
	a := &Announcing{cv: cv, live: cv.o.Broadcast.Live(cv.o.Shell.Redraw)}
	cv.o.Shell.Push(a)
	if !cv.o.Shell.Visible(a) {
		a.live.Close()
	}
}

func (cv *View) announceKey() gogui.View {
	st := gogui.CurrentTheme().Cfg.TextStyleDef
	return cv.o.UI.Toolkit.WideKey(
		"broadcast-all", say.T("broadcast.all"), st, reach()*1.2, style.Partial,
		func(gogui.EventCtx) { cv.announce() },
	)
}

func (cv *View) announceScreen(a *Announcing) *navigation.Screen {
	return &navigation.Screen{
		Title: say.T("broadcast.all"),
		Fixed: true,
		View:  a,
		Build: func(*gogui.Window) gogui.View { return cv.announceBody(a) },
	}
}

func (cv *View) announceBody(a *Announcing) gogui.View {
	words := gogui.CurrentTheme().Cfg.TextStyleDef
	line := func(text string, st gogui.TextStyle) gogui.View {
		return gogui.Text(gogui.TextCfg{Text: text, TextStyle: st, Mode: gogui.TextModeWrap})
	}
	heard, away := reached(a.live.Ears())
	said := []gogui.View{line(heard, words)}
	if away != "" {
		said = append(said, line(away, widgets.Secondary()))
	}

	big := words
	big.Size *= 1.4
	label, state := say.T("broadcast.hold"), style.Partial
	press := func(e gogui.EventCtx) {
		a.live.Talk(true)
		a.press.Begin(e.Window, func(w *gogui.Window, _ float32) {
			a.live.Talk(false)
			w.InvalidateLayout()
		})
		e.Window.InvalidateLayout()
		e.Consume()
	}
	switch {
	case cv.o.Muted():
		label, press = say.T("broadcast.muted"), nil
	case a.live.Talking():
		label, state = say.T("broadcast.talking"), style.Chosen
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingLarge,
		Content: []gogui.View{
			gogui.Column(gogui.ContainerCfg{
				Sizing:  gogui.FillFill,
				Padding: gogui.NoPadding,
				Spacing: gogui.SpacingSmall,
				Clip:    true,
				Content: said,
			}),
			cv.o.UI.Toolkit.HoldKey("broadcast-hold", label, big, reach()*2.6, state, press),
			cv.o.UI.Toolkit.WideKey(
				"broadcast-done", say.T("broadcast.done"), words, reach()*1.2, style.Partial,
				func(gogui.EventCtx) { cv.o.Shell.Remove(a) },
			),
		},
	})
}

// reached says who hears a live broadcast, and who does not.
func reached(ears []broadcast.Ear) (heard, away string) {
	names := map[broadcast.Hearing][]string{}
	for _, e := range ears {
		names[e.State] = append(names[e.State], e.Name)
	}
	list := func(key string, of []string) string {
		slices.Sort(of)
		return say.F(key, map[string]any{"Names": strings.Join(of, ", ")})
	}
	switch {
	case len(names[broadcast.Listening]) > 0:
		heard = list("broadcast.heard", names[broadcast.Listening])
	case len(names[broadcast.Calling]) > 0:
		heard = say.T("broadcast.connecting")
	default:
		heard = say.T("broadcast.nobody")
	}
	if len(names[broadcast.Away]) > 0 {
		away = list("broadcast.away", names[broadcast.Away])
	}
	return heard, away
}
