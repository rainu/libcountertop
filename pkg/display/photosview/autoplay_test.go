package photosview

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/photoframe"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/media/photos"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type autoplaySettings struct{ schema.Photos }

func (s *autoplaySettings) Read() schema.Photos                 { return s.Photos }
func (s *autoplaySettings) Update(f func(*schema.Photos)) error { f(&s.Photos); return nil }

type autoplaySource struct {
	pictures []photos.Picture
	next     int
}

func (s *autoplaySource) Next() (photos.Picture, bool) {
	if s.next >= len(s.pictures) {
		return photos.Picture{}, false
	}
	p := s.pictures[s.next]
	s.next++
	return p, true
}

type autoplayCover struct{ name string }

func (*autoplayCover) Covers() bool { return true }

type autoplaySession struct {
	state      string
	foreground bool
	stops      int
	shell      *shell.Shell
	cover      *autoplayCover
}

func (s *autoplaySession) State() string    { return s.state }
func (s *autoplaySession) Foreground() bool { return s.foreground }
func (s *autoplaySession) Stop() {
	s.stops++
	if s.cover != nil {
		s.shell.Remove(s.cover)
	}
}
func autoplayView(t *testing.T, pictures ...photos.Picture) (*View, *autoplaySource) {
	t.Helper()
	source := &autoplaySource{pictures: pictures}
	cfg := schema.DefaultPhotos()
	cfg.Feed.Enabled = true
	cfg.AppSource = schema.SourceFeed
	cfg.AppEvery = schema.Delay("5s")
	v := &View{o: Options{Shell: shell.New(), Settings: &autoplaySettings{cfg}},
		app: &App{}, frame: photoframe.New("autoplay-test", source), handledVideo: -1}
	v.o.Shell.Push(v.app)
	return v, source
}
func autoplayImage(t *testing.T) photos.Picture {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	return photos.Picture{ID: "image", Source: "feed", Data: b.Bytes()}
}
func autoplayVideo() photos.Picture {
	return photos.Picture{
		ID:     "video",
		Source: "feed",
		URL:    "https://example.com/v.mp4",
		MIME:   "video/mp4",
	}
}
func installAutoplay(v *View, calls *int) *autoplaySession {
	session := &autoplaySession{state: "playing", foreground: true, shell: v.o.Shell,
		cover: &autoplayCover{name: "owned video"}}
	v.o.AutoplayVideo = func(photos.Picture) (VideoSession, error) {
		*calls++
		v.o.Shell.Push(session.cover)
		return session, nil
	}
	return session
}
func TestAutoplayStartsOncePausesAndAdvancesAfterNaturalEnd(t *testing.T) {
	v, source := autoplayView(t, autoplayVideo(), autoplayImage(t))
	now := time.Now()
	v.frame.Next(now)
	calls := 0
	session := installAutoplay(v, &calls)
	v.step(now)
	for range 3 {
		v.step(now.Add(time.Second))
	}
	if calls != 1 || source.next != 1 {
		t.Fatal("video started repeatedly or image timer skipped it")
	}
	session.state = "paused"
	v.step(now.Add(time.Hour))
	if source.next != 1 || calls != 1 {
		t.Fatal("pause advanced the slideshow")
	}
	session.state = "ended"
	v.step(now.Add(2 * time.Hour))
	pic, _ := v.frame.Showing()
	if pic.ID != "image" || session.stops != 1 || !v.o.Shell.Visible(v.app) {
		t.Fatal("natural completion did not return to the next image")
	}
}
func TestManualVideoStopDoesNotAutoplayAgain(t *testing.T) {
	v, source := autoplayView(t, autoplayVideo(), autoplayImage(t))
	now := time.Now()
	v.frame.Next(now)
	calls := 0
	session := installAutoplay(v, &calls)
	v.step(now)
	session.state = "idle"
	v.o.Shell.Remove(session.cover)
	for range 5 {
		v.step(now.Add(time.Minute))
	}
	if calls != 1 || source.next != 1 {
		t.Fatal("manual stop restarted or skipped the current video")
	}
	v.startVideo(autoplayVideo(), 1, now, true)
	if calls != 2 {
		t.Fatal("explicit retry was blocked")
	}
}
func TestAutoplayNeverStartsBehindAnotherApp(t *testing.T) {
	v, _ := autoplayView(t, autoplayVideo())
	now := time.Now()
	v.frame.Next(now)
	calls := 0
	installAutoplay(v, &calls)
	other := &autoplayCover{name: "settings"}
	v.o.Shell.Push(other)
	if v.step(now) || calls != 0 {
		t.Fatal("hidden Photos started video")
	}
}
func TestLeavingPhotosCancelsOnlyItsOwnedVideo(t *testing.T) {
	for _, remove := range []bool{false, true} {
		v, _ := autoplayView(t, autoplayVideo())
		now := time.Now()
		v.frame.Next(now)
		calls := 0
		session := installAutoplay(v, &calls)
		v.step(now)
		other := &autoplayCover{name: "another app"}
		v.o.Shell.Push(other)
		session.foreground = false
		if remove {
			v.o.Shell.Remove(v.app)
		}
		v.step(now)
		if session.stops != 1 || v.o.Shell.Top() != other {
			t.Fatal("app switch did not release owned video safely")
		}
	}
}
func TestVideoFailureAdvancesAfterDelayWithoutReloadStorm(t *testing.T) {
	v, source := autoplayView(t, autoplayVideo(), autoplayImage(t))
	now := time.Now()
	v.frame.Next(now)
	calls := 0
	v.o.AutoplayVideo = func(photos.Picture) (VideoSession, error) { calls++; return nil, errors.New("unsupported") }
	for n := range 5 {
		v.step(now.Add(time.Duration(n) * time.Second))
	}
	if calls != 1 || source.next != 1 {
		t.Fatal("failed video was reloaded every tick")
	}
	v.step(now.Add(videoErrorDelay))
	if source.next != 2 {
		t.Fatal("failed video did not advance after delay")
	}
}
func TestIdenticalVideoInNextTraversalAutoplaysAgain(t *testing.T) {
	v, _ := autoplayView(t, autoplayVideo(), autoplayVideo())
	now := time.Now()
	v.frame.Next(now)
	calls := 0
	session := installAutoplay(v, &calls)
	v.step(now)
	session.state = "ended"
	v.step(now.Add(time.Second))
	session.state = "playing"
	v.step(now.Add(2 * time.Second))
	if calls != 2 {
		t.Fatal("next occurrence of same video did not start")
	}
}
func TestAsynchronousFailureAndDisabledFeedReleasePlayer(t *testing.T) {
	for _, state := range []string{"error", "replaced", "disabled"} {
		v, _ := autoplayView(t, autoplayVideo(), autoplayImage(t))
		now := time.Now()
		v.frame.Next(now)
		calls := 0
		session := installAutoplay(v, &calls)
		v.step(now)
		session.state = state
		if state == "disabled" {
			if err := v.o.Settings.Update(
				func(c *schema.Photos) { c.Feed.Enabled = false },
			); err != nil {
				t.Fatal(err)
			}
		}
		v.step(now.Add(time.Second))
		if session.stops != 1 || calls != 1 {
			t.Fatal("terminal state retained the player")
		}
	}
}

