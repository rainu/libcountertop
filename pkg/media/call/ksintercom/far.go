package ksintercom

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/gorilla/websocket"

	"github.com/ygelfand/libcountertop/pkg/media/call"
	"github.com/ygelfand/libcountertop/pkg/media/rtc"
)

const (
	requestWait = 4 * time.Second
	bodyMost    = 64 << 10
)

var errRefused = errors.New("the kiosk refused")

// party is a device as the intercom's messages describe it.
type party struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	Version string `json:"version"`
	TLS     bool   `json:"tls,omitempty"`
}

// offer says a call takes video, and whether the caller's camera is on.
type offer struct {
	Camera bool `json:"camera"`
}

type invitation struct {
	Call  string `json:"call"`
	Kind  string `json:"kind"`
	From  party  `json:"from"`
	Video *offer `json:"video,omitempty"`
}

type signal struct {
	Action string `json:"action"`
}

type answer struct {
	Status string `json:"status"`
	Video  bool   `json:"video,omitempty"`
}

// far is one call with a kiosk.
type far struct {
	x      *exchange
	id     string
	peer   string
	host   string
	placed bool
	secure bool
	video  bool
	voices chan *websocket.Conn
	views  chan *websocket.Conn
	link   *link
}

func (x *exchange) far(id, peer, host string, placed bool) *far {
	return &far{
		x: x, id: id, peer: peer, host: host, placed: placed,
		voices: make(chan *websocket.Conn, 1),
		views:  make(chan *websocket.Conn, 1),
	}
}

func (f *far) keep() {
	f.x.mu.Lock()
	f.x.open[f.id] = f
	f.x.mu.Unlock()
}

func (f *far) forget() {
	f.x.mu.Lock()
	delete(f.x.open, f.id)
	f.x.mu.Unlock()
	for _, waiting := range []chan *websocket.Conn{f.voices, f.views} {
		select {
		case conn := <-waiting:
			_ = conn.Close()
		default:
		}
	}
}

// arrive hands over a socket the kiosk opened, in place of one still waiting.
func arrive(waiting chan *websocket.Conn, conn *websocket.Conn) {
	for {
		select {
		case waiting <- conn:
			return
		default:
		}
		select {
		case old := <-waiting:
			_ = old.Close()
		default:
		}
	}
}

func await(ctx context.Context, waiting chan *websocket.Conn) (*websocket.Conn, error) {
	select {
	case conn := <-waiting:
		return conn, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *far) post(ctx context.Context, path string, body any) (int, answer, error) {
	var a answer
	data, err := json.Marshal(body)
	if err != nil {
		return 0, a, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestWait)
	defer cancel()
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		scheme("http", f.secure)+"://"+f.host+path,
		bytes.NewReader(data),
	)
	if err != nil {
		return 0, a, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.x.sign.token(f.id, f.x.self().ID, time.Now()))
	resp, err := client.Do(req)
	if err != nil {
		return 0, a, err
	}
	defer resp.Body.Close()
	_ = json.NewDecoder(io.LimitReader(resp.Body, bodyMost)).Decode(&a)
	return resp.StatusCode, a, nil
}

func (f *far) Open(m rtc.Media, lost func(call.Reason)) call.Link {
	f.link = newLink(m, func(r call.Reason) { f.forget(); lost(r) })
	switch {
	case f.placed && m.Screen != nil:
		f.link.arm(func(ctx context.Context) (*websocket.Conn, error) {
			return f.dialSocket(ctx, "video")
		}, false)
	case !f.placed && f.video:
		f.link.arm(func(ctx context.Context) (*websocket.Conn, error) {
			return await(ctx, f.views)
		}, true)
		f.link.roll()
	}
	return f.link
}

func (f *far) Ring(ctx context.Context) (call.Reason, error) {
	if k, ok := f.x.kiosk(f.peer); ok {
		k = f.x.ask(ctx, k)
		f.host, f.secure = hostPort(k.Addr, k.Port), k.Secure
	}
	in := invitation{Call: f.id, Kind: "call", From: f.x.party(f.secure)}
	if f.link.video != nil {
		in.Video = &offer{Camera: f.link.video.sending()}
	}
	f.keep()
	status, a, err := f.post(ctx, "/api/intercom/call", in)
	if err == nil && status == http.StatusOK {
		switch a.Status {
		case "ringing", "auto":
			if a.Video {
				f.link.roll()
			}
			return "", nil
		case "busy":
			f.forget()
			return call.ReasonBusy, nil
		}
	}
	f.forget()
	if err != nil {
		return "", err
	}
	slog.Info("kiosk did not take the call", "status", status, "answer", a.Status)
	return call.ReasonUnavailable, nil
}

func (f *far) signal(ctx context.Context, action string) error {
	status, _, err := f.post(ctx, "/api/intercom/call/"+url.PathEscape(f.id), signal{action})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("%s: %w: status %d", action, errRefused, status)
	}
	return nil
}

// Connect joins the voices: the caller opens the socket once the call is answered.
func (f *far) Connect(ctx context.Context) error {
	if f.placed {
		conn, err := f.dialSocket(ctx, "audio")
		if err != nil {
			return err
		}
		f.link.join(conn)
		return nil
	}
	if err := f.signal(ctx, "answer"); err != nil {
		return err
	}
	conn, err := await(ctx, f.voices)
	if err != nil {
		return fmt.Errorf("waiting for the kiosk's voice: %w", err)
	}
	f.link.join(conn)
	return nil
}

func (f *far) End(ctx context.Context, reason call.Reason) error {
	defer f.forget()
	action := "hangup"
	switch reason {
	case call.ReasonDeclined:
		action = "decline"
	case call.ReasonCancelled:
		action = "cancel"
	case call.ReasonUnanswered:
		action = "missed"
		if f.placed {
			action = "cancel"
		}
	}
	return f.signal(ctx, action)
}
