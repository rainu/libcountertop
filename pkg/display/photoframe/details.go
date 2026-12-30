package photoframe

import (
	"strings"

	"github.com/go-gui-org/go-glyph"
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/clockview"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/photos"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const (
	detailSize = 0.5
	detailLine = 1.4
	detailEdge = 0.5
	between    = " · "
)

func details(p photos.Picture) []string {
	var out []string
	if p.Place != "" {
		out = append(out, p.Place)
	}
	if !p.Taken.IsZero() {
		out = append(out, say.Date(p.Taken, say.MonthYear))
	}
	return out
}

// Details is the caption, place and date of the photo on show, in the corner clearest of what it avoids.
func (f *Frame) Details(
	w *gogui.Window,
	area ui.Rect,
	ink theme.Theme,
	change schema.PhotoTransition,
	avoid ...ui.Rect,
) (gogui.View, bool) {
	f.mu.Lock()
	p := f.staged
	f.mu.Unlock()
	lines := details(p)
	if len(lines) == 0 && p.Caption == "" {
		return nil, false
	}
	size := style.Reach() * detailSize
	st := clockview.Outlined(
		clockview.Lettering(glyph.TypefaceRegular, size, ink.Text),
		ink,
	)
	edge := int(style.Reach() * detailEdge)
	most := area.W - 2*edge
	if one := strings.Join(lines, between); int(w.TextWidth(one, st)) < most {
		lines = nil
		if one != "" {
			lines = []string{one}
		}
	}
	if p.Caption != "" {
		lines = append([]string{p.Caption}, lines...)
	}
	wide := 0
	for i, l := range lines {
		lines[i] = widgets.Ellipsize(w, l, st, float32(most))
		wide = max(wide, int(w.TextWidth(lines[i], st))+1)
	}
	wide = min(wide, most)
	at, right := corner(area, wide, int(size*detailLine)*len(lines), edge, avoid)

	seen := float32(1)
	if change != schema.TransitionCut {
		seen = f.arriving(w)
	}
	st.Color, st.StrokeColor = st.Color.WithOpacity(seen), st.StrokeColor.WithOpacity(seen)
	content := make([]gogui.View, len(lines))
	for i, l := range lines {
		content[i] = gogui.Label(l, st)
	}
	side := gogui.HAlignLeft
	if right {
		side = gogui.HAlignRight
	}
	return widgets.Placed(at, gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingPx(0),
		HAlign:  side,
		VAlign:  gogui.VAlignMiddle,
		Clip:    true,
		Content: content,
	})), true
}

func (f *Frame) arriving(w *gogui.Window) float32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lettered == f.onStage {
		return f.seen
	}
	f.lettered, f.seen = f.onStage, 0
	version := f.onStage
	tw := gogui.NewTweenAnimation("photo-details-"+f.name, 0, 1, func(v float32, _ *gogui.Window) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.lettered == version {
			f.seen = v
		}
	})
	tw.Duration, tw.Easing = changeFor, gogui.EaseInOutCubic
	w.QueueCommand(func(w *gogui.Window) { w.AnimationAdd(tw) })
	return 0
}

func corner(area ui.Rect, w, h, edge int, avoid []ui.Rect) (at ui.Rect, right bool) {
	least := -1
	for _, top := range []bool{false, true} {
		for _, r := range []bool{false, true} {
			c := ui.Rect{X: area.X + edge, Y: area.Y + area.H - edge - h, W: w, H: h}
			if r {
				c.X = area.X + area.W - edge - w
			}
			if top {
				c.Y = area.Y + edge
			}
			over := 0
			for _, a := range avoid {
				over += shared(c, a)
			}
			if least < 0 || over < least {
				at, right, least = c, r, over
			}
		}
	}
	return at, right
}

func shared(a, b ui.Rect) int {
	w := min(a.X+a.W, b.X+b.W) - max(a.X, b.X)
	h := min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
	return max(w, 0) * max(h, 0)
}
