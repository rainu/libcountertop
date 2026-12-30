package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func addonServer(
	t *testing.T,
	manifest string,
	routes map[string]string,
) (*httptest.Server, *[]string) {
	t.Helper()
	body, err := os.ReadFile("testdata/" + manifest)
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.EscapedPath())
		if r.URL.Path == "/cfg/manifest.json" {
			_, _ = w.Write(body)
			return
		}
		reply, ok := routes[r.URL.EscapedPath()]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return srv, &asked
}

func TestBaseTakesWhatPeoplePaste(t *testing.T) {
	for in, want := range map[string]string{
		"https://v3-cinemeta.strem.io/manifest.json":                                                         "https://v3-cinemeta.strem.io",
		"https://v3-cinemeta.strem.io/":                                                                      "https://v3-cinemeta.strem.io",
		"stremio://torrentio.example/key=abc/manifest.json":                                                  "https://torrentio.example/key=abc",
		" https://a.example/x%2Fy/manifest.json?x=1 ":                                                        "https://a.example/x%2Fy",
		"https://torrentio.example/language=vietnamese|debridoptions=nodownloadlinks|torbox=k/manifest.json": "https://torrentio.example/language=vietnamese|debridoptions=nodownloadlinks|torbox=k",
	} {
		got, err := Base(in)
		if err != nil || got != want {
			t.Errorf("Base(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ftp://a.example/manifest.json", "not a link"} {
		if _, err := Base(bad); err == nil {
			t.Errorf("Base(%q) took an address that isn't an addon", bad)
		}
	}
}

func TestHideKeepsKeysOutOfMessages(t *testing.T) {
	err := func() error {
		_, err := Base("ftp://torrentio.example/realdebrid=SECRET/manifest.json")
		return err
	}()
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("the error carries the addon's key: %v", err)
	}
}

func TestManifestReadsStringAndObjectResources(t *testing.T) {
	srv, _ := addonServer(t, "cinemeta.json", nil)
	a, err := Client{}.Manifest(context.Background(), srv.URL+"/cfg/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if a.Name() != "Cinemeta" || a.Base != srv.URL+"/cfg" {
		t.Fatalf("read %q at %q", a.Name(), a.Base)
	}
	switch {
	case !a.Serves(ResourceMeta, "movie", "tt0111161"):
		t.Error("Cinemeta should serve movie metadata for an IMDb id")
	case a.Serves(ResourceMeta, "movie", "kitsu:1"):
		t.Error("Cinemeta should not be asked about ids outside its prefixes")
	case a.Serves(ResourceStream, "movie", "tt0111161"):
		t.Error("Cinemeta serves no streams")
	case !a.Serves(ResourceCatalog, "series", ""):
		t.Error("Cinemeta has series catalogs")
	}
	if got := len(a.Rows()); got != 3 {
		t.Errorf("%d home rows, want 3 (the year catalog needs a genre)", got)
	}
	if got := len(a.Searches()); got != 2 {
		t.Errorf("%d search catalogs, want 2", got)
	}
}

func TestCatalogAsksWithEncodedExtras(t *testing.T) {
	srv, asked := addonServer(t, "cinemeta.json", map[string]string{
		"/cfg/catalog/movie/top/search=the%20matrix&skip=100.json": `{"metas":[
			{"id":"tt0133093","type":"movie","name":"The Matrix","imdbRating":8.7,"releaseInfo":1999},
			{"id":"","name":"broken"}]}`,
	})
	c := Client{}
	a, err := c.Manifest(context.Background(), srv.URL+"/cfg")
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Catalog(context.Background(), a, a.Manifest.Catalogs[0], 100, "the matrix")
	if err != nil {
		t.Fatalf("%v (asked %v)", err, *asked)
	}
	if len(got) != 1 || got[0].Name != "The Matrix" || got[0].Rating != "8.7" ||
		got[0].ReleaseInfo != "1999" {
		t.Fatalf("read %+v", got)
	}
}

func TestMetaOrdersSeasonsAndEpisodes(t *testing.T) {
	srv, _ := addonServer(t, "cinemeta.json", map[string]string{
		"/cfg/meta/series/tt0903747.json": `{"meta":{"id":"tt0903747","type":"series","name":"Breaking Bad",
			"videos":[
				{"id":"tt0903747:2:1","title":"Seven Thirty-Seven","season":2,"episode":1},
				{"id":"tt0903747:0:1","name":"Special","season":0,"episode":1},
				{"id":"tt0903747:1:2","title":"Cat's in the Bag","season":"1","episode":"2"},
				{"id":"tt0903747:1:1","title":"Pilot","season":1,"episode":1}]}}`,
	})
	c := Client{}
	a, _ := c.Manifest(context.Background(), srv.URL+"/cfg")
	m, err := c.Meta(context.Background(), a, "series", "tt0903747")
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Seasons(); len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 0 {
		t.Fatalf("seasons %v, want [1 2 0]", got)
	}
	eps := m.Episodes(1)
	if len(eps) != 2 || eps[0].Label() != "Pilot" || eps[1].ID != "tt0903747:1:2" {
		t.Fatalf("season 1 %+v", eps)
	}
	if _, err := c.Meta(context.Background(), a, "series", "tt404"); err != ErrNotFound {
		t.Fatalf("a missing item gave %v, want ErrNotFound", err)
	}
}

func TestAllStreamsKeepsOrderAndFailures(t *testing.T) {
	good, _ := addonServer(t, "streams.json", map[string]string{
		"/cfg/stream/movie/tt0133093.json": `{"streams":[{"name":"1080p","url":"https://cdn.example/m.mp4"}]}`,
	})
	var slowAsked atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "manifest.json") {
			body, _ := os.ReadFile("testdata/streams.json")
			_, _ = w.Write(body)
			return
		}
		slowAsked.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer slow.Close()
	meta, _ := addonServer(t, "cinemeta.json", nil)
	c := Client{}
	var addons []Addon
	for _, u := range []string{meta.URL + "/cfg", slow.URL, good.URL + "/cfg"} {
		a, err := c.Manifest(context.Background(), u)
		if err != nil {
			t.Fatal(err)
		}
		addons = append(addons, a)
	}
	found := c.AllStreams(context.Background(), addons, "movie", "tt0133093", 200*time.Millisecond)
	if len(found) != 2 {
		t.Fatalf("asked %d addons, want 2 (Cinemeta serves no streams)", len(found))
	}
	if found[0].Err == nil || slowAsked.Load() != 1 {
		t.Errorf("the slow addon should time out, got %v", found[0].Err)
	}
	if found[1].Err != nil || len(found[1].Streams) != 1 {
		t.Errorf("the good addon gave %+v", found[1])
	}
}