func TestTimedImageAdvancesToAutomaticVideo(t *testing.T) {
	v, source := autoplayView(t, autoplayImage(t), autoplayVideo())
	now := time.Now()
	v.frame.Next(now)
	calls := 0
	installAutoplay(v, &calls)
	v.step(now.Add(5 * time.Second))
	v.step(now.Add(6 * time.Second))
	if source.next != 2 || calls != 1 {
		t.Fatal("image timer did not hand off to video autoplay")
	}
}
func TestManualImageTimingStillStaysOnImages(t *testing.T) {
	v, source := autoplayView(t, autoplayImage(t), autoplayVideo())
	now := time.Now()
	v.frame.Next(now)
	calls := 0
	installAutoplay(v, &calls)
	if err := v.o.Settings.Update(
		func(c *schema.Photos) { c.AppEvery = schema.Delay("never") },
	); err != nil {
		t.Fatal(err)
	}
	v.step(now.Add(time.Hour))
	if source.next != 1 || calls != 0 {
		t.Fatal("autoplay changed manual image timing")
	}
}

func TestCompletedVideoWaitsForTheNextFeedBatchWithoutReplaying(t *testing.T) {
	v, source := autoplayView(t, autoplayVideo())
	now := time.Now()
	v.frame.Next(now)
	calls := 0
	session := installAutoplay(v, &calls)
	v.step(now)
	session.state = "ended"
	v.step(now.Add(time.Second))
	v.step(now.Add(2 * time.Second))
	if calls != 1 || source.next != 1 {
		t.Fatal("completed video replayed while feed was refilling")
	}
	source.pictures = append(source.pictures, autoplayImage(t))
	v.step(now.Add(3 * time.Second))
	pic, _ := v.frame.Showing()
	if pic.ID != "image" || calls != 1 {
		t.Fatal("late next batch left the slideshow stalled")
	}
}
func TestFailedVideoAlsoWaitsForALateNextBatch(t *testing.T) {
	v, source := autoplayView(t, autoplayVideo())
	now := time.Now()
	v.frame.Next(now)
	calls := 0
	v.o.AutoplayVideo = func(photos.Picture) (VideoSession, error) { calls++; return nil, errors.New("broken") }
	v.step(now)
	v.step(now.Add(videoErrorDelay))
	source.pictures = append(source.pictures, autoplayImage(t))
	v.step(now.Add(videoErrorDelay + time.Second))
	pic, _ := v.frame.Showing()
	if pic.ID != "image" || calls != 1 {
		t.Fatal("error handoff stalled or retried broken clip")
	}
}

func TestStaleVideoCardCannotPlayAnEntryAfterTheFrameAdvanced(t *testing.T) {
	v, _ := autoplayView(t, autoplayVideo(), autoplayImage(t))
	now := time.Now()
	v.frame.Next(now)
	old, _ := v.frame.Showing()
	v.frame.Next(now)
	current, _ := v.frame.Current()
	calls := 0
	installAutoplay(v, &calls)
	v.startVideo(old, current.Version, now, true)
	if calls != 0 {
		t.Fatal("stale card started a video over a later image")
	}
}

func (s *autoplaySource) Empty() bool { return len(s.pictures) == 0 }
