package photos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func feedConfig(raw string) schema.Photos {
	c := schema.DefaultPhotos()
	c.Feed = schema.JSONFeed{Enabled: true, URL: raw}
	c.AppSource = schema.SourceFeed
	return c
}
func TestJSONFeedRankedPaginationThroughSharedLibrary(t *testing.T) {
	pages, downloads := 0, 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/image/") {
			downloads++
			if _, err := w.Write(twoTone(8, 4)); err != nil {
				t.Errorf("fixture operation failed: %v", err)
			}
			return
		}
		pages++
		page := 0
		if _, err := fmt.Sscanf(r.URL.Path, "/page/%d", &page); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
		items := []any{}
		for i := range 30 {
			n := page*30 + i
			items = append(
				items,
				map[string]any{
					"id": fmt.Sprint(n),
					"attachments": []any{
						map[string]any{
							"url":       fmt.Sprintf("%s/image/%d?signature=opaque", srv.URL, n),
							"mime_type": "image/jpeg",
						},
					},
				},
			)
		}
		next := ""
		if page < 3 {
			next = fmt.Sprintf("%s/page/%d", srv.URL, page+1)
		}
		if err := json.NewEncoder(w).
			Encode(map[string]any{"version": "https://jsonfeed.org/version/1.1", "title": "Ranked", "items": items, "next_url": next}); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
	}))
	defer srv.Close()
	l, _ := library(t, feedConfig(srv.URL+"/page/0?query=ordinary"), t.TempDir())
	app := l.Source("app")
	l.step(context.Background())
	if pages != 1 || downloads != 4 {
		t.Fatalf("eager fetch: pages=%d downloads=%d", pages, downloads)
	}
	for i := range 120 {
		l.step(context.Background())
		p, ok := app.Next()
		if !ok {
			t.Fatalf("missing ranked item %d, state %+v", i, l.State("feed"))
		}
		// IDs end in their sequential (1-based) attachment position, irrespective of pages.
		if !strings.HasSuffix(p.ID, fmt.Sprintf("-%06x", i+1)) {
			t.Fatalf("out of order at %d: %s", i, p.ID)
		}
		if len(l.feedLibrary.ready) > 8 || len(l.feedLibrary.feeds[0].deck) > 48 {
			t.Fatal("unbounded cache/deck")
		}
	}
	l.step(context.Background())
	if first, ok := app.Next(); !ok || !strings.HasSuffix(first.ID, "-000001") {
		t.Fatal("complete ranked traversal did not restart from the first page")
	}
	if pages != 5 || downloads != 124 {
		t.Fatalf("pages %d downloads %d", pages, downloads)
	}
}
func TestJSONFeedMixedMediaAndBadLinks(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good":
			if _, err := w.Write(twoTone(8, 4)); err != nil {
				t.Errorf("fixture operation failed: %v", err)
			}
		case "/expired":
			http.Error(w, "expired", http.StatusForbidden)
		case "/bad":
			if _, err := w.Write([]byte("not an image")); err != nil {
				t.Errorf("fixture operation failed: %v", err)
			}
		default:
			if err := json.NewEncoder(w).Encode(map[string]any{
				"version": "https://jsonfeed.org/version/1.1", "title": "Mixed", "items": []any{
					map[string]any{"id": "x", "attachments": []any{
						map[string]string{
							"url":       srv.URL + "/expired?secret=hidden",
							"mime_type": "image/jpeg",
						},
						map[string]string{"url": srv.URL + "/bad", "mime_type": "image/png"},
						map[string]string{"url": "file:///secret", "mime_type": "image/jpeg"},
						map[string]string{"url": srv.URL + "/gif", "mime_type": "image/gif"},
						map[string]string{"url": srv.URL + "/good", "mime_type": "image/jpeg"},
						map[string]string{
							"url":       srv.URL + "/movie?token=hidden",
							"mime_type": "video/mp4",
						},
					}},
				},
			}); err != nil {
				t.Errorf("fixture operation failed: %v", err)
			}
		}
	}))
	defer srv.Close()
	l, _ := library(t, feedConfig(srv.URL+"/feed"), t.TempDir())
	l.step(context.Background())
	l.step(context.Background())
	app := l.Source("app")
	first, ok := app.Next()
	if !ok || len(first.Data) == 0 || first.URL != "" {
		t.Fatalf("image missing %+v", first)
	}
	second, ok := app.Next()
	if !ok || second.URL != srv.URL+"/movie?token=hidden" || second.MIME != "video/mp4" ||
		len(second.Data) != 0 {
		t.Fatalf("video missing")
	}
	if l.State("feed").Status != FeedPartial {
		t.Fatalf("bad attachments not reported: %+v", l.State("feed"))
	}
	if strings.Contains(l.State("feed").Says(), "secret") {
		t.Fatal("secret in status")
	}
}
func TestJSONFeedExplicitSelectionPreservesOtherProviders(t *testing.T) {
	c := feedConfig("https://example.com/feed")
	c.Immich = schema.Immich{Enabled: true, Server: "https://existing.example", Key: "unchanged"}
	c.Google.Enabled = true
	c.Google.Albums[0].URL = "https://photos.example/album"
	before := c
	table := NewTable()
	for _, change := range []struct{ name, value string }{{"feed.url", "https://example.com/feed?q=opaque"}, {"feed.enabled", "on"}, {"app.source", "feed"}, {"wallpaper.source", "mixed"}, {"saver.source", "existing"}} {
		row, ok := table.Find(change.name)
		if !ok {
			t.Fatal(change.name)
		}
		if e := row.Write(&c, change.value); e != nil {
			t.Fatal(e)
		}
	}
	if c.Immich != before.Immich || c.Google != before.Google {
		t.Fatal("existing sources mutated")
	}
	if c.AppSource != schema.SourceFeed || c.WallpaperSource != schema.SourceMixed {
		t.Fatal("selection missing")
	}
	row, _ := table.Find("feed.url")
	if row.Kind != setting.Text || row.Visible(&c) != c.Feed.URL {
		t.Fatal("feed URL must be an ordinary readable text setting")
	}
}
func TestJSONFeedValidationLimitsAndPrivacy(t *testing.T) {
	for _, raw := range []string{"file:///secret", "https://u:p@example.com/f", "ftp://example.com/f", "https://example.com/f#fragment", " " + strings.Repeat("x", 5000)} {
		if validFeedURL(raw) {
			t.Fatal("unsafe URL accepted")
		}
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oversize":
			if _, err := w.Write([]byte(strings.Repeat(" ", feedPageBytes+1))); err != nil {
				t.Errorf("fixture operation failed: %v", err)
			}
		case "/bad":
			if _, err := w.Write([]byte("{invalid")); err != nil {
				t.Errorf("fixture operation failed: %v", err)
			}
		case "/cycle":
			fmt.Fprintf(
				w,
				`{"version":"https://jsonfeed.org/version/1.1","title":"x","items":[],"next_url":%q}`,
				srv.URL+"/cycle",
			)
		case "/redirect":
			http.Redirect(w, r, "file:///secret", http.StatusFound)
		default:
			if _, err := w.Write(
				[]byte(`{"version":"https://jsonfeed.org/version/1","title":"old","items":[]}`),
			); err != nil {
				t.Errorf("fixture operation failed: %v", err)
			}
		}
	}))
	defer srv.Close()
	for _, path := range []string{"/oversize", "/bad", "/old", "/redirect"} {
		_, _, e := JSONFeed().Open(context.Background(), feedConfig(srv.URL+path+"?token=do-not-leak"))
		if e == nil || strings.Contains(e.Error(), "do-not-leak") ||
			strings.Contains(e.Error(), srv.URL) {
			t.Fatalf("unsafe error %v", e)
		}
	}
	sess, _, e := JSONFeed().Open(context.Background(), feedConfig(srv.URL+"/cycle"))
	if e != nil {
		t.Fatal(e)
	}
	s := sess.(*feedSession)
	_, _, e = s.Draw(context.Background(), time.Now(), true)
	if e != nil || s.next != "" || s.Notice() == "" {
		t.Fatal("cycle not stopped")
	}
	if !s.RefreshDue(time.Now().Add(retryAfter+time.Second), false) {
		t.Fatal("automatic refresh missing")
	}
}
func TestJSONFeedRefreshClearsOnlyItsOwnCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image" {
			if _, err := w.Write(twoTone(8, 4)); err != nil {
				t.Errorf("fixture operation failed: %v", err)
			}
			return
		}
		fmt.Fprintf(
			w,
			`{"version":"https://jsonfeed.org/version/1.1","title":"x","items":[{"id":"1","attachments":[{"url":%q,"mime_type":"image/jpeg"}]}]}`,
			"http://"+r.Host+"/image",
		)
	}))
	defer srv.Close()
	l, c := library(t, feedConfig(srv.URL), t.TempDir())
	l.step(context.Background())
	p, ok := l.Source("app").Next()
	if !ok {
		t.Fatal("missing first image")
	}
	c.Feed.Refresh = !c.Feed.Refresh
	l.step(context.Background())
	p2, ok := l.Source("app").Next()
	if !ok || p.ID != p2.ID {
		t.Fatal("refresh did not restart")
	}
	c.Feed.Enabled = false
	l.step(context.Background())
	if _, ok := l.Source("app").Next(); ok {
		t.Fatal("disabled feed leaked into default source")
	}
	if l.State("feed").Status != Off {
		t.Fatal("feed still active")
	}
}

