package castsender

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

const (
	appSession = "s1"
	transport  = "web-1"
	mediaID    = 7
)

type device struct {
	conn *cast.Conn
	got  chan cast.Message
}

func fake(t *testing.T, answer func(d *device, m cast.Message, h cast.Header)) (net.Conn, *device) {
	t.Helper()
	ours, theirs := net.Pipe()
	d := &device{conn: cast.NewConn(theirs), got: make(chan cast.Message, 64)}
	go func() {
		defer close(d.got)
		for {
			m, err := d.conn.Read()
			if err != nil {
				return
			}
			d.got <- m
			h, err := cast.Kind(m.Payload)
			if err == nil && answer != nil {
				answer(d, m, h)
			}
		}
	}()
	t.Cleanup(func() { _ = d.conn.Close() })
	return ours, d
}

func (d *device) say(from, ns, payload string) {
	_ = d.conn.Write(
		cast.Message{Source: from, Destination: cast.SenderID, Namespace: ns, Payload: payload},
	)
}

func (d *device) expect(
	t *testing.T,
	what string,
	match func(cast.Message, cast.Header) bool,
) cast.Message {
	t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case m, ok := <-d.got:
			if !ok {
				t.Fatalf("the connection closed before %s", what)
			}
			if h, err := cast.Kind(m.Payload); err == nil && match(m, h) {
				return m
			}
		case <-timeout:
			t.Fatalf("no %s", what)
		}
	}
}

func ours() cast.Application {
	return cast.Application{
		AppID:       cast.DefaultMediaReceiver,
		SessionID:   appSession,
		TransportID: transport,
	}
}

func playing(d *device, m cast.Message, h cast.Header) {
	switch h.Type {
	case cast.TypeLaunch:
		d.say(cast.ReceiverID, cast.NSReceiver, cast.Status(h.RequestID, cast.ReceiverStatus{
			Applications: []cast.Application{ours()},
		}))
	case cast.TypeLoad:
		load, _ := cast.ParseLoad(m.Payload)
		d.say(transport, cast.NSMedia, cast.MediaStatusPayload(h.RequestID, cast.MediaStatus{
			MediaSessionID: mediaID,
			PlayerState:    cast.StatePlaying,
			CurrentTime:    load.CurrentTime,
			Media:          &load.Media,
		}))
	}
}

func channel() cast.Media {
	return cast.Media{
		ContentID:   "http://tv.example/live/u/p/101.m3u8",
		ContentType: "application/x-mpegURL",
		StreamType:  cast.StreamLive,
		Metadata:    cast.Metadata{Title: "Channel 101"},
	}
}

type ends chan End

func (e ends) wait(t *testing.T) End {
	t.Helper()
	select {
	case got := <-e:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("the session did not end")
		return End{}
	}
}

func casting(
	t *testing.T,
	answer func(*device, cast.Message, cast.Header),
	beat time.Duration,
) (*Session, *device, ends) {
	t.Helper()
	raw, d := fake(t, answer)
	ended := make(ends, 4)
	s, err := start(context.Background(), raw, channel(), 90*time.Second, Options{
		Ended: func(e End) { ended <- e },
	}, beat)
	if err != nil {
		t.Fatalf("cast: %v", err)
	}
	return s, d, ended
}

func TestACastLaunchesTheMediaReceiverAndLoadsAtThePosition(t *testing.T) {
	s, d, _ := casting(t, playing, time.Hour)

	launch := d.expect(
		t,
		"launch",
		func(_ cast.Message, h cast.Header) bool { return h.Type == cast.TypeLaunch },
	)
	if r, _ := cast.ParseLaunch(launch.Payload); r.AppID != cast.DefaultMediaReceiver {
		t.Fatalf("launched %q", r.AppID)
	}
	load := d.expect(
		t,
		"load",
		func(_ cast.Message, h cast.Header) bool { return h.Type == cast.TypeLoad },
	)
	r, _ := cast.ParseLoad(load.Payload)
	if load.Destination != transport || r.Media.ContentID != channel().ContentID ||
		r.CurrentTime != 90 {
		t.Fatalf("loaded %+v at %v on %q", r.Media, r.CurrentTime, load.Destination)
	}
	if st := s.State().Media; st.PlayerState != cast.StatePlaying || st.MediaSessionID != mediaID {
		t.Fatalf("state %+v", st)
	}
}

