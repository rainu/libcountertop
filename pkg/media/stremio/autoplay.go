package stremio

import (
	"context"
	"log/slog"
	"slices"

	"github.com/ygelfand/libcountertop/pkg/fetch"
)

const backupCount = 3

func (s *Service) backups(m Meta, v *Video, c Choice) []Choice {
	kind := m.Type
	if v != nil && kind == "" {
		kind = "series"
	}
	s.mu.Lock()
	sh := s.streams[kind+"|"+Key(m, v)]
	var kept []Choice
	if sh != nil && len(sh.items) > 0 {
		kept = sh.items[0].Kept
	}
	s.mu.Unlock()
	return after(kept, c)
}

func after(kept []Choice, c Choice) []Choice {
	i := slices.IndexFunc(kept, func(k Choice) bool { return k.Stream.URL == c.Stream.URL })
	var out []Choice
	for _, k := range kept[i+1:] {
		if k.Stream.URL == c.Stream.URL {
			continue
		}
		out = append(out, k)
		if len(out) == backupCount {
			break
		}
	}
	return out
}

func nextVideo(m Meta, v Video) (Video, bool) {
	eps := m.Episodes(int(v.Season))
	i := slices.IndexFunc(eps, func(e Video) bool { return e.ID == v.ID })
	if i >= 0 && i+1 < len(eps) {
		return eps[i+1], true
	}
	if v.Season == 0 {
		return Video{}, false
	}
	seasons := m.Seasons()
	j := slices.Index(seasons, int(v.Season))
	if j < 0 || j+1 >= len(seasons) || seasons[j+1] == 0 {
		return Video{}, false
	}
	if next := m.Episodes(seasons[j+1]); len(next) > 0 {
		return next[0], true
	}
	return Video{}, false
}

func (s *Service) playNext(m Meta, v Video, before Choice) {
	next, ok := nextVideo(m, v)
	if !ok {
		return
	}
	kind := m.Type
	if kind == "" {
		kind = "series"
	}
	ctx, cancel := context.WithTimeout(context.Background(), streamWait+callTime)
	defer cancel()
	found := s.client.AllStreams(ctx, s.Addons(), kind, next.ID, streamWait)
	var l Limits
	if s.o.Limits != nil {
		l = s.o.Limits()
	}
	kept, _ := Pick(found, l, wanted())
	if len(kept) == 0 {
		slog.Info("stremio next episode has no stream", "id", next.ID)
		return
	}
	i := 0
	if g := before.Stream.BehaviorHints.BingeGroup; g != "" {
		if j := slices.IndexFunc(kept, func(k Choice) bool {
			return k.Stream.BehaviorHints.BingeGroup == g
		}); j >= 0 {
			i = j
		}
	}
	slog.Info("stremio plays the next episode", "id", next.ID, "same_release", i > 0 ||
		(before.Stream.BehaviorHints.BingeGroup != "" &&
			kept[0].Stream.BehaviorHints.BingeGroup == before.Stream.BehaviorHints.BingeGroup))
	if err := s.start(kept[i], m, &next, after(kept, kept[i])); err != nil {
		slog.Warn("stremio next episode", "err", fetch.Bare(err))
	}
}