func TestJSONFeedWallpaperAndSaverNeverDecodeVideo(t *testing.T) {
	for _, consumer := range []string{"wallpaper", "saver"} {
		c := feedConfig("https://example.com/feed")
		c.WallpaperSource = schema.SourceFeed
		c.SaverSource = schema.SourceFeed
		l, _ := library(t, c, t.TempDir())
		child := l.feedSurfaces[consumer]
		if err := os.MkdirAll(child.o.Dir, 0700); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
		child.ready = []entry{
			{Source: "feed", ID: "video", URL: "https://example.com/v.mp4", MIME: "video/mp4"},
			{Source: "feed", ID: "image"},
		}
		if err := os.WriteFile(child.file(child.ready[1]), twoTone(8, 4), 0600); err != nil {
			t.Fatal(err)
		}
		p, ok := l.Source(consumer).Next()
		if !ok || p.ID != "image" || p.URL != "" {
			t.Fatalf("%s selected a video", consumer)
		}
	}
}
func TestJSONFeedDefaultDoesNotMixAndMixedKeepsFeedOrder(t *testing.T) {
	c := feedConfig("https://example.com/feed")
	c.AppSource = schema.SourceExisting
	l, settings := library(t, c, t.TempDir())
	l.ready = []entry{{Source: "immich", ID: "old"}}
	l.feedLibrary.ready = []entry{
		{Source: "feed", ID: "one", URL: "https://example.com/1", MIME: "video/mp4"},
		{Source: "feed", ID: "two", URL: "https://example.com/2", MIME: "video/mp4"},
	}
	if e := os.WriteFile(l.file(l.ready[0]), twoTone(8, 4), 0600); e != nil {
		t.Fatal(e)
	}
	source := l.Source("app")
	for range 3 {
		if p, ok := source.Next(); !ok || p.Source != "immich" {
			t.Fatal("feed changed the existing selection")
		}
	}
	settings.AppSource = schema.SourceMixed
	var ranked []string
	for range 4 {
		p, ok := source.Next()
		if ok && p.Source == "feed" {
			ranked = append(ranked, p.ID)
		}
	}
	if strings.Join(ranked, ",") != "one,two" {
		t.Fatalf("rank lost: %v", ranked)
	}
}

