package photos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestJSONFeedReloadsCompleteTraversalForEachSurface(t *testing.T) {
	for _, surface := range []string{"app", "wallpaper", "saver"} {
		t.Run(surface, func(t *testing.T) {
			var requests atomic.Int64
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/image" {
						_, _ = w.Write(twoTone(8, 4))
						return
					}
					round := requests.Add(1)
					var items []any
					for n := range 2 {
						items = append(items, map[string]any{
							"id": fmt.Sprint(n), "attachments": []any{
								map[string]string{
									"url": fmt.Sprintf(
										"http://%s/image?round=%d&n=%d",
										r.Host,
										round,
										n,
									),
									"mime_type": "image/jpeg",
								},
							},
						})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{
						"version": "https://jsonfeed.org/version/1.1",
						"title":   "Loop",
						"items":   items,
					})
				}),
			)
			defer srv.Close()
			c := feedConfig(srv.URL)
			c.WallpaperSource, c.SaverSource = schema.SourceFeed, schema.SourceFeed
			l, _ := library(t, c, t.TempDir())
			child := l.feedSurfaces[surface]
			now := time.Now()
			child.o.Now = func() time.Time { return now }
			source := l.Source(surface)
			child.step(context.Background())
			first, ok := source.Next()
			if !ok {
				t.Fatal("first picture missing")
			}
			now = now.Add(time.Hour)
			child.step(context.Background())
			if requests.Load() != 1 {
				t.Fatal("refresh truncated unread ranked entries")
			}
			second, ok := source.Next()
			if !ok || !strings.HasSuffix(second.ID, "-000002") {
				t.Fatal("second ranked picture missing")
			}
			child.step(context.Background())
			next, ok := source.Next()
			if !ok || requests.Load() != 2 || !strings.HasSuffix(next.ID, "-000001") {
				t.Fatal("complete feed was not reloaded in the next provider tick")
			}
			if next.ID == first.ID {
				t.Fatal("replayed cached picture instead of renewing feed URLs")
			}
		})
	}
}

func TestJSONFeedShortTraversalRestartsWithoutTimerDelay(t *testing.T) {
	var requests atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image" {
			_, _ = w.Write(twoTone(8, 4))
			return
		}
		requests.Add(1)
		_, _ = fmt.Fprintf(w,
			`{"version":"https://jsonfeed.org/version/1.1","title":"Short","items":[`+
				`{"id":"one","attachments":[{"url":%q,"mime_type":"image/jpeg"}]}]}`,
			"http://"+r.Host+"/image")
	}))
	defer srv.Close()
	l, _ := library(t, feedConfig(srv.URL), t.TempDir())
	for round := range 3 {
		l.step(context.Background())
		if _, ok := l.Source("app").Next(); !ok {
			t.Fatalf("round %d stalled behind a refresh timer", round)
		}
		if requests.Load() != int64(round+1) {
			t.Fatal("feed was not fetched afresh")
		}
	}
}

func TestJSONFeedUnusableTraversalBacksOff(t *testing.T) {
	for _, mode := range []string{"empty", "unsupported", "broken", "overbudget", "unreachable", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			var requests atomic.Int64
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/image" {
						if mode == "overbudget" {
							_, _ = w.Write(twoTone(8, 4))
							return
						}
						http.Error(w, "gone", 404)
						return
					}
					requests.Add(1)
					if mode == "unreachable" {
						http.Error(w, "retry", http.StatusServiceUnavailable)
						return
					}
					if mode == "invalid" {
						_, _ = w.Write([]byte("not JSON"))
						return
					}
					items := []any{}
					if mode == "unsupported" || mode == "broken" || mode == "overbudget" {
						mime := "image/jpeg"
						if mode == "unsupported" {
							mime = "image/gif"
						}
						items = append(items, map[string]any{
							"id": "one", "attachments": []any{map[string]string{
								"url": "http://" + r.Host + "/image", "mime_type": mime,
							}},
						})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{
						"version": "https://jsonfeed.org/version/1.1",
						"title":   "Retry",
						"items":   items,
					})
				}),
			)
			defer srv.Close()
			l, _ := library(t, feedConfig(srv.URL), t.TempDir())
			now := time.Now()
			child := l.feedLibrary
			if mode == "overbudget" {
				child.o.BytesMost = 1
			}
			child.o.Now = func() time.Time { return now }
			for range 12 {
				child.step(context.Background())
			}
			if requests.Load() != 1 {
				t.Fatal("unusable feed caused repeated requests")
			}
			now = now.Add(retryAfter + time.Second)
			child.step(context.Background())
			if requests.Load() != 2 {
				t.Fatal("unusable feed did not retry after backoff")
			}
		})
	}
}

