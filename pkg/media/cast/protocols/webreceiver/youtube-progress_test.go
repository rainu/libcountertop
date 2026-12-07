package webreceiver

import (
	"strings"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
)

func TestYouTubeProgressFirstImageCannotStayPlaying(t *testing.T) {
	var h youtubeProgressHealth
	now := time.Unix(100, 0)
	s := urlplayer.Snapshot{State: "playing", Width: 1280, Height: 720, Duration: 950}
	for _, tc := range []struct {
		after  time.Duration
		state  string
		failed bool
	}{
		{0, "playing", false},
		{4 * time.Second, "playing", false},
		{5 * time.Second, "loading", false},
		{29 * time.Second, "loading", false},
		{30 * time.Second, "", true},
	} {
		got, failure := h.check(now.Add(tc.after), s)
		if (failure != "") != tc.failed || (!tc.failed && got.State != tc.state) {
			t.Fatalf("at %v: %+v, %q", tc.after, got, failure)
		}
		if strings.Contains(failure, "http") || strings.Contains(failure, "950") {
			t.Fatal("unsafe diagnostic", failure)
		}
	}
}

func TestYouTubeProgressChecksClockAndPictureIndependently(t *testing.T) {
	for _, moving := range []string{"clock", "picture", "both"} {
		t.Run(moving, func(t *testing.T) {
			var h youtubeProgressHealth
			now := time.Unix(100, 0)
			s := urlplayer.Snapshot{State: "playing", Width: 1280, Height: 720}
			for i := 0; i <= 30; i++ {
				if moving != "picture" {
					s.Position = float64(i)
				}
				if moving != "clock" {
					s.Frames = int64(i * 30)
				}
				got, failure := h.check(now.Add(time.Duration(i)*time.Second), s)
				if i == 30 {
					if moving == "both" {
						if failure != "" || got.State != "playing" {
							t.Fatal(got, failure)
						}
					} else if failure == "" {
						t.Fatal("one moving counter hid stalled "+moving, got)
					}
				}
			}
		})
	}
}

func TestYouTubeProgressPauseEndHandoffAndNewLoadResetHealth(t *testing.T) {
	for _, state := range []string{"paused", "idle", "error", "ended"} {
		t.Run(state, func(t *testing.T) {
			var h youtubeProgressHealth
			now := time.Unix(100, 0)
			s := urlplayer.Snapshot{State: "playing", Width: 1280, Height: 720}
			_, _ = h.check(now, s)
			resting := s
			resting.State = state
			resting.Ended = state == "ended"
			got, failure := h.check(now.Add(time.Hour), resting)
			if failure != "" || got.State != state {
				t.Fatal(got, failure)
			}
			got, failure = h.check(now.Add(2*time.Hour), s)
			if failure != "" || got.State != "playing" {
				t.Fatal("inherited old deadline", got, failure)
			}
		})
	}
}

func TestYouTubeProgressRecoveryBackwardSeekAndDecoderReplacement(t *testing.T) {
	var h youtubeProgressHealth
	now := time.Unix(100, 0)
	s := urlplayer.Snapshot{State: "playing", Position: 100, Frames: 3000, Width: 1280, Height: 720}
	_, _ = h.check(now, s)
	got, failure := h.check(now.Add(10*time.Second), s)
	if failure != "" || got.State != "loading" {
		t.Fatal(got, failure)
	}
	s.Position, s.Frames = 1, 30
	got, failure = h.check(now.Add(29*time.Second), s)
	if failure != "" || got.State != "playing" {
		t.Fatal("backward seek failed", got, failure)
	}
	s.Position, s.Frames = 2, 60
	got, failure = h.check(now.Add(31*time.Second), s)
	if failure != "" || got.State != "playing" {
		t.Fatal("recovery failed", got, failure)
	}
}

func TestYouTubeProgressAudioOnlyAndBufferingAreBounded(t *testing.T) {
	now := time.Unix(100, 0)
	var h youtubeProgressHealth
	s := urlplayer.Snapshot{State: "playing"}
	for i := 0; i <= 60; i++ {
		s.Position = float64(i)
		got, failure := h.check(now.Add(time.Duration(i)*time.Second), s)
		if failure != "" || got.State != "playing" {
			t.Fatal("audio-only requires video frames", got, failure)
		}
	}
	s.State = "loading"
	if _, failure := h.check(now.Add(90*time.Second), s); failure == "" {
		t.Fatal("buffering stayed unbounded")
	}
}

func TestYouTubeProgressResolutionChangeDoesNotExtendStoppedClock(t *testing.T) {
	var h youtubeProgressHealth
	now := time.Unix(100, 0)
	s := urlplayer.Snapshot{State: "playing", Width: 1280, Height: 720}
	_, _ = h.check(now, s)
	s.Width, s.Height = 640, 360
	if _, failure := h.check(now.Add(30*time.Second), s); failure == "" {
		t.Fatal("resolution change hid a stopped audio clock")
	}
}
