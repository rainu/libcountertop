package iptvapp

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/guide"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/castto"
	"github.com/ygelfand/libcountertop/pkg/media/xtream"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	lineupID       = "iptv-lineup"
	barShare       = 0.05
	lineupOverscan = 8
)

func handoff(t any) (castto.Handoff, bool) {
	c, ok := t.(interface{ Cast() (castto.Handoff, bool) })
	if !ok {
		return castto.Handoff{}, false
	}
	return c.Cast()
}

func (a *App) Carries(t any) bool {
	h, ok := handoff(t)
	if !ok {
		return false
	}
	_, ok = a.o.IPTV.Carries(h.Media.ContentID)
	return ok
}

func (a *App) Opened() {
	a.mu.Lock()
	a.revealed = false
	a.filter[a.channels] = ""
	a.mu.Unlock()
}

func (a *App) Lineup(w *gogui.Window, width float32, t any, done func()) gogui.View {
	h, ok := handoff(t)
	if !ok {
		return note("")
	}
	on, ok := a.o.IPTV.Carries(h.Media.ContentID)
	if !ok {
		return note("")
	}
	find := a.search(a.channels, say.T("iptv.find"))
	chans, loaded := a.lineupFor(on)
	searching := false
	if _, filter := a.choice(a.channels); strings.TrimSpace(filter) != "" {
		all, ready, _ := a.o.IPTV.Offered()
		chans, loaded, searching = matching(all, filter, func(c xtream.Channel) string {
			return c.Name
		}), ready, true
	}
	switch {
	case !loaded:
		return headedList(find, note(say.T("home.loading")))
	case len(chans) == 0:
		return headedList(find, note(say.T("iptv.nothing")))
	}
	shared := xtream.SharedPrefix(names(chans))
	watch := func(c xtream.Channel) {
		if c.ID != on.ID {
			a.switchTo(t, c, h.Pictured, done)
		}
	}

	theme := gogui.CurrentTheme()
	gap := theme.Cfg.SpacingSmall
	gutter := theme.ScrollbarStyle.Size + 2*theme.ScrollbarStyle.GapEdge
	inner := width - gutter
	pitch := lineupHeight(w) + gap
	now := time.Now()
	_, vh := w.WindowSize()
	first, last := gogui.ListVisibleRange(
		len(chans), pitch, float32(vh), a.lineupScrolled(w), lineupOverscan,
	)
	var rows []gogui.View
	if first > 0 {
		rows = append(rows, blank(width, float32(first)*pitch-gap))
	}
	for i := first; i <= last && i < len(chans); i++ {
		c := chans[i]
		rows = append(rows, a.lineupRow(w, c, shared, inner, pitch-gap, now, c.ID == on.ID, watch))
	}
	if rest := len(chans) - 1 - last; last >= 0 && rest > 0 {
		rows = append(rows, blank(width, float32(rest)*pitch-gap))
	}
	if !searching {
		at := slices.IndexFunc(chans, func(c xtream.Channel) bool { return c.ID == on.ID })
		a.reveal(w, float32(at)*pitch)
	}
	return headedList(find, gogui.Column(gogui.ContainerCfg{
		ID:         lineupID,
		Sizing:     gogui.FillFill,
		Padding:    gogui.NewPadding(0, gutter, 0, 0),
		Spacing:    gogui.SpacingSmall,
		Scrollable: true,
		ScrollMode: gogui.ScrollVerticalOnly,
		Clip:       true,
		OnGesture:  a.o.UI.HoldStill,
		Content:    rows,
	}))
}

func headedList(find, list gogui.View) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall,
		Content: []gogui.View{find, list},
	})
}

func blank(width, height float32) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Width: width, Height: max(height, 0), Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
	})
}

func fontHeight(w *gogui.Window, st gogui.TextStyle) float32 {
	if m := w.TextMeasurer(); m != nil {
		return m.FontHeight(st)
	}
	return st.Size
}

func lineupHeight(w *gogui.Window) float32 {
	t := gogui.CurrentTheme()
	pad := t.Cfg.PaddingSmall
	lines := fontHeight(w, t.Cfg.TextStyleDef) + fontHeight(w, widgets.Secondary())
	return pad.Top + pad.Bottom + lines + style.Reach()*barShare + 2*t.Cfg.SpacingSmall
}

