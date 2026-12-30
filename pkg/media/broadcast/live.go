package broadcast

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"slices"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/network/peer"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	// LiveCap marks a device that plays a broadcast while it is spoken.
	LiveCap = "live"

	liveHeader = "X-Countertop-Live"

	// Frame is how much sound goes out at a time, 80 ms.
	Frame = Rate * 80 / 1000

	hearChunk  = Rate * 20 / 1000
	backlog    = 128
	lastWords  = 250 * time.Millisecond
	pauseAfter = 200 * time.Millisecond
	pauseLead  = Rate * 60 / 1000
)

// Listener is one kiosk hearing a live broadcast.
type Listener interface {
	Say(pcm []int16) error
	// Left is closed when the kiosk stops listening.
	Left() <-chan struct{}
	// Close returns once the kiosk has played what it was sent.
	Close()
}

type Hearing int

const (
	Calling Hearing = iota
	Listening
	Away
)

// Ear is a device a live broadcast goes to.
type Ear struct {
	Name  string
	State Hearing
}

type ear struct {
	Ear
	voice chan []int16
}

// Live is a broadcast heard while it is spoken.
type Live struct {
	b       *Broadcaster
	changed func()
	ctx     context.Context
	stop    context.CancelFunc
	open    context.Context
	shut    context.CancelFunc
	workers sync.WaitGroup

	mu    sync.Mutex
	ears  []*ear
	mouth sync.WaitGroup
	lift  context.CancelFunc
}

// Listeners are the devices a broadcast goes to.
func (b *Broadcaster) Listeners() []peer.Peer { return append(b.Targets(), b.kiosks()...) }

func live(p peer.Peer) bool { return slices.Contains(p.Caps, LiveCap) }

// CanLive reports whether any device would hear a live broadcast.
func (b *Broadcaster) CanLive() bool {
	return slices.ContainsFunc(b.Targets(), live) || len(b.kiosks()) > 0
}

// Live connects every listener that plays live; changed is called when one starts or stops hearing it.
func (b *Broadcaster) Live(changed func()) *Live {
	ctx, stop := context.WithCancel(context.Background())
	open, shut := context.WithCancel(ctx)
	l := &Live{b: b, changed: changed, ctx: ctx, stop: stop, open: open, shut: shut}
	id := rand.Text()
	add := func(p peer.Peer, run func(*ear)) {
		e := &ear{Ear: Ear{Name: p.Name}, voice: make(chan []int16, backlog)}
		l.ears = append(l.ears, e)
		l.workers.Add(1)
		safe.Go("live broadcast", func() {
			defer l.workers.Done()
			run(e)
			for range e.voice {
			}
		})
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range b.Targets() {
		if !live(p) {
			away := Ear{Name: p.Name, State: Away}
			l.ears = append(l.ears, &ear{Ear: away, voice: make(chan []int16)})
			continue
		}
		add(p, func(e *ear) { l.toPeer(e, p) })
	}
	for _, p := range b.kiosks() {
		add(p, func(e *ear) { l.toKiosk(e, id, p) })
	}
	slog.Info("live broadcast", "to", len(l.ears))
	return l
}

func (l *Live) Ears() []Ear {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Ear, len(l.ears))
	for i, e := range l.ears {
		out[i] = e.Ear
	}
	return out
}

func (l *Live) set(e *ear, to Hearing) {
	l.mu.Lock()
	was := e.State
	e.State = to
	l.mu.Unlock()
	if was != to {
		l.changed()
	}
}

func (l *Live) Talking() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lift != nil
}

// Talk opens or closes the microphone.
func (l *Live) Talk(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !on {
		l.quiet()
		return
	}
	if l.lift != nil || l.open.Err() != nil {
		return
	}
	ctx, lift := context.WithCancel(l.ctx)
	l.lift = lift
	l.mouth.Add(1)
	safe.Go("live broadcast microphone", func() { defer l.mouth.Done(); l.speak(ctx) })
}

func (l *Live) quiet() {
	if l.lift != nil {
		l.lift()
		l.lift = nil
	}
}

