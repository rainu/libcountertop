package weatherview

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/display/dashboard"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestWeatherIsLevelWithTheClockButKeepsItsSide(t *testing.T) {
	sides := []schema.Align{schema.AlignLeft, schema.AlignCenter, schema.AlignRight}
	for _, panel := range [][2]int{{800, 480}, {1280, 800}, {800, 1280}} {
		vw, vh := panel[0], panel[1]
		for _, at := range []schema.Position{
			schema.PositionTop, schema.PositionCenter, schema.PositionBottom,
		} {
			for _, size := range schema.Sizes() {
				for _, clockSide := range sides {
					clock := dashboard.Place(at, clockSide, size, vw, vh)
					for _, weather := range sides {
						row, ok := Beside(clock, weather, vw)
						if ok != (weather != clockSide) {
							t.Errorf("%dx%d %s clock %s, weather %s: lined up %v",
								vw, vh, size, clockSide, weather, ok)
						}
						if row != (ui.Rect{Y: clock.Y, W: vw, H: clock.H}) {
							t.Errorf("row %+v for the clock's %+v", row, clock)
						}
					}
				}
			}
		}
	}
}

func TestWeatherWithoutAClockIsNotLinedUp(t *testing.T) {
	if _, ok := Beside(ui.Rect{}, schema.AlignRight, 800); ok {
		t.Error("lined up with a clock that is not shown")
	}
}
