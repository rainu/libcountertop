package idleview

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/media/photos"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type saverSource struct {
	items     []photos.Picture
	available bool
}

func (s *saverSource) Next() (photos.Picture, bool) {
	if len(s.items) == 0 {
		return photos.Picture{}, false
	}
	s.available = true
	p := s.items[0]
	s.items = s.items[1:]
	return p, true
}

type saverSession struct {
	state   string
	stopped bool
}

func (s *saverSession) State() string { return s.state }
func (s *saverSession) Stop()         { s.stopped = true }
func saverImage(id string) photos.Picture {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	return photos.Picture{ID: id, Data: b.Bytes()}
}

func mediaRig(
	t *testing.T,
	items ...photos.Picture,
) (*View, *Settings, *saverSource, *[]*saverSession) {
	t.Helper()
	cfg := &Settings{Photos: schema.DefaultPhotos()}
	cfg.Photos.Feed.Enabled = true
	cfg.Photos.SaverSource = schema.SourceFeed
	cfg.Idle.First.Kind = schema.IdlePhotos
	cfg.Idle.PhotoEvery = schema.Delay5s
	src := &saverSource{items: items}
	var sessions []*saverSession
	v := New(Dependencies{Read: func() Settings { return *cfg }, Shell: shell.New(), Photos: src,
		AutoplayVideo: func(p photos.Picture, area func() ui.Rect) (VideoSession, error) {
			s := &saverSession{state: "playing"}
			sessions = append(sessions, s)
			return s, nil
		}})
	v.options.Shell.Push(v)
	t.Cleanup(v.Close)
	return v, cfg, src, &sessions
}
func TestSaverMixedFeedUsesImageIntervalAndNaturalVideoEnd(t *testing.T) {
	video := photos.Picture{ID: "video", URL: "https://media.example/video.mp4", MIME: "video/mp4"}
	v, cfg, _, sessions := mediaRig(t, saverImage("first"), video, saverImage("last"))
	now := time.Now()
	v.turnPhotos(*cfg, now)
	pic, _ := v.Frame(0).Showing()
	if pic.ID != "first" {
		t.Fatal("first image missing")
	}
	v.turnPhotos(*cfg, now.Add(6*time.Second))
	v.turnPhotos(*cfg, now.Add(6*time.Second))
	if len(*sessions) != 1 {
		t.Fatal("video did not autoplay")
	}
	v.turnPhotos(*cfg, now.Add(time.Hour))
	pic, _ = v.Frame(0).Showing()
	if pic.ID != "video" {
		t.Fatal("image interval interrupted video")
	}
	(*sessions)[0].state = "ended"
	v.turnPhotos(*cfg, now.Add(time.Hour))
	pic, _ = v.Frame(0).Showing()
	if pic.ID != "last" || !(*sessions)[0].stopped {
		t.Fatal("natural end did not advance")
	}
}
func TestSaverWakeAndNightStopVideoWithoutRestart(t *testing.T) {
	for _, wake := range []bool{true, false} {
		v, cfg, _, sessions := mediaRig(
			t,
			photos.Picture{ID: "v", URL: "https://media.example/v", MIME: "video/mp4"},
		)
		v.turnPhotos(*cfg, time.Now())
		if len(*sessions) != 1 {
			t.Fatal("video not started")
		}
		if wake {
			v.options.Shell.Remove(v)
		} else {
			v.setNight(schema.NightOff)
		}
		v.turnPhotos(v.read(), time.Now())
		if !(*sessions)[0].stopped {
			t.Fatal("video survived wake/night")
		}
		if len(*sessions) != 1 {
			t.Fatal("hidden restart")
		}
	}
}
func TestSaverFailedVideoSkipsAfterDelayAndLateBatchResumes(t *testing.T) {
	v, cfg, src, _ := mediaRig(
		t,
		photos.Picture{ID: "bad", URL: "https://media.example/v", MIME: "video/mp4"},
	)
	calls := 0
	v.options.AutoplayVideo = func(photos.Picture, func() ui.Rect) (VideoSession, error) {
		calls++
		return nil, errors.New("unavailable")
	}
	now := time.Now()
	v.turnPhotos(*cfg, now)
	v.turnPhotos(*cfg, now.Add(time.Second))
	if calls != 1 {
		t.Fatal("failed video retried every tick")
	}
	v.turnPhotos(*cfg, now.Add(6*time.Second))
	src.items = append(src.items, saverImage("late"))
	v.turnPhotos(*cfg, now.Add(7*time.Second))
	pic, _ := v.Frame(0).Showing()
	if pic.ID != "late" {
		t.Fatal("late next batch stalled")
	}
}
func TestSaverTwoSlotsUseAtMostOneVideoDecoder(t *testing.T) {
	a := photos.Picture{ID: "a", URL: "https://media.example/a", MIME: "video/mp4"}
	b := a
	b.ID = "b"
	v, cfg, _, sessions := mediaRig(t, a, b)
	cfg.Idle.Second.Kind = schema.IdlePhotos
	now := time.Now()
	v.turnPhotos(*cfg, now)
	if len(*sessions) != 1 {
		t.Fatal("more than one decoder")
	}
	(*sessions)[0].state = "ended"
	v.turnPhotos(*cfg, now.Add(time.Second))
	if len(*sessions) != 2 || !(*sessions)[0].stopped {
		t.Fatal("pending slot did not get its turn")
	}
}

func TestSaverSourceChangeStopsVideoAndDropsOldFrames(t *testing.T) {
	v, cfg, src, sessions := mediaRig(
		t,
		photos.Picture{ID: "old", URL: "https://media.example/v", MIME: "video/mp4"},
	)
	v.turnPhotos(*cfg, time.Now())
	src.items = append(src.items, saverImage("existing"))
	cfg.Photos.Feed.Enabled = false
	v.turnPhotos(*cfg, time.Now())
	pic, _ := v.Frame(0).Showing()
	if !(*sessions)[0].stopped || pic.ID != "existing" || len(*sessions) != 1 {
		t.Fatal("source change retained old playback")
	}
}
func TestSaverPausedVideoDoesNotAdvanceAndCloseStopsIt(t *testing.T) {
	v, cfg, _, sessions := mediaRig(
		t,
		photos.Picture{ID: "v", URL: "https://media.example/v", MIME: "video/mp4"},
		saverImage("next"),
	)
	v.turnPhotos(*cfg, time.Now())
	(*sessions)[0].state = "paused"
	v.turnPhotos(*cfg, time.Now().Add(time.Hour))
	pic, _ := v.Frame(0).Showing()
	if pic.ID != "v" || (*sessions)[0].stopped {
		t.Fatal("pause advanced the feed")
	}
	v.Close()
	if !(*sessions)[0].stopped {
		t.Fatal("Close left decoder running")
	}
}

func (s *saverSource) Empty() bool { return len(s.items) == 0 && !s.available }
