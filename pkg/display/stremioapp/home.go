package stremioapp

import (
	"cmp"
	"strconv"
	"strings"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) homePage(w *gogui.Window) gogui.View {
	a.mu.Lock()
	typed, query := a.typed, a.query
	a.mu.Unlock()
	field := a.o.UI.Search(gogui.InputCfg{
		ID:          "stremio-search",
		Text:        typed,
		Placeholder: say.T("stremio.search"),
		Sizing:      gogui.FillFit,
		OnTextChanged: func(text string, e gogui.EventCtx) {
			a.typing(text)
			e.Window.InvalidateLayout()
		},
	}, a.commit)
	if !a.o.Stremio.SignedIn() {
		field = gogui.Row(gogui.ContainerCfg{
			Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
			VAlign: gogui.VAlignMiddle,
			Content: []gogui.View{field, a.chip("stremio-home-signin", "mdi:account-arrow-right",
				say.T("stremio.account.signin"), false, a.o.Stremio.SignIn)},
		})
	}
	var body gogui.View
	if query != "" {
		body = a.found(w, query)
	} else {
		body = a.rows(w)
	}
	return a.spinning(w, field, body)
}

const (
	homeScroll  = "stremio-home"
	foundScroll = "stremio-results"
)

func rowStep() float32 {
	side := style.Reach() * cardUnits
	return side*tall + style.Reach()*1.8 + gogui.CurrentTheme().SpacingLarge
}

func (a *App) rows(w *gogui.Window) gogui.View {
	rows := a.o.Stremio.Rows()
	if len(rows) == 0 {
		return note(say.T("stremio.norows"))
	}
	_, vh := w.WindowSize()
	near := onScreen(w, homeScroll, rowStep(), float32(vh))
	views := make([]gogui.View, 0, len(rows)+1)
	if row := a.goOnRow(w, near.has(0)); row != nil {
		views = append(views, row)
	}
	var problem error
	for i, r := range rows {
		r.Genre = a.genre(r)
		items, loaded, err := a.o.Stremio.Row(r)
		problem = cmp.Or(problem, err)
		if loaded && (err != nil || len(items) == 0) && r.Genre == "" {
			continue
		}
		id := "stremio-row-" + strconv.Itoa(i)
		views = append(views, a.row(w, id, title(r), items, loaded, near.has(len(views)), rowExtra{
			more:   func() { a.o.Stremio.More(r) },
			paging: a.o.Stremio.Paging(r),
			genres: a.genreChips(id, r),
		}))
	}
	switch {
	case problem != nil:
		views = append(views, a.failed())
	case len(views) == 0:
		return note(say.T("stremio.empty"))
	}
	return a.scroll(homeScroll, views, watchScroll(homeScroll, rowStep(), float32(vh), near, nil))
}

func (a *App) found(w *gogui.Window, query string) gogui.View {
	hits, loaded, err := a.o.Stremio.Search(query)
	switch {
	case !loaded:
		return widgets.Spinner(int(widgets.PageWidth(w)), int(style.Reach()*cardUnits*tall))
	case err != nil:
		return a.failed()
	case len(hits) == 0:
		return note(say.T("stremio.nothing"))
	}
	_, vh := w.WindowSize()
	near := onScreen(w, foundScroll, rowStep(), float32(vh))
	views := make([]gogui.View, 0, len(hits))
	for i, h := range hits {
		views = append(views, a.row(w, "stremio-found-"+strconv.Itoa(i), title(h.Row), h.Items,
			true, near.has(i), rowExtra{}))
	}
	return a.scroll(foundScroll, views, watchScroll(foundScroll, rowStep(), float32(vh), near, nil))
}

func title(r stremio.Row) string {
	name := r.Catalog.Name
	if name == "" {
		name = r.Catalog.ID
	}
	switch t := r.Catalog.Type; t {
	case "movie", "series", "channel", "tv":
		return say.F(
			"stremio.row",
			map[string]any{"Name": name, "Kind": say.T("stremio.kind." + t)},
		)
	}
	return name
}

type rowExtra struct {
	more   func()
	paging bool
	genres *chips
}

