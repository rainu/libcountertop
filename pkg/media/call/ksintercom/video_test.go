package ksintercom

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/ygelfand/libcountertop/pkg/media/call"
	"github.com/ygelfand/libcountertop/pkg/media/callstatus"
	"github.com/ygelfand/libcountertop/pkg/media/rtc"
	"github.com/ygelfand/libcountertop/pkg/network/peer"
)

// An SPS for 1280x720, High profile, level 3.1.
var sps720 = []byte{
	0, 0, 0, 1, 0x67, 0x64, 0x00, 0x1f, 0xac, 0xd9, 0x40, 0x50, 0x05, 0xbb, 0x01, 0x10,
	0x00, 0x00, 0x03, 0x00, 0x10, 0x00, 0x00, 0x03, 0x03, 0xc0, 0xf1, 0x83, 0x19, 0x60,
}

// eyes is a screen and a camera whose frames a test hands over.
type eyes struct {
	film chan rtc.Frame

	mu    sync.Mutex
	shown []rtc.Frame
	keys  int
	most  call.Size
}

func newEyes() *eyes { return &eyes{film: make(chan rtc.Frame, 64)} }

func (e *eyes) Start(f call.Feed) (call.Picture, rtc.Camera) {
	e.mu.Lock()
	e.most = f.Most
	e.mu.Unlock()
	return e, lens{e}
}

func (e *eyes) Show(f rtc.Frame) { e.mu.Lock(); e.shown = append(e.shown, f); e.mu.Unlock() }

func (e *eyes) seen() []rtc.Frame {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]rtc.Frame(nil), e.shown...)
}

func (e *eyes) asked() int { e.mu.Lock(); defer e.mu.Unlock(); return e.keys }

func (*eyes) Update(call.Shown)                     {}
func (*eyes) Close()                                {}
func (*eyes) Stats() (remote, self call.LayerStats) { return }

type lens struct{ e *eyes }

func (l lens) Frames() (<-chan rtc.Frame, func()) { return l.e.film, func() {} }
func (l lens) Key()                               { l.e.mu.Lock(); l.e.keys++; l.e.mu.Unlock() }
func (lens) LevelID() string                      { return "64001f" }

func key(at time.Duration) rtc.Frame {
	return rtc.Frame{
		Data: append(append([]byte(nil), sps720...), 0, 0, 0, 1, 0x65, 1),
		PTS:  at,
		Key:  true,
	}
}

func between(at time.Duration) rtc.Frame {
	return rtc.Frame{Data: []byte{0, 0, 0, 1, 0x41, 2}, PTS: at}
}

func (d *device) seeing() peer.Peer {
	return Kiosk{
		ID: d.x.self().ID, Name: d.x.self().Name, Addr: "127.0.0.1", Port: d.x.port, Video: true,
		Status: Ready,
	}.peer()
}

func TestAVideoCallCarriesThePictureBothWays(t *testing.T) {
	ae, be := newEyes(), newEyes()
	a, b := startWith(t, "kitchen", "secret", ae), startWith(t, "hall", "secret", be)
	if err := a.calls.Start(b.seeing(), true); err != nil {
		t.Fatal(err)
	}
	wait(t, "ringing", func() bool { return b.state() == "ringing" })
	if c, _ := b.calls.Now(); !c.Video {
		t.Error("it rings as a voice call")
	}
	b.calls.Answer()
	wait(t, "both talk", func() bool { return a.state() == "talking" && b.state() == "talking" })
	ae.film <- key(0)
	ae.film <- between(40 * time.Millisecond)
	be.film <- key(0)
	wait(t, "pictures both ways", func() bool { return len(be.seen()) >= 2 && len(ae.seen()) >= 1 })
	if got := be.seen(); !got[0].Key || got[1].Key || got[1].PTS != 40*time.Millisecond {
		t.Errorf("frames came as %v %v at %v", got[0].Key, got[1].Key, got[1].PTS)
	}
	wait(t, "the picture's size", func() bool {
		remote, _ := b.calls.Sizes()
		return remote == call.Size{Width: 1280, Height: 720}
	})
	if ae.most.Width != 1280 {
		t.Errorf("the camera was asked for up to %+v", ae.most)
	}
	a.calls.Camera(false)
	wait(t, "the camera shows as off", func() bool {
		c, _ := b.calls.Now()
		return c.RemoteCameraOff
	})
	before := len(be.seen())
	ae.film <- key(time.Second)
	time.Sleep(50 * time.Millisecond)
	if after := len(be.seen()); after != before {
		t.Error("a picture went out with the camera off")
	}
	b.calls.Hangup()
	wait(t, "both idle", func() bool { return a.state() == "idle" && b.state() == "idle" })
}

