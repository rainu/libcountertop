package playerview

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/castto"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	castGlyph = "mdi:cast"
	castWidth = 8
)

type Caster interface {
	Look(ctx context.Context)
	Targets() []castto.Target
	Current() (castto.Target, bool)
	Cast(ctx context.Context, t castto.Target, h castto.Handoff) error
	Playing(ctx context.Context, t castto.Target) (cast.MediaStatus, bool)
	Join(ctx context.Context, t castto.Target) error
}

type castable interface {
	Cast() (castto.Handoff, bool)
}

type casting struct {
	mu      sync.Mutex
	from    castable
	shown   []castto.Target
	sending string
	failed  string
}

func (pv *Renderer) castable(t any) (castable, bool) {
	if pv.options.Caster == nil {
		return nil, false
	}
	c, ok := t.(castable)
	if !ok {
		return nil, false
	}
	_, ok = c.Cast()
	return c, ok
}

func (pv *Renderer) castCorner(t any, vw int, level float32) (gogui.View, bool) {
	from, ok := pv.castable(t)
	if !ok {
		return nil, false
	}
	return widgets.IconCorner(
		pv.options.UI.Presses.Pressable, "cast", castGlyph, vw, widgets.CornerFloating, level,
		func() { pv.openCast(from) },
	), true
}

func (pv *Renderer) remote() bool {
	_, ok := pv.options.Player.Transport().(*castto.Remote)
	return ok
}

func (pv *Renderer) openCast(from castable) {
	c := &pv.casting
	c.mu.Lock()
	c.from, c.shown, c.sending, c.failed = from, nil, "", ""
	c.mu.Unlock()
	pv.options.Shell.Redraw()
	safe.Go("cast look", func() {
		pv.options.Caster.Look(context.Background())
		pv.options.Shell.Redraw()
	})
}

func (pv *Renderer) closeCast() {
	c := &pv.casting
	c.mu.Lock()
	c.from = nil
	c.mu.Unlock()
	pv.options.Shell.Redraw()
}

func (pv *Renderer) castTo(t castto.Target) {
	c := &pv.casting
	c.mu.Lock()
	from := c.from
	current, casting := pv.options.Caster.Current()
	if from == nil || c.sending != "" || casting && current.ID == t.ID {
		c.mu.Unlock()
		return
	}
	h, ok := from.Cast()
	if !ok {
		c.mu.Unlock()
		return
	}
	h.Shown = pv.options.Player.Open
	c.sending, c.failed = t.ID, ""
	c.mu.Unlock()
	pv.options.Shell.Redraw()
	safe.Go("cast to", func() {
		err := pv.options.Caster.Cast(context.Background(), t, h)
		c.mu.Lock()
		c.sending = ""
		if err != nil {
			c.failed = t.ID
		} else {
			c.from = nil
		}
		c.mu.Unlock()
		if err != nil {
			slog.Warn("casting failed", "to", t.Name, "err", err)
		}
		pv.options.Shell.Redraw()
	})
}

