package stretch

import (
	"math"
	"testing"
)

const (
	rate     = 48000
	channels = 2
)

type tape struct {
	samples []int16
	at      int
}

func (t *tape) pull(n int) []int16 {
	n = min(n, len(t.samples)-t.at)
	t.at += n
	return t.samples[t.at-n : t.at]
}

func hum(hz float64, frames int) *tape {
	t := &tape{samples: make([]int16, frames*channels)}
	for f := range frames {
		at := float64(f) / rate
		v := int16(8000*math.Sin(2*math.Pi*hz*at) + 3000*math.Sin(2*math.Pi*2.5*hz*at))
		t.samples[f*channels], t.samples[f*channels+1] = v, v
	}
	return t
}

func played(s *Stretcher, t *tape, speed float64) []int16 {
	var out []int16
	buf := make([]int16, 960*channels)
	for {
		n := s.Read(buf, speed, t.pull)
		out = append(out, buf[:n]...)
		if n < len(buf) {
			return out
		}
	}
}

func power(pcm []int16, hz float64) float64 {
	var re, im float64
	frames := len(pcm) / channels
	for f := range frames {
		a := 2 * math.Pi * hz * float64(f) / rate
		re += float64(pcm[f*channels]) * math.Cos(a)
		im += float64(pcm[f*channels]) * math.Sin(a)
	}
	return 2 * math.Hypot(re, im) / float64(frames)
}

func TestSpeedChangesTheLengthAndNotThePitch(t *testing.T) {
	const hz = 220
	for _, speed := range []float64{0.5, 0.75, 1.25, 1.5, 2} {
		in := hum(hz, 4*rate)
		out := played(New(rate, channels), in, speed)
		want := 4 / speed
		if got := float64(len(out)/channels) / rate; math.Abs(got-want) > 0.06 {
			t.Errorf("at %vx it lasts %.2f s, want %.2f", speed, got, want)
		}
		if p := power(out, hz); p < 6500 {
			t.Errorf("at %vx the note is down to %.0f of 8000", speed, p)
		}
		if p := power(out, hz*speed); p > 800 {
			t.Errorf("at %vx a note sounds at the shifted pitch, %.0f", speed, p)
		}
	}
}

func TestNoClicksAtTheJoins(t *testing.T) {
	in := hum(220, 3*rate)
	most := 0
	for f := 1; f < len(in.samples)/channels; f++ {
		most = max(most, abs(int(in.samples[f*channels])-int(in.samples[(f-1)*channels])))
	}
	for _, speed := range []float64{0.75, 1.5, 2} {
		out := played(New(rate, channels), &tape{samples: in.samples}, speed)
		for f := 1; f < len(out)/channels-rate/10; f++ {
			if step := abs(int(out[f*channels]) - int(out[(f-1)*channels])); step > most*3/2 {
				t.Errorf(
					"at %vx a jump of %d at %d, the sound's own largest is %d",
					speed,
					step,
					f,
					most,
				)
				break
			}
		}
	}
}

func TestWhatWasTakenInIsCountedAndGivenBack(t *testing.T) {
	for _, speed := range []float64{0.5, 1.5, 2} {
		in := hum(220, 2*rate)
		s := New(rate, channels)
		buf := make([]int16, 700*channels)
		for i := range 60 {
			s.Read(buf, speed, in.pull)
			gone := float64((in.at-s.Held())/channels) / speed
			if want := float64((i + 1) * 700); math.Abs(gone-want) > 4 {
				t.Fatalf("at %vx after %v frames it counts %v", speed, want, gone)
			}
		}
		held := s.Held()
		if rest := s.Rest(); len(rest) != held {
			t.Errorf("at %vx it held %d and gave back %d", speed, held, len(rest))
		}
		if s.Held() != 0 {
			t.Errorf("at %vx it still holds %d", speed, s.Held())
		}
	}
}

func TestSilenceStaysSilent(t *testing.T) {
	out := played(New(rate, channels), &tape{samples: make([]int16, rate*channels)}, 1.5)
	for i, v := range out {
		if v != 0 {
			t.Fatalf("sample %d is %d", i, v)
		}
	}
}

func abs(v int) int { return max(v, -v) }

func BenchmarkSecondAtOneAndAHalf(b *testing.B) {
	in := hum(220, 2*rate)
	s := New(rate, channels)
	buf := make([]int16, 960*channels)
	b.ReportAllocs()
	for b.Loop() {
		in.at = 0
		for range 50 {
			s.Read(buf, 1.5, in.pull)
		}
	}
}
