package castsender

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	heartbeatEvery  = 5 * time.Second
	heartbeatMissed = 3
	answerWithin    = 10 * time.Second
	playWithin      = 30 * time.Second
)

var (
	ErrRefused = errors.New("castsender: the device refused to play it")
	ErrStopped = errors.New("castsender: the device stopped the cast")
	ErrSilent  = errors.New("castsender: the device stopped answering")
	ErrNothing = errors.New("castsender: nothing is playing")
)

type State struct {
	Media  cast.MediaStatus
	Volume cast.Volume
}

type End struct {
	Reason string
	Err    error
}

type Options struct {
	Changed func(State)
	Ended   func(End)
}

type Session struct {
	conn    *cast.Conn
	peer    string
	done    chan struct{}
	started chan struct{}
	once    sync.Once

	mu       sync.Mutex
	next     int
	waiting  map[int]chan cast.Message
	heard    time.Time
	app      cast.Application
	launched bool
	media    int
	retired  int
	state    State
	ended    *End
	notify   Options
}

func dial(ctx context.Context, addr string) (net.Conn, error) {
	d := tls.Dialer{
		NetDialer: &net.Dialer{Timeout: answerWithin},
		//nolint:gosec // Cast devices present self-signed certificates
		Config: &tls.Config{InsecureSkipVerify: true},
	}
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("castsender: reaching %s: %w", addr, err)
	}
	return raw, nil
}

func Cast(
	ctx context.Context,
	addr string,
	m cast.Media,
	at time.Duration,
	o Options,
) (*Session, error) {
	raw, err := dial(ctx, addr)
	if err != nil {
		return nil, err
	}
	return start(ctx, raw, m, at, o, heartbeatEvery)
}

func Join(ctx context.Context, addr string, o Options) (*Session, error) {
	raw, err := dial(ctx, addr)
	if err != nil {
		return nil, err
	}
	return begin(raw, o, heartbeatEvery, func(s *Session) error { return s.join(ctx) })
}

func start(
	ctx context.Context,
	raw net.Conn,
	m cast.Media,
	at time.Duration,
	o Options,
	beat time.Duration,
) (*Session, error) {
	return begin(raw, o, beat, func(s *Session) error { return s.open(ctx, m, at) })
}

func begin(
	raw net.Conn,
	o Options,
	beat time.Duration,
	open func(*Session) error,
) (*Session, error) {
	s := &Session{
		conn:    cast.NewConn(raw),
		peer:    raw.RemoteAddr().String(),
		done:    make(chan struct{}),
		started: make(chan struct{}),
		waiting: map[int]chan cast.Message{},
		heard:   time.Now(),
	}
	s.conn.Trace = s.trace
	safe.Go("cast sender", s.read)
	safe.Go("cast sender heartbeat", func() { s.beat(beat) })

	if err := open(s); err != nil {
		s.leave()
		s.finish(End{Err: err})
		return nil, err
	}

	s.mu.Lock()
	if s.ended != nil {
		e := *s.ended
		s.mu.Unlock()
		return nil, errors.Join(ErrRefused, e.Err)
	}
	s.notify = o
	s.mu.Unlock()
	return s, nil
}

