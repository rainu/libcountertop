package xtream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const channelList = "\ufeff#EXTM3U\r\n" +
	`#EXTINF:-1 tvg-chno="7" tvg-logo="https://pics.example/a,b.png" group-title="Été;News",Één, HD` + "\r\n" +
	"#EXTVLCOPT:http-user-agent=x\r\n" +
	"https://one.example/live/a.m3u8?k=1\r\n" +
	"#EXTINF:-1,Zwei\n#EXTGRP:Nord\nlocal/b.m3u8\n" +
	"#EXTINF:-1,Loose\nhttp://two.example/c\n" +
	"#EXTINF:-1,Loose\nhttp://two.example/d\n" +
	"#EXTINF:-1,Loose\nhttp://two.example/d\n" +
	"#EXTINF:-1,Multicast\nudp://239.0.0.1:1234\n" +
	"http://two.example/nameless\n"

func listServer(t *testing.T, body string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c, err := NewPlaylistClient(srv.URL+"/tv/list.m3u?token=s3cret", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPlaylistChannels(t *testing.T) {
	c := listServer(t, channelList)
	if _, err := c.SignIn(context.Background()); err != nil {
		t.Fatal(err)
	}
	all, err := c.LiveChannels(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("got %d channels: %+v", len(all), all)
	}
	first := all[0]
	if first.Name != "Één, HD" || first.Number != 7 || first.Category != "Été" ||
		first.Logo != "https://pics.example/a,b.png" {
		t.Errorf("first channel %+v", first)
	}
	if got := c.LiveURL(first.ID); got != "https://one.example/live/a.m3u8?k=1" {
		t.Errorf("first stream %q", got)
	}
	if got := c.LiveURL(all[1].ID); !strings.HasSuffix(got, "/tv/local/b.m3u8") {
		t.Errorf("relative stream %q", got)
	}
	if all[2].ID == all[3].ID {
		t.Error("two channels of one name share an id")
	}
	cats, err := c.LiveCategories(context.Background())
	if err != nil || len(cats) != 3 {
		t.Fatalf("categories %+v, %v", cats, err)
	}
	north, err := c.LiveChannels(context.Background(), "Nord")
	if err != nil || len(north) != 1 || north[0].Name != "Zwei" {
		t.Errorf("one category %+v, %v", north, err)
	}
}

func TestPlaylistLeavesOutMoviesAndEpisodes(t *testing.T) {
	c := listServer(t, "#EXTM3U\n"+
		"#EXTINF:-1 group-title=\"News\",One\nhttp://x/live/1.m3u8\n"+
		"#EXTINF:-1 group-title=\"Films\",Film\nhttp://x/movie/2.MKV?token=a\n"+
		"#EXTINF:-1 group-title=\"Series\",Episode\nhttp://x/series/3.mp4\n"+
		"#EXTINF:-1 group-title=\"News\",Two\nhttp://x/live/4\n")
	all, err := c.LiveChannels(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Name != "One" || all[1].Name != "Two" {
		t.Errorf("channels %+v, want One and Two", all)
	}
	cats, err := c.LiveCategories(context.Background())
	if err != nil || len(cats) != 1 || cats[0].Name != "News" {
		t.Errorf("categories %+v, %v, want only News", cats, err)
	}
}

func TestPlaylistKeepsIDsWhenReordered(t *testing.T) {
	ids := func(body string) map[string]int64 {
		all, err := listServer(t, body).LiveChannels(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int64{}
		for _, ch := range all {
			out[ch.Name] = ch.ID
		}
		return out
	}
	before := ids("#EXTM3U\n#EXTINF:-1,A\nhttp://x/a\n#EXTINF:-1,B\nhttp://x/b\n")
	after := ids("#EXTM3U\n#EXTINF:-1,B\nhttp://y/b\n#EXTINF:-1,A\nhttp://y/a\n")
	if before["A"] != after["A"] || before["B"] != after["B"] {
		t.Errorf("ids moved: %v then %v", before, after)
	}
}

func TestPlaylistRefusesWhatIsNotOne(t *testing.T) {
	for name, body := range map[string]string{
		"page":   "<html></html>",
		"empty":  "#EXTM3U\n",
		"stream": "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\ns.ts\n",
	} {
		if _, err := listServer(
			t,
			body,
		).SignIn(context.Background()); !errors.Is(
			err,
			ErrPlaylist,
		) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPlaylistErrorsLeaveTheAddressOut(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	c, err := NewPlaylistClient(srv.URL+"/list.m3u?token=s3cret", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	srv.Close()
	if _, err := c.SignIn(context.Background()); err == nil ||
		strings.Contains(err.Error(), "s3cret") {
		t.Errorf("error %v", err)
	}
}

func TestPlaylistHasNoMoviesSeriesOrGuide(t *testing.T) {
	c := listServer(t, channelList)
	ctx := context.Background()
	if got, err := c.MovieCategories(ctx); err != nil || len(got) != 0 {
		t.Errorf("movies %v, %v", got, err)
	}
	if got, err := c.ShowCategories(ctx); err != nil || len(got) != 0 {
		t.Errorf("series %v, %v", got, err)
	}
	if got, err := c.Movies(ctx, ""); err != nil || len(got) != 0 {
		t.Errorf("all movies %v, %v", got, err)
	}
	if got, err := c.Shows(ctx, ""); err != nil || len(got) != 0 {
		t.Errorf("all series %v, %v", got, err)
	}
	if got, err := c.Guide(ctx, 1, 1); err != nil || len(got) != 0 {
		t.Errorf("guide %v, %v", got, err)
	}
}

func TestAPlaylistAloneIsComplete(t *testing.T) {
	list := schema.IPTV{Playlist: "http://x/list.m3u"}
	if !list.Complete() || (schema.IPTV{}).Complete() || list.SameAccount(schema.IPTV{}) {
		t.Error("a playlist is an account of its own")
	}
}

func TestAPlaylistStreamLeadsBackToItsChannel(t *testing.T) {
	c := listServer(t, channelList)
	all, err := c.LiveChannels(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range all {
		if id, ok := c.LiveChannel(c.LiveURL(ch.ID)); !ok || id != ch.ID {
			t.Errorf("%s read as %d, %v", ch.Name, id, ok)
		}
	}
	for _, u := range []string{"", "https://www.youtube.com/watch?v=abc"} {
		if id, ok := c.LiveChannel(u); ok {
			t.Errorf("%q read as channel %d", u, id)
		}
	}
}

func TestOnlyHLSStreamsAreCalledHLS(t *testing.T) {
	c := listServer(t, channelList)
	for u, want := range map[string]string{
		"https://one.example/live/a.m3u8?k=1": liveType,
		"http://two.example/c":                "",
		"http://two.example/d.mp4":            "",
	} {
		if got := c.liveType(u); got != want {
			t.Errorf("%s is %q, want %q", u, got, want)
		}
	}
}

func TestARefusedPlaylistIsARefusedAccount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	c, err := NewPlaylistClient(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SignIn(context.Background()); !errors.Is(err, ErrSignIn) {
		t.Errorf("error %v", err)
	}
}

func TestThePlaylistAddressIsMasked(t *testing.T) {
	for _, row := range NewTable().Rows() {
		if row.Name == "playlist" && row.Kind != setting.Credential {
			t.Errorf("the playlist address is shown as %s", row.Kind)
		}
	}
}

type memory struct {
	mu sync.Mutex
	c  schema.IPTV
}

func (m *memory) Read() schema.IPTV {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.c
}

func (m *memory) Update(f func(*schema.IPTV)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f(&m.c)
	return nil
}

func TestAPlaylistKeepsFavoritesFiltersAndVoice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n" +
			"#EXTINF:-1 group-title=\"North | News\",One\nhttp://x/1.m3u8\n" +
			"#EXTINF:-1 group-title=\"North | Films\",Two\nhttp://x/2.m3u8\n" +
			"#EXTINF:-1 tvg-chno=\"30\",Three\nhttp://x/3.m3u8\n"))
	}))
	defer srv.Close()
	gone := strconv.FormatInt(identity("Gone"), 10)
	two := strconv.FormatInt(identity("Two"), 10)
	settings := &memory{c: schema.IPTV{Playlist: srv.URL, Favorites: []string{gone, two}}}
	s := New(Options{Settings: settings, HTTP: srv.Client()})
	ctx := context.Background()

	if ch, err := s.Channel(ctx, "30"); err != nil || ch.Name != "Three" {
		t.Fatalf("channel 30 is %+v, %v", ch, err)
	}
	if got := s.Favorites(); !slices.Equal(got, []string{two}) {
		t.Errorf("favorites %v, want %s", got, two)
	}
	ch, err := s.Channel(ctx, "two")
	if err != nil {
		t.Fatal(err)
	}
	media, err := s.Media(ch)
	if err != nil || media.ContentURL != "http://x/2.m3u8" {
		t.Errorf("media %+v, %v", media, err)
	}
	if on, ok := s.Carries(media.ContentID); !ok || on.ID != ch.ID {
		t.Errorf("carries %+v, %v", on, ok)
	}
	if _, err := s.Media(Channel{ID: 1, Name: "Gone"}); !errors.Is(err, ErrNoChannel) {
		t.Errorf("a channel off the list: %v", err)
	}
	if _, ok := s.Carries(""); ok {
		t.Error("nothing playing read as a channel")
	}
	if err := s.Flip("North | Films", false); err != nil {
		t.Fatal(err)
	}
	if ch, err := s.Channel(ctx, "two"); err == nil && ch.Name == "Two" {
		t.Error("a channel in a switched-off group was offered")
	}
}

func TestLookingUpAStreamDoesNotWaitForADownload(t *testing.T) {
	asked, answer := make(chan struct{}, 1), make(chan struct{})
	var slow atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if slow.Load() {
			asked <- struct{}{}
			<-answer
		}
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://x/a\n"))
	}))
	defer srv.Close()
	c, err := NewPlaylistClient(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	slow.Store(true)
	c.list.mu.Lock()
	c.list.at = time.Now().Add(-2 * listStale)
	c.list.mu.Unlock()
	done := make(chan error, 1)
	go func() { done <- c.refresh(context.Background()) }()
	<-asked
	got := make(chan string, 1)
	go func() { got <- c.LiveURL(identity("A")) }()
	select {
	case u := <-got:
		if u != "http://x/a" {
			t.Errorf("stream %q", u)
		}
	case <-time.After(5 * time.Second):
		t.Error("the lookup waited for the download")
	}
	close(answer)
	if err := <-done; err != nil {
		t.Error(err)
	}
}

