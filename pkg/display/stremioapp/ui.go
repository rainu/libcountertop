package stremioapp

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	cardUnits = 3.2
	tall      = 1.5
	wide      = 0.5625
)

func (a *App) noAddons() gogui.View {
	return centered(
		wrap(say.T("stremio.noaddons"), widgets.Secondary()),
		gogui.Row(gogui.ContainerCfg{
			Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
			Content: []gogui.View{
				a.chip("stremio-signin", "mdi:account-arrow-right",
					say.T("stremio.account.signin"), true, a.o.Stremio.SignIn),
				a.chip("stremio-open-settings", "mdi:cog-outline", say.T("settings.title"),
					false, func() { a.o.Shell.OpenSettings(a.Page()) }),
			},
		}),
	)
}

func (a *App) trouble(text string) gogui.View {
	if err := a.o.Stremio.Problem(); err != nil {
		text += "\n" + err.Error()
	}
	return centered(
		wrap(text, widgets.Secondary()),
		gogui.Row(gogui.ContainerCfg{
			Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
			Content: []gogui.View{
				a.chip("stremio-retry", "mdi:refresh", say.T("common.actions.retry"), true,
					a.o.Stremio.Retry),
				a.chip("stremio-settings-again", "mdi:cog-outline", say.T("settings.title"),
					false, func() { a.o.Shell.OpenSettings(a.Page()) }),
			},
		}),
	)
}

func (a *App) failed() gogui.View {
	return centered(
		wrap(say.T("stremio.unreachable"), widgets.Secondary()),
		a.chip("stremio-retry-failed", "mdi:refresh", say.T("common.actions.retry"), true,
			a.o.Stremio.RetryFailed),
	)
}

func (a *App) chip(id, icon, label string, on bool, do func()) gogui.View {
	reach := style.Reach()
	glyph := gogui.CurrentTheme().TextStyleIconMedium
	glyph.Family, glyph.Size = icons.Family, reach*0.5
	cfg := gogui.ContainerCfg{
		ID:      id,
		Sizing:  gogui.FitFit,
		Padding: gogui.NewPadding(reach*0.18, reach*0.32, reach*0.18, reach*0.32),
		Spacing: gogui.SpacingSmall,
		VAlign:  gogui.VAlignMiddle,
	}
	st := gogui.CurrentTheme().Cfg.TextStyleDef
	a.o.UI.Toolkit.Tab(&cfg, &st, widgets.Chosen(on))
	glyph.Color = st.Color
	if icon != "" {
		cfg.Content = append(cfg.Content, gogui.Label(icons.Glyph(icons.Named(icon)), glyph))
	}
	cfg.Content = append(cfg.Content, gogui.Label(label, st))
	return a.o.UI.Toolkit.Pressable(gogui.Row, cfg, func(e gogui.EventCtx) {
		do()
		e.Consume()
	})
}

func (a *App) scroll(id string, views []gogui.View, onScroll func(gogui.EventCtx)) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		ID: id, Sizing: gogui.FillFill, Padding: gogui.NewPadding(0, style.Reach()*0.4, 0, 0),
		Spacing: gogui.SpacingLarge, Scrollable: true, ScrollMode: gogui.ScrollVerticalOnly,
		OnGesture: a.o.UI.HoldStill, OnScroll: onScroll, Content: views,
	})
}

func (a *App) poster(url, glyph string, w, h float32) gogui.View {
	var layers []gogui.View
	if url != "" {
		if src := a.pictures.Src(url, int(w)); src != "" {
			layers = append(layers, gogui.Image(gogui.ImageCfg{Src: src, Width: w, Height: h}))
		}
	}
	if len(layers) == 0 {
		st := gogui.CurrentTheme().TextStyleIconMedium
		st.Family, st.Size = icons.Family, min(w, h)*0.35
		st.Color = widgets.Secondary().Color
		layers = append(layers, gogui.Column(gogui.ContainerCfg{
			Sizing: gogui.FillFill, Padding: gogui.NoPadding,
			HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle,
			Content: []gogui.View{gogui.Label(icons.Glyph(icons.Named(glyph)), st)},
		}))
	}
	return gogui.Stack(gogui.ContainerCfg{
		Width: w, Height: h, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
		Radius: gogui.RadiusPx(min(w, h) * 0.05), Clip: true,
		Color:   gogui.CurrentTheme().Cfg.ColorPanel,
		Content: layers,
	})
}

func (a *App) spinning(w *gogui.Window, views ...gogui.View) gogui.View {
	if a.startingStream() != "" {
		vw, vh := w.WindowSize()
		views = append(views, gogui.Column(gogui.ContainerCfg{
			Float: true, FloatAnchor: gogui.FloatMiddleCenter, FloatTieOff: gogui.FloatMiddleCenter,
			Padding: gogui.NoPadding,
			Content: []gogui.View{widgets.SpinnerGlyph(float32(min(vw, vh)) / spinnerPart)},
		}))
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
		Content: views,
	})
}

func (a *App) heading(w *gogui.Window, name string) gogui.View {
	st := gogui.CurrentTheme().TextStyleDisplay
	room := widgets.PageWidth(w) - style.Reach()*1.5
	return gogui.Label(widgets.Ellipsize(w, name, st, room), st)
}

func note(text string) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.PaddingLarge,
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle,
		Content: []gogui.View{wrap(text, widgets.Secondary())},
	})
}

func centered(views ...gogui.View) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.PaddingLarge, Spacing: gogui.SpacingLarge,
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle, Content: views,
	})
}

func wrap(text string, st gogui.TextStyle) gogui.View {
	return gogui.Text(gogui.TextCfg{Text: text, TextStyle: st, Mode: gogui.TextModeWrap})
}