func (s *Session) open(ctx context.Context, m cast.Media, at time.Duration) error {
	if err := s.write(cast.NSConnection, cast.ReceiverID, cast.Connect()); err != nil {
		return err
	}

	reply, err := s.ask(ctx, cast.NSReceiver, cast.ReceiverID, func(h cast.Header) any {
		return cast.LaunchRequest{Header: h, AppID: cast.DefaultMediaReceiver}
	}, cast.TypeLaunch)
	if err != nil {
		return err
	}
	status, err := cast.ParseStatus(reply.Payload)
	if err != nil {
		return err
	}
	app, ok := running(status, cast.DefaultMediaReceiver)
	if !ok {
		return fmt.Errorf("castsender: %s did not start the media receiver", s.peer)
	}
	s.mu.Lock()
	s.app, s.launched = app, true
	s.mu.Unlock()

	if err := s.write(cast.NSConnection, app.TransportID, cast.Connect()); err != nil {
		return err
	}

	reply, err = s.ask(ctx, cast.NSMedia, app.TransportID, func(h cast.Header) any {
		return cast.LoadRequest{Header: h, Media: m, CurrentTime: at.Seconds()}
	}, cast.TypeLoad)
	if err != nil {
		return err
	}
	if h, _ := cast.Kind(reply.Payload); h.Type != cast.TypeMediaStatus {
		return fmt.Errorf("%w: %s", ErrRefused, h.Type)
	}

	timer := time.NewTimer(playWithin)
	defer timer.Stop()
	select {
	case <-s.started:
		return nil
	case <-s.done:
		return errors.Join(ErrRefused, s.over())
	case <-timer.C:
		return fmt.Errorf("castsender: %s did not start playing", s.peer)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Session) join(ctx context.Context) error {
	if err := s.write(cast.NSConnection, cast.ReceiverID, cast.Connect()); err != nil {
		return err
	}
	reply, err := s.ask(ctx, cast.NSReceiver, cast.ReceiverID, func(h cast.Header) any {
		return h
	}, cast.TypeGetStatus)
	if err != nil {
		return err
	}
	status, err := cast.ParseStatus(reply.Payload)
	if err != nil {
		return err
	}
	app, ok := showing(status)
	if !ok {
		return ErrNothing
	}
	s.mu.Lock()
	s.app = app
	s.mu.Unlock()

	if err := s.write(cast.NSConnection, app.TransportID, cast.Connect()); err != nil {
		return err
	}
	if _, err := s.ask(ctx, cast.NSMedia, app.TransportID, func(h cast.Header) any {
		return h
	}, cast.TypeGetStatus); err != nil {
		return err
	}
	s.mu.Lock()
	media := s.media
	s.mu.Unlock()
	if media == 0 {
		return ErrNothing
	}
	return nil
}

func showing(s cast.ReceiverStatus) (cast.Application, bool) {
	for _, a := range s.Applications {
		if a.IsIdleScreen || a.TransportID == "" {
			continue
		}
		for _, ns := range a.Namespaces {
			if ns.Name == cast.NSMedia {
				return a, true
			}
		}
	}
	return cast.Application{}, false
}

func (s *Session) Close() {
	s.mu.Lock()
	transport := s.app.TransportID
	s.mu.Unlock()
	if transport != "" {
		_ = s.write(cast.NSConnection, transport, cast.Close())
	}
	s.finish(End{Reason: cast.IdleCancelled})
}

func (s *Session) leave() {
	s.mu.Lock()
	app, launched := s.app, s.launched
	s.app = cast.Application{}
	s.mu.Unlock()
	if app.SessionID == "" || !launched {
		return
	}
	_ = s.write(cast.NSConnection, app.TransportID, cast.Close())
	_ = s.command(cast.NSReceiver, cast.ReceiverID, func(h cast.Header) any {
		return cast.StopRequest{Header: h, SessionID: app.SessionID}
	}, cast.TypeStop)
}

func running(s cast.ReceiverStatus, app string) (cast.Application, bool) {
	for _, a := range s.Applications {
		if a.AppID == app && a.TransportID != "" {
			return a, true
		}
	}
	return cast.Application{}, false
}

func (s *Session) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *Session) Load(ctx context.Context, m cast.Media) error {
	s.mu.Lock()
	transport := s.app.TransportID
	s.retired, s.media = s.media, 0
	s.state.Media = cast.MediaStatus{Media: &m}
	s.mu.Unlock()
	reply, err := s.ask(ctx, cast.NSMedia, transport, func(h cast.Header) any {
		return cast.LoadRequest{Header: h, Media: m}
	}, cast.TypeLoad)
	if err != nil {
		return err
	}
	if h, _ := cast.Kind(reply.Payload); h.Type != cast.TypeMediaStatus {
		return fmt.Errorf("%w: %s", ErrRefused, h.Type)
	}
	return nil
}

