package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/playback"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type drain struct {
	mu     sync.Mutex
	failed error
	at     time.Duration
}

func (d *drain) Play(src playback.Source) {
	s, ok := src.(playback.Stream)
	if !ok {
		return
	}
	d.mu.Lock()
	d.at = s.Start()
	d.mu.Unlock()
	go func() {
		pcm := make([]int16, 9600)
		for {
			if _, err := s.Read(context.Background(), pcm); err != nil {
				return
			}
		}
	}()
}

func (d *drain) Failed(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failed = err
}

func (d *drain) failure() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.failed
}

func (d *drain) Position(playback.Source) (time.Duration, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.at, false
}

func (d *drain) Attend(*playback.Session)             {}
func (d *drain) Stop(playback.Source)                 {}
func (d *drain) Handoff(playback.Source)              {}
func (d *drain) Pause(playback.Source)                {}
func (d *drain) Resume(playback.Source)               {}
func (d *drain) Behind(playback.Source) time.Duration { return 0 }
func (d *drain) Changed(playback.Source)              {}

func TestAClipShorterThanThePlaceGivesWayToTheNextStream(t *testing.T) {
	for _, clip := range []string{"clip.mkv", "clip.mp4"} {
		t.Run(clip, func(t *testing.T) {
			var mu sync.Mutex
			asked := map[string]bool{}
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					asked[r.URL.Path] = true
					mu.Unlock()
					http.ServeFile(w, r, "../urlplayer/testdata/"+clip)
				}),
			)
			defer srv.Close()
			settings := &memory{c: schema.Stremio{
				Addons: []string{schema.Cinemeta},
				Watching: []schema.StremioWatched{
					{Key: "tt1", ID: "tt1", Type: "movie", Name: "Dune", At: 3086, Length: 9300},
				},
			}}
			out := &drain{}
			s := New(Options{
				Settings: settings,
				Player: PlayerOptions{
					HTTP: srv.Client(), Output: out,
					Resample: func(int) func([]int16) []int16 {
						return func(pcm []int16) []int16 { return pcm }
					},
				},
			})
			first := Choice{Stream: Stream{URL: srv.URL + "/first"}}
			second := Choice{Stream: Stream{URL: srv.URL + "/second"}}
			m := Meta{ID: "tt1", Type: "movie", Name: "Dune"}
			if err := s.player.play(first, m, nil, []Choice{second}); err != nil {
				t.Fatal(err)
			}
			eventuallyWithin(t, 5*time.Second, "the second stream", func() bool {
				mu.Lock()
				defer mu.Unlock()
				return asked["/second"]
			})
			eventuallyWithin(t, 5*time.Second, "the failure", func() bool {
				_, on := s.player.Playing()
				return !on && out.failure() != nil
			})
			if at := s.player.Resume("tt1"); at != 3086*time.Second {
				t.Errorf("the place moved to %v", at)
			}
			if w := s.Watching(); len(w) != 1 || w[0].Length != 9300 {
				t.Errorf("watching %+v", w)
			}
		})
	}
}

func eventuallyWithin(t *testing.T, most time.Duration, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if done() {
			return
		}
	}
	t.Fatalf("%s never happened", what)
}
