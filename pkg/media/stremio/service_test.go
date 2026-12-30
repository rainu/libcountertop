package stremio

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type memory struct {
	mu sync.Mutex
	c  schema.Stremio
}

func (m *memory) Read() schema.Stremio {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.c.Clone()
}

func (m *memory) Update(change func(*schema.Stremio)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(&m.c)
	return nil
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for range 200 {
		if done() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never happened", what)
}

func TestServiceReadsAddonsAndPicksStreams(t *testing.T) {
	meta, _ := addonServer(t, "cinemeta.json", map[string]string{
		"/cfg/catalog/movie/top.json": `{"metas":[{"id":"tt0133093","type":"movie","name":"The Matrix"}]}`,
		"/cfg/meta/movie/tt0133093.json": `{"meta":{"id":"tt0133093","type":"movie",
			"name":"The Matrix","description":"A hacker learns the truth."}}`,
	})
	streams, _ := addonServer(t, "streams.json", map[string]string{
		"/cfg/stream/movie/tt0133093.json": `{"streams":[
			{"title":"The.Matrix.1999.2160p.HDR.x265","url":"https://cdn.example/4k.mkv"},
			{"title":"The.Matrix.1999.1080p.x264","url":"https://cdn.example/1080.mp4"},
			{"title":"The Matrix 1080p","infoHash":"abc"}]}`,
	})
	gone := httptest.NewServer(http.NotFoundHandler())
	defer gone.Close()
	settings := &memory{c: schema.Stremio{Addons: []string{
		meta.URL + "/cfg/manifest.json", gone.URL + "/manifest.json", streams.URL + "/cfg",
	}}}
	s := New(Options{
		Settings: settings,
		Limits:   func() Limits { return Limits{Tallest: Standard(1088), TenBit: true} },
	})
	s.Open()
	eventually(t, "reading the manifests", func() bool { return s.Status() != Loading })
	if s.Status() != Ready || len(s.Addons()) != 2 || len(s.Broken()) != 1 {
		t.Fatalf("status %d, %d addons, broken %v", s.Status(), len(s.Addons()), s.Broken())
	}
	rows := s.Rows()
	if len(rows) != 3 || rows[0].Catalog.ID != "top" {
		t.Fatalf("rows %+v", rows)
	}
	var items []Preview
	eventually(t, "the first row", func() bool {
		got, loaded, _ := s.Row(rows[0])
		items = got
		return loaded
	})
	if len(items) != 1 {
		t.Fatalf("row %+v", items)
	}
	eventually(t, "the metadata", func() bool {
		m, loaded, _ := s.Meta(items[0])
		return loaded && m.Description != ""
	})
	var p Picked
	eventually(t, "the streams", func() bool {
		got, loaded := s.Streams("movie", "tt0133093")
		p = got
		return loaded
	})
	if p.Asked != 1 || len(p.Kept) != 1 || p.Kept[0].Stream.URL != "https://cdn.example/1080.mp4" ||
		len(p.Left) != 2 {
		t.Fatalf("picked %+v", p)
	}
}

func TestAFailedRowIsAskedForAgain(t *testing.T) {
	meta, _ := addonServer(t, "cinemeta.json", nil)
	var down atomic.Bool
	down.Store(true)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/catalog/") {
			if down.Load() {
				http.Error(w, "down", http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(`{"metas":[{"id":"tt1","type":"movie","name":"Dune"}]}`))
			return
		}
		http.Redirect(w, r, meta.URL+r.URL.Path, http.StatusFound)
	}))
	defer front.Close()
	s := New(Options{Settings: &memory{
		c: schema.Stremio{Addons: []string{front.URL + "/cfg/manifest.json"}},
	}})
	s.Open()
	eventually(t, "reading the manifest", func() bool { return s.Status() == Ready })
	row := s.Rows()[0]
	eventually(t, "the failure", func() bool {
		_, loaded, err := s.Row(row)
		return loaded && err != nil
	})
	down.Store(false)
	s.RetryFailed()
	eventually(t, "the row", func() bool {
		items, _, err := s.Row(row)
		return err == nil && len(items) == 1
	})
}

func TestSavingNewAddonsReadsThemAgain(t *testing.T) {
	meta, _ := addonServer(t, "cinemeta.json", nil)
	settings := &memory{}
	s := New(Options{Settings: settings})
	if s.Status() != NoAddons {
		t.Fatalf("status %d with no addons", s.Status())
	}
	if err := s.Settings().Change("addons", "  "+meta.URL+"/cfg/manifest.json\n"+
		meta.URL+"/cfg  "); err != nil {
		t.Fatal(err)
	}
	if got := settings.Read().Addons; len(got) != 1 {
		t.Fatalf("saved %v, want the one addon once", got)
	}
	eventually(t, "reading the saved addon", func() bool { return s.Status() == Ready })
}

func TestStandardHeights(t *testing.T) {
	for in, want := range map[int]int{1088: 1080, 2160: 2160, 720: 720, 1200: 1080, 300: 300} {
		if got := Standard(in); got != want {
			t.Errorf("Standard(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestContentTypeFromName(t *testing.T) {
	for url, want := range map[string]string{
		"https://x.example/a/b.mkv?token=1": "video/x-matroska",
		"https://x.example/master.m3u8":     hlsType,
		"https://x.example/play/123":        "",
	} {
		if got := contentType(Stream{URL: url}); got != want {
			t.Errorf("%s: %q, want %q", url, got, want)
		}
	}
}

func TestOnlyStreamAddonsStillGetCatalogs(t *testing.T) {
	meta, _ := addonServer(t, "cinemeta.json", nil)
	gone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer gone.Close()
	s := New(Options{
		Settings: &memory{c: schema.Stremio{Addons: []string{gone.URL + "/manifest.json"}}},
		Fallback: meta.URL + "/cfg/manifest.json",
	})
	s.Open()
	eventually(t, "reading the manifests", func() bool { return s.Status() != Loading })
	if s.Status() != Ready || len(s.Rows()) == 0 || len(s.Broken()) != 1 {
		t.Fatalf("status %d, %d rows, broken %v", s.Status(), len(s.Rows()), s.Broken())
	}
}

func TestADebridCloudCatalogStillBringsCinemetaFirst(t *testing.T) {
	meta, _ := addonServer(t, "cinemeta.json", nil)
	debrid, _ := addonServer(t, "debrid.json", nil)
	s := New(Options{
		Settings: &memory{c: schema.Stremio{Addons: []string{debrid.URL + "/cfg"}}},
		Fallback: meta.URL + "/cfg/manifest.json",
	})
	s.Open()
	eventually(t, "reading the manifests", func() bool { return s.Status() != Loading })
	rows := s.Rows()
	if len(rows) != 4 || rows[0].Addon.Name() != "Cinemeta" || rows[3].Catalog.ID != "cloud" {
		t.Fatalf("rows %+v", rows)
	}
}
