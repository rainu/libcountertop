package stremioapp

import (
	"strconv"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/say"
)

type chips struct {
	toggle gogui.View
	list   gogui.View
}

func (a *App) genre(r stremio.Row) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.genres[r.Key()]
}

func (a *App) setGenre(r stremio.Row, g string) {
	a.mu.Lock()
	if a.genres == nil {
		a.genres = map[string]string{}
	}
	if g == "" {
		delete(a.genres, r.Key())
	} else {
		a.genres[r.Key()] = g
	}
	a.genreOpen = ""
	a.mu.Unlock()
	a.redraw()
}

func (a *App) genreChips(id string, r stremio.Row) *chips {
	options := r.Genres()
	if len(options) == 0 {
		return nil
	}
	all := r
	all.Genre = ""
	a.mu.Lock()
	open := a.genreOpen == all.Key()
	a.mu.Unlock()
	label := say.T("stremio.genre.all")
	if r.Genre != "" {
		label = r.Genre
	}
	c := &chips{toggle: a.chip(id+"-genre", "mdi:filter-variant", label, r.Genre != "", func() {
		a.mu.Lock()
		if a.genreOpen == all.Key() {
			a.genreOpen = ""
		} else {
			a.genreOpen = all.Key()
		}
		a.mu.Unlock()
		a.redraw()
	})}
	if !open {
		return c
	}
	views := []gogui.View{a.chip(id+"-genre-all", "", say.T("stremio.genre.all"), r.Genre == "",
		func() { a.setGenre(all, "") })}
	for i, g := range options {
		views = append(views, a.chip(id+"-genre-"+strconv.Itoa(i), "", g, g == r.Genre,
			func() { a.setGenre(all, g) }))
	}
	c.list = gogui.Wrap(gogui.ContainerCfg{
		Sizing: gogui.FillFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		Content: views,
	})
	return c
}
