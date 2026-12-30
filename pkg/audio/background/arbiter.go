package background

import (
	"fmt"
	"log/slog"
	"sync"
)

type Producer interface {
	Stand(down bool)
}

type AnnouncementMixer interface {
	MixAnnouncements() bool
}

type Hold int

const (
	Free Hold = iota
	Shared
	Exclusive
)

type Arbiter struct {
	mu       sync.Mutex
	playing  Producer
	paused   map[Producer]bool
	hold     Hold
	ducks    int
	sounding bool

	Ducked   func(on bool)
	Sounding func(on bool)
}

func (a *Arbiter) Paused(p Producer, on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.paused == nil {
		a.paused = map[Producer]bool{}
	}
	if on {
		a.paused[p] = true
	} else {
		delete(a.paused, p)
	}
	a.resound()
}

func (a *Arbiter) busy() bool {
	return a.hold != Free || a.playing != nil && !a.paused[a.playing]
}

func (a *Arbiter) resound() {
	on := a.busy()
	if on == a.sounding {
		return
	}
	a.sounding = on
	if a.Sounding != nil {
		a.Sounding(on)
	}
}

func (a *Arbiter) Took(p Producer) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if stood := a.playing; stood != nil && stood != p {
		slog.Debug("background handover", "from", kind(stood), "to", kind(p))
		stood.Stand(true)
	}
	a.playing = p
	a.tell()
	a.resound()
}

func (a *Arbiter) Gave(p Producer) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.playing == p {
		a.playing = nil
	}
	delete(a.paused, p)
	a.tell()
	a.resound()
}

func (a *Arbiter) Hold(h Hold) {
	a.mu.Lock()
	defer a.mu.Unlock()

	was := a.ducked()
	a.hold = h
	defer a.resound()
	if a.ducked() {
		a.reduck(was)
		a.tell()
		return
	}
	a.tell()
	a.reduck(was)
}

func (a *Arbiter) Owns(p Producer) bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.hold == Exclusive || a.hold == Shared && !mixes(p) {
		return false
	}
	return a.playing == nil || a.playing == p
}

func (a *Arbiter) Duck() (release func()) {
	a.mu.Lock()
	defer a.mu.Unlock()

	was := a.ducked()
	a.ducks++
	a.reduck(was)

	var once sync.Once
	return func() {
		once.Do(func() {
			a.mu.Lock()
			defer a.mu.Unlock()

			was := a.ducked()
			a.ducks--
			a.reduck(was)
		})
	}
}

func (a *Arbiter) ducked() bool { return a.ducks > 0 || a.hold == Shared }

func (a *Arbiter) reduck(was bool) {
	on := a.ducked()
	if on == was || a.Ducked == nil {
		return
	}
	a.Ducked(on)
}

func (a *Arbiter) Playing() Producer {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.playing
}

func (a *Arbiter) tell() {
	if p := a.playing; p != nil {
		p.Stand(a.hold == Exclusive || a.hold == Shared && !mixes(p))
	}
}

func mixes(p Producer) bool {
	m, ok := p.(AnnouncementMixer)
	return ok && m.MixAnnouncements()
}

func kind(p Producer) string {
	if p == nil {
		return "nothing"
	}
	return fmt.Sprintf("%T", p)
}
