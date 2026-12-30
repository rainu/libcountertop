package stremioapp

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) titlePage(w *gogui.Window) gogui.View {
	it := a.current()
	m, loaded, err := a.o.Stremio.Meta(it)
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	quiet := widgets.Secondary()
	about := []gogui.View{}
	if facts := joined(m.ReleaseInfo.String(), m.Runtime, rating(m.Rating.String()),
		strings.Join(m.Genres, ", ")); facts != "" {
		about = append(about, wrap(facts, quiet))
	}
	if m.Description != "" {
		about = append(about, wrap(m.Description, body))
	}
	series := m.Type == "series" || len(m.Videos) > 0
	if !series {
		player := a.o.Stremio.Player()
		if at := player.Resume(stremio.Key(m, nil)); at > 0 {
			about = append(about, gogui.Row(gogui.ContainerCfg{
				Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
				Content: []gogui.View{
					a.chip("stremio-resume", "mdi:play",
						say.F("stremio.resume", map[string]any{"At": clock(at)}), true,
						func() { a.pick(nil) }),
					a.chip("stremio-fromstart", "mdi:restart", say.T("stremio.fromstart"), false,
						func() {
							player.Forget(stremio.Key(m, nil))
							a.pick(nil)
						}),
				},
			}))
		} else {
			about = append(about, a.chip("stremio-play", "mdi:play", say.T("stremio.play"), true,
				func() { a.pick(nil) }))
		}
	}
	views := []gogui.View{a.top(w, m.Poster, glyph(m.Type), about)}
	if series {
		switch {
		case !loaded:
			views = append(views,
				widgets.Spinner(int(widgets.PageWidth(w)), int(style.Reach()*2)))
		case err != nil:
			views = append(views, a.failed())
		case len(m.Videos) == 0:
			views = append(views, note(say.T("stremio.noepisodes")))
		default:
			seasons := m.Seasons()
			season := a.chosenSeason(seasons)
			if len(seasons) > 1 {
				views = append(views, a.seasons(seasons, season))
			}
			for _, v := range m.Episodes(season) {
				views = append(views, a.episode(w, m, v))
			}
		}
	}
	return a.spinning(w, a.scroll("stremio-title-"+it.ID, views, nil))
}

func (a *App) chosenSeason(seasons []int) int {
	a.mu.Lock()
	want := a.season
	a.mu.Unlock()
	for _, s := range seasons {
		if s == want {
			return s
		}
	}
	return seasons[0]
}

func (a *App) seasons(seasons []int, chosen int) gogui.View {
	chips := make([]gogui.View, 0, len(seasons))
	for _, n := range seasons {
		label := say.F("stremio.season", map[string]any{"N": n})
		if n == 0 {
			label = say.T("stremio.specials")
		}
		chips = append(chips, a.chip("stremio-season-"+strconv.Itoa(n), "", label, n == chosen,
			func() {
				a.mu.Lock()
				a.season = n
				a.mu.Unlock()
				a.redraw()
			}))
	}
	return gogui.Wrap(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
		Content: chips,
	})
}

func (a *App) episode(w *gogui.Window, m stremio.Meta, v stremio.Video) gogui.View {
	reach := style.Reach()
	picture := reach * 3.2
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	quiet := widgets.Secondary()
	room := widgets.PageWidth(w) - picture - reach*1.2
	name := v.Label()
	switch {
	case name == "":
		name = say.F("stremio.episode", map[string]any{"N": int(v.Episode)})
	case v.Episode > 0:
		name = strconv.Itoa(int(v.Episode)) + ". " + name
	}
	lines := []gogui.View{gogui.Label(widgets.Ellipsize(w, name, body, room), body)}
	if aired := day(v.Released); aired != "" {
		lines = append(lines, gogui.Label(aired, quiet))
	}
	if at := a.o.Stremio.Player().Resume(stremio.Key(m, &v)); at > 0 {
		lines = append(
			lines,
			gogui.Label(say.F("stremio.watched", map[string]any{"At": clock(at)}), quiet),
		)
	}
	if v.Overview != "" {
		lines = append(lines, gogui.Label(widgets.Ellipsize(w, v.Overview, quiet, room), quiet))
	}
	return a.o.UI.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
		ID: "stremio-episode-" + v.ID, Sizing: gogui.FillFit, Padding: gogui.PaddingSmall,
		Spacing: gogui.SpacingMedium, VAlign: gogui.VAlignMiddle, Radius: gogui.RadiusMedium,
		Content: []gogui.View{
			a.poster(firstOf(v.Thumbnail, m.Background, m.Poster), "mdi:play", picture,
				picture*wide),
			gogui.Column(gogui.ContainerCfg{
				Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
				Content: lines,
			}),
		},
	}, func(ev gogui.EventCtx) {
		a.pick(&v)
		ev.Consume()
	})
}

func (a *App) top(w *gogui.Window, picture, glyph string, about []gogui.View) gogui.View {
	width := widgets.PageWidth(w)
	vw, vh := w.WindowSize()
	side := width * 0.28
	shape := gogui.Row
	if vw < vh {
		side, shape = width*0.45, gogui.Column
	}
	info := gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
		Content: about,
	})
	return shape(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingLarge,
		Content: []gogui.View{a.poster(picture, glyph, side, side*tall), info},
	})
}

func day(released string) string {
	if len(released) >= 10 && released[4] == '-' {
		return released[:10]
	}
	return ""
}

func joined(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

func firstOf(options ...string) string {
	for _, o := range options {
		if o != "" {
			return o
		}
	}
	return ""
}

func clock(d time.Duration) string {
	sec := int(d / time.Second)
	h, m, s := sec/3600, sec/60%60, sec%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}
