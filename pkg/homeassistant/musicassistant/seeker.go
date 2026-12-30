package musicassistant

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/homeassistant"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const seekAction = "media_player.media_seek"

var errNoPlayer = errors.New("musicassistant: no player for this device")

type SeekHA interface {
	Perform(ctx context.Context, action string, data, templates map[string]string) error
	MusicPlayers(ctx context.Context, player string) ([]homeassistant.MusicSpeaker, error)
}

type SeekerOptions struct {
	HA      SeekHA
	Player  func() string
	Changed func()
}

type Seeker struct {
	o SeekerOptions

	mu     sync.Mutex
	entity string
	asking bool
	fails  int
	until  time.Time
}

func NewSeeker(o SeekerOptions) *Seeker { return &Seeker{o: o} }

// Ready reports whether this device's Music Assistant entity is known, and looks it up when it is not.
func (s *Seeker) Ready() bool {
	s.mu.Lock()
	known := s.entity != ""
	ask := !known && !s.asking && time.Now().After(s.until)
	if ask {
		s.asking = true
	}
	s.mu.Unlock()
	if ask {
		safe.Go("music assistant player", s.find)
	}
	return known
}

func (s *Seeker) Seek(to time.Duration) {
	s.mu.Lock()
	entity := s.entity
	s.mu.Unlock()
	if entity == "" {
		return
	}
	safe.Go("music assistant seek", func() { s.seek(entity, to) })
}

func (s *Seeker) seek(entity string, to time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), askTime)
	defer cancel()
	at := strconv.Itoa(int(max(to, 0).Seconds()))
	err := s.o.HA.Perform(ctx, seekAction, map[string]string{"entity_id": entity},
		map[string]string{"seek_position": "{{ " + at + " }}"})
	slog.Debug("music assistant seek", "entity", entity, "to", at, "err", err)
	if err == nil {
		return
	}
	slog.Warn("seeking in music assistant", "err", err)
	s.mu.Lock()
	s.entity = ""
	s.mu.Unlock()
	s.changed()
}

func (s *Seeker) find() {
	ctx, cancel := context.WithTimeout(context.Background(), askTime)
	defer cancel()
	found, err := s.o.HA.MusicPlayers(ctx, s.o.Player())
	entity := ""
	for _, f := range found {
		if f.Mine {
			entity = f.Entity
		}
	}
	if err == nil && entity == "" {
		err = errNoPlayer
	}
	s.mu.Lock()
	s.asking = false
	if err != nil {
		s.fails++
		s.until = time.Now().Add(backoff(s.fails, err))
	} else {
		s.entity, s.fails, s.until = entity, 0, time.Time{}
	}
	s.mu.Unlock()
	slog.Debug("music assistant player", "entity", entity, "err", err)
	s.changed()
}

func (s *Seeker) changed() {
	if s.o.Changed != nil {
		s.o.Changed()
	}
}
