package widgets

import (
	"testing"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/interaction"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func shapeOf(l *gogui.Layout, id string) *gogui.Shape {
	if l.Shape != nil && l.Shape.ID == id {
		return l.Shape
	}
	for i := range l.Children {
		if s := shapeOf(&l.Children[i], id); s != nil {
			return s
		}
	}
	return nil
}

func TestRailStaysOnTheScreen(t *testing.T) {
	kit := Toolkit{
		Kit:       func() style.Kit { return style.ByName("standard").Kit },
		Pressable: interaction.New().Pressable,
	}
	const vw, vh = 800, 480
	for _, edge := range []schema.Edge{
		schema.EdgeLeft, schema.EdgeRight, schema.EdgeTop, schema.EdgeBottom,
	} {
		for _, n := range []int{1, 5, 12} {
			w := gogui.SimpleWindow("rail", vw, vh, &struct{}{}, func(*gogui.Window) {})
			entries := make([]RailEntry, n)
			for i := range entries {
				entries[i] = RailEntry{Label: "A", Open: func() {}}
			}
			layout := w.TestRender(func(w *gogui.Window) gogui.View {
				return kit.Rail(w, RailOptions{Entries: entries, Edge: edge})
			})
			s := shapeOf(layout, "rail")
			if s == nil {
				t.Fatalf("%s, %d entries: no rail", edge, n)
			}
			if s.X < 0 || s.Y < 0 || s.X+s.Width > vw || s.Y+s.Height > vh {
				t.Errorf("%s, %d entries: rail at %v,%v sized %vx%v leaves the screen",
					edge, n, s.X, s.Y, s.Width, s.Height)
			}
		}
	}
}
