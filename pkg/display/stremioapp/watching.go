package stremioapp

import (
	"strconv"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) goOnRow(w *gogui.Window, shown bool) gogui.View {
	list := a.o.Stremio.Watching()
	if len(list) == 0 {
		return nil
	}
	const id = "stremio-watching"
	side := style.Reach() * cardUnits
	head := gogui.CurrentTheme().Cfg.TextStyleDef
	head.Size *= 1.2
	vw, _ := w.WindowSize()
	near, step := span{}, side+gogui.CurrentTheme().SpacingMedium
	if shown {
		near = onScreen(w, id, step, float32(vw))
	}
	cards := make([]gogui.View, 0, len(list))
	for i, it := range list {
		cards = append(cards, a.watchedCard(w, id+"-"+strconv.Itoa(i), it, side, near.has(i)))
	}
	bar := gogui.CurrentTheme().ScrollbarStyle
	line := gogui.Row(gogui.ContainerCfg{
		ID: id, Sizing: gogui.FillFit, Spacing: gogui.SpacingMedium,
		Padding:    gogui.NewPadding(0, 0, bar.Size+2*bar.GapEdge, 0),
		Scrollable: true, ScrollMode: gogui.ScrollHorizontalOnly, Clip: true,
		OnGesture: a.o.UI.HoldStill, Content: cards,
		OnScroll: watchScroll(id, step, float32(vw), near, nil),
	})
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		Content: []gogui.View{gogui.Label(say.T("stremio.watching"), head), line},
	})
}

func (a *App) watchedCard(
	w *gogui.Window,
	id string,
	it stremio.Watched,
	side float32,
	near bool,
) gogui.View {
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	quiet := widgets.Secondary()
	kind := "movie"
	if it.Episode > 0 || it.Type == "series" {
		kind = "series"
	}
	lines := []gogui.View{
		a.poster(posterIf(it.Poster, near), glyph(kind), side, side*tall),
		gogui.Label(widgets.Ellipsize(w, it.Name, body, side), body),
	}
	if facts := watchedFacts(it); facts != "" {
		lines = append(lines, gogui.Label(widgets.Ellipsize(w, facts, quiet, side), quiet))
	}
	return a.o.UI.Toolkit.Pressable(gogui.Column, gogui.ContainerCfg{
		ID: id, Width: side, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall, Radius: gogui.RadiusMedium, Content: lines,
	}, func(e gogui.EventCtx) {
		a.goOn(it)
		e.Consume()
	})
}

func watchedFacts(it stremio.Watched) string {
	var episode, left string
	if it.Episode > 0 {
		episode = say.F("stremio.short", map[string]any{"S": it.Season, "E": it.Episode})
	}
	if d := stremio.Left(it); d > 0 {
		left = say.F("stremio.remaining", map[string]any{"Left": clock(d)})
	}
	return joined(episode, left)
}

func (a *App) goOn(it stremio.Watched) {
	season := -1
	if it.Episode > 0 {
		season = it.Season
	}
	a.mu.Lock()
	a.item, a.season, a.video = stremio.Opens(it), season, nil
	a.mu.Unlock()
	a.o.Shell.Push(a.title)
}

func (a *App) spoken(show stremio.Show) {
	a.o.Stremio.Open()
	a.mu.Lock()
	a.item, a.season, a.video = show.Item, show.Season, nil
	a.typed, a.query = "", ""
	a.mu.Unlock()
	a.o.Shell.Remove(a.sources)
	a.o.Shell.Remove(a.title)
	a.o.Shell.Push(a.home)
	a.o.Shell.Push(a.title)
	a.redraw()
}
