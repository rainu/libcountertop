package captions

import (
	"strconv"
	"strings"

	gogui "github.com/go-gui-org/go-gui/gui"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/media/subtitles"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	lineScale = 1.15
	lineShare = 0.85
	scrimA    = 160
	lineLift  = 0.6
	shownLift = 0.32
)

var (
	ink   = gogui.RGB(0xff, 0xff, 0xff)
	scrim = gogui.Color{A: scrimA}
)

func Layer(vw, vh int, views ...gogui.View) gogui.View {
	var shown []gogui.View
	for _, v := range views {
		if v != nil {
			shown = append(shown, v)
		}
	}
	if len(shown) == 0 {
		return nil
	}
	return gogui.Column(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatTopLeft, FloatTieOff: gogui.FloatTopLeft,
		Width: float32(vw), Height: float32(vh), Sizing: gogui.FixedFixed,
		Padding: gogui.NoPadding, Content: []gogui.View{gogui.Stack(gogui.ContainerCfg{
			Sizing: gogui.FillFill, Padding: gogui.NoPadding, Content: shown,
		})},
	})
}

func Line(w *gogui.Window, text string, vw, vh int, shown bool) gogui.View {
	if text == "" {
		return nil
	}
	st := gogui.CurrentTheme().Cfg.TextStyleDef
	st.Size *= lineScale
	st.Color = ink
	st.Align = gogui.TextAlignCenter
	reach := style.Reach()
	pad := gogui.NewPadding(reach*0.06, reach*0.22, reach*0.06, reach*0.22)
	widest := float32(vw)*lineShare - pad.Left - pad.Right
	var rows []gogui.View
	for _, l := range strings.Split(text, "\n") {
		cfg := gogui.ContainerCfg{Color: scrim, Padding: pad, Sizing: gogui.FitFit}
		if w.TextWidth(l, st) > widest {
			cfg.Width, cfg.Sizing = widest+pad.Left+pad.Right, gogui.FixedFit
			cfg.Content = []gogui.View{
				gogui.Text(gogui.TextCfg{Text: l, TextStyle: st, Mode: gogui.TextModeWrap}),
			}
		} else {
			cfg.Content = []gogui.View{gogui.Label(l, st)}
		}
		rows = append(rows, gogui.Row(cfg))
	}
	lift := reach * lineLift
	if shown {
		lift = float32(vh) * shownLift
	}
	return gogui.Column(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatBottomLeft, FloatTieOff: gogui.FloatBottomLeft,
		Width: float32(vw), Sizing: gogui.FixedFit, Padding: gogui.Padding{Bottom: lift},
		HAlign: gogui.HAlignCenter, Spacing: gogui.SpacingSmall, Content: rows,
	})
}

type Chip func(id, icon, label string, on bool, do func()) gogui.View

func Picker(chip Chip, c *subtitles.Captions, key string, open bool, inset float32,
	toggle func(), pick func(i int),
) gogui.View {
	tracks, chosen, busy := c.State(key)
	label := say.T("subtitles.off")
	names := subtitles.Names(tracks, Language)
	switch {
	case busy:
		label = say.T("subtitles.reading")
	case chosen >= 0 && chosen < len(tracks):
		label = names[chosen]
	case len(tracks) == 0:
		label = say.T("subtitles.none")
	}
	views := []gogui.View{
		chip(
			"subtitles",
			"mdi:subtitles-outline",
			say.T("subtitles.title")+": "+label,
			chosen >= 0,
			toggle,
		),
	}
	if open && len(tracks) > 0 {
		views = append(
			views,
			chip("subtitles-off", "", say.T("subtitles.off"), chosen < 0, func() { pick(-1) }),
		)
		for i := range tracks {
			views = append(
				views,
				chip("subtitles-"+strconv.Itoa(i), "", names[i], i == chosen, func() { pick(i) }),
			)
		}
	}
	return gogui.Column(gogui.ContainerCfg{
		Float: true, FloatAnchor: gogui.FloatTopRight, FloatTieOff: gogui.FloatTopRight,
		FloatOffsetX: -inset, FloatOffsetY: style.Reach() * 0.3,
		Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		HAlign: gogui.HAlignRight, Content: views,
	})
}

func Language(code string) string {
	if code == "" {
		return say.T("subtitles.closed")
	}
	base := subtitles.Language(code)
	tag, err := language.Parse(base)
	if err != nil {
		return strings.ToUpper(code)
	}
	panel := language.Make(say.Chosen())
	name := display.Languages(panel).Name(tag)
	if name == "" {
		return strings.ToUpper(base)
	}
	return cases.Title(panel).String(name)
}