func TestAnsweringWithVoiceOnlySendsAndShowsNoPicture(t *testing.T) {
	ae, be := newEyes(), newEyes()
	a, b := startWith(t, "kitchen", "secret", ae), startWith(t, "hall", "secret", be)
	if err := a.calls.Start(b.seeing(), true); err != nil {
		t.Fatal(err)
	}
	wait(t, "ringing", func() bool { return b.state() == "ringing" })
	b.calls.AnswerAudio()
	wait(t, "both talk", func() bool { return a.state() == "talking" && b.state() == "talking" })
	wait(t, "the caller sees no camera", func() bool {
		c, _ := a.calls.Now()
		return c.RemoteCameraOff
	})
	for i := range 10 {
		ae.film <- key(time.Duration(i) * 40 * time.Millisecond)
	}
	be.film <- key(0)
	time.Sleep(50 * time.Millisecond)
	if len(be.seen()) != 0 || len(ae.seen()) != 0 {
		t.Errorf("pictures shown: %d and %d", len(ae.seen()), len(be.seen()))
	}
}

func TestAVoiceCallNeverOffersVideo(t *testing.T) {
	a := startWith(t, "kitchen", "secret", newEyes())
	b := startWith(t, "hall", "secret", newEyes())
	if err := a.calls.Start(b.seeing(), false); err != nil {
		t.Fatal(err)
	}
	wait(t, "ringing", func() bool { return b.state() == "ringing" })
	if c, _ := b.calls.Now(); c.Video {
		t.Error("it rings as a video call")
	}
}

// pair joins a video to a socket the test plays the kiosk on.
func pair(t *testing.T, e *eyes) *websocket.Conn {
	t.Helper()
	conns := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var up websocket.Upgrader
		if conn, err := up.Upgrade(w, r, nil); err == nil {
			conns <- conn
		}
	}))
	t.Cleanup(srv.Close)
	far, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	v := &video{
		media:  rtc.Media{Screen: e, Camera: lens{e}},
		next:   func(ctx context.Context) (*websocket.Conn, error) { return await(ctx, conns) },
		camera: func(bool) {},
		sized:  func(callstatus.Size) {},
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); v.run(ctx) }()
	t.Cleanup(func() { stop(); <-done; _ = far.Close() })
	return far
}

func TestAKioskThatFallsBehindGetsAKeyFrameNext(t *testing.T) {
	e := newEyes()
	far := pair(t, e)
	pictures := make(chan byte, 64)
	go func() {
		defer close(pictures)
		for {
			kind, data, err := far.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.BinaryMessage {
				pictures <- data[0]
			}
		}
	}()
	e.film <- key(0)
	for range 12 {
		e.film <- between(0)
	}
	for range inFlight {
		<-pictures
	}
	select {
	case <-pictures:
		t.Fatal("more than the limit went out unacknowledged")
	case <-time.After(50 * time.Millisecond):
	}
	if err := far.WriteMessage(websocket.TextMessage, []byte(`{"type":"ack","n":6}`)); err != nil {
		t.Fatal(err)
	}
	was := e.asked()
	wait(t, "the camera is asked for a key frame", func() bool {
		select {
		case e.film <- between(0):
		default:
		}
		return e.asked() > was
	})
	e.film <- key(0)
	if flags := <-pictures; flags&1 == 0 {
		t.Error("it went on with a frame the kiosk cannot decode")
	}
}

func TestPicturesWaitForAKeyFrame(t *testing.T) {
	e := newEyes()
	far := pair(t, e)
	for _, f := range []rtc.Frame{between(0), key(0), between(0)} {
		if err := far.WriteMessage(
			websocket.BinaryMessage,
			picture(f, callstatus.Size{Width: 640, Height: 480}),
		); err != nil {
			t.Fatal(err)
		}
	}
	wait(t, "the key frame and the one after", func() bool { return len(e.seen()) == 2 })
	if !e.seen()[0].Key {
		t.Error("it started on a frame that cannot be decoded")
	}
}
