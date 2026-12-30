package screens

import (
	"testing"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/shell"
)

func TestAPageOpensAtItsTopAndGoingBackReturnsToTheSamePlace(t *testing.T) {
	sh := shell.New()
	a := &App{o: Options{Shell: sh}}
	list, system := &Screen{View: &view{covers: true}}, &Screen{View: &view{covers: true}}
	tall := float32(3000)
	w := gogui.SimpleWindow("scroll", 800, 480, &struct{}{}, func(*gogui.Window) {})
	w.TestRender(func(*gogui.Window) gogui.View {
		return gogui.Column(gogui.ContainerCfg{
			ID: pageID, Sizing: gogui.FillFill, Scrollable: true,
			Content: []gogui.View{gogui.Column(gogui.ContainerCfg{
				Width: 100, Height: tall, Sizing: gogui.FixedFixed,
			})},
		})
	})

	sh.Push(list.View)
	w.ScrollVerticalTo(pageID, -900)
	sh.Push(system.View)
	a.rescroll(w, list, system)
	if at := w.ScrollVerticalOffset(pageID); at != 0 {
		t.Fatalf("the opened page starts at %v, want its top", at)
	}

	tall = 600
	w.TestRender(nil)
	w.ScrollVerticalTo(pageID, -50)
	sh.Remove(system.View)
	a.rescroll(w, system, list)
	tall = 3000
	w.TestRender(nil)
	w.FrameFn()
	if at := w.ScrollVerticalOffset(pageID); at != -900 {
		t.Errorf("going back shows the list at %v, want -900", at)
	}
	if _, kept := a.moves.places[system.View]; kept {
		t.Error("a closed page's place was kept")
	}
}
