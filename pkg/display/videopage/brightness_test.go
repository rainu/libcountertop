package videopage

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type lamp struct {
	mu    sync.Mutex
	holds int
}

func (l *lamp) HoldVideo() func() {
	l.mu.Lock()
	l.holds++
	l.mu.Unlock()
	return sync.OnceFunc(func() { l.mu.Lock(); l.holds--; l.mu.Unlock() })
}
func (l *lamp) VideoBrightness() schema.BrightnessProfile {
	return schema.BrightnessProfile{Backlight: 70, Mode: schema.ModeAuto}
}
func (l *lamp) SetVideoBrightness(int) error         { return nil }
func (l *lamp) SetVideoMode(schema.ScreenMode) error { return nil }
func (l *lamp) want(t *testing.T, n int) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.holds != n {
		t.Fatalf("holds %d, want %d", l.holds, n)
	}
}

type interrupt struct{}

func (interrupt) Covers() bool { return true }
func TestVideoBrightnessFollowsPictureVisibilityAndAllExits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stack := shell.New()
		defer stack.Close()
		lamp := &lamp{}
		p := New(playing(), Dependencies{Shell: stack, Brightness: lamp})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); p.Run(ctx) }()
		synctest.Wait()
		lamp.want(t, 0)
		p.SetPicture(true)
		lamp.want(t, 1)
		p.SetLoading(true)
		lamp.want(t, 1) // buffering is still video playback
		stack.Push(interrupt{})
		lamp.want(t, 0)
		stack.Pop()
		lamp.want(t, 1)
		p.SetNote("decoder error")
		lamp.want(t, 0)
		p.SetPicture(true)
		lamp.want(t, 1)
		p.SetPicture(false)
		lamp.want(t, 0) // completion/stop
		p.SetPicture(true)
		lamp.want(t, 1) // next video
		stack.Remove(p)
		lamp.want(t, 0) // user exits
		p.Show()
		lamp.want(t, 1)
		cancel()
		<-done
		lamp.want(t, 0) // cancellation/shutdown
	})
}