func (l *Live) speak(held context.Context) {
	release := l.b.o.Turns.Listen()
	defer release()
	frames, stop := l.b.o.Sound.Frames()
	defer stop()
	ctx, end := context.WithCancel(l.ctx)
	defer end()
	defer context.AfterFunc(held, func() { time.AfterFunc(lastWords, end) })()

	var pending []int16
	for {
		select {
		case <-ctx.Done():
			l.say(append(pending, make([]int16, Frame-len(pending))...))
			return
		case pcm, ok := <-frames:
			if !ok {
				return
			}
			pending = append(pending, pcm...)
			for len(pending) >= Frame {
				l.say(slices.Clone(pending[:Frame]))
				pending = pending[Frame:]
			}
		}
	}
}

func (l *Live) say(frame []int16) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.ears {
		if e.State == Away {
			continue
		}
		select {
		case e.voice <- frame:
		default:
			slog.Debug("live broadcast fell behind", "to", e.Name)
		}
	}
}

// Close ends the broadcast once everything said has gone out.
func (l *Live) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open.Err() != nil {
		return
	}
	l.quiet()
	l.shut()
	safe.Go("live broadcast end", func() {
		defer l.stop()
		l.mouth.Wait()
		for _, e := range l.ears {
			close(e.voice)
		}
		l.workers.Wait()
		slog.Info("live broadcast over")
	})
}

func (l *Live) toKiosk(e *ear, id string, p peer.Peer) {
	defer l.set(e, Away)
	k, err := l.b.o.Kiosks.Open(id, p)
	if err != nil {
		slog.Warn("live broadcast not delivered", "to", p.Name, "err", err)
		return
	}
	defer k.Close()
	l.set(e, Listening)
	for {
		select {
		case <-k.Left():
			return
		case frame, ok := <-e.voice:
			if !ok || k.Say(frame) != nil {
				return
			}
		}
	}
}

func (l *Live) toPeer(e *ear, p peer.Peer) {
	defer l.set(e, Away)
	if err := l.stream(e, p); err != nil {
		slog.Warn("live broadcast not delivered", "to", p.Name, "err", err)
	}
}

func (l *Live) stream(e *ear, p peer.Peer) error {
	addr, err := p.SecureAddr()
	if err != nil {
		return err
	}
	body, voice := io.Pipe()
	ctx := httptrace.WithClientTrace(l.ctx, &httptrace.ClientTrace{
		Got100Continue: func() { l.set(e, Listening) },
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+Path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", format)
	req.Header.Set("Expect", "100-continue")
	req.Header.Set(fromHeader, l.b.o.Peers.Self().ID)
	req.Header.Set(liveHeader, "1")

	answered, done := context.WithCancel(l.ctx)
	var sending sync.WaitGroup
	sending.Go(func() {
		defer voice.Close()
		for {
			select {
			case <-answered.Done():
				return
			case frame, ok := <-e.voice:
				if !ok {
					return
				}
				if _, err := voice.Write(encode(frame)); err != nil {
					return
				}
			}
		}
	})
	resp, err := l.b.o.Client.Do(req)
	done()
	_ = body.Close()
	sending.Wait()
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		return errors.New(resp.Status)
	}
	return nil
}

// hear plays a live broadcast as its request body arrives.
func (b *Broadcaster) hear(w http.ResponseWriter, r *http.Request, from string) {
	over := make(chan struct{})
	err := b.Announced(from, func(ctx context.Context, play func([]int16)) {
		defer close(over)
		defer context.AfterFunc(ctx, func() {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now())
		})()
		body, buf := bufio.NewReader(r.Body), make([]byte, 2*hearChunk)
		for ctx.Err() == nil {
			n, err := io.ReadFull(body, buf)
			if n > 1 {
				play(decode(buf[:n&^1]))
			}
			if err != nil {
				return
			}
		}
	})
	switch {
	case errors.Is(err, ErrBusy):
		http.Error(w, "busy", http.StatusConflict)
		return
	case err != nil:
		http.Error(w, "not taking broadcasts", http.StatusForbidden)
		return
	}
	<-over
	w.WriteHeader(http.StatusAccepted)
}

// spaced puts a little silence ahead of sound that follows a pause, so late packets do not break it up.
func spaced(play func([]int16)) func([]int16) {
	last := time.Now()
	return func(pcm []int16) {
		if time.Since(last) > pauseAfter {
			play(make([]int16, pauseLead))
		}
		last = time.Now()
		play(pcm)
	}
}
