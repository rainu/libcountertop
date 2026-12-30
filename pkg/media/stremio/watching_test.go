package stremio

import (
	"context"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestPlacesOutlastARestart(t *testing.T) {
	settings := &memory{c: schema.Stremio{Addons: []string{schema.Cinemeta}}}
	s := New(Options{Settings: settings, Limits: func() Limits { return Limits{Tallest: 1080} }})
	stop := func(m Meta, v *Video, at, length time.Duration) {
		_, cancel := context.WithCancel(context.Background())
		now := &playing{key: Key(m, v), cancel: cancel, meta: m, video: v, at: at, length: length}
		s.player.mu.Lock()
		s.player.playing = now
		s.player.mu.Unlock()
		s.player.end(now, now.nearEnd())
	}
	dune := Meta{ID: "tt1160419", Type: "movie", Name: "Dune", Poster: "https://img.example/d.jpg"}
	wives := Meta{ID: "tt31038430", Type: "series", Name: "The Hunting Wives"}
	stop(dune, nil, 30*time.Minute, 155*time.Minute)
	stop(wives, &Video{ID: "tt31038430:1:1", Season: 1, Episode: 1}, 20*time.Minute, 50*time.Minute)
	stop(wives, &Video{ID: "tt31038430:1:2", Season: 1, Episode: 2, Title: "Knockin' Boots"},
		12*time.Minute, 50*time.Minute)

	got := s.Watching()
	if len(got) != 2 || got[0].Key != "tt31038430:1:2" || got[0].Episode != 2 ||
		got[1].Key != "tt1160419" || got[1].At != 1800 || got[1].Length != 9300 {
		t.Fatalf("watching %+v", got)
	}
	if Left(got[1]) != 125*time.Minute || Opens(got[0]).ID != "tt31038430" {
		t.Fatalf("left %v, opens %+v", Left(got[1]), Opens(got[0]))
	}

	again := New(
		Options{Settings: settings, Limits: func() Limits { return Limits{Tallest: 1080} }},
	)
	if at := again.Player().Resume("tt1160419"); at != 30*time.Minute {
		t.Fatalf("after a restart Dune resumes at %v", at)
	}
	again.Player().Forget("tt1160419")
	if w := again.Watching(); len(w) != 1 || w[0].ID != "tt31038430" {
		t.Fatalf("after forgetting Dune %+v", w)
	}
	stop(wives, &Video{ID: "tt31038430:1:2", Season: 1, Episode: 2}, 49*time.Minute, 50*time.Minute)
	if w := s.Watching(); len(w) != 0 {
		t.Fatalf("an episode watched to its end stayed: %+v", w)
	}
}
