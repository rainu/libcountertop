package ksintercom

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"log/slog"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/gorilla/websocket"

	"github.com/ygelfand/libcountertop/pkg/media/callstatus"
	"github.com/ygelfand/libcountertop/pkg/media/rtc"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	pictureHeader = 9
	pictureMost   = 4 << 20
	inFlight      = 6
	reopenEvery   = 2 * time.Second
	askEvery      = 500 * time.Millisecond
)

type notice struct {
	Type string `json:"type"`
	On   *bool  `json:"on,omitempty"`
	N    uint64 `json:"n,omitempty"`
}

// video is a call's pictures over a second WebSocket, one H.264 frame a message.
type video struct {
	media rtc.Media
	// next waits for the socket to use, after any earlier one closed.
	next   func(ctx context.Context) (*websocket.Conn, error)
	camera func(on bool)
	sized  func(callstatus.Size)

	blind atomic.Bool

	mu   sync.Mutex
	conn *websocket.Conn

	sent, recv, keys atomic.Uint64
	waiting, asked   atomic.Uint64
	wanted           atomic.Uint64
}

func (v *video) run(ctx context.Context) {
	for ctx.Err() == nil {
		conn, err := v.next(ctx)
		if err != nil {
			slog.Debug("kiosk call video", "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(reopenEvery):
			}
			continue
		}
		v.carry(ctx, conn)
	}
}

func (v *video) carry(ctx context.Context, conn *websocket.Conn) {
	slog.Info("kiosk call video connected")
	conn.SetReadLimit(pictureMost)
	ctx, stop := context.WithCancel(ctx)
	v.mu.Lock()
	v.conn = conn
	v.mu.Unlock()
	var acked, sent atomic.Uint64
	var workers sync.WaitGroup
	workers.Add(1)
	safe.Go("kiosk call camera", func() { defer workers.Done(); v.film(ctx, &sent, &acked) })
	unhook := context.AfterFunc(ctx, func() { _ = conn.Close() })
	v.tell()
	v.RequestKey()
	v.watch(conn, &sent, &acked)
	v.mu.Lock()
	v.conn = nil
	v.mu.Unlock()
	stop()
	unhook()
	_ = conn.Close()
	workers.Wait()
}

func (v *video) watch(conn *websocket.Conn, sent, acked *atomic.Uint64) {
	var got uint64
	var first uint32
	var asked time.Time
	var size callstatus.Size
	started, broken := false, true
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if kind == websocket.TextMessage {
			v.heard(data, sent, acked)
			continue
		}
		got++
		v.say(notice{Type: "ack", N: got})
		if len(data) <= pictureHeader || v.media.Screen == nil {
			continue
		}
		key := data[0]&1 != 0
		v.recv.Add(1)
		if key {
			v.keys.Add(1)
			broken = false
		}
		if broken {
			v.waiting.Add(1)
			if time.Since(asked) >= askEvery {
				asked = time.Now()
				v.RequestKey()
			}
			continue
		}
		now := callstatus.Size{
			Width:  int(binary.BigEndian.Uint16(data[1:])),
			Height: int(binary.BigEndian.Uint16(data[3:])),
		}
		if now != size && now.Width > 0 && now.Height > 0 {
			size = now
			v.sized(size)
		}
		at := binary.BigEndian.Uint32(data[5:])
		if !started {
			first, started = at, true
		}
		v.media.Screen.Show(rtc.Frame{
			Data: data[pictureHeader:],
			PTS:  time.Duration(at-first) * time.Millisecond,
			Key:  key,
		})
	}
}

func (v *video) heard(data []byte, sent, acked *atomic.Uint64) {
	var m notice
	if json.Unmarshal(data, &m) != nil {
		return
	}
	switch m.Type {
	case "ack":
		if m.N > acked.Load() && m.N <= sent.Load() {
			acked.Store(m.N)
		}
	case "camera":
		v.camera(m.On != nil && *m.On)
	case "key":
		v.wanted.Add(1)
		if v.media.Camera != nil {
			v.media.Camera.Key()
		}
	}
}

func (v *video) film(ctx context.Context, sent, acked *atomic.Uint64) {
	if v.media.Camera == nil {
		return
	}
	frames, done := v.media.Camera.Frames()
	defer done()
	v.media.Camera.Key()
	var size callstatus.Size
	var asked time.Time
	waiting := true
	for {
		select {
		case <-ctx.Done():
			return
		case f, ok := <-frames:
			if !ok {
				return
			}
			if v.blind.Load() || sent.Load()-acked.Load() >= inFlight {
				waiting = true
				continue
			}
			if waiting && !f.Key {
				if time.Since(asked) >= askEvery {
					asked = time.Now()
					v.media.Camera.Key()
				}
				continue
			}
			waiting = false
			if f.Key {
				if now, ok := sizeOf(f.Data); ok {
					size = now
				}
			}
			sent.Add(1)
			if v.send(websocket.BinaryMessage, picture(f, size)) != nil {
				return
			}
			v.sent.Add(1)
		}
	}
}

func (v *video) send(kind int, data []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.conn == nil {
		return websocket.ErrCloseSent
	}
	_ = v.conn.SetWriteDeadline(time.Now().Add(writeWait))
	return v.conn.WriteMessage(kind, data)
}

func (v *video) say(m notice) {
	data, err := json.Marshal(m)
	if err == nil {
		err = v.send(websocket.TextMessage, data)
	}
	if err != nil {
		slog.Debug("kiosk call video message", "type", m.Type, "err", err)
	}
}

func (v *video) sending() bool { return v.media.Camera != nil && !v.blind.Load() }

func (v *video) tell() {
	on := v.sending()
	v.say(notice{Type: "camera", On: &on})
}

func (v *video) CameraOff(off bool) {
	if v.blind.Swap(off) != off {
		v.tell()
	}
}

func (v *video) RequestKey() {
	if v.media.Screen == nil {
		return
	}
	v.asked.Add(1)
	v.say(notice{Type: "key"})
}

func picture(f rtc.Frame, size callstatus.Size) []byte {
	out := make([]byte, pictureHeader, pictureHeader+len(f.Data))
	if f.Key {
		out[0] = 1
	}
	binary.BigEndian.PutUint16(out[1:], uint16(size.Width))
	binary.BigEndian.PutUint16(out[3:], uint16(size.Height))
	binary.BigEndian.PutUint32(out[5:], uint32(f.PTS.Milliseconds()))
	return append(out, f.Data...)
}

func sizeOf(annexB []byte) (callstatus.Size, bool) {
	var au h264.AnnexB
	if au.Unmarshal(annexB) != nil {
		return callstatus.Size{}, false
	}
	for _, n := range au {
		if len(n) == 0 || h264.NALUType(n[0]&0x1f) != h264.NALUTypeSPS {
			continue
		}
		var sps h264.SPS
		if sps.Unmarshal(n) != nil {
			return callstatus.Size{}, false
		}
		return callstatus.Size{Width: sps.Width(), Height: sps.Height()}, true
	}
	return callstatus.Size{}, false
}

func (f *far) dialSocket(ctx context.Context, what string) (*websocket.Conn, error) {
	u := url.URL{
		Scheme:   scheme("ws", f.secure),
		Host:     f.host,
		Path:     "/api/intercom/" + what + "/" + f.id,
		RawQuery: url.Values{"token": {f.x.sign.token(f.id, f.x.self().ID, time.Now())}}.Encode(),
	}
	conn, resp, err := dialer.DialContext(ctx, u.String(), nil)
	if resp != nil {
		_ = resp.Body.Close()
	}
	return conn, err
}