func TestUnsupportedOnlyFeedReportsPartialRatherThanHidingTheProblem(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write(
			[]byte(
				`{"version":"https://jsonfeed.org/version/1.1","title":"Unsupported","items":[{"id":"1","attachments":[{"url":"https://example.com/a.gif","mime_type":"image/gif"}]}]}`,
			),
		); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
	}))
	defer srv.Close()
	l, _ := library(t, feedConfig(srv.URL), t.TempDir())
	l.step(context.Background())
	if l.State("feed").Status != FeedPartial {
		t.Fatal("unsupported-only feed hid the reason")
	}
}

func TestEachSurfaceRetainsTheWholeRankedFeed(t *testing.T) {
	c := feedConfig("https://example.com/feed")
	c.WallpaperSource = schema.SourceFeed
	c.SaverSource = schema.SourceFeed
	l, _ := library(t, c, t.TempDir())
	for _, surface := range []string{"app", "wallpaper", "saver"} {
		child := l.feedSurfaces[surface]
		if err := os.MkdirAll(child.o.Dir, 0700); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
		for i := range 3 {
			e := entry{Source: "feed", ID: fmt.Sprint(i)}
			child.ready = append(child.ready, e)
			if err := os.WriteFile(child.file(e), twoTone(8, 4), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	sources := []*Selection{l.Source("app"), l.Source("wallpaper"), l.Source("saver")}
	for i := range 3 {
		for _, source := range sources {
			p, ok := source.Next()
			if !ok || p.ID != fmt.Sprint(i) {
				t.Fatalf("%s lost a ranked item at %d", source.consumer, i)
			}
		}
	}
}

func TestControlClientConstructionDoesNotEvictActiveFeedCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image" {
			if _, err := w.Write(twoTone(8, 4)); err != nil {
				t.Errorf("fixture operation failed: %v", err)
			}
			return
		}
		fmt.Fprintf(
			w,
			`{"version":"https://jsonfeed.org/version/1.1","title":"x","items":[{"id":"1","attachments":[{"url":%q,"mime_type":"image/jpeg"}]}]}`,
			"http://"+r.Host+"/image",
		)
	}))
	defer srv.Close()
	dir := t.TempDir()
	cfg := feedConfig(srv.URL)
	active, _ := library(t, cfg, dir)
	active.step(context.Background())
	client, _ := library(t, cfg, dir) // Same constructors used by an independent CLI.
	if _, ok := active.Source("app").Next(); !ok {
		t.Fatal("a control client deleted the active image cache")
	}
	if _, ok := client.Source("app").Next(); ok {
		t.Fatal("a restart restored a partial ranked cache instead of the feed")
	}
	// An actual new runner resets ephemeral leftovers and starts at the first item.
	client.step(context.Background())
	if _, ok := client.Source("app").Next(); !ok {
		t.Fatal("restarted runner did not begin a fresh traversal")
	}
}

