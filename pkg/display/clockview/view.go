package clockview

import (
	"fmt"
	"hash/fnv"
	"math"

	"github.com/go-gui-org/go-glyph"
	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
)

type View func(w *gogui.Window, box ui.Rect, r Reading, ink theme.Theme) gogui.View

func Lettering(weight glyph.Typeface, size float32, c theme.Color) gogui.TextStyle {
	st := gogui.CurrentTheme().Cfg.TextStyleDef
	st.Typeface, st.Size, st.Color = weight, max(size, 1), widgets.Color(c)
	return st
}

const outline = 1

func Outlined(st gogui.TextStyle, ink theme.Theme) gogui.TextStyle {
	st.StrokeWidth, st.StrokeColor = outline, widgets.Color(ink.Background)
	return st
}

func (r Reading) lettering(
	weight glyph.Typeface,
	size float32,
	c theme.Color,
	ink theme.Theme,
) gogui.TextStyle {
	st := Lettering(weight, size, c)
	if r.Behind != nil {
		return st
	}
	return Outlined(st, ink)
}

func Fitted(w *gogui.Window, text string, st gogui.TextStyle, maxW, maxH float32) float32 {
	return widgets.Shrink(maxH, maxW, func(size float32) float32 {
		st.Size = size
		return w.TextWidth(text, st)
	})
}

const probe = 100

func lineAt(w *gogui.Window, st gogui.TextStyle, size float32) float32 {
	st.Size = size
	if tm := w.TextMeasurer(); tm != nil {
		return tm.FontHeight(st)
	}
	return size * 1.4
}

func widthAt(w *gogui.Window, text string, st gogui.TextStyle, size float32) float32 {
	st.Size = size
	return w.TextWidth(text, st)
}

func filled(box ui.Rect, wide, tall float32) float32 {
	return probe * min(float32(box.W)/max(wide, 1), float32(box.H)/max(tall, 1))
}

func stack(r Reading, gap float32, content ...gogui.View) gogui.View {
	inner := gogui.ContainerCfg{
		Padding: gogui.NoPadding,
		Spacing: gogui.SpacingPx(gap),
		HAlign:  gogui.HAlignCenter,
		Content: content,
	}
	if r.Behind == nil {
		inner.Sizing, inner.VAlign = gogui.FillFill, gogui.VAlignMiddle
		return gogui.Column(inner)
	}
	r.Behind(&inner)
	return centred(gogui.Column(inner))
}

func centred(content gogui.View) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		HAlign:  gogui.HAlignCenter,
		VAlign:  gogui.VAlignMiddle,
		Content: []gogui.View{content},
	})
}

func dateLine(r Reading, size float32, ink theme.Theme) []gogui.View {
	if !r.Dated() {
		return nil
	}
	return []gogui.View{
		gogui.Label(r.Date, r.lettering(glyph.TypefaceRegular, size, ink.Muted, ink)),
	}
}

func Plain(w *gogui.Window, box ui.Rect, r Reading, ink theme.Theme) gogui.View {
	big := r.lettering(glyph.TypefaceBold, 0, ink.Text, ink)
	size := Fitted(w, r.Time+r.Suffix, big, float32(box.W)*0.86, float32(box.H)*0.34)
	if r.Fill {
		wide := widthAt(w, r.Time, big, probe)
		if r.Suffix != "" {
			wide += widthAt(w, r.Suffix, big, probe*0.24) + probe*0.08
		}
		size = filled(box, wide, lineAt(w, big, probe))
	}
	big.Size = size

	line := []gogui.View{gogui.Label(r.Time, big)}
	if r.Suffix != "" {
		line = append(
			line,
			gogui.Label(r.Suffix, r.lettering(glyph.TypefaceBold, size*0.24, ink.Muted, ink)),
		)
	}
	return stack(r, size*0.1, append([]gogui.View{
		gogui.Row(
			gogui.ContainerCfg{
				Padding: gogui.NoPadding,
				Spacing: gogui.SpacingPx(size * 0.08),
				Content: line,
			},
		),
	}, dateLine(r, size*0.20, ink)...)...)
}

