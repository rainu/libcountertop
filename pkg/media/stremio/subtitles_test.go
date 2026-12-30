package stremio

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const srt = "1\r\n00:00:01,000 --> 00:00:03,500\r\nXin chào\r\n\r\n" +
	"2\r\n00:00:03,000 --> 00:00:05,000\r\nPhía trên\r\n\r\n"

const testAgent = "(Countertop 1.0, example.org)"

func panelLanguage(t *testing.T, tag string) {
	t.Helper()
	before := say.Chosen()
	say.Use(tag)
	t.Cleanup(func() { say.Use(before) })
}

func TestTracksPutThePanelsLanguageFirst(t *testing.T) {
	panelLanguage(t, "de")
	if got := Tracks([]Subtitle{
		{URL: "https://s/vi", Lang: "vie"},
		{URL: "https://s/en", Lang: "eng"},
		{URL: "https://s/de", Lang: "ger"},
	}); got[0].Lang != "de" || got[1].Lang != "en" {
		t.Fatalf("tracks on a German panel %+v", got)
	}
	panelLanguage(t, "vi")
	got := Tracks([]Subtitle{
		{ID: "1", URL: "https://s/fr", Lang: "fre"},
		{ID: "2", URL: "https://s/en", Lang: "en", Label: "SDH"},
		{ID: "3", URL: "https://s/vi", Lang: "vie"},
		{ID: "4", URL: "https://s/vi", Lang: "vie"},
		{ID: "5", Lang: "vie"},
	})
	if len(got) != 3 || got[0].URL != "https://s/vi" || got[1].Lang != "en" ||
		got[1].Label != "SDH" || got[2].Lang != "fr" {
		t.Fatalf("tracks %+v", got)
	}
}

func TestPlayerOffersSubtitlesToEveryStreamOfAVideo(t *testing.T) {
	panelLanguage(t, "vi")
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	_, _ = z.Write([]byte(srt))
	_ = z.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != testAgent {
			t.Errorf("subtitles asked as %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write(gz.Bytes())
	}))
	defer srv.Close()
	p := NewPlayer(PlayerOptions{HTTP: srv.Client(), Agent: testAgent})
	up := urlplayer.New(urlplayer.Options{HTTP: p.o.HTTP})
	setupCaptions(up, p.o.HTTP)
	p.mu.Lock()
	p.player, p.playing = up, &playing{key: "tt1", cancel: func() {}}
	p.mu.Unlock()

	p.offer("other", Tracks([]Subtitle{{URL: srv.URL + "/x", Lang: "vie"}}))
	p.offer("tt1", Tracks([]Subtitle{
		{URL: srv.URL + "/en", Lang: "eng"}, {URL: srv.URL + "/vi", Lang: "vie"},
	}))
	p.started(up, "tt1", "https://cdn/first.mkv")
	eventually(t, "the Vietnamese track read", func() bool {
		tracks, chosen, busy := p.Subtitles()
		return len(tracks) == 2 && tracks[0].Lang == "vi" && chosen == 0 && !busy
	})

	p.started(up, "tt1", "https://cdn/second.mkv")
	if tracks, _, _ := p.Subtitles(); len(tracks) != 2 {
		t.Fatalf("the next stream lost the subtitles: %+v", tracks)
	}

	up.Captions().Choose("https://cdn/second.mkv", -1)
	p.mu.Lock()
	p.playing = &playing{key: "tt2", cancel: func() {}}
	p.mu.Unlock()
	p.started(up, "tt2", "https://cdn/other.mkv")
	if tracks, _, _ := p.Subtitles(); len(tracks) != 0 {
		t.Fatalf("the next video kept the last one's subtitles: %+v", tracks)
	}
	p.offer("tt2", Tracks([]Subtitle{{URL: srv.URL + "/vi", Lang: "vie"}}))
	if _, chosen, _ := p.Subtitles(); chosen != -1 {
		t.Error("subtitles came back on after the viewer turned them off")
	}
}
