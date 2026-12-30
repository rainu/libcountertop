package playerview

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/apps"
	"github.com/ygelfand/libcountertop/pkg/display/menu"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/castto"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type nearby struct {
	mu      sync.Mutex
	page    *shell.Page
	playing map[string]string
	looking bool
	joining string
	failed  string
}

func (pv *Renderer) CastApp() apps.App {
	return apps.App{
		ID:   schema.AppCast,
		Name: func() string { return say.T("player.cast") },
		Icon: castGlyph,
		Open: func() {
			if pv.remote() {
				pv.options.Player.Open()
				return
			}
			pv.options.Shell.Push(pv.castPage())
		},
	}
}

func (pv *Renderer) castPage() *shell.Page {
	n := &pv.nearby
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.page == nil {
		n.page = &shell.Page{
			Title:  say.T("player.cast"),
			OnOpen: pv.lookNearby,
			Build:  pv.nearbyRows,
		}
	}
	return n.page
}

func (pv *Renderer) lookNearby() {
	if pv.options.Caster == nil {
		return
	}
	n := &pv.nearby
	n.mu.Lock()
	if n.looking {
		n.mu.Unlock()
		return
	}
	n.playing, n.looking, n.joining, n.failed = map[string]string{}, true, "", ""
	n.mu.Unlock()
	pv.options.Shell.Redraw()
	safe.Go("cast look", func() {
		ctx := context.Background()
		pv.options.Caster.Look(ctx)
		var wg sync.WaitGroup
		for _, t := range pv.options.Caster.Targets() {
			if !t.Busy {
				continue
			}
			wg.Go(func() {
				st, ok := pv.options.Caster.Playing(ctx, t)
				if !ok {
					return
				}
				n.mu.Lock()
				n.playing[t.ID] = st.Media.Title()
				n.mu.Unlock()
				pv.options.Shell.Redraw()
			})
		}
		wg.Wait()
		n.mu.Lock()
		n.looking = false
		n.mu.Unlock()
		pv.options.Shell.Redraw()
	})
}

func (pv *Renderer) nearbyRows() ([]menu.Row, []func(int)) {
	if pv.options.Caster == nil {
		return nil, nil
	}
	n := &pv.nearby
	n.mu.Lock()
	playing := make(map[string]string, len(n.playing))
	for id, title := range n.playing {
		playing[id] = title
	}
	looking, joining, failed := n.looking, n.joining, n.failed
	n.mu.Unlock()

	current, casting := pv.options.Caster.Current()
	found := slices.DeleteFunc(pv.options.Caster.Targets(), func(t castto.Target) bool {
		_, ok := playing[t.ID]
		return !ok && (!casting || t.ID != current.ID)
	})
	if casting {
		found = connectedFirst(found, current.ID)
	}
	if len(found) == 0 {
		label := say.T("player.cast_idle")
		row := menu.Row{Label: label, Kind: menu.Plain, Dim: true}
		if looking {
			row.Picture = widgets.SpinnerGlyph(gogui.CurrentTheme().TextStyleIconMedium.Size)
			row.Label = ""
		}
		return []menu.Row{row}, []func(int){nil}
	}
	rows := make([]menu.Row, 0, len(found))
	taps := make([]func(int), 0, len(found))
	for _, t := range found {
		row := menu.Row{Glyph: targetGlyph(t), Label: t.Name, Hint: playing[t.ID], Kind: menu.Plain}
		switch t.ID {
		case joining:
			row.Picture = widgets.SpinnerGlyph(gogui.CurrentTheme().TextStyleIconMedium.Size)
		case failed:
			row.Hint = say.T("player.cast_failed")
		}
		rows = append(rows, row)
		taps = append(taps, func(int) { pv.joinNearby(t) })
	}
	return rows, taps
}

func (pv *Renderer) joinNearby(t castto.Target) {
	n := &pv.nearby
	n.mu.Lock()
	if n.joining != "" {
		n.mu.Unlock()
		return
	}
	n.joining, n.failed = t.ID, ""
	n.mu.Unlock()
	pv.options.Shell.Redraw()
	safe.Go("cast join", func() {
		err := pv.options.Caster.Join(context.Background(), t)
		n.mu.Lock()
		n.joining = ""
		if err != nil {
			n.failed = t.ID
		}
		n.mu.Unlock()
		if err != nil {
			slog.Warn("joining a cast failed", "to", t.Name, "err", err)
			pv.options.Shell.Redraw()
			return
		}
		pv.options.Player.Open()
	})
}