func Stack(w *gogui.Window, box ui.Rect, r Reading, ink theme.Theme) gogui.View {
	hour, minute, ok := split(r)
	if !ok {
		return Plain(w, box, r, ink)
	}
	big := r.lettering(glyph.TypefaceBold, 0, ink.Text, ink)
	size := Fitted(w, hour, big, float32(box.W)*0.80, float32(box.H)*0.34)
	if r.Fill {
		top := widthAt(w, hour, big, probe)
		if r.Suffix != "" {
			top += widthAt(w, r.Suffix, big, probe*0.22) + probe*0.06
		}
		wide := max(top, widthAt(w, minute, big, probe))
		size = filled(box, wide, 2*lineAt(w, big, probe)-probe*0.22)
	}
	big.Size = size
	tight := gogui.SpacingPx(-size * 0.22)

	top := []gogui.View{gogui.Label(hour, big)}
	if r.Suffix != "" {
		top = append(
			top,
			gogui.Label(r.Suffix, r.lettering(glyph.TypefaceBold, size*0.22, ink.Muted, ink)),
		)
	}
	digits := gogui.Column(
		gogui.ContainerCfg{
			Padding: gogui.NoPadding,
			Spacing: tight,
			HAlign:  gogui.HAlignCenter,
			Content: []gogui.View{
				gogui.Row(
					gogui.ContainerCfg{
						Padding: gogui.NoPadding,
						Spacing: gogui.SpacingPx(size * 0.06),
						Content: top,
					},
				),
				gogui.Label(minute, big),
			},
		},
	)
	return stack(r, size*0.08, append([]gogui.View{digits}, dateLine(r, size*0.13, ink)...)...)
}

func Cards(w *gogui.Window, box ui.Rect, r Reading, ink theme.Theme) gogui.View {
	hour, minute, ok := split(r)
	if !ok {
		return Plain(w, box, r, ink)
	}
	across := box.W >= box.H
	long, short := float32(box.W)*r.share(0.88), float32(box.H)*r.share(0.74)
	if !across {
		long, short = float32(box.H)*r.share(0.74), float32(box.W)*r.share(0.88)
	}
	side := min(short, long/2.055)
	gap := side * 0.055

	card := func(digits string, corner string) gogui.View {
		st := Lettering(glyph.TypefaceBold, 0, ink.Text)
		st.Size = Fitted(w, "00", st, side*0.74, side*0.54)
		content := []gogui.View{gogui.Label(digits, st)}
		if corner != "" {
			content = append(content, gogui.Column(gogui.ContainerCfg{
				Float:        true,
				FloatAnchor:  gogui.FloatTopRight,
				FloatTieOff:  gogui.FloatTopRight,
				FloatOffsetX: -side * 0.09,
				FloatOffsetY: side * 0.09,
				Padding:      gogui.NoPadding,
				Content: []gogui.View{
					gogui.Label(corner, Lettering(glyph.TypefaceBold, side*0.15, ink.Muted)),
				},
			}))
		}
		return gogui.Column(gogui.ContainerCfg{
			Width:  side,
			Height: side,
			Sizing: gogui.FixedFixed,
			HAlign: gogui.HAlignCenter,
			VAlign: gogui.VAlignMiddle,
			Color: widgets.Color(
				ink.Surface),

			Radius:  gogui.RadiusPx(side * 0.11),
			Padding: gogui.NoPadding,
			Content: content,
		})
	}
	pair := []gogui.View{card(hour, r.Suffix), card(minute, "")}
	var block gogui.View
	if across {
		block = gogui.Row(
			gogui.ContainerCfg{
				Padding: gogui.NoPadding,
				Spacing: gogui.SpacingPx(gap),
				Content: pair,
			},
		)
	} else {
		block = gogui.Column(
			gogui.ContainerCfg{
				Padding: gogui.NoPadding,
				Spacing: gogui.SpacingPx(gap),
				Content: pair,
			},
		)
	}
	return stack(r, side*0.16, append([]gogui.View{block}, dateLine(r, side*0.085, ink)...)...)
}

