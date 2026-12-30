package ksintercom

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/ygelfand/libcountertop/pkg/audio/upsample"
	"github.com/ygelfand/libcountertop/pkg/media/call"
	"github.com/ygelfand/libcountertop/pkg/media/callstatus"
	"github.com/ygelfand/libcountertop/pkg/media/rtc"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	frameSamples = 1280
	messageMost  = 64 << 10
	writeWait    = 2 * time.Second
	pingEvery    = 5 * time.Second
	silentFor    = 15 * time.Second
	leadIn       = rtc.PlayRate * rtc.PlayChannels * 60 / 1000
)

type control struct {
	Type string `json:"type"`
	On   bool   `json:"on"`
}

// link is a call's voice over one WebSocket, 80 ms of 16 kHz mono PCM a message, and its video over another.
type link struct {
	media rtc.Media
	lost  func(call.Reason)

	ctx     context.Context
	stop    context.CancelFunc
	workers sync.WaitGroup
	life    sync.Mutex
	closed  sync.Once

	write sync.Mutex
	voice *websocket.Conn
	video *video

	muted      atomic.Bool
	sent, recv atomic.Uint64

	mu     sync.Mutex
	remote callstatus.Status
}

func newLink(m rtc.Media, lost func(call.Reason)) *link {
	ctx, stop := context.WithCancel(context.Background())
	return &link{media: m, lost: lost, ctx: ctx, stop: stop}
}

func (l *link) worker(name string, run func()) {
	l.life.Lock()
	defer l.life.Unlock()
	if l.ctx.Err() != nil {
		return
	}
	l.workers.Add(1)
	safe.Go(name, func() { defer l.workers.Done(); run() })
}

func (l *link) join(conn *websocket.Conn) {
	conn.SetReadLimit(messageMost)
	l.write.Lock()
	l.voice = conn
	l.write.Unlock()
	l.worker("kiosk call voice out", func() { l.speak(conn) })
	l.worker("kiosk call voice in", func() { l.hear(conn) })
}

func (l *link) roll() { l.worker("kiosk call video", func() { l.video.run(l.ctx) }) }

func (l *link) arm(next func(context.Context) (*websocket.Conn, error), cameraOn bool) {
	l.video = &video{
		media:  l.media,
		next:   next,
		camera: func(on bool) { l.tell(func(s *callstatus.Status) { s.CameraOff = !on }) },
		sized:  func(sz callstatus.Size) { l.receive("size", sz) },
	}
	l.tell(func(s *callstatus.Status) { s.CameraOff = !cameraOn })
}

func (l *link) speak(conn *websocket.Conn) {
	frames, done := l.media.Audio.Frames()
	defer done()
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	pending := make([]int16, 0, 2*frameSamples)
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-ping.C:
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeWait)) != nil {
				return
			}
		case pcm, ok := <-frames:
			if !ok {
				return
			}
			if l.muted.Load() {
				pending = pending[:0]
				continue
			}
			pending = append(pending, pcm...)
			for len(pending) >= frameSamples {
				if l.send(websocket.BinaryMessage, bytesOf(pending[:frameSamples])) != nil {
					return
				}
				l.sent.Add(1)
				pending = append(pending[:0], pending[frameSamples:]...)
			}
		}
	}
}

func (l *link) hear(conn *websocket.Conn) {
	up, _ := upsample.New(upsample.Sinc, rtc.PlayRate)
	alive := func() { _ = conn.SetReadDeadline(time.Now().Add(silentFor)) }
	conn.SetPongHandler(func(string) error { alive(); return nil })
	alive()
	var out []int16
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			if l.ctx.Err() == nil {
				l.lost(call.ReasonDropped)
			}
			return
		}
		alive()
		if kind == websocket.BinaryMessage {
			l.recv.Add(1)
			if l.drained() {
				l.media.Audio.Play(make([]int16, leadIn))
			}
			out = up.Run(samplesOf(data), out[:0])
			l.media.Audio.Play(out)
			continue
		}
		var m control
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.Type {
		case "talk":
			l.tell(func(s *callstatus.Status) { s.Muted = !m.On })
		case "end":
			l.lost(call.ReasonHangup)
			return
		}
	}
}

func (l *link) drained() bool {
	q, ok := l.media.Audio.(interface{ Queued() int })
	return ok && q.Queued() == 0
}

// tell hands on the far side's status; its voice and video sockets report parts of it at the same time.
func (l *link) tell(change func(*callstatus.Status)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	change(&l.remote)
	l.receive("status", l.remote)
}

func (l *link) receive(kind string, v any) {
	if l.media.Received == nil {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		slog.Debug("kiosk call status", "err", err)
		return
	}
	l.media.Received(rtc.Message{Kind: kind, Data: data})
}

func (l *link) send(kind int, data []byte) error {
	l.write.Lock()
	defer l.write.Unlock()
	if l.voice == nil {
		return rtc.ErrNotOpen
	}
	_ = l.voice.SetWriteDeadline(time.Now().Add(writeWait))
	return l.voice.WriteMessage(kind, data)
}

func (l *link) say(m control) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return l.send(websocket.TextMessage, data)
}

func (l *link) Send(kind string, _ any) error {
	if kind != "status" {
		return nil
	}
	return l.say(control{Type: "talk", On: !l.muted.Load()})
}

func (l *link) Mute(on bool) { l.muted.Store(on) }
func (l *link) Muted() bool  { return l.muted.Load() }

func (l *link) CameraOff(off bool) {
	if l.video != nil {
		l.video.CameraOff(off)
	}
}

func (l *link) Sending() bool { return l.video != nil && l.video.sending() }

func (l *link) RequestKey() {
	if l.video != nil {
		l.video.RequestKey()
	}
}

func (l *link) Stats() rtc.Stats {
	s := rtc.Stats{AudioSent: l.sent.Load(), AudioRecv: l.recv.Load()}
	if v := l.video; v != nil {
		s.VideoSent, s.VideoRecv, s.VideoKeys = v.sent.Load(), v.recv.Load(), v.keys.Load()
		s.VideoWaiting = v.waiting.Load()
		s.KeysRequested, s.KeysAsked = v.asked.Load(), v.wanted.Load()
	}
	return s
}

func (l *link) Close() error {
	l.closed.Do(func() {
		l.life.Lock()
		l.stop()
		l.life.Unlock()
		_ = l.say(control{Type: "end"})
		l.write.Lock()
		if l.voice != nil {
			_ = l.voice.Close()
		}
		l.write.Unlock()
		l.workers.Wait()
	})
	return nil
}

func bytesOf(pcm []int16) []byte {
	out := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(out[2*i:], uint16(v))
	}
	return out
}

func samplesOf(data []byte) []int16 {
	out := make([]int16, len(data)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(data[2*i:]))
	}
	return out
}