func (s *Session) Play() error  { return s.control(cast.TypePlay, 0) }
func (s *Session) Pause() error { return s.control(cast.TypePause, 0) }

func (s *Session) Seek(to time.Duration) error { return s.control(cast.TypeSeek, to) }

func (s *Session) SetVolume(level float64) error {
	return s.command(cast.NSReceiver, cast.ReceiverID, func(h cast.Header) any {
		return cast.SetVolumeRequest{Header: h, Volume: cast.Volume{Level: &level}}
	}, cast.TypeSetVolume)
}

func (s *Session) Mute(muted bool) error {
	return s.command(cast.NSReceiver, cast.ReceiverID, func(h cast.Header) any {
		return cast.SetVolumeRequest{Header: h, Volume: cast.Volume{Muted: &muted}}
	}, cast.TypeSetVolume)
}

func (s *Session) Stop(ctx context.Context) {
	s.mu.Lock()
	if s.ended != nil {
		s.mu.Unlock()
		return
	}
	app, media := s.app, s.media
	s.app = cast.Application{}
	s.mu.Unlock()

	if media != 0 {
		_ = s.command(cast.NSMedia, app.TransportID, func(h cast.Header) any {
			return cast.MediaRequest{Header: h, MediaSessionID: media}
		}, cast.TypeStopMedia)
	}
	_ = s.write(cast.NSConnection, app.TransportID, cast.Close())
	_, _ = s.ask(ctx, cast.NSReceiver, cast.ReceiverID, func(h cast.Header) any {
		return cast.StopRequest{Header: h, SessionID: app.SessionID}
	}, cast.TypeStop)
	s.finish(End{Reason: cast.IdleCancelled})
}

func (s *Session) control(kind string, to time.Duration) error {
	s.mu.Lock()
	transport, media := s.app.TransportID, s.media
	s.mu.Unlock()
	return s.command(cast.NSMedia, transport, func(h cast.Header) any {
		return cast.MediaRequest{Header: h, MediaSessionID: media, CurrentTime: to.Seconds()}
	}, kind)
}

func (s *Session) command(ns, to string, build func(cast.Header) any, kind string) error {
	s.mu.Lock()
	s.next++
	id := s.next
	s.mu.Unlock()
	return s.send(ns, to, build(cast.Header{Type: kind, RequestID: id}))
}

func (s *Session) ask(
	ctx context.Context,
	ns, to string,
	build func(cast.Header) any,
	kind string,
) (cast.Message, error) {
	s.mu.Lock()
	s.next++
	id := s.next
	reply := make(chan cast.Message, 1)
	s.waiting[id] = reply
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.waiting, id)
		s.mu.Unlock()
	}()

	if err := s.send(ns, to, build(cast.Header{Type: kind, RequestID: id})); err != nil {
		return cast.Message{}, err
	}

	timer := time.NewTimer(answerWithin)
	defer timer.Stop()
	select {
	case m := <-reply:
		return m, nil
	case <-s.done:
		return cast.Message{}, s.over()
	case <-timer.C:
		return cast.Message{}, fmt.Errorf("castsender: %s did not answer a %s", s.peer, kind)
	case <-ctx.Done():
		return cast.Message{}, ctx.Err()
	}
}

func (s *Session) send(ns, to string, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("castsender: writing a message: %w", err)
	}
	return s.write(ns, to, string(body))
}

func (s *Session) write(ns, to, payload string) error {
	return s.conn.Write(cast.Message{
		Source:      cast.SenderID,
		Destination: to,
		Namespace:   ns,
		Payload:     payload,
	})
}

func (s *Session) read() {
	for {
		m, err := s.conn.Read()
		if err != nil {
			s.finish(End{Err: err})
			return
		}
		s.mu.Lock()
		s.heard = time.Now()
		s.mu.Unlock()
		s.receive(m)
	}
}

