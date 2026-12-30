package iptvapp

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const dropSettle = 400 * time.Millisecond

type Favorites struct {
	iptv *xtream.Service
	held widgets.Drag

	mu      sync.Mutex
	query   string
	from    int
	dy      float32
	pitch   float32
	dropped time.Time
}

func NewFavorites(s *xtream.Service) *Favorites { return &Favorites{iptv: s, from: -1} }

func (*Favorites) Covers() bool { return true }

func (*Favorites) Timeout() time.Duration { return shell.SettingsTimeout }

func (f *Favorites) searching() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.query
}

func (f *Favorites) setQuery(q string) {
	f.mu.Lock()
	f.query = q
	f.mu.Unlock()
}

func (a *App) favoritesScreen(f *Favorites) *navigation.Screen {
	return &navigation.Screen{
		Title: say.T("iptv.favorites"),
		View:  f,
		Build: func(*gogui.Window) gogui.View { return a.favoritesView(f) },
	}
}

func (a *App) favoritesView(f *Favorites) gogui.View {
	query := f.searching()
	searched := func(rows ...gogui.View) gogui.View {
		return a.o.UI.SearchList(widgets.SearchList{
			ID:          "iptv-favorites-search",
			Placeholder: say.T("iptv.find"),
			Query:       query,
			SetQuery:    f.setQuery,
		}, rows...)
	}
	offered, loaded, err := f.iptv.Offered()
	switch {
	case !loaded:
		return searched(textRow(a, "loading", say.T("home.loading")))
	case err != nil && len(offered) == 0:
		return searched(textRow(a, "failed", say.T("iptv.unreachable")))
	}
	starred := f.iptv.Favorites()
	listed := xtream.StarredFirst(offered, starred)
	if want := strings.ToLower(strings.TrimSpace(query)); want != "" {
		listed = matching(listed, want, func(c xtream.Channel) string { return c.Name })
	}
	if len(listed) == 0 {
		return searched(textRow(a, "none", say.T("iptv.nothing")))
	}
	more := max(len(listed)-xtream.FoundMost, 0)
	listed = listed[:len(listed)-more]
	row := func(c xtream.Channel) gogui.View {
		on := slices.Contains(starred, strconv.FormatInt(c.ID, 10))
		return a.o.UI.Row(fmt.Sprintf("channel-%d", c.ID), "favorites", menu.Row{
			Label: c.Name, Kind: menu.Toggle, On: on, Chosen: on,
		}, func(int) {
			if !f.settling() {
				report(f.iptv.SetFavorite(c.ID, !on))
			}
		}, false)
	}
	rows := make([]gogui.View, 0, len(listed)+1)
	ordered := 0
	if query == "" {
		ordered = min(len(xtream.FavoritesOf(offered, starred)), len(listed))
	}
	if ordered > 1 {
		rows = append(rows, f.arrangeable(listed[:ordered], row))
	} else {
		ordered = 0
	}
	for _, c := range listed[ordered:] {
		rows = append(rows, row(c))
	}
	if more > 0 {
		rows = append(rows, a.o.UI.Row("more", "favorites", menu.Row{
			Label: say.F("iptv.more", map[string]any{"N": more}), Dim: true,
		}, nil, false))
	}
	return searched(rows...)
}

func (f *Favorites) arrangeable(
	favorites []xtream.Channel,
	row func(xtream.Channel) gogui.View,
) gogui.View {
	shown := favorites
	if from, to := f.lifted(len(favorites)); from >= 0 {
		shown = movedTo(favorites, from, to)
	}
	views := make([]gogui.View, len(shown))
	for i, c := range shown {
		views[i] = row(c)
	}
	return gogui.Column(gogui.ContainerCfg{
		ID:      "iptv-favorites-order",
		Sizing:  gogui.FillFit,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingTight,
		Content: views,
		OnGesture: func(e gogui.EventCtx) {
			if e.Event.GestureType != gogui.GestureLongPress ||
				e.Event.GesturePhase != gogui.GesturePhaseBegan || !f.lift(e, favorites) {
				return
			}
			e.Consume()
			e.Window.InvalidateLayout()
		},
	})
}

func (f *Favorites) lift(e gogui.EventCtx, favorites []xtream.Channel) bool {
	s := e.Layout.Shape
	if s.Height <= 0 || len(favorites) == 0 {
		return false
	}
	pitch := s.Height / float32(len(favorites))
	y := e.Event.CentroidY
	from := int((y - s.Y) / pitch)
	if from < 0 || from >= len(favorites) {
		return false
	}
	f.mu.Lock()
	f.from, f.dy, f.pitch = from, 0, pitch
	f.mu.Unlock()
	f.held.Track(e.Window, func(m gogui.EventCtx) {
		f.mu.Lock()
		if f.from >= 0 {
			f.dy = m.Event.MouseY - y
		}
		f.mu.Unlock()
		m.Window.InvalidateLayout()
	}, func(*gogui.Window, float32) { f.drop(favorites) })
	return true
}

func (f *Favorites) lifted(n int) (from, to int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.from < 0 || f.from >= n || f.pitch <= 0 {
		return -1, -1
	}
	return f.from, min(max(f.from+int(math.Round(float64(f.dy/f.pitch))), 0), n-1)
}

func (f *Favorites) drop(favorites []xtream.Channel) {
	from, to := f.lifted(len(favorites))
	f.mu.Lock()
	f.from, f.dropped = -1, time.Now()
	f.mu.Unlock()
	if from < 0 || from == to {
		return
	}
	order := movedTo(favorites, from, to)
	ids := make([]int64, len(order))
	for i, c := range order {
		ids[i] = c.ID
	}
	report(f.iptv.ArrangeFavorites(ids))
}

func (f *Favorites) settling() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.from >= 0 || time.Since(f.dropped) < dropSettle
}

func movedTo[T any](list []T, from, to int) []T {
	out := slices.Clone(list)
	held := out[from]
	out = slices.Delete(out, from, from+1)
	return slices.Insert(out, to, held)
}
