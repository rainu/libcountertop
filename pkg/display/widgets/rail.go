package widgets

import (
	"fmt"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type RailEntry struct {
	Label, Glyph string
	SVG          string
	Open         func()
}
type RailOptions struct {
	Entries []RailEntry
	Edge    schema.Edge
	Close   func()
}

func RailDepth() float32 {
	return style.Reach()*1.5 + 2*gogui.PaddingSmall.Top + gogui.PaddingMedium.Top
}

func railCell(along float32, entries int) float32 {
	cell := style.Reach() * 1.5
	if entries == 0 {
		return cell
	}
	gaps := gogui.SpacingSmall.Or(0) * float32(entries-1)
	room := along - 2*(gogui.PaddingMedium.Top+gogui.PaddingSmall.Top) - gaps
	return min(cell, room/float32(entries))
}

// RailHint marks the edge a hidden rail swipes in from.
func RailHint(w *gogui.Window, edge schema.Edge) gogui.View {
	vw, vh := w.WindowSize()
	long, thick, inset := int(style.Reach()*1.5), max(int(style.Reach()*0.1), 3), 4
	at := ui.Rect{X: vw - thick - inset, Y: (vh - long) / 2, W: thick, H: long}
	switch edge {
	case schema.EdgeLeft:
		at.X = inset
	case schema.EdgeTop:
		at = ui.Rect{X: (vw - long) / 2, Y: inset, W: long, H: thick}
	case schema.EdgeBottom:
		at = ui.Rect{X: (vw - long) / 2, Y: vh - thick - inset, W: long, H: thick}
	}
	return Placed(at, gogui.Column(gogui.ContainerCfg{
		ID:      "rail-hint",
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		Radius:  gogui.RadiusPx(float32(thick) / 2),
		Color:   gogui.White.WithOpacity(0.55),
		Shadow:  &gogui.BoxShadow{Color: gogui.Black.WithOpacity(0.5), BlurRadius: 4},
	}))
}

func (kit *Toolkit) Rail(w *gogui.Window, options RailOptions) gogui.View {
	t := gogui.CurrentTheme()
	vw, vh := w.WindowSize()
	close := options.Close

	edge := options.Edge
	across := edge == schema.EdgeTop || edge == schema.EdgeBottom
	along := float32(vh)
	if across {
		along = float32(vw)
	}
	cell := railCell(along, len(options.Entries))
	mark := t.TextStyleIconLarge
	mark.Color = t.Cfg.TextStyleDef.Color
	mark.Size = cell * 0.6
	mark.Family = icons.Family
	var buttons []gogui.View
	for i, e := range options.Entries {
		open := e.Open
		cfg := gogui.ContainerCfg{
			ID:      fmt.Sprintf("rail-%d", i),
			Width:   cell,
			Height:  cell,
			Sizing:  gogui.FixedFixed,
			Padding: gogui.NoPadding,
			HAlign:  gogui.HAlignCenter,
			VAlign:  gogui.VAlignMiddle,
			Radius:  gogui.RadiusMedium,
		}
		st := t.Cfg.TextStyleDef
		if e.Glyph != "" {
			st = mark
		}
		kit.controls().Key(&cfg, &st, style.Rest)
		face := gogui.Label(e.Label, st)
		if e.Glyph != "" {
			face = gogui.Label(e.Glyph, st)
		}
		if e.SVG != "" {
			face = gogui.Svg(gogui.SvgCfg{
				ID: fmt.Sprintf("rail-svg-%d", i), SvgData: e.SVG, Width: st.Size, Height: st.Size,
				Color: st.Color,
			})
		}
		cfg.Content = []gogui.View{face}
		buttons = append(buttons, kit.Pressable(gogui.Row, cfg, func(gogui.EventCtx) {
			if close != nil {
				close()
			}
			open()
		}))
	}

	strip := kit.Panel(gogui.ContainerCfg{
		ID:      "rail",
		Padding: gogui.PaddingSmall,
		Spacing: gogui.SpacingSmall,
		Shadow:  &gogui.BoxShadow{Color: gogui.Black.WithOpacity(0.55), OffsetY: 6, BlurRadius: 24},
		OnClick: func(e gogui.EventCtx) { e.Consume() },
		Content: buttons,
	})
	bar := gogui.Column(strip)
	if across {
		bar = gogui.Row(strip)
	}

	cfg := gogui.ContainerCfg{
		ID:      "rail-away",
		Width:   float32(vw),
		Height:  float32(vh),
		Sizing:  gogui.FixedFixed,
		Padding: gogui.PaddingMedium,
		HAlign:  gogui.HAlignRight,
		VAlign:  gogui.VAlignMiddle,
		Content: []gogui.View{bar},
	}
	switch edge {
	case schema.EdgeLeft:
		cfg.HAlign = gogui.HAlignLeft
	case schema.EdgeTop:
		cfg.HAlign, cfg.VAlign = gogui.HAlignCenter, gogui.VAlignTop
	case schema.EdgeBottom:
		cfg.HAlign, cfg.VAlign = gogui.HAlignCenter, gogui.VAlignBottom
	}
	if close != nil {
		cfg.OnClick = func(e gogui.EventCtx) {
			e.Consume()
			close()
		}
	}
	return gogui.Column(cfg)
}
