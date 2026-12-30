package playerview

import (
	"fmt"
	"strings"
	"sync"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/interaction"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	videoplayer "github.com/ygelfand/libcountertop/pkg/display/videopage"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
)

const (
	seekSettle = 250 * time.Millisecond
	seekLand   = 3 * time.Second

	waveAhead = 0.5
)

type scrub struct {
	mu    sync.Mutex
	sk    nowplaying.Seeker
	to    time.Duration
	held  bool
	until time.Time
	timer *time.Timer
}

func (s *scrub) move(sk nowplaying.Seeker, to time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sk, s.to, s.held = sk, to, true
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(seekSettle, s.land)
}

func (s *scrub) land() {
	s.mu.Lock()
	sk, to := s.sk, s.to
	s.held, s.until = false, time.Now().Add(seekLand)
	s.mu.Unlock()
	if sk != nil && sk.CanSeek() {
		sk.Seek(to)
	}
}

func (s *scrub) shown(elapsed time.Duration) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held || time.Now().Before(s.until) {
		return s.to
	}
	return elapsed
}

const (
	stillKind    = "art"
	squaredKind  = "cover"
	backdropKind = "backdrop"
)

func imageKey(kind string, img *ui.Image) string {
	w, h := img.Size()
	return fmt.Sprintf("%s/%p/%dx%d", kind, img, w, h)
}

func Still(img *ui.Image) string {
	w, h := img.Size()
	key := imageKey(stillKind, img)
	if gogui.HasImage(key) {
		return "mem:" + key
	}
	return gogui.UseImage(key, w, h, widgets.NRGBA(img))
}

func Squared(img *ui.Image) string {
	w, h := img.Size()
	side := min(w, h)
	x0, y0 := (w-side)/2, (h-side)/2
	key := imageKey(squaredKind, img)
	if gogui.HasImage(key) {
		return "mem:" + key
	}
	pix := make([]byte, 0, side*side*4)
	for y := range side {
		for x := range side {
			c := img.At(x0+x, y0+y)
			pix = append(pix, c.R, c.G, c.B, 255)
		}
	}
	return gogui.UseImage(key, side, side, pix)
}

func ClockText(d time.Duration) string {
	d = d.Round(time.Second)
	h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func clockWidth(w *gogui.Window, length time.Duration, st gogui.TextStyle) float32 {
	shape := ClockText(length)
	var widest float32
	for d := '0'; d <= '9'; d++ {
		text := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return d
			}
			return r
		}, shape)
		widest = max(widest, w.TextWidth(text, st))
	}
	return widest
}

func clockLabel(
	text string,
	width float32,
	st gogui.TextStyle,
	align gogui.HorizontalAlign,
) gogui.View {
	return gogui.Row(
		gogui.ContainerCfg{
			Width:   width,
			Sizing:  gogui.FixedFit,
			Padding: gogui.NoPadding,
			HAlign:  align,
			Content: []gogui.View{gogui.Label(text, st)},
		},
	)
}

func (p *Renderer) progress(
	w *gogui.Window,
	now nowplaying.Now,
	sk nowplaying.Seeker,
	st gogui.TextStyle,
	marks []videoplayer.Mark,
) gogui.View {
	at := p.seeking.shown(now.Elapsed)
	canSeek := sk != nil && sk.CanSeek()
	lo, hi := time.Duration(0), now.Length
	painted := spans(marks, now.Length)
	if now.Edge > 0 {
		lo, hi = now.Earliest, now.Edge
		painted = append(
			painted,
			outOfReach(now.Length, 0, lo),
			outOfReach(now.Length, hi, now.Length),
		)
	}
	cfg := gogui.SliderCfg{
		ID:       "seek",
		Height:   reach(),
		Sizing:   gogui.FillFit,
		Value:    float32(at.Seconds()),
		Max:      float32(now.Length.Seconds()),
		Disabled: !canSeek,
		OnChange: func(v float32, e gogui.EventCtx) {
			p.seeking.move(sk, min(max(time.Duration(v*float32(time.Second)), lo), hi))
			e.Window.InvalidateLayout()
		},
	}
	seek := p.kit.SeekBar(cfg, painted)
	if len(now.Waveform) > 0 && len(painted) == 0 {
		seek = p.kit.WaveformBar(cfg, now.Waveform, st.Color.WithOpacity(waveAhead))
	}
	bar := p.options.UI.Grip(seek)
	content := []gogui.View{bar}
	if now.LiveWithin == 0 || now.Edge > 0 {
		wide := clockWidth(w, now.Length, st)
		content = []gogui.View{
			clockLabel(ClockText(at), wide, st, gogui.HAlignRight),
			bar,
			clockLabel(ClockText(now.Length), wide, st, gogui.HAlignLeft),
		}
	}
	return gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FillFit,
		VAlign:  gogui.VAlignMiddle,
		Spacing: gogui.SpacingMedium,
		Content: content,
	})
}

