package playerview

import (
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	videoplayer "github.com/ygelfand/libcountertop/pkg/display/videopage"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const (
	videoSkip  = 10 * time.Second
	scrimAlpha = 170
	nextWide   = 5
	nextTall   = 3
	flickSpeed = 300
	fastTimes  = 2
	fastShare  = 2.0 / 3
)

var (
	videoInk   = gogui.Color{R: 0xf2, G: 0xf2, B: 0xf2, A: 0xff}
	adFill     = gogui.Color{R: 0xff, G: 0xcc, A: 0xff}
	adInk      = gogui.Color{R: 0x10, G: 0x10, B: 0x10, A: 0xff}
	videoQuiet = gogui.Color{R: 0xb0, G: 0xb0, B: 0xb0, A: 0xff}
	videoScrim = gogui.Color{A: scrimAlpha}
)

func (pv *Renderer) Video(w *gogui.Window, p *videoplayer.Page) gogui.View {
	vw, vh := w.WindowSize()
	look := p.Look()
	full := gogui.ContainerCfg{Sizing: gogui.FillFill, Padding: gogui.NoPadding}

	var layers []gogui.View
	if look.Picture {
		if vh > vw && look.FrameW > 0 && look.FrameH > 0 {
			if now := look.Controls.Now(); len(now.Mark) > 0 {
				mark := ui.Picture(now.Mark, now.MarkID)
				above := (vh - vw*look.FrameH/look.FrameW) / 2
				layers = append(
					layers,
					floatAt(
						0,
						0,
						float32(vw),
						float32(above),
						centredImage(Still(mark), float32(vw)/2, float32(above)/2),
					),
				)
			}
		}
	} else {
		black := full
		black.Color = gogui.Color{A: 0xff}
		layers = append(layers, floatAt(0, 0, float32(vw), float32(vh), gogui.Column(black)))
		layers = append(layers, floatAt(0, 0, float32(vw), float32(vh), backdrop(look, vw, vh)))
	}
	if look.Spinning {
		layers = append(
			layers,
			floatAt(
				0,
				0,
				float32(vw),
				float32(vh),
				widgets.Spinner(vw, vh),
			),
		)
	}
	if look.Shown {
		bottom := pv.railRoom()
		side := videoRailWidth()
		height := videoFaderHeight(vh)
		ink := gogui.CurrentTheme().TextStyleDef
		ink.Color = videoQuiet
		rail := func(id string, content gogui.View) gogui.View {
			cfg := gogui.ContainerCfg{
				ID: id, Width: side, Sizing: gogui.FixedFit,
				Padding: gogui.PaddingSmall,
			}
			if content != nil {
				cfg.Content = []gogui.View{content}
			}
			return gogui.Column(cfg)
		}
		var controls []gogui.View
		if brightness := p.Brightness(); brightness != nil {
			controls = append(controls, rail("video-brightness-rail",
				pv.videoBrightness(p, brightness, ink, height)))
		} else {
			controls = append(controls, rail("video-brightness-space", nil))
		}
		controls = append(controls, pv.videoBand(w, p, look))
		if pv.options.MediaVolume != nil {
			controls = append(controls, rail("video-volume-rail", pv.videoVolume(p, height)))
		} else {
			controls = append(controls, rail("video-volume-space", nil))
		}
		layers = append(layers, widgets.LeaveCorner(
			pv.options.UI.Presses.Pressable, "video-back", widgets.CornerFloating, 1,
			func() { pv.options.Shell.Remove(p) },
		))
		layers = append(layers, pv.corners(look.Controls, vw, 1)...)
		layers = append(layers, gogui.Row(gogui.ContainerCfg{
			ID:          "video-controls",
			Float:       true,
			FloatAnchor: gogui.FloatBottomLeft,
			FloatTieOff: gogui.FloatBottomLeft,
			Width:       float32(vw),
			Sizing:      gogui.FixedFit,
			VAlign:      gogui.VAlignTop,
			Spacing:     gogui.NoSpacing,
			Padding:     gogui.NewPadding(0, 0, bottom, 0),
			Color:       videoScrim,
			Content:     controls,
		}))
	}
	if look.Controls != nil {
		if b := look.Controls.Now().Break; b != nil {
			layers = append(layers, pv.ad(b))
		}
	}
	if look.Times > 1 {
		layers = append(layers, pv.fast(look.Times))
	}
	if line := pv.captionLine(w, look.Controls, vw, vh, look.Shown); line != nil {
		layers = append(layers, line)
	}
	for _, layer := range pv.options.VideoLayers {
		if v := layer(w, vw, vh, look.Shown); v != nil {
			layers = append(layers, v)
		}
	}
	layers = append(layers, pv.popups(w, look.Controls)...)

	cfg := full
	cfg.ID = "video"
	cfg.Content = layers
	cfg.OnGesture = func(e gogui.EventCtx) {
		if hurried(e, p, vw) {
			return
		}
		if !tapped(e) {
			drag(e, p, vh)
			return
		}
		if look.Shown {
			p.Conceal()
		} else {
			p.Reveal()
		}
		e.Consume()
		e.Window.InvalidateLayout()
	}
	return gogui.Column(cfg)
}

func hurried(e gogui.EventCtx, p *videoplayer.Page, width int) bool {
	ev := e.Event
	if ev == nil || ev.GestureType != gogui.GestureLongPress {
		return false
	}
	switch ev.GesturePhase {
	case gogui.GesturePhaseBegan:
		if ev.CentroidX < float32(width)*fastShare || !p.Hurry(fastTimes) {
			return false
		}
	case gogui.GesturePhaseChanged:
		return false
	default:
		if p.Look().Times == 1 {
			return false
		}
		p.Hurry(1)
	}
	e.Consume()
	e.Window.InvalidateLayout()
	return true
}

func tapped(e gogui.EventCtx) bool {
	return e.Event != nil && e.Event.GestureType == gogui.GestureTap
}

func drag(e gogui.EventCtx, p *videoplayer.Page, height int) {
	ev := e.Event
	if ev == nil || !p.Slides() {
		return
	}
	switch {
	case ev.GestureType == gogui.GestureSwipe:
		fling := float32(0)
		if ev.VelocityY*ev.VelocityY > ev.VelocityX*ev.VelocityX &&
			ev.VelocityY*ev.VelocityY >= flickSpeed*flickSpeed {
			fling = ev.VelocityY
		}
		p.DragTo(ev.CentroidY, height)
		p.DragEnd(fling, height)
	case ev.GestureType != gogui.GesturePan:
		return
	case ev.GesturePhase == gogui.GesturePhaseBegan:
		p.DragStart(ev.CentroidY)
	case ev.GesturePhase == gogui.GesturePhaseChanged:
		p.DragTo(ev.CentroidY, height)
	default:
		p.DragTo(ev.CentroidY, height)
		p.DragEnd(0, height)
	}
	e.Consume()
}

func (pv *Renderer) railRoom() float32 {
	shown, pinned := pv.options.Shell.Dock()
	if !shown || pinned || pv.options.Dock == nil || pv.options.Dock() != schema.EdgeBottom {
		return 0
	}
	return widgets.RailDepth()
}

func liveAt(now nowplaying.Now) time.Duration {
	if now.Edge > 0 {
		return now.Edge
	}
	return now.Length
}

func floatAt(x, y, w, h float32, v gogui.View) gogui.View {
	cfg := gogui.ContainerCfg{
		Float:        true,
		FloatOffsetX: x,
		FloatOffsetY: y,
		Width:        w,
		Height:       h,
		Sizing:       gogui.FixedFixed,
		Padding:      gogui.NoPadding,
		Content:      []gogui.View{v},
	}
	if h == 0 {
		cfg.Sizing = gogui.FixedFit
	}
	return gogui.Column(cfg)
}

func centredImage(src string, w, h float32) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignMiddle,
		Content: []gogui.View{gogui.Image(gogui.ImageCfg{Src: src, Width: w, Height: h})},
	})
}

