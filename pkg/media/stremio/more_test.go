package stremio

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestMoreAddsTheNextPageUntilTheCatalogEnds(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/manifest.json":
			_, _ = io.WriteString(
				w,
				`{"id":"x","name":"X","version":"1","resources":["catalog"],"types":["movie"],
				"catalogs":[{"type":"movie","id":"top","name":"Top",
				"extra":[{"name":"skip"},{"name":"genre","options":["Action","Drama"]}]}]}`,
			)
		case "/catalog/movie/top.json":
			_, _ = io.WriteString(w, `{"metas":[{"id":"a","name":"A"},{"id":"b","name":"B"}]}`)
		case "/catalog/movie/top/skip=2.json":
			_, _ = io.WriteString(w, `{"metas":[{"id":"b","name":"B"},{"id":"c","name":"C"}]}`)
		case "/catalog/movie/top/skip=3.json":
			_, _ = io.WriteString(w, `{"metas":[]}`)
		case "/catalog/movie/top/genre=Drama.json":
			_, _ = io.WriteString(w, `{"metas":[{"id":"d","name":"D"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := New(Options{
		Settings: &memory{c: schema.Stremio{Addons: []string{srv.URL + "/manifest.json"}}},
		Limits:   func() Limits { return Limits{Tallest: 1080} },
	})
	s.Open()
	eventually(t, "the manifest", func() bool { return s.Status() == Ready })
	r := s.Rows()[0]
	if g := r.Genres(); len(g) != 2 || g[1] != "Drama" {
		t.Fatalf("genres %v", g)
	}
	count := func(r Row) int {
		items, loaded, _ := s.Row(r)
		if !loaded {
			return -1
		}
		return len(items)
	}
	eventually(t, "the first page", func() bool { return count(r) == 2 })
	s.More(r)
	eventually(t, "the second page", func() bool { return !s.Paging(r) && count(r) == 3 })
	s.More(r)
	eventually(t, "the empty page", func() bool { return !s.Paging(r) })
	s.More(r)
	mu.Lock()
	all := strings.Join(asked, " ")
	mu.Unlock()
	if n := strings.Count(all, "skip="); n != 2 {
		t.Fatalf("asked for %d pages after the end: %v", n, all)
	}
	drama := r
	drama.Genre = "Drama"
	eventually(t, "the Drama row", func() bool { return count(drama) == 1 })
}
