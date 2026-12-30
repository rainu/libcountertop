package iptvapp

import (
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type Picks struct {
	iptv *xtream.Service

	mu    sync.Mutex
	query string
	open  map[string]bool
}

func NewPicks(s *xtream.Service) *Picks { return &Picks{iptv: s, open: map[string]bool{}} }

func (*Picks) Covers() bool { return true }

func (*Picks) Timeout() time.Duration { return shell.SettingsTimeout }

func (p *Picks) state() (string, map[string]bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.query, p.open
}

func (p *Picks) setQuery(q string) {
	p.mu.Lock()
	p.query = q
	p.mu.Unlock()
}

func (p *Picks) expand(path string) {
	p.mu.Lock()
	open := maps.Clone(p.open)
	open[path] = !open[path]
	p.open = open
	p.mu.Unlock()
}

func (a *App) picksScreen(p *Picks) *navigation.Screen {
	return &navigation.Screen{
		Title: say.T("iptv.picks.live"),
		View:  p,
		Build: func(*gogui.Window) gogui.View { return a.picksView(p) },
	}
}

func (a *App) picksView(p *Picks) gogui.View {
	query, open := p.state()
	searched := func(rows ...gogui.View) gogui.View {
		return a.o.UI.SearchList(widgets.SearchList{
			ID:          "iptv-picks-search",
			Placeholder: say.T("iptv.picks.find"),
			Query:       query,
			SetQuery:    p.setQuery,
		}, rows...)
	}
	root, loaded, err := p.iptv.Tree()
	switch {
	case !loaded:
		return searched(textRow(a, "loading", say.T("home.loading")))
	case err != nil && len(root.Children) == 0:
		return searched(textRow(a, "failed", say.T("iptv.unreachable")))
	}
	pick := p.iptv.Pick()
	st, _, _ := root.State(pick)
	views := []gogui.View{a.o.UI.Row("all", "picks", menu.Row{
		Label: say.T("iptv.picks.all"), Kind: menu.Toggle, On: st == xtream.AllOn,
		Chosen: st != xtream.AllOff,
	}, func(int) { report(p.iptv.Flip("", st != xtream.AllOn)) }, false)}
	shown := root.Matching(query)
	if shown == nil {
		return searched(append(views, textRow(a, "none", say.T("iptv.nothing")))...)
	}
	draw := &treeDraw{a: a, p: p, pick: pick, open: open, searching: query != ""}
	for _, c := range shown.Children {
		views = draw.node(views, c, 0)
	}
	return searched(views...)
}

func textRow(a *App, id, text string) gogui.View {
	return a.o.UI.Row(id, "picks", menu.Row{Label: text}, nil, false)
}

type treeDraw struct {
	a         *App
	p         *Picks
	pick      schema.IPTVPick
	open      map[string]bool
	searching bool
	n         int
}

func (d *treeDraw) node(views []gogui.View, n *xtream.Node, depth int) []gogui.View {
	d.n++
	id := fmt.Sprintf("node-%d", d.n)
	st, on, of := n.State(d.pick)
	flip := func() { report(d.p.iptv.Flip(n.Path, st != xtream.AllOn)) }
	if n.Leaf() {
		row := d.a.o.UI.Row(id, "picks", menu.Row{
			Label: n.Label, Kind: menu.Toggle, On: st == xtream.AllOn, Chosen: st == xtream.AllOn,
		}, func(int) { flip() }, false)
		return append(views, widgets.Indented(row, depth))
	}
	state := style.Rest
	switch st {
	case xtream.AllOn:
		state = style.Chosen
	case xtream.SomeOn:
		state = style.Partial
	}
	expanded := d.open[n.Path] || d.searching
	views = append(views, widgets.Indented(d.a.o.UI.PickSection(widgets.PickSection{
		ID:     id,
		Name:   n.Label,
		Count:  say.F("iptv.picks.count", map[string]any{"N": on, "Of": of}),
		Open:   expanded,
		Expand: func() { d.p.expand(n.Path) },
		Switch: true,
		On:     st == xtream.AllOn,
		Toggle: flip,
		State:  state,
	}), depth))
	if !expanded {
		return views
	}
	for _, c := range n.Children {
		views = d.node(views, c, depth+1)
	}
	return views
}

func report(err error) {
	if err != nil {
		slog.Error("saving the IPTV picks failed", "err", err)
	}
}