func (a *App) lineupRow(
	w *gogui.Window,
	c xtream.Channel,
	shared string,
	width, height float32,
	now time.Time,
	playing bool,
	watch func(xtream.Channel),
) gogui.View {
	t := gogui.CurrentTheme()
	body := t.Cfg.TextStyleDef
	if playing {
		body.Color = t.Cfg.ColorAccent
	}
	quiet := widgets.Secondary()
	pad := t.Cfg.PaddingSmall
	gap := t.Cfg.SpacingSmall
	side := height - pad.Top - pad.Bottom
	room := width - side - pad.Left - pad.Right - gap
	lines := []gogui.View{
		gogui.Label(widgets.Ellipsize(w, xtream.Shown(c.Name, shared), body, room), body),
	}
	if state := a.state(c); state != "" {
		lines = append(lines, gogui.Label(widgets.Ellipsize(w, state, quiet, room), quiet))
	} else if p, ok := a.onNow(c, now); ok {
		done, _ := p.Progress(now)
		span := a.clock(p.Start) + "–" + a.clock(p.End)
		title := room - w.TextWidth(span, quiet) - 2*gap
		lines = append(lines,
			gogui.Row(gogui.ContainerCfg{
				Width:   room,
				Sizing:  gogui.FixedFit,
				Padding: gogui.NoPadding,
				Spacing: gogui.SpacingSmall,
				Content: []gogui.View{
					gogui.Label(widgets.Ellipsize(w, p.Title, quiet, title), quiet),
					gogui.Row(gogui.ContainerCfg{Sizing: gogui.FillFit, Padding: gogui.NoPadding}),
					gogui.Label(span, quiet),
				},
			}),
			guide.Bar(room, room*float32(done)),
		)
	}
	return a.o.UI.Toolkit.Pressable(gogui.Row, gogui.ContainerCfg{
		ID:      "iptv-lineup-" + strconv.FormatInt(c.ID, 10),
		Height:  height,
		Sizing:  gogui.FillFixed,
		Padding: pad,
		Spacing: gogui.SpacingSmall,
		VAlign:  gogui.VAlignMiddle,
		Radius:  gogui.RadiusMedium,
		Color:   t.Cfg.ColorPanel,
		Clip:    true,
		Content: []gogui.View{
			a.logo(c, side),
			gogui.Column(gogui.ContainerCfg{
				Width: room, Sizing: gogui.FixedFit, Padding: gogui.NoPadding,
				Spacing: gogui.SpacingSmall, Content: lines,
			}),
		},
	}, func(e gogui.EventCtx) {
		watch(c)
		e.Consume()
	})
}

func (a *App) onNow(c xtream.Channel, now time.Time) (guide.Programme, bool) {
	if c.Guide == "" {
		return guide.Programme{}, false
	}
	got, _, _ := a.o.IPTV.Guide(c.ID, now)
	shown := make([]guide.Programme, 0, len(got))
	for _, p := range got {
		shown = append(shown, guide.Programme{Title: p.Title, Start: p.Start, End: p.End})
	}
	return guide.On(shown, now)
}

func (a *App) lineupScrolled(w *gogui.Window) float32 {
	for _, id := range w.ResolveID(lineupID) {
		return w.ScrollVerticalOffset(id)
	}
	return 0
}

func (a *App) reveal(w *gogui.Window, offset float32) {
	a.mu.Lock()
	done := a.revealed
	a.mu.Unlock()
	if done || offset < 0 {
		return
	}
	ids := w.ResolveID(lineupID)
	if len(ids) == 0 {
		w.QueueCommand(func(w *gogui.Window) { w.InvalidateLayout() })
		return
	}
	for _, id := range ids {
		w.ScrollVerticalTo(id, -offset)
	}
	a.mu.Lock()
	a.revealed = true
	a.mu.Unlock()
}

func (a *App) lineupFor(on xtream.Channel) ([]xtream.Channel, bool) {
	a.mu.Lock()
	chans := a.lineup
	a.mu.Unlock()
	if slices.ContainsFunc(chans, func(c xtream.Channel) bool { return c.ID == on.ID }) {
		return chans, true
	}
	chans, loaded, _ := a.o.IPTV.Channels(on.Category)
	return chans, loaded
}

func (a *App) switchTo(t any, c xtream.Channel, pictured bool, done func()) {
	r, remote := t.(*castto.Remote)
	a.start(xtream.ChannelKey(c), func() error {
		if !remote {
			if err := a.o.IPTV.Play(c); err != nil {
				return err
			}
			done()
			return nil
		}
		m, err := a.o.IPTV.Media(c)
		if err != nil {
			return err
		}
		if err := r.Load(
			context.Background(),
			castto.Handoff{Media: m, Pictured: pictured},
		); err != nil {
			return err
		}
		a.o.IPTV.Chose(c)
		done()
		return nil
	})
}