func (s *Session) receive(m cast.Message) {
	h, err := cast.Kind(m.Payload)
	if err != nil {
		return
	}

	switch {
	case m.Namespace == cast.NSHeartbeat && h.Type == cast.TypePing:
		_ = s.write(cast.NSHeartbeat, m.Source, cast.Pong())
	case m.Namespace == cast.NSConnection && h.Type == cast.TypeClose:
		s.finish(End{Err: ErrStopped})
	case h.Type == cast.TypeStatus:
		s.receiverStatus(m.Payload)
	case h.Type == cast.TypeMediaStatus:
		s.mediaStatus(m.Payload)
	}

	if h.RequestID == 0 {
		return
	}
	s.mu.Lock()
	reply := s.waiting[h.RequestID]
	s.mu.Unlock()
	if reply != nil {
		select {
		case reply <- m:
		default:
		}
	}
}

func (s *Session) receiverStatus(p string) {
	status, err := cast.ParseStatus(p)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.state.Volume = status.Volume
	gone := s.app.SessionID != "" && !holds(status, s.app.SessionID)
	s.mu.Unlock()

	s.changed()
	if gone {
		s.finish(End{Err: ErrStopped})
	}
}

func holds(s cast.ReceiverStatus, session string) bool {
	for _, a := range s.Applications {
		if a.SessionID == session {
			return true
		}
	}
	return false
}

func (s *Session) mediaStatus(p string) {
	statuses, err := cast.ParseMediaStatus(p)
	if err != nil {
		return
	}
	var end *End
	playing := false
	s.mu.Lock()
	if len(statuses) == 0 && s.media != 0 {
		end = &End{Err: ErrStopped}
	}
	for _, st := range statuses {
		if s.media != 0 && st.MediaSessionID != s.media || st.MediaSessionID == s.retired {
			continue
		}
		s.media = st.MediaSessionID
		if st.Media == nil {
			st.Media = s.state.Media.Media
		}
		s.state.Media = st
		switch st.PlayerState {
		case cast.StatePlaying, cast.StateBuffering, cast.StatePaused:
			playing = true
		case cast.StateIdle:
			if st.IdleReason != "" {
				end = &End{Reason: st.IdleReason}
			}
		}
	}
	s.mu.Unlock()

	if playing {
		s.once.Do(func() { close(s.started) })
	}
	s.changed()
	if end != nil {
		s.leave()
		s.finish(*end)
	}
}

func (s *Session) beat(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
		}
		s.mu.Lock()
		quiet := time.Since(s.heard)
		s.mu.Unlock()
		if quiet > every*heartbeatMissed {
			s.finish(End{Err: ErrSilent})
			return
		}
		_ = s.write(cast.NSHeartbeat, cast.ReceiverID, cast.Ping())
	}
}

func (s *Session) changed() {
	s.mu.Lock()
	fn, state := s.notify.Changed, s.state
	s.mu.Unlock()
	if fn != nil {
		fn(state)
	}
}

func (s *Session) trace(in bool, m cast.Message) {
	if m.Namespace == cast.NSHeartbeat {
		return
	}
	way := "cast sender out"
	if in {
		way = "cast sender in"
	}
	slog.Debug(way, "peer", s.peer, "from", m.Source, "to", m.Destination,
		"namespace", m.Namespace, "body", m.Payload)
}

func (s *Session) finish(e End) {
	s.mu.Lock()
	if s.ended != nil {
		s.mu.Unlock()
		return
	}
	s.ended = &e
	fn := s.notify.Ended
	s.mu.Unlock()
	slog.Debug("cast sender ended", "peer", s.peer, "reason", e.Reason, "err", e.Err)

	close(s.done)
	s.conn.CloseWhenSent(answerWithin)
	if fn != nil {
		fn(e)
	}
}

func (s *Session) over() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended == nil || s.ended.Err == nil {
		return ErrStopped
	}
	return s.ended.Err
}
