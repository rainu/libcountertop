package ksintercom

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/ygelfand/libcountertop/pkg/media/broadcast"
	"github.com/ygelfand/libcountertop/pkg/network/peer"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	announcement = "broadcast"
	voiceRate    = broadcast.Rate
	frameLength  = frameSamples * time.Second / voiceRate

	// A kiosk rings for up to 2 s over an announcement, and stops its sound at the end message.
	ringFor = 2 * time.Second
	tailFor = time.Second

	socketWait = 10 * time.Second
)

// Hear hands announcements from kiosks to a.
func (i *Intercom) Hear(a broadcast.Audience) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.audience = a
}

// Listeners are the kiosks an announcement goes to.
func (i *Intercom) Listeners() []peer.Peer {
	return slices.DeleteFunc(i.Peers(), func(p peer.Peer) bool { return !p.Callable() })
}

// Announce plays 16 kHz mono sound on every ready kiosk and returns how many took it.
func (i *Intercom) Announce(samples []int16) int {
	x := i.current()
	if x == nil {
		return 0
	}
	id := rand.Text()
	var took atomic.Int64
	var asked sync.WaitGroup
	for _, k := range x.list() {
		asked.Go(func() {
			h, err := x.invite(id, k)
			if err != nil {
				slog.Warn("announcement not delivered", "to", k.Name, "err", err)
				return
			}
			took.Add(1)
			safe.Go("kiosk announcement", func() { h.play(samples) })
		})
	}
	asked.Wait()
	return int(took.Load())
}

func (i *Intercom) Open(id string, p peer.Peer) (broadcast.Listener, error) {
	x := i.current()
	if x == nil {
		return nil, errors.New("kiosk calls are off")
	}
	k, ok := x.kiosk(p.ID)
	if !ok {
		return nil, errors.New("the kiosk is gone")
	}
	h, err := x.invite(id, k)
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (x *exchange) invite(id string, k Kiosk) (*hearer, error) {
	k = x.ask(x.ctx, k)
	if k.Status != Ready {
		return nil, errors.New(string(k.Status))
	}
	f := x.far(id, k.ID, hostPort(k.Addr, k.Port), true)
	f.secure = k.Secure
	status, a, err := f.post(x.ctx, "/api/intercom/call", invitation{
		Call: id, Kind: announcement, From: x.party(k.Secure),
	})
	switch {
	case err != nil:
		return nil, err
	case status != http.StatusOK || a.Status != "listening":
		return nil, errors.New(a.Status)
	}
	conn, err := f.dialSocket(x.ctx, "audio")
	if err != nil {
		return nil, err
	}
	return x.hearing(conn), nil
}

// hearer is a kiosk playing an announcement.
type hearer struct {
	conn       *websocket.Conn
	ctx        context.Context
	ring, tail time.Duration
}

func (x *exchange) hearing(conn *websocket.Conn) *hearer {
	ctx, left := context.WithCancel(x.ctx)
	conn.SetReadLimit(messageMost)
	safe.Go("kiosk announcement replies", func() {
		defer left()
		for !ended(conn) {
		}
	})
	if err := tell(conn, control{Type: "talk", On: true}); err != nil {
		slog.Debug("kiosk announcement", "err", err)
	}
	return &hearer{conn: conn, ctx: ctx, ring: x.ring, tail: x.tail}
}

func (h *hearer) Left() <-chan struct{} { return h.ctx.Done() }

func (h *hearer) Say(pcm []int16) error {
	_ = h.conn.SetWriteDeadline(time.Now().Add(writeWait))
	return h.conn.WriteMessage(websocket.BinaryMessage, bytesOf(pcm))
}

func (h *hearer) Close() {
	defer h.conn.Close()
	select {
	case <-h.ctx.Done():
	case <-time.After(h.tail):
		_ = tell(h.conn, control{Type: "end"})
	}
}

// play sends a finished recording at the speed it was spoken.
func (h *hearer) play(samples []int16) {
	defer h.Close()
	silence := make([]int16, frameSamples)
	frames := slices.Repeat([][]int16{silence}, int(h.ring/frameLength))
	for part := range slices.Chunk(samples, frameSamples) {
		frames = append(frames, append(slices.Clone(part), silence[len(part):]...))
	}
	pace := time.NewTicker(frameLength)
	defer pace.Stop()
	for _, frame := range frames {
		if h.Say(frame) != nil {
			return
		}
		select {
		case <-h.ctx.Done():
			return
		case <-pace.C:
		}
	}
}

// ended reads one message, and reports whether it was the last.
func ended(conn *websocket.Conn) bool {
	kind, data, err := conn.ReadMessage()
	if err != nil {
		return true
	}
	var m control
	return kind == websocket.TextMessage && json.Unmarshal(data, &m) == nil && m.Type == "end"
}

func tell(conn *websocket.Conn, m control) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
	return conn.WriteMessage(websocket.TextMessage, data)
}

// hear answers a kiosk's announcement and plays it as it arrives.
func (x *exchange) hear(f *far, from string) answer {
	x.i.mu.Lock()
	audience := x.i.audience
	x.i.mu.Unlock()
	if audience == nil {
		return answer{Status: "refused"}
	}
	f.keep()
	err := audience.Announced(from, func(ctx context.Context, play func([]int16)) {
		defer f.forget()
		f.listen(ctx, play)
	})
	switch {
	case errors.Is(err, broadcast.ErrBusy):
		f.forget()
		return answer{Status: "busy"}
	case err != nil:
		f.forget()
		return answer{Status: "refused"}
	}
	return answer{Status: "listening"}
}

func (f *far) listen(ctx context.Context, play func([]int16)) {
	ctx, done := context.WithCancel(ctx)
	defer done()
	waiting, cancel := context.WithTimeout(ctx, socketWait)
	conn, err := await(waiting, f.voices)
	cancel()
	if err != nil {
		slog.Warn("no sound came with the kiosk's announcement", "err", err)
		return
	}
	defer conn.Close()
	conn.SetReadLimit(messageMost)
	defer context.AfterFunc(ctx, func() {
		_ = tell(conn, control{Type: "end"})
		_ = conn.Close()
	})()
	defer context.AfterFunc(f.x.ctx, done)()
	alive := func() { _ = conn.SetReadDeadline(time.Now().Add(silentFor)) }
	conn.SetPongHandler(func(string) error { alive(); return nil })
	alive()
	safe.Go("kiosk announcement ping", func() { ping(ctx, conn) })

	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		alive()
		if kind == websocket.BinaryMessage {
			play(samplesOf(data))
			continue
		}
		var m control
		if json.Unmarshal(data, &m) == nil && m.Type == "end" {
			return
		}
	}
}

func ping(ctx context.Context, conn *websocket.Conn) {
	tick := time.NewTicker(pingEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeWait)) != nil {
				return
			}
		}
	}
}