func TestStreamHintsRead(t *testing.T) {
	var s Stream
	err := json.Unmarshal([]byte(`{"url":"https://x.example/a.mkv","behaviorHints":{
		"notWebReady":true,"filename":"A.2024.1080p.mkv","videoSize":123,
		"proxyHeaders":{"request":{"User-Agent":"Stremio"}}}}`), &s)
	if err != nil {
		t.Fatal(err)
	}
	h := s.BehaviorHints
	if !h.NotWebReady || h.Filename == "" || h.VideoSize != 123 ||
		h.ProxyHeaders.Request["User-Agent"] != "Stremio" {
		t.Fatalf("read %+v", h)
	}
}

func TestRequestsCarryTheAgentAndTheAddressAsWritten(t *testing.T) {
	var agent, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent, path = r.UserAgent(), r.URL.RawPath
		if path == "" {
			path = r.URL.Path
		}
		body, _ := os.ReadFile("testdata/streams.json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	if _, err := (Client{Agent: testAgent}).Manifest(context.Background(),
		srv.URL+"/language=vietnamese|torbox=k/manifest.json"); err != nil {
		t.Fatal(err)
	}
	if agent != testAgent {
		t.Errorf("sent User-Agent %q, want %q", agent, testAgent)
	}
	if path != "/language=vietnamese|torbox=k/manifest.json" {
		t.Errorf("asked for %q, want the path as written", path)
	}
}
