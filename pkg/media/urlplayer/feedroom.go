package urlplayer

import (
	"slices"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/playback"
)

// Chromium's limits for Cast devices, media/base/demuxer_memory_limit_cast.cc.
const (
	soundRoom   = 2 << 20
	pictureRoom = 30 << 20
	hevcRoom    = 80 << 20
)

type Room struct {
	Full     bool
	Buffered []Range
}

// Trim drops what was played before at from each lane over its limit, and tells which are still full.
func (f *Feed) Trim(at time.Duration) map[int]Room {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[int]Room, len(f.lanes))
	for id, l := range f.lanes {
		l.trim(at, l.room())
		out[id] = Room{Full: l.size() >= l.room(), Buffered: l.buffered()}
	}
	return out
}

// Empty lets go of everything fed, for a feed nothing plays any more.
func (f *Feed) Empty() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.lanes)
	f.changed.Broadcast()
}

func (l *lane) room() int {
	switch {
	case !l.video:
		return soundRoom
	case l.config != nil && l.config.codec != playback.H264:
		return hevcRoom
	}
	return pictureRoom
}

func (l *lane) size() int {
	n := len(l.held)
	for _, s := range l.samples {
		n += len(s.data)
	}
	return n
}

func (l *lane) trim(at time.Duration, room int) {
	over := l.size() - room
	if over < 0 {
		return
	}
	playing, buffered := l.key(at)
	if !buffered {
		playing = slices.IndexFunc(l.samples, func(s fed) bool { return s.at > at })
		if playing < 0 {
			playing = len(l.samples)
		}
	}
	front, freed := 0, 0
	for front < playing && (freed <= over || !l.samples[front].key) {
		freed += len(l.samples[front].data)
		front++
	}
	back := len(l.samples)
	for !buffered && back > front && (freed <= over || !l.samples[back].key) {
		back--
		freed += len(l.samples[back].data)
		if freed > over && l.samples[back].key {
			break
		}
	}
	l.samples = slices.Clone(l.samples[front:back])
}