func TestARefusedLoadFailsTheCastAndEndsNothing(t *testing.T) {
	raw, _ := fake(t, func(d *device, m cast.Message, h cast.Header) {
		if h.Type == cast.TypeLoad {
			d.say(transport, cast.NSMedia, cast.LoadFailed(h.RequestID))
			return
		}
		playing(d, m, h)
	})
	ended := make(ends, 1)
	_, err := start(
		context.Background(),
		raw,
		channel(),
		0,
		Options{Ended: func(e End) { ended <- e }},
		time.Hour,
	)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("err %v, want refused", err)
	}
	select {
	case e := <-ended:
		t.Fatalf("a failed cast reported an end: %+v", e)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestALoadThatNeverPlaysFailsTheCastAndClosesTheApp(t *testing.T) {
	raw, d := fake(t, func(d *device, m cast.Message, h cast.Header) {
		if h.Type != cast.TypeLoad {
			playing(d, m, h)
			return
		}
		d.say(transport, cast.NSMedia, cast.MediaStatusPayload(h.RequestID, cast.MediaStatus{
			MediaSessionID: mediaID,
			PlayerState:    cast.StateIdle,
		}))
		d.say(transport, cast.NSMedia, cast.MediaBroadcastPayload(cast.MediaStatus{
			MediaSessionID: mediaID,
			PlayerState:    cast.StateIdle,
			IdleReason:     cast.IdleError,
		}))
	})
	_, err := start(context.Background(), raw, channel(), 0, Options{}, time.Hour)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("err %v, want refused", err)
	}
	stop := d.expect(t, "app stop", func(_ cast.Message, h cast.Header) bool {
		return h.Type == cast.TypeStop
	})
	if r, _ := cast.ParseStop(stop.Payload); r.SessionID != appSession {
		t.Fatalf("stopped %q", r.SessionID)
	}
}

func TestTheSessionEndsWhenTheDeviceStopsPlaying(t *testing.T) {
	_, d, ended := casting(t, playing, time.Hour)
	d.say(transport, cast.NSMedia, cast.MediaBroadcastPayload(cast.MediaStatus{
		MediaSessionID: mediaID,
		PlayerState:    cast.StateIdle,
		IdleReason:     cast.IdleCancelled,
	}))
	if e := ended.wait(t); e.Reason != cast.IdleCancelled {
		t.Fatalf("ended %+v", e)
	}
}

func TestTheSessionEndsWhenAnotherAppTakesTheDevice(t *testing.T) {
	_, d, ended := casting(t, playing, time.Hour)
	d.say(cast.ReceiverID, cast.NSReceiver, cast.Status(0, cast.ReceiverStatus{
		Applications: []cast.Application{
			{AppID: "233637DE", SessionID: "other", TransportID: "web-2"},
		},
	}))
	if e := ended.wait(t); !errors.Is(e.Err, ErrStopped) {
		t.Fatalf("ended %+v", e)
	}
}

func TestTheSessionEndsWhenTheDeviceCloses(t *testing.T) {
	_, d, ended := casting(t, playing, time.Hour)
	d.say(transport, cast.NSConnection, cast.Close())
	if e := ended.wait(t); !errors.Is(e.Err, ErrStopped) {
		t.Fatalf("ended %+v", e)
	}
}