func TestOrderedFeedImageCacheHasAHardByteBudget(t *testing.T) {
	data := twoTone(8, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image" {
			if _, err := w.Write(data); err != nil {
				t.Errorf("fixture operation failed: %v", err)
			}
			return
		}
		var items []any
		for n := range 10 {
			items = append(
				items,
				map[string]any{
					"id": fmt.Sprint(n),
					"attachments": []any{
						map[string]string{
							"url":       "http://" + r.Host + fmt.Sprintf("/image?n=%d", n),
							"mime_type": "image/jpeg",
						},
					},
				},
			)
		}
		if err := json.NewEncoder(w).
			Encode(map[string]any{"version": "https://jsonfeed.org/version/1.1", "title": "x", "items": items}); err != nil {
			t.Errorf("fixture operation failed: %v", err)
		}
	}))
	defer srv.Close()
	cfg := feedConfig(srv.URL)
	settings := &settings{cfg}
	budget := int64(2 * len(data))
	l := New(Options{Settings: settings, Dir: t.TempDir(), Keep: 2, BytesMost: budget})
	for n := range 10 {
		l.step(context.Background())
		var held int64
		for _, e := range l.feedLibrary.ready {
			held += e.Size
		}
		if held > budget {
			t.Fatalf("cache held %d bytes; budget %d", held, budget)
		}
		if _, ok := l.Source("app").Next(); !ok {
			t.Fatalf("budget stalled ranked item %d", n)
		}
	}
	defaults := New(Options{Settings: settings, Dir: t.TempDir()})
	if defaults.o.Keep != 24 || defaults.feedLibrary.o.Keep != 4 {
		t.Fatal("feed window changed legacy prefetch or ignored hardware bound")
	}
	tight := New(Options{Settings: settings, Dir: t.TempDir(), Keep: 4, BytesMost: 100})
	tight.step(context.Background())
	if tight.State("feed").Status != FeedPartial {
		t.Fatal("over-budget image did not provide feedback")
	}
}
