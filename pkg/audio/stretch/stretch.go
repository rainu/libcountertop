// Package stretch plays sound faster or slower at its own pitch (WSOLA).
package stretch

import "math"

const (
	hopsPerSecond  = 50
	reachPerSecond = 100
	coarse         = 6
)

// Stretcher turns interleaved samples into the same sound at another speed.
type Stretcher struct {
	channels int
	hop      int
	reach    int
	fade     []float32

	speed float64
	in    []int16
	mono  []float32
	// at is the media position in in, in frames; follow is where the last piece would have gone on.
	at     float64
	follow int
	joined bool

	out  []int16
	read int
}

func New(rate, channels int) *Stretcher {
	s := &Stretcher{channels: channels, hop: rate / hopsPerSecond, reach: rate / reachPerSecond}
	s.fade = make([]float32, s.hop)
	for i := range s.fade {
		s.fade[i] = float32(0.5 - 0.5*math.Cos(math.Pi*(float64(i)+0.5)/float64(s.hop)))
	}
	return s
}

// Held is how many samples were taken in and not yet played.
func (s *Stretcher) Held() int {
	ahead := len(s.in)/s.channels - int(s.at)
	return max(0, ahead)*s.channels + s.owed()
}

// owed is the media behind output that is made and not yet read.
func (s *Stretcher) owed() int {
	left := (len(s.out) - s.read) / s.channels
	return int(float64(left)*s.speed) * s.channels
}

// Rest gives back what was taken in and not played, and starts over.
func (s *Stretcher) Rest() []int16 {
	from := max(0, int(s.at)*s.channels-s.owed())
	rest := append([]int16(nil), s.in[min(from, len(s.in)):]...)
	s.Reset()
	return rest
}

// Settle gives back the sound that carries straight on from what was played, for going on at normal speed.
func (s *Stretcher) Settle() []int16 {
	from := int(s.at)
	if s.joined {
		from = s.follow
	}
	rest := append([]int16(nil), s.out[s.read:]...)
	rest = append(rest, s.in[min(from*s.channels, len(s.in)):]...)
	s.Reset()
	return rest
}

func (s *Stretcher) Reset() {
	s.in, s.mono, s.out = s.in[:0], s.mono[:0], s.out[:0]
	s.at, s.follow, s.joined, s.read = 0, 0, false, 0
}

// Read fills out at speed, taking input from pull, which gives fewer samples than asked only when it has no more.
func (s *Stretcher) Read(out []int16, speed float64, pull func(n int) []int16) int {
	s.speed = speed
	n := 0
	for n < len(out) {
		if s.read == len(s.out) && !s.piece(pull) {
			break
		}
		c := copy(out[n:], s.out[s.read:])
		s.read += c
		n += c
	}
	return n
}

// piece makes the next hop of output, or passes on what is left when the input has run out.
func (s *Stretcher) piece(pull func(n int) []int16) bool {
	s.out, s.read = s.out[:0], 0
	s.trim()
	need := int(s.at) + s.reach + 2*s.hop
	if have := len(s.in) / s.channels; have < need {
		s.take(pull((need - have) * s.channels))
	}
	if len(s.in)/s.channels < need {
		from := int(s.at)
		if s.joined {
			from = s.follow
		}
		s.out = append(s.out, s.in[min(from*s.channels, len(s.in)):]...)
		s.in, s.mono = s.in[:0], s.mono[:0]
		s.at, s.follow, s.joined = 0, 0, false
		return len(s.out) > 0
	}
	start := int(s.at)
	if s.joined {
		start = s.match(start)
		for i := range s.hop {
			up := s.fade[i]
			for c := range s.channels {
				old := float32(s.in[(s.follow+i)*s.channels+c])
				fresh := float32(s.in[(start+i)*s.channels+c])
				s.out = append(s.out, int16(old+(fresh-old)*up))
			}
		}
	} else {
		s.out = append(s.out, s.in[start*s.channels:(start+s.hop)*s.channels]...)
	}
	s.follow, s.joined = start+s.hop, true
	s.at += float64(s.hop) * s.speed
	return true
}

func (s *Stretcher) take(samples []int16) {
	s.in = append(s.in, samples...)
	for f := range len(samples) / s.channels {
		var sum float32
		for c := range s.channels {
			sum += float32(samples[f*s.channels+c])
		}
		s.mono = append(s.mono, sum)
	}
}

// trim drops input no later piece can reach.
func (s *Stretcher) trim() {
	drop := int(s.at) - s.reach
	if s.joined {
		drop = min(drop, s.follow)
	}
	drop = min(drop, len(s.mono))
	if drop < s.hop {
		return
	}
	s.in = s.in[:copy(s.in, s.in[drop*s.channels:])]
	s.mono = s.mono[:copy(s.mono, s.mono[drop:])]
	s.at -= float64(drop)
	s.follow -= drop
}

// match finds the start near at that carries on best from the last piece.
func (s *Stretcher) match(at int) int {
	low, high := max(0, at-s.reach), at+s.reach
	if s.follow >= low && s.follow <= high {
		return s.follow
	}
	best := s.closest(low, high, coarse)
	return s.closest(max(low, best-coarse+1), min(high, best+coarse-1), 1)
}

func (s *Stretcher) closest(low, high, step int) int {
	want := s.mono[s.follow : s.follow+s.hop]
	best, top := low, float32(math.Inf(-1))
	for from := low; from <= high; from += step {
		have := s.mono[from : from+s.hop]
		var like, power float32
		for i := 0; i < len(want); i += step {
			like += want[i] * have[i]
			power += have[i] * have[i]
		}
		score := like / float32(math.Sqrt(float64(power)+1))
		if score > top {
			best, top = from, score
		}
	}
	return best
}
