package playerview

import (
	"reflect"
	"sync"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
)

const (
	channelsGlyph = "mdi:television-guide"
	channelsWide  = 0.4
	channelsTall  = 0.5
)

type Channels interface {
	Carries(t any) bool
	Opened()
	Lineup(w *gogui.Window, width float32, t any, done func()) gogui.View
}

type guiding struct {
	mu     sync.Mutex
	opened any
}

func same(a, b any) bool {
	if a == nil || b == nil || reflect.TypeOf(a) != reflect.TypeOf(b) {
		return false
	}
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	return va.Comparable() && vb.Comparable() && va.Equal(vb)
}

func (pv *Renderer) popups(w *gogui.Window, t any) []gogui.View {
	var out []gogui.View
	if v := pv.castPicker(w, t); v != nil {
		out = append(out, v)
	}
	if v := pv.channelGuide(w, t); v != nil {
		out = append(out, v)
	}
	return out
}

func (pv *Renderer) carried(t any) bool {
	return pv.options.Channels != nil && pv.options.Channels.Carries(t)
}

func (pv *Renderer) corners(t any, vw int, level float32) []gogui.View {
	var out []gogui.View
	slot := 0
	if corner, ok := pv.castCorner(t, vw, level); ok {
		out = append(out, corner)
		slot++
	}
	if pv.carried(t) {
		out = append(out, widgets.IconCornerAt(
			pv.options.UI.Presses.Pressable, "channels", channelsGlyph, vw, slot,
			widgets.CornerFloating, level, func() { pv.openChannels(t) },
		))
	}
	return out
}

func (pv *Renderer) openChannels(t any) {
	pv.options.Channels.Opened()
	g := &pv.guide
	g.mu.Lock()
	g.opened = t
	g.mu.Unlock()
	pv.options.Shell.Redraw()
}

func (pv *Renderer) closeChannels() {
	g := &pv.guide
	g.mu.Lock()
	g.opened = nil
	g.mu.Unlock()
	pv.options.Shell.Redraw()
}

func (pv *Renderer) channelGuide(w *gogui.Window, t any) gogui.View {
	g := &pv.guide
	g.mu.Lock()
	opened := g.opened
	if opened != nil && (!same(opened, t) || !pv.carried(t)) {
		g.opened, opened = nil, nil
	}
	g.mu.Unlock()
	if opened == nil {
		return nil
	}
	vw, vh := w.WindowSize()
	at := ui.Rect{X: vw - int(float32(vw)*channelsWide), W: int(float32(vw) * channelsWide), H: vh}
	if vh > vw {
		at = ui.Rect{
			Y: vh - int(float32(vh)*channelsTall),
			W: vw,
			H: int(float32(vh) * channelsTall),
		}
	}
	pad := gogui.CurrentTheme().Cfg.PaddingMedium
	inside := float32(at.W) - pad.Left - pad.Right
	panel := gogui.Column(gogui.ContainerCfg{
		ID:      "channels-panel",
		Sizing:  gogui.FillFill,
		Padding: pad,
		Color:   gogui.CurrentTheme().Cfg.ColorBackground,
		Content: []gogui.View{
			pv.options.Channels.Lineup(w, inside, t, pv.closeChannels),
		},
		OnClick: func(e gogui.EventCtx) { e.Consume() },
	})
	return widgets.Placed(ui.Rect{W: vw, H: vh}, gogui.Column(gogui.ContainerCfg{
		ID:      "channels",
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		OnClick: func(e gogui.EventCtx) {
			pv.closeChannels()
			e.Consume()
		},
		Content: []gogui.View{widgets.Placed(at, panel)},
	}))
}
