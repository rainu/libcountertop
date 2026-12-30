package xtream

import (
	"slices"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

type onAir struct {
	channel Channel
	timer   *time.Timer
	told    bool
	shown   string
}

func airing(got []Programme, now time.Time) (Programme, bool) {
	for _, p := range got {
		if !now.Before(p.Start) && now.Before(p.End) {
			return p, true
		}
	}
	return Programme{}, false
}

func (s *Service) tune(ch Channel) {
	s.mu.Lock()
	if s.air != nil && s.air.timer != nil {
		s.air.timer.Stop()
	}
	s.air = &onAir{channel: ch}
	s.chosen = &ch
	s.mu.Unlock()
	s.retitle(true)
}

func (s *Service) Chose(ch Channel) {
	s.mu.Lock()
	s.chosen = &ch
	s.mu.Unlock()
}

func (s *Service) Carries(contentID string) (Channel, bool) {
	s.mu.Lock()
	ch, c := s.chosen, s.client
	s.mu.Unlock()
	if c == nil || contentID == "" {
		return Channel{}, false
	}
	if ch != nil && c.LiveURL(ch.ID) == contentID {
		return *ch, true
	}
	id, ok := c.LiveChannel(contentID)
	if !ok {
		return Channel{}, false
	}
	all, _, _ := s.Channels("")
	i := slices.IndexFunc(all, func(x Channel) bool { return x.ID == id })
	if i < 0 {
		return Channel{}, false
	}
	s.Chose(all[i])
	return all[i], true
}

func (s *Service) Media(ch Channel) (cast.Media, error) {
	c, err := s.signedIn()
	if err != nil {
		return cast.Media{}, err
	}
	got, _, _ := s.Guide(ch.ID, time.Now())
	md := titled(ch.Name, "", ch.Logo)
	if p, ok := airing(got, time.Now()); ok {
		md = titled(p.Title, ch.Name, ch.Logo)
	}
	media := liveMedia(c, ch, md)
	if media.ContentURL == "" {
		return cast.Media{}, ErrNoChannel
	}
	return media, nil
}

func (s *Service) guided(channel int64) ([]Programme, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, ok := s.guides[channel]
	if !ok {
		return nil, false
	}
	return sh.items, sh.loaded
}

func (s *Service) retitle(fetch bool) {
	s.mu.Lock()
	a := s.air
	s.mu.Unlock()
	if a == nil {
		return
	}
	key := ChannelKey(a.channel)
	if s.player.Playing() != key {
		s.mu.Lock()
		if s.air == a {
			if a.timer != nil {
				a.timer.Stop()
			}
			s.air = nil
		}
		s.mu.Unlock()
		return
	}

	now := time.Now()
	got, loaded := s.guided(a.channel.ID)
	if fetch {
		got, loaded, _ = s.Guide(a.channel.ID, now)
	}
	p, ok := airing(got, now)

	s.mu.Lock()
	if s.air != a {
		s.mu.Unlock()
		return
	}
	tell := !a.told || a.shown != p.Title
	a.told, a.shown = true, p.Title
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	switch {
	case ok:
		a.timer = time.AfterFunc(p.End.Sub(now), func() { s.retitle(true) })
	case loaded:
		a.timer = time.AfterFunc(guideRetry, func() { s.retitle(true) })
	}
	s.mu.Unlock()

	if !tell {
		return
	}
	md := titled(a.channel.Name, "", a.channel.Logo)
	if ok {
		md = titled(p.Title, a.channel.Name, a.channel.Logo)
	}
	s.player.describe(key, md)
}
