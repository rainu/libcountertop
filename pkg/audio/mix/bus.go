package mix

import (
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/stretch"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type Bus struct {
	mu    sync.Mutex
	lanes map[schema.Stream]*lane
	src   Source

	Ramp int

	srcBuf []int16
	parts  []Part
}

type Part struct {
	Stream  schema.Stream
	Samples []int16
	Level   float32
}

type lane struct {
	Queue
	gain    float32
	duck    float32
	ducked  float32
	muted   bool
	heard   time.Time
	speed   float64
	stretch *stretch.Stretcher
	fast    []int16

	pulled uint64
	marks  [kept]mark
	marked int
}

const kept = 256

type mark struct {
	at     uint64
	span   int
	before uint64
	got    int
}

func (l *lane) remember(m mark) {
	l.marks[l.marked%kept] = m
	l.marked++
}

func (l *lane) heardAt(frame uint64, channels int) uint64 {
	for i := range min(l.marked, kept) {
		m := l.marks[(l.marked-1-i)%kept]
		if frame < m.at {
			continue
		}
		into := (frame - m.at) * uint64(channels)
		if m.span == 0 || into >= uint64(m.span) {
			return m.before + uint64(m.got)
		}
		return m.before + uint64(m.got)*into/uint64(m.span)
	}
	if l.marked == 0 {
		return 0
	}
	return l.marks[(l.marked-min(l.marked, kept))%kept].before
}

func (l *lane) level() float32 {
	if l.muted {
		return 0
	}
	return l.gain
}

func advance(from, to float32, samples, ramp int) float32 {
	if samples <= 0 || from == to {
		return from
	}
	step := float32(samples)
	if ramp > 0 {
		step /= float32(ramp)
	}
	if from < to {
		return min(from+step, to)
	}
	return max(from-step, to)
}

func ramp(samples []int16, from, to float32, ramp int) float32 {
	if from == 1 && to == 1 {
		return 1
	}
	step := float32(1)
	if ramp > 0 {
		step = 1 / float32(ramp)
	}
	g := from
	for i, v := range samples {
		switch {
		case g < to:
			g = min(g+step, to)
		case g > to:
			g = max(g-step, to)
		}
		samples[i] = int16(float32(v) * g)
	}
	return g
}

func (l *lane) next(n int) []int16 {
	if l.stretch == nil {
		chunk := l.Next(n)
		l.pulled += uint64(len(chunk))
		return chunk
	}
	if l.speed == 1 {
		held, rest := l.stretch.Held(), l.stretch.Settle()
		l.stretch = nil
		l.Return(rest)
		chunk := l.Next(n)
		l.pulled += uint64(max(0, held-len(rest)+len(chunk)))
		return chunk
	}
	if cap(l.fast) < n {
		l.fast = make([]int16, n)
	}
	taken, held := 0, l.stretch.Held()
	out := l.fast[:n]
	out = out[:l.stretch.Read(out, l.speed, func(k int) []int16 {
		raw := l.Next(k)
		taken += len(raw)
		return raw
	})]
	l.pulled += uint64(max(0, taken+held-l.stretch.Held()))
	return out
}

// take gives up everything not played yet, what the stretcher holds included.
func (l *lane) take() []int16 {
	if l.stretch == nil {
		return l.Take()
	}
	return append(l.stretch.Rest(), l.Take()...)
}

func (l *lane) clear() {
	l.Clear()
	if l.stretch != nil {
		l.stretch.Reset()
	}
}

func (l *lane) length() int {
	if l.stretch == nil {
		return l.Len()
	}
	return l.stretch.Held() + l.Len()
}

func (b *Bus) lane(s schema.Stream) *lane {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s)
}

func (b *Bus) held(s schema.Stream) *lane {
	if b.lanes == nil {
		b.lanes = map[schema.Stream]*lane{}
	}
	l, ok := b.lanes[s]
	if !ok {
		l = &lane{gain: 1, duck: 1, ducked: 1}
		b.lanes[s] = l
	}
	return l
}

func (b *Bus) Push(s schema.Stream, samples []int16) { b.lane(s).Push(samples) }

