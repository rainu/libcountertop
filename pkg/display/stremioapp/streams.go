package stremioapp

import (
	"fmt"
	"strings"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/stremio"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func (a *App) pick(v *stremio.Video) {
	it := a.current()
	id := it.ID
	if v != nil {
		id = v.ID
	}
	a.o.Stremio.Forget(it.Type, id)
	a.mu.Lock()
	a.video = v
	a.mu.Unlock()
	a.o.Shell.Push(a.sources)
}

func (a *App) asked() (stremio.Preview, *stremio.Video, string, string) {
	a.mu.Lock()
	it, v := a.item, a.video
	a.mu.Unlock()
	if v != nil {
		return it, v, it.Type, v.ID
	}
	return it, nil, it.Type, it.ID
}

func (a *App) watching() string {
	it, v, _, _ := a.asked()
	if v == nil {
		return it.Name
	}
	if v.Season > 0 && v.Episode > 0 {
		return fmt.Sprintf("%s · S%02dE%02d", it.Name, int(v.Season), int(v.Episode))
	}
	return it.Name + " · " + v.Label()
}

func (a *App) streamsPage(w *gogui.Window) gogui.View {
	it, v, kind, id := a.asked()
	p, loaded := a.o.Stremio.Streams(kind, id)
	if !loaded {
		return centered(
			widgets.SpinnerGlyph(style.Reach()*1.5),
			wrap(say.T("stremio.finding"), widgets.Secondary()),
		)
	}
	m, _, _ := a.o.Stremio.Meta(it)
	quiet := widgets.Secondary()
	var views []gogui.View
	if len(p.Kept) == 0 {
		text := say.T("stremio.nostreams")
		switch {
		case p.Unplayable():
			text = say.T("stremio.unplayable")
		case p.Asked == 0 && len(a.o.Stremio.Broken()) == 0:
			text = say.T("stremio.nostreamaddon")
		}
		views = append(views, wrap(text, quiet))
	}
	for i, c := range p.Kept {
		views = append(views, a.source(w, fmt.Sprintf("stremio-stream-%d", i), c, m, v))
	}
	if p.Failed > 0 {
		views = append(views, wrap(say.F("stremio.failed", map[string]any{"N": p.Failed}), quiet))
	}
	return a.spinning(w, a.scroll("stremio-streams", views, nil))
}

func (a *App) source(
	w *gogui.Window,
	id string,
	c stremio.Choice,
	m stremio.Meta,
	v *stremio.Video,
) gogui.View {
	body := gogui.CurrentTheme().Cfg.TextStyleDef
	quiet := widgets.Secondary()
	room := widgets.PageWidth(w) - style.Reach()*1.2
	facts := joined(height(c.Height), codec(c), size(c.Size), c.Addon)
	lines := []gogui.View{gogui.Label(widgets.Ellipsize(w, facts, body, room), body)}
	if about := firstLine(c.Stream.About()); about != "" {
		lines = append(lines, gogui.Label(widgets.Ellipsize(w, about, quiet, room), quiet))
	}
	if a.startingStream() == c.Stream.URL {
		lines = append(lines, gogui.Label(say.T("stremio.starting"), quiet))
	}
	return a.o.UI.Toolkit.Pressable(gogui.Column, gogui.ContainerCfg{
		ID: id, Sizing: gogui.FillFit, Padding: gogui.PaddingSmall, Spacing: gogui.SpacingSmall,
		Radius: gogui.RadiusMedium, Color: gogui.CurrentTheme().Cfg.ColorPanel, Content: lines,
	}, func(e gogui.EventCtx) {
		a.start(c, m, v)
		e.Consume()
	})
}

func height(h int) string {
	if h <= 0 {
		return ""
	}
	return fmt.Sprintf("%dp", h)
}

func codec(c stremio.Choice) string {
	name := map[string]string{
		stremio.CodecAVC: "H.264", stremio.CodecHEVC: "HEVC", stremio.CodecMPEG4: "MPEG-4",
	}[c.Codec]
	if name != "" && c.TenBit {
		name += " 10-bit"
	}
	return name
}

func size(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MB", n>>20)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}