func (a *App) row(
	w *gogui.Window,
	id, heading string,
	items []stremio.Preview,
	loaded, shown bool,
	extra rowExtra,
) gogui.View {
	side := style.Reach() * cardUnits
	head := gogui.CurrentTheme().Cfg.TextStyleDef
	head.Size *= 1.2
	var line gogui.View
	if !loaded {
		line = widgets.Spinner(int(widgets.PageWidth(w)), int(side*tall))
	} else {
		vw, _ := w.WindowSize()
		near, step := span{}, side+gogui.CurrentTheme().SpacingMedium
		if shown {
			near = onScreen(w, id, step, float32(vw))
		}
		more := func(now span) {
			if extra.more != nil && now.has(len(items)-1) {
				extra.more()
			}
		}
		cards := make([]gogui.View, 0, len(items)+1)
		for i, it := range items {
			cards = append(cards, a.card(w, id+"-"+strconv.Itoa(i), it, side, near.has(i)))
		}
		if extra.paging {
			cards = append(cards, widgets.Spinner(int(side), int(side*tall)))
		}
		if len(items) == 0 {
			cards = append(cards, wrap(say.T("stremio.nothing"), widgets.Secondary()))
		}
		bar := gogui.CurrentTheme().ScrollbarStyle
		line = gogui.Row(gogui.ContainerCfg{
			ID: id, Sizing: gogui.FillFit, Spacing: gogui.SpacingMedium,
			Padding:    gogui.NewPadding(0, 0, bar.Size+2*bar.GapEdge, 0),
			Scrollable: true, ScrollMode: gogui.ScrollHorizontalOnly, Clip: true,
			Content:  cards,
			OnScroll: watchScroll(id, step, float32(vw), near, more),
			OnGesture: func(e gogui.EventCtx) {
				a.o.UI.HoldStill(e)
				if g := e.Event; g != nil && g.GestureType == gogui.GesturePan &&
					g.GesturePhase == gogui.GesturePhaseChanged && g.GestureDX < 0 {
					more(onScreen(e.Window, id, step, float32(vw)))
				}
			},
		})
	}
	top := gogui.View(gogui.Label(heading, head))
	content := []gogui.View{top, line}
	if g := extra.genres; g != nil {
		content[0] = gogui.Row(gogui.ContainerCfg{
			Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
			VAlign: gogui.VAlignMiddle, Content: []gogui.View{top, g.toggle},
		})
		if g.list != nil {
			content = []gogui.View{content[0], g.list, line}
		}
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		Content: content,
	})
}

func (a *App) card(
	w *gogui.Window,
	id string,
	it stremio.Preview,
	side float32,
	near bool,
) gogui.View {
	h := side * tall
	switch it.PosterShape {
	case "landscape":
		h = side * wide
	case "square":
		h = side
	}
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	quiet := widgets.Secondary()
	lines := []gogui.View{
		a.poster(posterIf(it.Poster, near), glyph(it.Type), side, h),
		gogui.Label(widgets.Ellipsize(w, it.Name, body, side), body),
	}
	if facts := joined(it.ReleaseInfo.String(), rating(it.Rating.String())); facts != "" {
		lines = append(lines, gogui.Label(widgets.Ellipsize(w, facts, quiet, side), quiet))
	}
	return a.o.UI.Toolkit.Pressable(gogui.Column, gogui.ContainerCfg{
		ID: id, Width: side, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall, Radius: gogui.RadiusMedium, Content: lines,
	}, func(e gogui.EventCtx) {
		a.show(it)
		e.Consume()
	})
}

func glyph(t string) string {
	if t == "series" {
		return "mdi:filmstrip-box-multiple"
	}
	return "mdi:movie-open"
}

func rating(r string) string {
	if r == "" || r == "0" {
		return ""
	}
	return "★ " + r
}

func (a *App) show(it stremio.Preview) {
	a.mu.Lock()
	a.item, a.season, a.video = it, -1, nil
	a.mu.Unlock()
	a.o.Shell.Push(a.title)
}

func (a *App) current() stremio.Preview {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.item
}

func (a *App) typing(text string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.typed = text
	if a.pause != nil {
		a.pause.Stop()
	}
	a.pause = time.AfterFunc(typePause, a.commit)
}

func (a *App) commit() {
	a.mu.Lock()
	if a.pause != nil {
		a.pause.Stop()
	}
	typed := strings.TrimSpace(a.typed)
	changed := a.query != typed
	a.query = typed
	a.mu.Unlock()
	if changed {
		a.redraw()
	}
}

func posterIf(url string, near bool) string {
	if near {
		return url
	}
	return ""
}