func backdrop(look videoplayer.Look, vw, vh int) gogui.View {
	if b := look.Backdrop; b.Src != "" && look.Note == "" {
		scale := min(float32(vw)/float32(max(b.Width, 1)), float32(vh)/float32(max(b.Height, 1)))
		return centredImage(b.Src, float32(b.Width)*scale, float32(b.Height)*scale)
	}
	side := float32(min(vw, vh)) * 2 / 5
	var content []gogui.View
	if look.Logo != nil {
		lw, lh := look.Logo.Size()
		iw, ih := side, side*float32(lh)/float32(max(lw, 1))
		if ih > side {
			iw, ih = side*float32(lw)/float32(max(lh, 1)), side
		}
		content = append(
			content,
			gogui.Image(gogui.ImageCfg{Src: Still(look.Logo), Width: iw, Height: ih}),
		)
	}
	if look.Note != "" {
		st := gogui.CurrentTheme().TextStyleDef
		st.Color = gogui.Color{R: 0xdd, G: 0xdd, B: 0xdd, A: 0xff}
		content = append(content, gogui.Text(gogui.TextCfg{
			Text:      look.Note,
			TextStyle: st,
			Mode:      gogui.TextModeWrap,
		}))
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFill,
		Padding: gogui.PaddingLarge,
		Spacing: gogui.SpacingLarge,
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignMiddle,
		Content: content,
	})
}

