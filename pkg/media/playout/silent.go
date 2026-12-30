package playout

import (
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/media/pcm"
)

// NewSilent keeps the ordinary playback clock and EOF handling, but discards
// audio and never claims the foreground media session or speaker volume.
func NewSilent(screen Screen) *Output {
	return New(Options{
		Queue: &silentQueue{
			now: time.Now,
		}, Rate: 48000, Channels: 2, MaxAhead: 250 * time.Millisecond,
		Media: func() Media { return silentMedia{} },
		Took:  func(pcm.Producer) {}, Gave: func(pcm.Producer) {}, Screen: screen,
	})
}

type silentMedia struct{}

func (silentMedia) Began(nowplaying.Source)    {}
func (silentMedia) Present(nowplaying.Source)  {}
func (silentMedia) Ended(nowplaying.Source)    {}
func (silentMedia) Release(nowplaying.Source)  {}
func (silentMedia) External(nowplaying.Source) {}
func (silentMedia) Changed()                   {}

type silentQueue struct {
	mu      sync.Mutex
	now     func() time.Time
	touched time.Time
	pending time.Duration
	speed   float64
	pulled  uint64
	heard   uint64
}

func (q *silentQueue) update() {
	now := q.now()
	if !q.touched.IsZero() {
		was := q.pending
		q.pending = max(0, q.pending-time.Duration(float64(now.Sub(q.touched))*max(q.speed, 1)))
		q.heard += uint64((was - q.pending) * 48000 / time.Second)
	}
	q.touched = now
}
func (q *silentQueue) Play(s []int16) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.update()
	q.pending += time.Duration(len(s)/2) * time.Second / 48000
	q.pulled += uint64(len(s) / 2)
}
func (q *silentQueue) Queued() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.update()
	return int((q.pending*48000 + time.Second - 1) / time.Second)
}
func (q *silentQueue) Take() []int16 {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.update()
	n := int((q.pending*48000 + time.Second - 1) / time.Second)
	q.pending = 0
	return make([]int16, n*2)
}

func (q *silentQueue) Drain()               { q.mu.Lock(); defer q.mu.Unlock(); q.pending = 0; q.touched = q.now() }
func (q *silentQueue) Adjust(func([]int16)) {}

// Speed changes only the discard clock; silent playback never touches a mixer.
func (q *silentQueue) Speed(times float64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.update()
	q.speed = max(times, 1)
}

// Duck is intentionally inert: this queue discards audio without a mixer.
func (q *silentQueue) Duck(float32) {}

func (q *silentQueue) Pulled() uint64 { q.mu.Lock(); defer q.mu.Unlock(); return q.pulled }

func (q *silentQueue) Heard() uint64 { q.mu.Lock(); defer q.mu.Unlock(); q.update(); return q.heard }