func (pv *Renderer) castPicker(w *gogui.Window, source any) gogui.View {
	c := &pv.casting
	c.mu.Lock()
	from := c.from
	if from != nil && !same(from, source) {
		c.from, from = nil, nil
	}
	c.mu.Unlock()
	if from == nil {
		return nil
	}
	h, ok := from.Cast()
	if !ok {
		pv.closeCast()
		return nil
	}
	found := pv.options.Caster.Targets()
	if h.Pictured {
		found = slices.DeleteFunc(found, func(t castto.Target) bool { return !t.ShowsVideo() })
	}
	current, casting := pv.options.Caster.Current()
	c.mu.Lock()
	c.shown = castto.Merge(c.shown, found)
	shown, sending, failed := slices.Clone(c.shown), c.sending, c.failed
	c.mu.Unlock()
	if casting {
		shown = connectedFirst(shown, current.ID)
	}

	vw, vh := w.WindowSize()
	pad := int(gogui.PadLarge)
	width := min(int(reach()*castWidth), vw-2*pad)
	t := gogui.CurrentTheme()
	inside := t.Cfg.PaddingSmall
	text := t.TextStyleDef
	glyph := t.TextStyleIconMedium
	glyph.Family, glyph.Size = icons.Family, text.Size*1.2
	glyph.Color = t.Cfg.ColorTextSecondary
	name := float32(width) - inside.Left - inside.Right - 2*(glyph.Size+t.Cfg.SpacingSmall)

	var rows []gogui.View
	if len(shown) == 0 {
		rows = append(rows, gogui.Label(say.T("player.cast_none"), widgets.Secondary()))
	}
	for i, target := range shown {
		mark := gogui.View(gogui.Column(gogui.ContainerCfg{
			Width: glyph.Size, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
		}))
		switch {
		case target.ID == sending:
			mark = widgets.SpinnerGlyph(glyph.Size)
		case target.ID == failed:
			lit := glyph
			lit.Color = widgets.Color(pv.options.UI.Palette().Danger)
			mark = gogui.Label(icons.Glyph(icons.Named("mdi:alert-circle")), lit)
		case casting && current.ID == target.ID:
			lit := glyph
			lit.Color = t.Cfg.ColorAccent
			mark = gogui.Label(icons.Glyph(icons.Named("mdi:check")), lit)
		}
		rows = append(rows, pv.options.UI.Presses.Pressable(gogui.Row, gogui.ContainerCfg{
			ID:      fmt.Sprintf("cast-%d", i),
			Height:  reach(),
			Sizing:  gogui.FillFixed,
			Padding: gogui.NewPadding(0, inside.Right, 0, inside.Left),
			Spacing: gogui.SpacingSmall,
			Radius:  gogui.RadiusMedium,
			VAlign:  gogui.VAlignMiddle,
			Content: []gogui.View{
				gogui.Label(icons.Glyph(icons.Named(targetGlyph(target))), glyph),
				gogui.Label(widgets.Ellipsize(w, target.Name, text, name), text),
				stretch(),
				mark,
			},
		}, func(gogui.EventCtx) { pv.castTo(target) }))
	}
	top := pad + widgets.CornerSide() + pad/2
	list := gogui.Column(gogui.ContainerCfg{
		ID:         "cast-list",
		Sizing:     gogui.FillFit,
		MaxHeight:  float32(vh-top-pad) - 2*inside.Top - inside.Bottom - reach(),
		Padding:    gogui.NoPadding,
		Scrollable: true,
		ScrollMode: gogui.ScrollVerticalOnly,
		OnGesture:  pv.options.UI.HoldStill,
		Content:    rows,
	})
	card := gogui.Column(pv.kit.Panel(gogui.ContainerCfg{
		Width:   float32(width),
		Sizing:  gogui.FixedFit,
		Padding: inside,
		Spacing: gogui.SpacingSmall,
		Content: []gogui.View{gogui.Label(say.T("player.cast_to"), widgets.Secondary()), list},
		OnClick: func(e gogui.EventCtx) { e.Consume() },
	}))
	return widgets.Placed(ui.Rect{W: vw, H: vh}, gogui.Column(gogui.ContainerCfg{
		ID:      "cast-picker",
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		OnClick: func(e gogui.EventCtx) {
			pv.closeCast()
			e.Consume()
		},
		Content: []gogui.View{
			widgets.Placed(ui.Rect{X: vw - pad - width, Y: top, W: width, H: vh - top - pad}, card),
		},
	}))
}

func connectedFirst(targets []castto.Target, id string) []castto.Target {
	i := slices.IndexFunc(targets, func(t castto.Target) bool { return t.ID == id })
	if i <= 0 {
		return targets
	}
	t := targets[i]
	return append([]castto.Target{t}, slices.Delete(targets, i, i+1)...)
}

func targetGlyph(t castto.Target) string {
	if t.ShowsVideo() {
		return "mdi:television"
	}
	return "mdi:speaker"
}