type refusing func(*http.Request) error

func (f refusing) RoundTrip(r *http.Request) (*http.Response, error) { return nil, f(r) }

func TestPlaylistErrorsLeaveTheHostOut(t *testing.T) {
	h := &http.Client{Transport: refusing(func(r *http.Request) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{
			Err: "no such host", Name: r.URL.Hostname(), Server: "192.0.2.1:53",
		}}
	})}
	c, err := NewPlaylistClient("https://lists.example:8443/me/s3cret.m3u", h)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.SignIn(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no such host") {
		t.Fatalf("error %v", err)
	}
	for _, private := range []string{"lists.example", "s3cret"} {
		if strings.Contains(err.Error(), private) {
			t.Errorf("%q names %q", err, private)
		}
	}
}

func TestTheWebPageShowsAPlaylist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n" +
			"#EXTINF:-1 group-title=\"North\",One\nhttp://x/1.m3u8\n" +
			"#EXTINF:-1 group-title=\"North\",Two\nhttp://x/2.m3u8\n" +
			"#EXTINF:-1 group-title=\"South\",Three\nhttp://x/3.m3u8\n"))
	}))
	defer srv.Close()
	settings := &memory{c: schema.IPTV{Playlist: srv.URL}}
	page := New(Options{Settings: settings, HTTP: srv.Client()}).Handler()
	ask := func(method, path, body string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		page.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	if got := ask("GET", "/", "", http.StatusOK); !strings.Contains(got, `"label":"South"`) {
		t.Errorf("categories %s", got)
	}
	two, three := identity("Two"), identity("Three")
	for _, id := range []int64{two, three} {
		ask("PUT", fmt.Sprintf("/favorites/%d", id), `{"on":true}`, http.StatusNoContent)
	}
	ask("PUT", "/favorites", fmt.Sprintf(`{"ids":[%d,%d]}`, three, two), http.StatusNoContent)
	var got struct{ Channels []webChannel }
	listed := func(path string) []string {
		t.Helper()
		got.Channels = nil
		if err := json.Unmarshal([]byte(ask("GET", path, "", http.StatusOK)), &got); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, ch := range got.Channels {
			names = append(names, ch.Name)
		}
		return names
	}
	if names := listed("/channels"); !slices.Equal(names, []string{"Three", "Two", "One"}) {
		t.Errorf("channels %v", names)
	}
	ask("PUT", "/flip", `{"path":"South","on":false}`, http.StatusOK)
	if names := listed("/channels?q=t"); !slices.Equal(names, []string{"Two"}) {
		t.Errorf("channels with South off %v", names)
	}
}
