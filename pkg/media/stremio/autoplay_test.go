package stremio

import (
	"context"
	"testing"
	"time"
)

func TestNextVideoWalksEpisodesAndSeasons(t *testing.T) {
	m := Meta{Videos: []Video{
		{ID: "s1e2", Season: 1, Episode: 2}, {ID: "s1e1", Season: 1, Episode: 1},
		{ID: "s2e1", Season: 2, Episode: 1}, {ID: "s0e1", Season: 0, Episode: 1},
	}}
	cases := map[string]string{"s1e1": "s1e2", "s1e2": "s2e1", "s2e1": "", "s0e1": ""}
	for from, want := range cases {
		var v Video
		for _, x := range m.Videos {
			if x.ID == from {
				v = x
			}
		}
		got, ok := nextVideo(m, v)
		if (want == "") == ok || got.ID != want {
			t.Errorf("after %s: %q %v, want %q", from, got.ID, ok, want)
		}
	}
}

func TestAfterListsTheNextStreams(t *testing.T) {
	kept := []Choice{
		{Stream: Stream{URL: "a"}}, {Stream: Stream{URL: "b"}}, {Stream: Stream{URL: "c"}},
		{Stream: Stream{URL: "b"}}, {Stream: Stream{URL: "d"}}, {Stream: Stream{URL: "e"}},
		{Stream: Stream{URL: "f"}},
	}
	got := after(kept, kept[1])
	if len(got) != 3 || got[0].Stream.URL != "c" || got[1].Stream.URL != "d" ||
		got[2].Stream.URL != "e" {
		t.Fatalf("after b: %+v", got)
	}
	if got := after(
		kept,
		Choice{Stream: Stream{URL: "zz"}},
	); len(got) != 3 ||
		got[0].Stream.URL != "a" {
		t.Fatalf("after an unlisted stream: %+v", got)
	}
}

func TestEndKeepsThePlaceAndStartsTheNextEpisode(t *testing.T) {
	p := New(Options{Settings: &memory{}}).Player()
	next := make(chan string, 1)
	p.onEnd = func(m Meta, v Video, c Choice) { next <- v.ID }
	run := func(key string, v *Video, at, length time.Duration, natural bool) {
		_, cancel := context.WithCancel(context.Background())
		now := &playing{
			key: key, meta: Meta{Preview: Preview{ID: key}}, cancel: cancel,
			video: v, at: at, length: length,
		}
		p.mu.Lock()
		p.playing = now
		p.mu.Unlock()
		p.end(now, natural || now.nearEnd())
	}
	run("film", nil, 30*time.Minute, 2*time.Hour, false)
	if got := p.Resume("film"); got != 30*time.Minute {
		t.Fatalf("film resumes at %v", got)
	}
	run("film", nil, time.Minute, 2*time.Hour, false)
	if got := p.Resume("film"); got != 0 {
		t.Fatalf("a film stopped in its first minute resumes at %v", got)
	}
	ep := &Video{ID: "s1e1", Season: 1, Episode: 1}
	run("s1e1", ep, 41*time.Minute, 42*time.Minute, false)
	select {
	case id := <-next:
		if id != "s1e1" {
			t.Fatalf("next episode asked after %q", id)
		}
	case <-time.After(time.Second):
		t.Fatal("an episode stopped in its credits did not start the next")
	}
	if p.Resume("s1e1") != 0 {
		t.Error("a finished episode kept its place")
	}
	run("s1e2", &Video{ID: "s1e2"}, 10*time.Minute, 42*time.Minute, false)
	select {
	case id := <-next:
		t.Fatalf("an episode stopped part-way started the next after %q", id)
	case <-time.After(100 * time.Millisecond):
	}
}
