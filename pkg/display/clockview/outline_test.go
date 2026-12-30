package clockview

import (
	"testing"

	"github.com/go-gui-org/go-glyph"
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
)

func TestOnlyTextWithoutABackingIsOutlined(t *testing.T) {
	ink := theme.Theme{
		Background: theme.Color{R: 1, G: 2, B: 3},
		Text:       theme.Color{R: 250, G: 250, B: 250},
	}
	bare := Reading{}.lettering(glyph.TypefaceBold, 40, ink.Text, ink)
	if bare.StrokeWidth != outline || bare.StrokeColor != widgets.Color(ink.Background) {
		t.Errorf("outline %v in %v, want %v in the background color",
			bare.StrokeWidth, bare.StrokeColor, outline)
	}
	backed := Reading{Behind: func(*gogui.ContainerCfg) {}}
	if st := backed.lettering(glyph.TypefaceBold, 40, ink.Text, ink); st.StrokeWidth != 0 {
		t.Errorf("text on a backing has an outline of %v", st.StrokeWidth)
	}
	if st := Lettering(glyph.TypefaceBold, 40, ink.Text); st.StrokeWidth != 0 {
		t.Errorf("text outside the clock and weather has an outline of %v", st.StrokeWidth)
	}
}