func heading(deg float64) (dx, dy float32) {
	rad := deg * math.Pi / 180
	return float32(math.Sin(rad)), float32(-math.Cos(rad))
}

func Words(w *gogui.Window, box ui.Rect, r Reading, ink theme.Theme) gogui.View {
	hour, minute, ok := clockHands(r)
	if !ok {
		return Plain(w, box, r, ink)
	}
	said := Say(hour, minute)
	big := r.lettering(glyph.TypefaceBold, 0, ink.Text, ink)
	longest := ""
	for _, line := range said {
		if len(line) > len(longest) {
			longest = line
		}
	}
	size := Fitted(w, longest, big, float32(box.W)*0.86, float32(box.H)*0.26)
	if r.Fill {
		var wide float32
		for _, line := range said {
			wide = max(wide, widthAt(w, line, big, probe))
		}
		n := float32(len(said))
		size = filled(box, wide, n*lineAt(w, big, probe)-(n-1)*probe*0.1)
	}
	big.Size = size

	var lines []gogui.View
	for _, line := range said {
		lines = append(lines, gogui.Label(line, big))
	}
	block := gogui.Column(
		gogui.ContainerCfg{
			Padding: gogui.NoPadding,
			Spacing: gogui.SpacingPx(-size * 0.1),
			Content: lines,
		},
	)
	return stack(r, size*0.3, append([]gogui.View{block}, dateLine(r, size*0.26, ink)...)...)
}

func Overlap(w *gogui.Window, box ui.Rect, r Reading, ink theme.Theme) gogui.View {
	hour, minute, ok := split(r)
	if !ok {
		return Plain(w, box, r, ink)
	}
	big := r.lettering(glyph.TypefaceBold, 0, ink.Text, ink)
	size := Fitted(w, hour, big, float32(box.W)*0.78/1.18, float32(box.H)*0.46)
	if r.Fill {
		top := widthAt(w, hour, big, probe)
		if r.Suffix != "" {
			top += widthAt(w, r.Suffix, big, probe*0.20)
		}
		wide := max(top, probe*0.18+widthAt(w, minute, big, probe))
		size = filled(box, wide, 2*lineAt(w, big, probe)-probe*0.45)
	}
	big.Size = size
	faint := big
	faint.Color = widgets.Color(ink.Muted)

	top := []gogui.View{gogui.Label(hour, faint)}
	if r.Suffix != "" {
		top = append(
			top,
			gogui.Label(r.Suffix, r.lettering(glyph.TypefaceBold, size*0.20, ink.Text, ink)),
		)
	}
	pair := gogui.Column(
		gogui.ContainerCfg{
			Padding: gogui.NoPadding,
			Spacing: gogui.SpacingPx(-size * 0.45),
			Content: []gogui.View{
				gogui.Row(gogui.ContainerCfg{Padding: gogui.NoPadding, Content: top}),
				gogui.Row(
					gogui.ContainerCfg{
						Padding: gogui.NewPadding(0, 0, 0, size*0.18),
						Content: []gogui.View{gogui.Label(minute, big)},
					},
				),
			},
		},
	)
	return stack(r, size*0.1, append([]gogui.View{pair}, dateLine(r, size*0.13, ink)...)...)
}

func canvasVersion(box ui.Rect, r Reading, ink theme.Theme, seconds bool) uint64 {
	second := 0
	if seconds {
		second = r.Second
	}
	h := fnv.New64a()
	fmt.Fprintf(
		h,
		"%s|%s|%d|%dx%d|%v|%v",
		r.Time,
		r.Date,
		second,
		box.W,
		box.H,
		ink,
		gogui.CurrentTheme().Cfg.TextStyleDef,
	)
	return h.Sum64()
}