func (pv *Renderer) videoBand(
	w *gogui.Window,
	p *videoplayer.Page,
	look videoplayer.Look,
) gogui.View {
	c := look.Controls
	now := c.Now()
	vw, vh := w.WindowSize()

	title := now.Title
	if title == "" {
		title = c.Label()
	}
	head := gogui.CurrentTheme().TextStyleDef
	head.Color, head.Size = videoInk, head.Size*1.6
	quiet := gogui.CurrentTheme().TextStyleDef
	quiet.Color = videoQuiet

	words := []gogui.View{gogui.Label(title, head)}
	if sub := strings.Join(nonEmpty(now.Artist, now.Album), " · "); sub != "" {
		words = append(words, gogui.Label(sub, quiet))
	}
	heading := []gogui.View{
		gogui.Column(
			gogui.ContainerCfg{
				Sizing:  gogui.FillFit,
				Padding: gogui.NoPadding,
				Clip:    true,
				Content: words,
			},
		),
	}
	if mark := ui.Picture(now.Mark, now.MarkID); mark != nil && vw > vh {
		mw, mh := mark.Size()
		side := reach()
		heading = append(
			[]gogui.View{
				gogui.Image(
					gogui.ImageCfg{
						Src:    Still(mark),
						Width:  side * float32(mw) / float32(max(mh, 1)),
						Height: side,
					},
				),
			},
			heading...)
	}

	rows := []gogui.View{
		gogui.Row(
			gogui.ContainerCfg{
				ID:      "video-heading",
				Sizing:  gogui.FillFit,
				Padding: gogui.NoPadding,
				Spacing: gogui.SpacingMedium,
				VAlign:  gogui.VAlignMiddle,
				Content: heading,
			},
		),
	}
	if now.Length > 0 {
		var sk nowplaying.Seeker = c
		var marks []videoplayer.Mark
		if mk, ok := c.(videoplayer.Marked); ok {
			marks = mk.Marks()
		}
		rows = append(rows, pv.progress(w, now, sk, quiet, marks))
	}
	if now.LiveWithin > 0 {
		rows = append(rows, pv.live(now, c, quiet))
	}
	rows = append(rows, gogui.Row(gogui.ContainerCfg{
		Sizing:  gogui.FillFit,
		Padding: gogui.NoPadding,
		VAlign:  gogui.VAlignMiddle,
		HAlign:  gogui.HAlignCenter,
		Content: []gogui.View{
			pv.videoTransport(p, now, c, vw, vh),
		},
	}))

	if len(now.Queue) > 0 {
		rows = append(rows, pv.videoNext(w, p, now.Queue, quiet))
	}

	return gogui.Column(gogui.ContainerCfg{
		ID:         "video-band",
		Width:      videoBandWidth(vw),
		Sizing:     gogui.FixedFit,
		MaxHeight:  max(1, float32(vh)-pv.railRoom()),
		Scrollable: true,
		ScrollMode: gogui.ScrollVerticalOnly,
		Clip:       true,
		Padding:    gogui.PaddingLarge,
		Spacing:    gogui.SpacingMedium,
		Content:    rows,
		OnGesture: func(e gogui.EventCtx) {
			pv.options.UI.HoldStill(e)
			if e.Event == nil {
				return
			}
			switch e.Event.GestureType {
			case gogui.GestureTap:
				p.Linger()
				e.Consume()
			case gogui.GestureSwipe:
				e.Consume()
			}
		},
	})
}