func TestDroppingConsumedFeedKeepsTheUnreadCursor(t *testing.T) {
	l, _ := library(t, schema.DefaultPhotos(), t.TempDir())
	l.ready = []entry{
		{Source: "feed", ID: "first"},
		{Source: "feed", ID: "second"},
		{Source: "immich", ID: "third"},
		{Source: "immich", ID: "unread"},
	}
	l.next = 3
	l.drop("feed")
	if l.next != 1 || len(l.ready) != 2 || l.ready[l.next].ID != "unread" {
		t.Fatal("dropping consumed entries skipped unread media")
	}
}

func TestJSONFeedVideoOnlyImageSurfacesBackOff(t *testing.T) {
	for _, surface := range []string{"app", "wallpaper", "saver"} {
		t.Run(surface, func(t *testing.T) {
			var requests atomic.Int64
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requests.Add(1)
					_, _ = w.Write([]byte(`{"version":"https://jsonfeed.org/version/1.1",` +
						`"title":"Video","items":[{"id":"v","attachments":[` +
						`{"url":"https://example.com/video.mp4","mime_type":"video/mp4"}]}]}`))
				}),
			)
			defer srv.Close()
			c := feedConfig(srv.URL)
			c.WallpaperSource, c.SaverSource = schema.SourceFeed, schema.SourceFeed
			l, _ := library(t, c, t.TempDir())
			child := l.feedSurfaces[surface]
			now := time.Now()
			child.o.Now = func() time.Time { return now }
			source := l.Source(surface)
			child.step(context.Background())
			_, playable := source.Next()
			if playable != (surface == "app") {
				t.Fatal("wrong video selection")
			}
			child.step(context.Background())
			want := int64(1)
			if surface == "app" {
				want = 2
			}
			if requests.Load() != want {
				t.Fatal("wrong video-only reload cadence")
			}
		})
	}
}

func TestJSONFeedEmptyRoundAfterSuccessBacksOff(t *testing.T) {
	var requests atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image" {
			_, _ = w.Write(twoTone(8, 4))
			return
		}
		if requests.Add(1) > 1 {
			_, _ = w.Write([]byte(`{"version":"https://jsonfeed.org/version/1.1",` +
				`"title":"Empty","items":[]}`))
			return
		}
		_, _ = fmt.Fprintf(w,
			`{"version":"https://jsonfeed.org/version/1.1","title":"First","items":[`+
				`{"id":"one","attachments":[{"url":%q,"mime_type":"image/jpeg"}]}]}`,
			"http://"+r.Host+"/image")
	}))
	defer srv.Close()
	l, _ := library(t, feedConfig(srv.URL), t.TempDir())
	child := l.feedLibrary
	child.step(context.Background())
	if _, ok := l.Source("app").Next(); !ok {
		t.Fatal("first round missing")
	}
	for range 12 {
		child.step(context.Background())
	}
	if requests.Load() != 2 {
		t.Fatal("previous successful round bypassed empty backoff")
	}
}

func TestVideoCapableSaverPreservesVideoOrderAndLoops(t *testing.T) {
	var requests atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = fmt.Fprintf(
			w,
			`{"version":"https://jsonfeed.org/version/1.1","title":"Video","items":[
{"id":"one","attachments":[{"url":"https://media.example/one.mp4","mime_type":"video/mp4"}]},
{"id":"two","attachments":[{"url":"https://media.example/two.mp4","mime_type":"video/mp4"}]}]}`,
		)
	}))
	defer srv.Close()
	c := feedConfig(srv.URL)
	c.SaverSource = schema.SourceFeed
	l, _ := library(t, c, t.TempDir())
	child := l.feedSurfaces["saver"]
	src := l.Source("saver").AllowVideos()
	child.step(context.Background())
	first, ok := src.Next()
	if !ok || first.URL != "https://media.example/one.mp4" {
		t.Fatal("first video lost")
	}
	second, ok := src.Next()
	if !ok || second.URL != "https://media.example/two.mp4" {
		t.Fatal("second video lost")
	}
	child.step(context.Background())
	again, ok := src.Next()
	if !ok || again.URL != first.URL || requests.Load() != 2 {
		t.Fatal("video saver traversal did not reload")
	}
}