type control struct {
	glyph   string
	do      func(nowplaying.Controller)
	need    nowplaying.Controls
	primary bool
}

func (p *Renderer) transport(now nowplaying.Now, l look) gogui.View {
	middle := control{glyph: gogui.IconPlay, do: nowplaying.Controller.Play, primary: true}
	if now.Playing && !now.Paused {
		middle = control{
			glyph:   gogui.IconPause,
			do:      nowplaying.Controller.Pause,
			need:    nowplaying.CanPause,
			primary: true,
		}
	}
	buttons := []control{
		{
			glyph: gogui.IconFastBackward,
			do:    nowplaying.Controller.Previous,
			need:  nowplaying.CanPrevious,
		},
		middle,
		{glyph: gogui.IconFastForward, do: nowplaying.Controller.Next, need: nowplaying.CanNext},
	}
	if p.remote() {
		buttons = []control{
			middle,
			{glyph: gogui.IconStop, do: nowplaying.Controller.Stop, need: nowplaying.CanStop},
		}
	}
	small := l.unit < smallUnit
	key := buttonSize{side: l.unit * (keyUnits + keyRoom), icon: l.unit * keyUnits}
	extra := buttonSize{side: l.unit * (extraUnits + keyRoom), icon: l.unit * extraUnits}
	if small {
		key.side, key.sizing = l.unit*playUnits, gogui.FillFixed
		extra = key
	}
	var shown []gogui.View
	for i, b := range buttons {
		if b.need != 0 && !now.Can.Has(b.need) {
			continue
		}
		do := b.do
		st := iconStyle(l.body.Color)
		size, fill := key, gogui.ColorTransparent
		if b.primary {
			st.Color = gogui.CurrentTheme().Cfg.ColorBackground
			if l.dark {
				st.Color = gogui.RGB(0x10, 0x10, 0x12)
			}
			size, fill = buttonSize{side: l.unit * playUnits, icon: l.unit * playIcon}, l.body.Color
		}
		shown = append(shown, p.round(fmt.Sprintf("transport-%d", i), b.glyph, st, size, fill,
			func() { do(p.options.Player.Transport()) }))
	}
	e := p.extras(now, l, extra)
	if small {
		return p.smallTransport(shown, e, l, extra)
	}
	left := group(e.volume.or(extra), e.lyrics.or(extra), e.shuffle.or(extra))
	right := group(e.repeat.or(extra), e.like.or(extra), e.stop.or(extra))
	center := gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		Padding: gogui.NoPadding,
		VAlign:  gogui.VAlignMiddle,
		Spacing: gogui.SpacingLarge,
		Content: shown,
	})
	return gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FillFit,
		Padding: gogui.NoPadding,
		Spacing: gogui.NoSpacing,
		VAlign:  gogui.VAlignMiddle,
		Content: []gogui.View{left, stretch(), center, stretch(), right},
	})
}

func (p *Renderer) smallTransport(
	keys []gogui.View,
	e extras,
	l look,
	size buttonSize,
) gogui.View {
	all := present(e.volume, e.lyrics, e.shuffle)
	all = append(all, keys...)
	all = append(all, present(e.repeat, e.like, e.stop)...)
	if len(all) > smallRow {
		name := "mdi:dots-horizontal"
		all = append(present(e.like), keys...)
		if p.more {
			name = "mdi:arrow-left"
			all = present(e.volume, e.shuffle, e.repeat, e.lyrics, e.stop)
		}
		st := iconStyle(l.body.Color)
		st.Family = icons.Family
		all = append(all, p.round("player-more", icons.Glyph(icons.Named(name)), st, size,
			gogui.ColorTransparent, func() { p.more = !p.more }))
	}
	return gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FillFit,
		Padding: gogui.NoPadding,
		Spacing: gogui.NoSpacing,
		VAlign:  gogui.VAlignMiddle,
		Content: all,
	})
}

type extraButton struct{ gogui.View }

func (b extraButton) or(size buttonSize) gogui.View {
	if b.View == nil {
		return slot(size.side)
	}
	return b.View
}

