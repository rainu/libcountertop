package widgets

import (
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
)

type PickSection struct {
	ID     string
	Name   string
	Count  string
	Open   bool
	Expand func()
	Switch bool
	On     bool
	Toggle func()
	State  style.State
}

func (u *UI) PickSection(s PickSection) gogui.View {
	t := gogui.CurrentTheme().Cfg
	glyph := gogui.IconArrowRight
	if s.Open {
		glyph = gogui.IconArrowDown
	}
	arrow := gogui.CurrentTheme().TextStyleIconMedium
	arrow.Color = t.ColorTextSecondary
	opener := u.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
		ID:      s.ID + "-open",
		Sizing:  gogui.FillFit,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingMedium,
		Content: []gogui.View{
			gogui.Label(glyph, arrow),
			gogui.Column(gogui.ContainerCfg{
				Sizing:  gogui.FillFit,
				Padding: gogui.NoPadding,
				Content: []gogui.View{
					gogui.Label(s.Name, gogui.TextStyle{}),
					gogui.Label(s.Count, Secondary()),
				},
			}),
		},
	}, func(e gogui.EventCtx) {
		s.Expand()
		e.Window.InvalidateLayout()
	})

	content := []gogui.View{opener}
	if s.Switch {
		content = append(content, u.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
			ID:      s.ID + "-switch",
			Padding: gogui.NoPadding,
			VAlign:  gogui.VAlignMiddle,
			Content: []gogui.View{u.Toolkit.Kit().Toggle(s.ID+"-sw", s.On)},
		}, func(e gogui.EventCtx) {
			s.Toggle()
			e.Window.InvalidateLayout()
		}))
	}
	cfg := gogui.ContainerCfg{
		ID:      s.ID,
		Sizing:  gogui.FillFit,
		VAlign:  gogui.VAlignMiddle,
		Padding: gogui.PaddingMedium,
		Spacing: gogui.SpacingMedium,
		Radius:  gogui.RadiusMedium,
		Content: content,
	}
	u.Toolkit.ListRow(&cfg, s.State)
	return gogui.Row(cfg)
}

func Indented(v gogui.View, depth int) gogui.View {
	return gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FillFit,
		Padding: gogui.NewPadding(0, 0, 0, style.Reach()*float32(depth)),
		Content: []gogui.View{v},
	})
}