func (b *Bus) Overlay(s schema.Stream, samples []int16) { b.lane(s).Overlay(samples) }

func (b *Bus) Take(s schema.Stream) []int16 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s).take()
}

func (b *Bus) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, l := range b.lanes {
		l.clear()
	}
}

func (b *Bus) ClearStream(s schema.Stream) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held(s).clear()
}

func (b *Bus) StreamLen(s schema.Stream) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s).length()
}

func (b *Bus) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	var most int
	for _, l := range b.lanes {
		most = max(most, l.length())
	}
	return most
}

func (b *Bus) SetGain(s schema.Stream, gain float32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held(s).gain = max(gain, 0)
}

func (b *Bus) Duck(s schema.Stream, gain float32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held(s).duck = max(gain, 0)
}

// SetSpeed plays a stream faster or slower at its own pitch; 1 is normal.
func (b *Bus) SetSpeed(s schema.Stream, speed float64, rate, channels int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	l := b.held(s)
	l.speed = speed
	if speed != 1 && l.stretch == nil {
		l.stretch = stretch.New(rate, channels)
	}
}

func (b *Bus) Gain(s schema.Stream) float32 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s).level()
}

func (b *Bus) Mute(s schema.Stream, on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held(s).muted = on
}

func (b *Bus) Muted(s schema.Stream) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s).muted
}

func (b *Bus) Heard(s schema.Stream, within time.Duration) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	l, ok := b.lanes[s]
	return ok && !l.heard.IsZero() && time.Since(l.heard) <= within
}

func (b *Bus) Pulled(s schema.Stream) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s).pulled
}

func (b *Bus) HeardAt(s schema.Stream, frame uint64, channels int) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held(s).heardAt(frame, channels)
}

func (b *Bus) Attach(src Source) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.src = src
}

func (b *Bus) Next(at uint64, out []int32) (queued int, rendered bool) {
	queued, rendered = b.gather(at, len(out))
	b.sum(out)
	return queued, rendered
}

// Parts and their samples are reused by the next call.
func (b *Bus) Parts(at uint64, n int) (parts []Part, queued int, rendered bool) {
	queued, rendered = b.gather(at, n)
	return b.parts, queued, rendered
}

func (b *Bus) gather(at uint64, n int) (queued int, rendered bool) {
	b.parts = b.parts[:0]
	now := time.Now()
	b.mu.Lock()
	silent := b.held(schema.StreamMain).muted
	level := func(l *lane) float32 {
		if silent {
			return 0
		}
		return l.level()
	}
	media := b.held(schema.StreamMedia)
	from := media.ducked
	for s, l := range b.lanes {
		before := l.pulled
		chunk := l.next(n)
		l.remember(mark{at: at, span: n, before: before, got: int(l.pulled - before)})
		queued = max(queued, len(chunk))
		start := l.ducked
		l.ducked = ramp(chunk, start, l.duck, b.Ramp)
		l.ducked = advance(l.ducked, l.duck, n-len(chunk), b.Ramp)
		if len(chunk) > 0 {
			b.parts = append(b.parts, Part{Stream: s, Samples: chunk, Level: level(l)})
			l.heard = now
		}
	}
	src, gain, duck, ramping := b.src, level(media), media.duck, b.Ramp
	if src != nil {
		media.heard = now
	}
	b.mu.Unlock()

	if src == nil {
		return queued, false
	}
	if cap(b.srcBuf) < n {
		b.srcBuf = make([]int16, n)
	}
	buf := b.srcBuf[:n]
	clear(buf)
	src.Render(at, buf)
	ramp(buf, from, duck, ramping)
	b.parts = append(b.parts, Part{Stream: schema.StreamMedia, Samples: buf, Level: gain})
	return queued, true
}

func (b *Bus) sum(out []int32) {
	clear(out)
	for _, p := range b.parts {
		add(out, p.Samples, p.Level)
	}
}

func add(into []int32, samples []int16, gain float32) {
	switch gain {
	case 0:
	case 1:
		for i, v := range samples {
			into[i] += int32(v)
		}
	default:
		for i, v := range samples {
			into[i] += int32(float32(v) * gain)
		}
	}
}