func (pv *Renderer) videoNext(
	w *gogui.Window,
	p *videoplayer.Page,
	queue []nowplaying.Track,
	quiet gogui.TextStyle,
) gogui.View {
	vw, vh := w.WindowSize()
	t := gogui.CurrentTheme()
	gap := t.Cfg.SpacingMedium
	bar := t.ScrollbarStyle
	gutter := bar.Size + 2*bar.GapEdge
	pad := t.Cfg.PaddingLarge
	room := float32(vw) - 2*videoRailWidth() - pad.Left - pad.Right - gutter
	across := float32(nextTall)
	if vw > vh {
		across = nextWide
	}
	cardW := (room - gap*(across-1)) / across
	cardH := cardW * 9 / 16
	ink := t.TextStyleDef
	ink.Color = videoInk
	cards := make([]gogui.View, 0, len(queue))
	for i, tr := range queue {
		box := gogui.ContainerCfg{
			Width:   cardW,
			Height:  cardH,
			Sizing:  gogui.FixedFixed,
			Padding: gogui.NoPadding,
			Radius:  gogui.RadiusMedium,
			Color:   videoScrim,
			Clip:    true,
			HAlign:  gogui.HAlignCenter,
			VAlign:  gogui.VAlignMiddle,
		}
		if src, size, ok := thumbnail(tr.Art, tr.ArtID, cardW, cardW, false); ok {
			iw, ih := size.X, size.Y
			fw, fh := cardW/float32(max(iw, 1)), cardH/float32(max(ih, 1))
			s := max(fw, fh)
			if ih > iw {
				s, box.Color = min(fw, fh), gogui.ColorTransparent
			}
			box.Content = []gogui.View{gogui.Image(gogui.ImageCfg{
				Src:    src,
				Width:  float32(iw) * s,
				Height: float32(ih) * s,
			})}
		}
		art := gogui.Column(box)
		play := tr.Play
		cards = append(cards, pv.options.UI.Presses.Pressable(gogui.Column, gogui.ContainerCfg{
			ID:      fmt.Sprintf("video-next-%d", i),
			Width:   cardW,
			Sizing:  gogui.FixedFit,
			Padding: gogui.NoPadding,
			Spacing: gogui.SpacingSmall,
			Content: []gogui.View{
				art,
				gogui.Label(widgets.Ellipsize(w, tr.Title, ink, cardW), ink),
				gogui.Label(widgets.Ellipsize(w, tr.Artist, quiet, cardW), quiet),
			},
		}, func(gogui.EventCtx) {
			p.Linger()
			if play != nil {
				play()
			}
		}))
	}
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFit,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall,
		Content: []gogui.View{
			gogui.Label(say.T("player.next"), quiet),
			gogui.Row(gogui.ContainerCfg{
				ID:         "video-next",
				Sizing:     gogui.FillFit,
				Padding:    gogui.NewPadding(0, 0, gutter, 0),
				Spacing:    gogui.SpacingMedium,
				Scrollable: true,
				ScrollMode: gogui.ScrollHorizontalOnly,
				Clip:       true,
				OnGesture:  pv.options.UI.HoldStill,
				Content:    cards,
			}),
		},
	})
}

func (pv *Renderer) live(
	now nowplaying.Now,
	c videoplayer.Controls,
	st gogui.TextStyle,
) gogui.View {
	fill := widgets.Color(pv.options.UI.Palette().Danger)
	var content []gogui.View
	edge := liveAt(now)
	if behind := edge - now.Elapsed; behind > now.LiveWithin {
		fill = gogui.Color{R: 0x60, G: 0x60, B: 0x60, A: 0xff}
		content = append(content, gogui.Label("-"+ClockText(behind), st))
	}
	content = append(
		content,
		gogui.Row(gogui.ContainerCfg{Sizing: gogui.FillFit, Padding: gogui.NoPadding}),
	)
	pill := gogui.CurrentTheme().TextStyleDef
	pill.Color = videoInk
	content = append(content, pv.options.UI.Presses.Pressable(gogui.Row, gogui.ContainerCfg{
		ID:      "video-live",
		Color:   fill,
		Radius:  gogui.RadiusLarge,
		Padding: gogui.PaddingSmall,
		Content: []gogui.View{gogui.Label(say.T("player.live"), pill)},
	}, func(gogui.EventCtx) {
		if c.CanSeek() && edge > 0 {
			c.Seek(edge)
		}
	}))
	return gogui.Row(
		gogui.ContainerCfg{
			Sizing:  gogui.FillFit,
			Padding: gogui.NoPadding,
			VAlign:  gogui.VAlignMiddle,
			Content: content,
		},
	)
}

