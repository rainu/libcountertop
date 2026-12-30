package stremioapp

import (
	gogui "github.com/go-gui-org/go-gui/gui"
)

const spare = 2

type span struct{ from, to int }

func (s span) has(i int) bool { return i >= s.from && i < s.to }

func onScreen(w *gogui.Window, id string, step, room float32) span {
	var at float32
	if ids := w.ResolveID(id); len(ids) > 0 {
		at = scrolled(w, ids[0], vertical(id))
	}
	return around(at, step, room)
}

func around(at, step, room float32) span {
	if step <= 0 {
		return span{0, 1 << 30}
	}
	from := int(at/step) - spare
	to := int((at+room)/step) + 1 + spare
	return span{max(from, 0), to}
}

func watchScroll(id string, step, room float32, drawn span, then func(span)) func(gogui.EventCtx) {
	return func(e gogui.EventCtx) {
		now := onScreen(e.Window, id, step, room)
		if now != drawn {
			e.Window.InvalidateLayout()
		}
		if then != nil {
			then(now)
		}
	}
}

func vertical(id string) bool { return id == homeScroll || id == foundScroll }

func scrolled(w *gogui.Window, id string, down bool) float32 {
	if down {
		return -w.ScrollVerticalOffset(id)
	}
	return -w.ScrollHorizontalOffset(id)
}
