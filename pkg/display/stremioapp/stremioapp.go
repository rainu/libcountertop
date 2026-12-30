package stremioapp

import (
	"log/slog"
	"sync"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/apps"
	"github.com/ygelfand/libcountertop/pkg/display/covers"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const (
	pictures    = 200
	spinnerPart = 7
	typePause   = 700 * time.Millisecond
)

type Options struct {
	UI      *widgets.UI
	Shell   *shell.Shell
	Stremio *stremio.Service
	Redraw  func()
}

const signWait = 6 * time.Minute

type Page struct {
	name    string
	signing func() bool
}

func (*Page) Covers() bool { return true }

func (p *Page) Timeout() time.Duration {
	if p.signing != nil && p.signing() {
		return signWait
	}
	return shell.AppTimeout
}

type App struct {
	o        Options
	home     *Page
	title    *Page
	sources  *Page
	pictures *covers.Covers

	mu        sync.Mutex
	typed     string
	query     string
	pause     *time.Timer
	item      stremio.Preview
	season    int
	video     *stremio.Video
	starting  string
	genres    map[string]string
	genreOpen string
}

func New(o Options) *App {
	a := &App{
		o:       o,
		home:    &Page{name: "home", signing: o.Stremio.Signing},
		title:   &Page{name: "title", signing: o.Stremio.Signing},
		sources: &Page{name: "streams", signing: o.Stremio.Signing},
		season:  -1,
	}
	a.pictures = covers.New(covers.Options{
		Prefix: "stremio",
		Shape:  covers.Wide,
		Get:    o.Stremio.Fetch,
		Redraw: a.redraw,
		Keep:   pictures,
	})
	o.Stremio.Asked.Listen(a.spoken)
	return a
}

func (a *App) App() apps.App {
	return apps.App{
		ID:   schema.AppStremio,
		Name: func() string { return say.T("stremio.app") },
		Icon: "mdi:movie-roll",
		Open: a.open,
	}
}

func (a *App) open() {
	a.o.Stremio.Open()
	a.o.Shell.Push(a.home)
}

func (a *App) Screen(v shell.View) *navigation.Screen {
	settings := func() { a.o.Shell.OpenSettings(a.Page()) }
	page := func(title string, build func(*gogui.Window) gogui.View) *navigation.Screen {
		return &navigation.Screen{
			Title: title, View: v, Build: a.gated(build), Fixed: true, Settings: settings,
		}
	}
	switch v {
	case a.home:
		return page(say.T("stremio.app"), a.homePage)
	case a.title:
		s := page(say.T("stremio.app"), a.titlePage)
		s.Head = func(w *gogui.Window) gogui.View { return a.heading(w, a.current().Name) }
		return s
	case a.sources:
		s := page(say.T("stremio.streams"), a.streamsPage)
		s.Head = func(w *gogui.Window) gogui.View { return a.heading(w, a.watching()) }
		return s
	}
	return nil
}

func (a *App) gated(build func(*gogui.Window) gogui.View) func(*gogui.Window) gogui.View {
	return func(w *gogui.Window) gogui.View {
		if a.o.Stremio.Signing() {
			return a.signing(w)
		}
		switch a.o.Stremio.Status() {
		case stremio.NoAddons:
			return a.noAddons()
		case stremio.Loading:
			return note(say.T("stremio.loading"))
		case stremio.Unreachable:
			return a.trouble(say.T("stremio.unreachable"))
		}
		return build(w)
	}
}

func (a *App) start(c stremio.Choice, m stremio.Meta, v *stremio.Video) {
	a.mu.Lock()
	a.starting = c.Stream.URL
	a.mu.Unlock()
	a.redraw()
	safe.Go("stremio play", func() {
		if err := a.o.Stremio.Play(c, m, v); err != nil {
			slog.Warn("stremio play", "video", stremio.Key(m, v), "err", fetch.Bare(err))
		}
		a.mu.Lock()
		a.starting = ""
		a.mu.Unlock()
		a.redraw()
	})
}

func (a *App) startingStream() string {
	a.mu.Lock()
	asked := a.starting
	a.mu.Unlock()
	if asked != "" {
		return asked
	}
	return a.o.Stremio.Player().Starting()
}

func (a *App) redraw() {
	if a.o.Redraw != nil {
		a.o.Redraw()
	}
}