func present(buttons ...extraButton) []gogui.View {
	var out []gogui.View
	for _, b := range buttons {
		if b.View != nil {
			out = append(out, b.View)
		}
	}
	return out
}

type extras struct{ volume, lyrics, shuffle, repeat, like, stop extraButton }

func (p *Renderer) extras(now nowplaying.Now, l look, size buttonSize) extras {
	st := iconStyle(l.dim.Color)
	mdi := st
	mdi.Family = icons.Family
	var e extras
	if loud := p.options.Loud; loud != nil {
		glyph := "mdi:volume-high"
		if muted := p.options.Muted; muted != nil && muted() {
			glyph = "mdi:volume-off"
		}
		e.volume.View = p.round("player-volume", icons.Glyph(icons.Named(glyph)), mdi, size,
			gogui.ColorTransparent, loud)
	}
	if !p.sheet(now).Empty() {
		lit := mdi
		if p.pane == lyricsPane {
			lit.Color = l.body.Color
		}
		e.lyrics.View = p.round("player-lyrics",
			icons.Glyph(icons.Named("mdi:microphone-variant")), lit,
			size, gogui.ColorTransparent, p.flip)
	}
	if now.Can.Has(nowplaying.CanStop) && !p.remote() {
		e.stop.View = p.round("player-stop", gogui.IconStop, st, size, gogui.ColorTransparent,
			func() { p.options.Player.Transport().Stop() })
	}
	toggle := func(id, name string, on bool, do func()) gogui.View {
		lit := mdi
		if on {
			lit.Color = l.body.Color
		}
		return p.round(id, icons.Glyph(icons.Named(name)), lit, size, gogui.ColorTransparent, do)
	}
	t := p.options.Player.Transport()
	if s, ok := t.(nowplaying.Shuffler); ok && now.Can.Has(nowplaying.CanShuffle) {
		name := "mdi:shuffle-disabled"
		if now.Shuffle {
			name = "mdi:shuffle-variant"
		}
		e.shuffle.View = toggle("player-shuffle", name, now.Shuffle,
			func() { s.SetShuffle(!now.Shuffle) })
	}
	if r, ok := t.(nowplaying.Repeater); ok && now.Can.Has(nowplaying.CanRepeat) {
		name := map[nowplaying.Repeat]string{
			nowplaying.RepeatAll: "mdi:repeat",
			nowplaying.RepeatOne: "mdi:repeat-once",
		}[now.Repeat]
		if name == "" {
			name = "mdi:repeat-off"
		}
		e.repeat.View = toggle("player-repeat", name, now.Repeat == nowplaying.RepeatAll ||
			now.Repeat == nowplaying.RepeatOne, func() { r.SetRepeat(now.Repeat.Next()) })
	}
	if k, ok := t.(nowplaying.Liker); ok && now.Can.Has(nowplaying.CanLike) {
		name := "mdi:heart-outline"
		if now.Liked {
			name = "mdi:heart"
		}
		e.like.View = toggle("player-like", name, now.Liked, func() { k.SetLiked(!now.Liked) })
	}
	return e
}

func group(views ...gogui.View) gogui.View {
	return gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FitFit,
		Padding: gogui.NoPadding,
		VAlign:  gogui.VAlignMiddle,
		Content: views,
	})
}

func slot(side float32) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Width: side, Height: side, Sizing: gogui.FixedFixed, Padding: gogui.NoPadding,
	})
}

func stretch() gogui.View {
	return gogui.Column(gogui.ContainerCfg{Sizing: gogui.FillFit, Padding: gogui.NoPadding})
}

type buttonSize struct {
	side, icon float32
	sizing     gogui.Sizing
}

func (p *Renderer) round(
	id, glyph string,
	st gogui.TextStyle,
	size buttonSize,
	fill gogui.Color,
	do func(),
) gogui.View {
	st.Size = size.icon
	sizing := size.sizing
	if sizing == (gogui.Sizing{}) {
		sizing = gogui.FixedFixed
	}
	ink := st.Color
	if fill.A > 0 {
		ink = interaction.Contrast(fill)
	}
	return p.options.UI.Presses.Inked(gogui.Column, gogui.ContainerCfg{
		ID:      id,
		Width:   size.side,
		Height:  size.side,
		Sizing:  sizing,
		Padding: gogui.NoPadding,
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignMiddle,
		Radius:  gogui.RadiusPx(size.side / 2),
		Color:   fill,
		Content: []gogui.View{gogui.Label(glyph, st)},
	}, ink, func(gogui.EventCtx) { do() })
}

const PriorityMini = 5