func (pv *Renderer) ad(b *nowplaying.Break) gogui.View {
	top := reach() * 0.5
	label := say.T("player.ad")
	if b.Clips > 0 {
		label = say.F("player.ad_clip", map[string]any{"Clip": b.Clip, "Clips": b.Clips})
	}
	if b.Length > 0 {
		label += " · " + ClockText(max(b.Length-b.At, 0))
	}
	pill := gogui.CurrentTheme().TextStyleDef
	pill.Color = adInk
	return gogui.Row(gogui.ContainerCfg{
		Float:        true,
		FloatAnchor:  gogui.FloatTopRight,
		FloatTieOff:  gogui.FloatTopRight,
		FloatOffsetX: -reach() * 0.5,
		FloatOffsetY: top,
		Color:        adFill,
		Radius:       gogui.RadiusLarge,
		Padding:      gogui.PaddingSmall,
		Content:      []gogui.View{gogui.Label(label, pill)},
	})
}

func (pv *Renderer) fast(times int) gogui.View {
	ink := gogui.CurrentTheme().TextStyleDef
	ink.Color = videoInk
	glyph := gogui.CurrentTheme().TextStyleIconLarge
	glyph.Color, glyph.Size = videoInk, ink.Size
	return gogui.Row(gogui.ContainerCfg{
		Float:        true,
		FloatAnchor:  gogui.FloatTopCenter,
		FloatTieOff:  gogui.FloatTopCenter,
		FloatOffsetY: reach() * 0.5,
		Color:        videoScrim,
		Radius:       gogui.RadiusLarge,
		Padding:      gogui.PaddingSmall,
		Spacing:      gogui.SpacingSmall,
		VAlign:       gogui.VAlignMiddle,
		Content: []gogui.View{
			gogui.Label(fmt.Sprintf("%d×", times), ink),
			gogui.Label(gogui.IconFastForward, glyph),
		},
	})
}

func (pv *Renderer) videoTransport(
	p *videoplayer.Page,
	now nowplaying.Now,
	c videoplayer.Controls,
	vw, vh int,
) gogui.View {
	atLive := now.LiveWithin > 0 && liveAt(now) > 0 && liveAt(now)-now.Elapsed <= now.LiveWithin
	middle := videoControl{glyph: gogui.IconPlay, do: c.Play, primary: true}
	if now.Playing && !now.Paused {
		middle = videoControl{glyph: gogui.IconPause, do: c.Pause, primary: true}
	}
	var shown []videoControl
	if now.Can.Has(nowplaying.CanPrevious) {
		shown = append(shown, videoControl{glyph: gogui.IconStepBackward, do: c.Previous})
	}
	if c.CanSeek() {
		shown = append(
			shown,
			videoControl{
				glyph: gogui.IconBackward,
				do:    func() { c.Seek(c.Now().Elapsed - videoSkip) },
			},
		)
	}
	if now.Can.Has(nowplaying.CanPause) {
		shown = append(shown, middle)
	}
	if c.CanSeek() {
		shown = append(
			shown,
			videoControl{
				glyph:    gogui.IconForward,
				do:       func() { c.Seek(c.Now().Elapsed + videoSkip) },
				disabled: atLive,
			},
		)
	}
	if now.Can.Has(nowplaying.CanNext) {
		shown = append(shown, videoControl{glyph: gogui.IconStepForward, do: c.Next})
	}
	if now.Can.Has(nowplaying.CanStop) {
		shown = append(shown, videoControl{glyph: gogui.IconStop, do: func() {
			c.Stop()
			pv.options.Shell.Remove(p)
		}})
	}
	if cc, ok := captionControl(c); ok {
		shown = append(shown, cc)
	}
	if pv.shrinks(p) {
		shown = append(shown, videoControl{
			glyph: gogui.IconCompress,
			do:    func() { pv.shrink(p, vw, vh) },
		})
	}

	wide := reach() * float32(max(len(shown)-1, 0))
	for _, b := range shown {
		wide += b.size() * 2
	}
	pad := gogui.CurrentTheme().Cfg.PaddingLarge
	scale := min(1, max(1, videoBandWidth(vw)-pad.Left-pad.Right)/max(wide, 1))

	var buttons []gogui.View
	for i, b := range shown {
		buttons = append(buttons, pv.videoButton(fmt.Sprintf("video-%d", i), b, p, scale))
	}
	return gogui.Row(
		gogui.ContainerCfg{
			Sizing:  gogui.FitFit,
			Padding: gogui.NoPadding,
			VAlign:  gogui.VAlignMiddle,
			Spacing: gogui.SpacingPx(reach() * scale),
			Content: buttons,
		},
	)
}

