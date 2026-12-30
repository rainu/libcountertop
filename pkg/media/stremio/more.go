package stremio

import (
	"context"
	"log/slog"
	"time"

	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const rowMost = 300

func (s *Service) More(r Row) {
	if !r.Catalog.Takes("skip") {
		return
	}
	s.mu.Lock()
	sh := s.rows[r.Key()]
	if s.status != Ready || sh == nil || !sh.loaded || sh.busy || sh.end || sh.err != nil ||
		len(sh.items) == 0 || len(sh.items) >= rowMost {
		s.mu.Unlock()
		return
	}
	sh.busy = true
	skip, generation := len(sh.items), s.generation
	s.mu.Unlock()
	s.redraw()
	safe.Go("stremio more", func() {
		ctx, cancel := context.WithTimeout(context.Background(), callTime)
		got, err := s.client.Page(ctx, r.Addon, r.Catalog, Page{Skip: skip, Genre: r.Genre})
		cancel()
		s.mu.Lock()
		if generation == s.generation {
			sh.busy = false
			if err != nil {
				slog.Warn("stremio more", "err", err)
			} else {
				added := addNew(&sh.items, got)
				sh.end = added == 0 || len(sh.items) >= rowMost
				sh.at = time.Now()
			}
		}
		s.mu.Unlock()
		s.redraw()
	})
}

func (s *Service) Paging(r Row) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh := s.rows[r.Key()]
	return sh != nil && sh.loaded && sh.busy
}

func addNew(list *[]Preview, got []Preview) int {
	seen := make(map[string]bool, len(*list))
	for _, it := range *list {
		seen[it.ID] = true
	}
	added := 0
	for _, it := range got {
		if seen[it.ID] || len(*list) >= rowMost {
			continue
		}
		seen[it.ID] = true
		*list = append(*list, it)
		added++
	}
	return added
}
