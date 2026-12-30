package iptvapp

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
)

func (a *App) choice(p *Page) (category, filter string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.category[p], a.filter[p]
}

func (a *App) header(p *Page, cats []xtream.Category, all, find string) gogui.View {
	category, _ := a.choice(p)
	options := make([]gogui.SelectOption, 0, len(cats)+1)
	options = append(options, gogui.NewSelectOption(all, ""))
	for _, c := range cats {
		options = append(options, gogui.NewSelectOption(c.Name, c.ID))
	}
	picker := selector("iptv-category-"+p.name, options, category, func(v string) {
		a.mu.Lock()
		a.category[p] = v
		a.mu.Unlock()
	})
	return headed(picker, a.search(p, find))
}

func selector(
	id string,
	options []gogui.SelectOption,
	chosen string,
	pick func(string),
) gogui.View {
	reach := style.Reach()
	return gogui.Select(gogui.SelectCfg{
		ID:        id,
		TextStyle: gogui.CurrentTheme().Cfg.TextStyleDef,
		Options:   options,
		Selected:  []string{chosen},
		Padding:   gogui.NewPadding(reach*0.18, reach*0.32, reach*0.18, reach*0.32),
		Radius:    gogui.RadiusLarge,
		Sizing:    gogui.FitFit,
		OnSelect: func(values []string, e gogui.EventCtx) {
			if len(values) == 0 {
				return
			}
			pick(values[0])
			e.Window.InvalidateLayout()
		},
	})
}

func headed(views ...gogui.View) gogui.View {
	return gogui.Row(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
		VAlign: gogui.VAlignMiddle, Content: views,
	})
}

func (a *App) search(p *Page, find string) gogui.View {
	_, filter := a.choice(p)
	return a.o.UI.Search(gogui.InputCfg{
		ID:          "iptv-find-" + p.name,
		Text:        filter,
		Placeholder: find,
		Sizing:      gogui.FillFit,
		OnTextChanged: func(text string, e gogui.EventCtx) {
			a.mu.Lock()
			a.filter[p] = text
			a.mu.Unlock()
			e.Window.InvalidateLayout()
		},
	}, nil)
}

func (a *App) spinning(w *gogui.Window, views ...gogui.View) gogui.View {
	if a.isStarting("") {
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