func TestTheDevicesPingIsAnswered(t *testing.T) {
	_, d, _ := casting(t, playing, time.Hour)
	d.say(cast.ReceiverID, cast.NSHeartbeat, cast.Ping())
	d.expect(t, "pong", func(m cast.Message, h cast.Header) bool {
		return m.Namespace == cast.NSHeartbeat && h.Type == cast.TypePong
	})
}

func TestASilentDeviceEndsTheSession(t *testing.T) {
	_, _, ended := casting(t, playing, 10*time.Millisecond)
	if e := ended.wait(t); !errors.Is(e.Err, ErrSilent) {
		t.Fatalf("ended %+v", e)
	}
}

func TestControlsGoToTheLoadedMedia(t *testing.T) {
	s, d, _ := casting(t, playing, time.Hour)
	if err := s.Pause(); err != nil {
		t.Fatal(err)
	}
	m := d.expect(
		t,
		"pause",
		func(_ cast.Message, h cast.Header) bool { return h.Type == cast.TypePause },
	)
	if r, _ := cast.ParseMediaRequest(
		m.Payload,
	); m.Destination != transport ||
		r.MediaSessionID != mediaID {
		t.Fatalf("pause %+v to %q", r, m.Destination)
	}
	if err := s.Seek(30 * time.Second); err != nil {
		t.Fatal(err)
	}
	m = d.expect(
		t,
		"seek",
		func(_ cast.Message, h cast.Header) bool { return h.Type == cast.TypeSeek },
	)
	if r, _ := cast.ParseMediaRequest(m.Payload); r.Seek() != 30*time.Second {
		t.Fatalf("seek to %v", r.Seek())
	}
}