type videoControl struct {
	glyph    string
	family   string
	do       func()
	primary  bool
	disabled bool
}

func (b videoControl) size() float32 {
	if b.primary {
		return reach() * 1.2
	}
	return reach() * 0.9
}

func (pv *Renderer) videoButton(
	id string,
	b videoControl,
	p *videoplayer.Page,
	scale float32,
) gogui.View {
	t := gogui.CurrentTheme()
	st, fill := t.TextStyleIconLarge, gogui.Color{R: 0x2a, G: 0x2a, B: 0x2a, A: 0xff}
	st.Color, st.Size = videoInk, b.size()*scale
	if b.family != "" {
		st.Family = b.family
	}
	if b.primary {
		fill = t.Cfg.ColorAccent
		st.Color = t.Cfg.ColorBackground
	}
	var do func(gogui.EventCtx)
	if b.disabled {
		fill = gogui.Color{R: 0x1a, G: 0x1a, B: 0x1a, A: 0xff}
		st.Color = gogui.Color{R: 0x55, G: 0x55, B: 0x55, A: 0xff}
	} else {
		act := b.do
		do = func(gogui.EventCtx) {
			p.Linger()
			act()
		}
	}
	return pv.options.UI.Presses.Button(id, b.glyph, st, fill, do)
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Brightness sits at the left end of the shared bottom control band.
// Use native vertical geometry: the device renderer does not rotate slider parts.
// Its coordinate grows downward, so invert only the view value, not stored state.
func (pv *Renderer) videoBrightness(
	p *videoplayer.Page,
	b videoplayer.Brightness,
	ink gogui.TextStyle,
	height float32,
) gogui.View {
	profile := b.VideoBrightness()
	button := func(id, label string, act func()) gogui.View {
		return pv.options.UI.Presses.Pressable(gogui.Row, gogui.ContainerCfg{
			ID: id, Sizing: gogui.FixedFixed, Width: reach(), Height: reach(),
			A11YLabel: say.T("screen.setting.video.backlight") + ": " + profile.Mode.Label(),
			HAlign:    gogui.HAlignCenter, VAlign: gogui.VAlignMiddle, Padding: gogui.NoPadding,
			Content: []gogui.View{gogui.Label(label, ink)},
		}, func(e gogui.EventCtx) { p.Linger(); act(); e.Window.InvalidateLayout() })
	}
	glyph := "mdi:weather-sunny"
	if profile.Mode == schema.ModeAuto {
		glyph = "mdi:brightness-auto"
	}
	icon := gogui.CurrentTheme().TextStyleIconMedium
	icon.Family = icons.Family
	icon.Color, icon.Size = videoInk, reach()*0.65
	if profile.Mode == schema.ModeAuto {
		icon.Color = gogui.CurrentTheme().Cfg.ColorAccent
	}
	ink = icon
	mode := button("video-brightness-mode", icons.Glyph(icons.Named(glyph)), func() {
		mode := schema.ModeAuto
		if b.VideoBrightness().Mode == schema.ModeAuto {
			mode = schema.ModeManual
		}
		if err := b.SetVideoMode(mode); err != nil {
			slog.Warn("saving video brightness mode failed", "err", err)
		}
	})
	slider := pv.videoSlider(gogui.SliderCfg{
		ID: "video-brightness", Sizing: gogui.FixedFixed, Width: reach(), Height: height,
		Vertical: true, ColorLeft: gogui.CurrentTheme().Cfg.ColorInterior,
		A11YCfg: gogui.A11YCfg{A11YLabel: say.T("screen.setting.video.backlight")},
		Min:     0, Max: 100, Value: float32(100 - profile.Backlight),
		OnChange: func(v float32, e gogui.EventCtx) {
			p.Linger()
			if err := b.SetVideoBrightness(100 - int(math.Round(float64(v)))); err != nil {
				slog.Warn("saving video brightness failed", "err", err)
			}
			e.Window.InvalidateLayout()
		},
	})
	return gogui.Column(gogui.ContainerCfg{
		ID:      "video-brightness-controls",
		Sizing:  gogui.FillFit,
		HAlign:  gogui.HAlignCenter,
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingSmall,
		VAlign:  gogui.VAlignMiddle,
		Content: []gogui.View{
			slider,
			mode,
		},
	})
}

// videoVolume operates on the same media channel as hardware and other controls.
func (pv *Renderer) videoVolume(p *videoplayer.Page, height float32) gogui.View {
	v := pv.options.MediaVolume
	glyph := "mdi:volume-high"
	if v.Muted(schema.StreamMedia) {
		glyph = "mdi:volume-off"
	}
	ink := gogui.CurrentTheme().TextStyleIconMedium
	ink.Family, ink.Color, ink.Size = icons.Family, videoInk, reach()*0.65
	button := pv.options.UI.Presses.Pressable(gogui.Column, gogui.ContainerCfg{
		ID:        "video-volume-mute",
		Width:     reach(),
		Height:    reach(),
		Sizing:    gogui.FixedFixed,
		A11YLabel: schema.StreamMedia.Label(),
		HAlign:    gogui.HAlignCenter,
		VAlign:    gogui.VAlignMiddle,
		Padding:   gogui.NoPadding,
		Content:   []gogui.View{gogui.Label(icons.Glyph(icons.Named(glyph)), ink)},
	}, func(e gogui.EventCtx) {
		v.Mute(schema.StreamMedia, !v.Muted(schema.StreamMedia))
		p.Linger()
		e.Window.InvalidateLayout()
	})
	slider := pv.videoSlider(gogui.SliderCfg{
		ID: "video-volume", Sizing: gogui.FixedFixed, Width: reach(), Height: height,
		Vertical: true, ColorLeft: gogui.CurrentTheme().Cfg.ColorInterior,
		A11YCfg: gogui.A11YCfg{A11YLabel: schema.StreamMedia.Label()},
		Min:     0, Max: 100, Value: float32(100 - v.Level(schema.StreamMedia)),
		OnChange: func(value float32, e gogui.EventCtx) {
			v.Mute(schema.StreamMedia, false)
			v.Set(schema.StreamMedia, 100-int(math.Round(float64(value))))
			p.Linger()
			e.Window.InvalidateLayout()
		},
	})
	return gogui.Column(gogui.ContainerCfg{
		ID: "video-volume-controls", Sizing: gogui.FillFit, HAlign: gogui.HAlignCenter,
		Padding: gogui.NoPadding, Spacing: gogui.SpacingSmall,
		Content: []gogui.View{
			slider,
			button,
		},
	})
}

// Keep the faders compact: they accompany the title, seek and transport controls,
// rather than covering the sides of the picture from top to bottom.
func videoFaderHeight(height int) float32 { return min(float32(height)*0.3, reach()*6) }

func videoRailWidth() float32 { return reach() + 2*gogui.CurrentTheme().Cfg.PaddingSmall.Left }

// Reserve the faders before fitting any central content. Scaling against the
// whole viewport lets a Fit child push the trailing volume rail off screen.
func videoBandWidth(width int) float32 {
	return max(1, float32(width)-2*videoRailWidth())
}

// The device touch adapter can release the stock mouse lock when a pan starts.
// Keep the touch pan owned by the fader and map it over the same native track.
func (pv *Renderer) videoSlider(cfg gogui.SliderCfg) gogui.View {
	cfg.Color = gogui.CurrentTheme().Cfg.ColorAccent
	cfg.ColorThumb = videoInk
	cfg.Size, cfg.ThumbSize = reach()*0.3, reach()*0.65
	return gogui.Column(gogui.ContainerCfg{
		Width: cfg.Width, Height: cfg.Height, Sizing: gogui.FixedFixed,
		Padding: gogui.NoPadding, Content: []gogui.View{pv.kit.Slider(cfg)},
		OnGesture: func(e gogui.EventCtx) {
			ev := e.Event
			if ev == nil || e.Layout == nil ||
				(ev.GestureType != gogui.GesturePan && ev.GestureType != gogui.GestureSwipe) {
				return
			}
			value := min(max((ev.CentroidY-e.Layout.Shape.Y)/cfg.Height, 0), 1) * 100
			cfg.OnChange(value, e)
			e.Consume()
		},
	})
}
