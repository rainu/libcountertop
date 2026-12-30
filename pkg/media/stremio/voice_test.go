package stremio

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestFindPicksWhatWasSaid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_, _ = io.WriteString(w, `{"id":"x","name":"X","version":"1","resources":["catalog"],
				"types":["movie"],"catalogs":[{"type":"movie","id":"top","name":"Top",
				"extra":[{"name":"search"}]}]}`)
		case "/catalog/movie/top/search=dune part two.json":
			_, _ = io.WriteString(w, `{"metas":[{"id":"tt1160419","type":"movie","name":"Dune"},
				{"id":"tt15239678","type":"movie","name":"Dune: Part Two"}]}`)
		case "/catalog/movie/top/search=dun.json":
			_, _ = io.WriteString(w, `{"metas":[{"id":"tt1160419","type":"movie","name":"Dune"}]}`)
		case "/catalog/movie/top/search=nothing.json":
			_, _ = io.WriteString(w, `{"metas":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	settings := &memory{c: schema.Stremio{
		Addons: []string{srv.URL + "/manifest.json"},
		Watching: []Watched{{
			Key: "tt31038430:1:2", Type: "series", ID: "tt31038430", Name: "The Hunting Wives",
			Season: 1, Episode: 2, At: 600,
		}},
	}}
	s := New(Options{Settings: settings, Limits: func() Limits { return Limits{Tallest: 1080} }})

	got, err := s.Find(t.Context(), "the hunting wives")
	if err != nil || got.Item.ID != "tt31038430" || got.Season != 1 {
		t.Fatalf("from Continue watching: %+v %v", got, err)
	}
	got, err = s.Find(t.Context(), "dune part two")
	if err != nil || got.Item.ID != "tt15239678" || got.Season != -1 {
		t.Fatalf("closest name: %+v %v", got, err)
	}
	got, err = s.Find(t.Context(), "dun")
	if err != nil || got.Item.ID != "tt1160419" {
		t.Fatalf("first result: %+v %v", got, err)
	}
	if _, err := s.Find(t.Context(), "nothing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nothing found: %v", err)
	}
	empty := New(Options{Settings: &memory{}, Limits: func() Limits { return Limits{} }})
	if _, err := empty.Find(t.Context(), "dune"); !errors.Is(err, errNoAddons) {
		t.Fatalf("no addons: %v", err)
	}
	a := s.VoiceAction(func() bool { return true })
	if a.Name != ActionName || len(a.Triggers) != 2 {
		t.Fatalf("action %+v", a)
	}
}