func TestALoadSwitchesTheMediaInTheSameSession(t *testing.T) {
	loads := 0
	s, d, ended := casting(t, func(d *device, m cast.Message, h cast.Header) {
		if h.Type != cast.TypeLoad {
			playing(d, m, h)
			return
		}
		loads++
		if loads == 1 {
			playing(d, m, h)
			return
		}
		d.say(transport, cast.NSMedia, cast.MediaBroadcastPayload(cast.MediaStatus{
			MediaSessionID: mediaID,
			PlayerState:    cast.StateIdle,
			IdleReason:     cast.IdleInterrupted,
		}))
		load, _ := cast.ParseLoad(m.Payload)
		d.say(transport, cast.NSMedia, cast.MediaStatusPayload(h.RequestID, cast.MediaStatus{
			MediaSessionID: mediaID + 1,
			PlayerState:    cast.StatePlaying,
			Media:          &load.Media,
		}))
	}, time.Hour)

	next := channel()
	next.ContentID, next.Metadata.Title = "http://tv.example/live/u/p/102.m3u8", "Channel 102"
	if err := s.Load(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	if st := s.State().Media; st.MediaSessionID != mediaID+1 || st.Media.Title() != "Channel 102" {
		t.Fatalf("state %+v", st)
	}
	select {
	case e := <-ended:
		t.Fatalf("the replaced media ended the session: %+v", e)
	case <-time.After(50 * time.Millisecond):
	}
	if err := s.Pause(); err != nil {
		t.Fatal(err)
	}
	m := d.expect(
		t,
		"pause",
		func(_ cast.Message, h cast.Header) bool { return h.Type == cast.TypePause },
	)
	if r, _ := cast.ParseMediaRequest(m.Payload); r.MediaSessionID != mediaID+1 {
		t.Fatalf("paused media %d", r.MediaSessionID)
	}
}

func busy(withMedia bool) func(*device, cast.Message, cast.Header) {
	return func(d *device, m cast.Message, h cast.Header) {
		if h.Type != cast.TypeGetStatus {
			return
		}
		if m.Namespace == cast.NSReceiver {
			app := ours()
			app.Namespaces = []cast.Namespace{{Name: cast.NSConnection}}
			if withMedia {
				app.Namespaces = append(app.Namespaces, cast.Namespace{Name: cast.NSMedia})
			}
			d.say(cast.ReceiverID, cast.NSReceiver, cast.Status(h.RequestID, cast.ReceiverStatus{
				Applications: []cast.Application{app},
			}))
			return
		}
		ch := channel()
		d.say(transport, cast.NSMedia, cast.MediaStatusPayload(h.RequestID, cast.MediaStatus{
			MediaSessionID: mediaID,
			PlayerState:    cast.StatePlaying,
			CurrentTime:    120,
			Media:          &ch,
		}))
	}
}

func TestJoiningPicksUpWhatTheDeviceIsPlaying(t *testing.T) {
	raw, d := fake(t, busy(true))
	s, err := begin(raw, Options{}, time.Hour, func(s *Session) error {
		return s.join(context.Background())
	})
	if err != nil {
		t.Fatal(err)
	}
	st := s.State().Media
	if st.MediaSessionID != mediaID || st.Media.ContentID != channel().ContentID ||
		st.CurrentTime != 120 {
		t.Fatalf("joined %+v", st)
	}
	if err := s.Pause(); err != nil {
		t.Fatal(err)
	}
	m := d.expect(
		t,
		"pause",
		func(_ cast.Message, h cast.Header) bool { return h.Type == cast.TypePause },
	)
	if r, _ := cast.ParseMediaRequest(m.Payload); m.Destination != transport ||
		r.MediaSessionID != mediaID {
		t.Fatalf("pause %+v to %q", r, m.Destination)
	}
	s.Close()
	d.expect(t, "close", func(m cast.Message, h cast.Header) bool {
		if m.Namespace == cast.NSReceiver && h.Type == cast.TypeStop {
			t.Fatal("leaving a joined session stopped the device's app")
		}
		return m.Namespace == cast.NSConnection && h.Type == cast.TypeClose
	})
}

func TestJoiningAnAppWithoutMediaFindsNothing(t *testing.T) {
	raw, d := fake(t, busy(false))
	_, err := begin(raw, Options{}, time.Hour, func(s *Session) error {
		return s.join(context.Background())
	})
	if !errors.Is(err, ErrNothing) {
		t.Fatalf("err %v, want nothing playing", err)
	}
	for m := range d.got {
		if h, _ := cast.Kind(m.Payload); h.Type == cast.TypeStop || h.Type == cast.TypeLaunch {
			t.Fatalf("joining sent %s", h.Type)
		}
	}
}

func TestStopStopsTheMediaAndTheApp(t *testing.T) {
	s, d, ended := casting(t, func(d *device, m cast.Message, h cast.Header) {
		if m.Namespace == cast.NSReceiver && h.Type == cast.TypeStop {
			d.say(cast.ReceiverID, cast.NSReceiver, cast.Status(h.RequestID, cast.ReceiverStatus{}))
			return
		}
		playing(d, m, h)
	}, time.Hour)

	s.Stop(context.Background())

	media := d.expect(t, "media stop", func(m cast.Message, h cast.Header) bool {
		return m.Namespace == cast.NSMedia && h.Type == cast.TypeStopMedia
	})
	if r, _ := cast.ParseMediaRequest(media.Payload); r.MediaSessionID != mediaID {
		t.Fatalf("stopped media %d", r.MediaSessionID)
	}
	app := d.expect(t, "app stop", func(m cast.Message, h cast.Header) bool {
		return m.Namespace == cast.NSReceiver && h.Type == cast.TypeStop
	})
	if r, _ := cast.ParseStop(app.Payload); r.SessionID != appSession {
		t.Fatalf("stopped app %q", r.SessionID)
	}
	if e := ended.wait(t); e.Reason != cast.IdleCancelled || e.Err != nil {
		t.Fatalf("ended %+v", e)
	}
	select {
	case e := <-ended:
		t.Fatalf("ended twice: %+v", e)
	case <-time.After(50 * time.Millisecond):
	}
}
