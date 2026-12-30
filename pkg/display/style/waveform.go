package style

import (
	"math"

	gogui "github.com/go-gui-org/go-gui/gui"
)

const (
	waveBar   float32 = 2
	waveGap   float32 = 1
	waveSlice         = 4
	waveSteps         = 2000
)

// Waveform draws bins, each 0 to 1, as bars mirrored about the middle of a seek bar height tall.
func Waveform(
	bins []float32,
	height float32,
	ahead gogui.Color,
) func(gogui.SliderLookState) gogui.SliderParts {
	t := gogui.CurrentTheme().Cfg
	played := t.ColorSelect
	if !played.IsSet() {
		played = t.ColorAccent
	}
	sum := checksum(bins)
	return func(s gogui.SliderLookState) gogui.SliderParts {
		return gogui.SliderParts{Track: gogui.DrawCanvas(gogui.DrawCanvasCfg{
			Sizing:  gogui.FillFixed,
			Height:  height,
			Version: sum ^ uint64(s.Pct*waveSteps),
			OnDraw: func(dc *gogui.DrawContext) {
				pitch := waveBar + waveGap
				tops := peaks(bins, int((dc.Width+waveGap)/pitch))
				left := (dc.Width - float32(len(tops))*pitch + waveGap) / 2
				head := dc.Width * s.Pct
				for i, v := range tops {
					x := left + float32(i)*pitch
					h := max(min(v, 1)*dc.Height, waveBar)
					done := min(max((head-x)/waveBar, 0), 1)
					dc.FilledRoundedRect(
						x,
						(dc.Height-h)/2,
						waveBar,
						h,
						waveBar/2,
						mix(ahead, played, done),
					)
				}
			},
		})}
	}
}

// peaks returns the loudest of the waveSlice bins at the middle of each of n even spans.
func peaks(bins []float32, n int) []float32 {
	if len(bins) == 0 || n <= 0 {
		return nil
	}
	out := make([]float32, n)
	for i := range out {
		from := i * len(bins) / n
		to := max((i+1)*len(bins)/n, from+1)
		if spare := to - from - waveSlice; spare > 0 {
			from += spare / 2
			to = from + waveSlice
		}
		for _, v := range bins[from:to] {
			out[i] = max(out[i], v)
		}
	}
	return out
}

func checksum(bins []float32) uint64 {
	h := uint64(14695981039346656037)
	for _, v := range bins {
		h = (h ^ uint64(math.Float32bits(v))) * 1099511628211
	}
	return h
}
