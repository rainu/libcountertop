package sendspin

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sendspin/sendspin-go/pkg/protocol"
	"github.com/gorilla/websocket"

	"github.com/ygelfand/libcountertop/pkg/hook"
)

func pcmChunk(at int64, frames int, value int16) protocol.AudioChunk {
	data := make([]byte, frames*Channels*2)
	for i := range frames * Channels {
		binary.LittleEndian.PutUint16(data[i*2:], uint16(value))
	}
	return protocol.AudioChunk{Timestamp: at, Data: data}
}

func TestAudioBeforeTheFirstClockSyncIsHeldThenPlayed(t *testing.T) {
	dec, err := newPCMDecoder(16)
	if err != nil {
		t.Fatal(err)
	}
	o := playing(t)
	s := &Session{out: o, dec: dec}

	s.heard(pcmChunk(microsFor(0), 480, 7))
	s.heard(pcmChunk(microsFor(480), 480, 8))
	if got := o.QueuedMs(); got != 0 {
		t.Fatalf("%d ms reached the speaker before the clock had synced", got)
	}

	s.offset.Store(true)
	s.heard(pcmChunk(microsFor(960), 480, 9))
	if got := o.QueuedMs(); got != 30 {
		t.Fatalf("queued %d ms after the sync, want all 30", got)
	}
	got := rendered(o, 1000, 1440)
	for i, want := range []int16{7, 8, 9} {
		if v := got[i*480*Channels]; v != want {
			t.Errorf("chunk %d starts with %d, want %d", i, v, want)
		}
	}
	if s.early != nil || s.held != 0 {
		t.Error("held audio is still kept after it was played")
	}
}

func TestAClearedStreamDropsTheAudioItHeld(t *testing.T) {
	dec, err := newPCMDecoder(16)
	if err != nil {
		t.Fatal(err)
	}
	o := playing(t)
	s := &Session{
		out:    o,
		dec:    dec,
		client: &protocol.Client{AudioChunks: make(chan protocol.AudioChunk)},
	}
	s.heard(pcmChunk(microsFor(0), 480, 7))
	s.cleared()

	s.offset.Store(true)
	s.heard(pcmChunk(microsFor(480), 480, 8))
	if got := o.QueuedMs(); got != 10 {
		t.Errorf("queued %d ms, want only the 10 ms sent after the clear", got)
	}
}

type room struct {
	hook  hook.Hook[int]
	mu    sync.Mutex
	level int
	muted bool
}

func (r *room) Level() int                     { r.mu.Lock(); defer r.mu.Unlock(); return r.level }
func (r *room) Muted() bool                    { r.mu.Lock(); defer r.mu.Unlock(); return r.muted }
func (r *room) Watch(changed func(int)) func() { return r.hook.Listen(changed) }

func (r *room) Set(level int) {
	r.mu.Lock()
	r.level = level
	r.mu.Unlock()
	r.hook.Emit(level)
}

func (r *room) Mute(on bool) {
	r.mu.Lock()
	r.muted = on
	r.mu.Unlock()
	r.hook.Emit(r.Level())
}

type told struct {
	Type    string `json:"type"`
	Payload struct {
		Player map[string]any `json:"player"`
	} `json:"payload"`
}

func TestTheServerHearsEveryVolumeChangeAndCanSetIt(t *testing.T) {
	r := &room{level: 60}
	out := NewOutput(nil, Controls{Volume: r, Media: r})
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := up.Upgrade(w, req, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = newSession(
			conn,
			out,
			nil,
			"kitchen",
			Identity{ID: "aa"},
			Callbacks{},
		).run(req.Context())
	}))
	defer srv.Close()

	server, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	send := func(kind string, payload any) {
		t.Helper()
		if err := server.WriteJSON(map[string]any{"type": kind, "payload": payload}); err != nil {
			t.Fatal(err)
		}
	}
	state := func(volume float64, muted bool) {
		t.Helper()
		_ = server.SetReadDeadline(time.Now().Add(5 * time.Second))
		for {
			var m told
			if err := server.ReadJSON(&m); err != nil {
				t.Fatalf("no report of volume %v, muted %v: %v", volume, muted, err)
			}
			p := m.Payload.Player
			if m.Type != "client/state" || p["volume"] != volume || p["muted"] != muted {
				continue
			}
			if !reflect.DeepEqual(p["supported_commands"], []any{"volume", "mute"}) {
				t.Errorf("declared %v", p["supported_commands"])
			}
			return
		}
	}

	var hello told
	if err := server.ReadJSON(&hello); err != nil || hello.Type != "client/hello" {
		t.Fatal(hello.Type, err)
	}
	send("server/hello", map[string]any{
		"server_id": "s", "name": "server", "version": 1,
		"active_roles": []string{"player@v1"}, "connection_reason": "discovery",
	})
	state(60, false)
	r.Set(35)
	state(35, false)
	r.Set(0)
	state(0, false)
	r.Mute(true)
	state(0, true)
	r.Mute(false)
	state(0, false)
	send("server/command", map[string]any{
		"player": map[string]any{"command": "volume", "volume": 80},
	})
	state(80, false)
	if r.Level() != 80 {
		t.Errorf("the room is at %d", r.Level())
	}
}
