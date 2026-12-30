package ksintercom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/libp2p/zeroconf/v2"

	"github.com/ygelfand/libcountertop/pkg/media/call"
	"github.com/ygelfand/libcountertop/pkg/network/address"
	"github.com/ygelfand/libcountertop/pkg/network/advertise"
	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
	"github.com/ygelfand/libcountertop/pkg/network/peer"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
)

const (
	service    = "_kiosk-satellite._tcp"
	domain     = "local."
	ttl        = 120
	headerWait = 5 * time.Second
	// own marks this project's devices, which call each other their own way.
	own = "countertop"
)

type identity struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Enabled  bool     `json:"enabled"`
	Key      string   `json:"key"`
	DND      bool     `json:"dnd"`
	Video    bool     `json:"video"`
	Endpoint endpoint `json:"endpoint"`
}

type endpoint struct {
	Port int  `json:"port"`
	TLS  bool `json:"tls"`
}

// exchange is the intercom while it is on, under one key.
type exchange struct {
	i       *Intercom
	ctx     context.Context
	calls   *call.Calls
	sign    *signer
	watch   *mdnswatch.Watcher
	entries func() []mdnswatch.Entry
	port    int

	ring, tail time.Duration

	mu      sync.Mutex
	open    map[string]*far
	answers map[string]Kiosk
	asking  map[string]chan struct{}
}

func (i *Intercom) exchange(ctx context.Context, calls *call.Calls, key string) *exchange {
	watch := mdnswatch.New(service)
	return &exchange{
		i:       i,
		ctx:     ctx,
		calls:   calls,
		sign:    newSigner(key),
		watch:   watch,
		entries: watch.Entries,
		port:    Port,
		ring:    ringFor,
		tail:    tailFor,
		open:    map[string]*far{},
		answers: map[string]Kiosk{},
		asking:  map[string]chan struct{}{},
	}
}

func (x *exchange) self() peer.Peer { return x.i.options.Self() }

// party is this device to a kiosk, under that kiosk's own encryption setting.
func (x *exchange) party(secure bool) party {
	me := x.self()
	p := party{ID: me.ID, Name: me.Name, Port: x.port, Version: me.Version, TLS: secure}
	for _, ip := range address.Addresses() {
		if ip.To4() != nil {
			p.Address = ip.String()
			break
		}
	}
	return p
}

func (x *exchange) run(ctx context.Context) error {
	if x.i.options.Open != nil {
		if err := x.i.options.Open(true); err != nil {
			slog.Error("opening the kiosk intercom port failed", "port", Port, "err", err)
		}
		defer func() {
			if err := x.i.options.Open(false); err != nil {
				slog.Warn("closing the kiosk intercom port failed", "port", Port, "err", err)
			}
		}()
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp4", fmt.Sprintf(":%d", Port))
	if err != nil {
		return fmt.Errorf("kiosk intercom: %w", err)
	}
	config, err := serving()
	if err != nil {
		_ = ln.Close()
		return fmt.Errorf("kiosk intercom: %w", err)
	}
	ln = listener{ln, config}
	srv := &http.Server{Handler: x.handler(), ReadHeaderTimeout: headerWait}
	var workers sync.WaitGroup
	defer workers.Wait()
	workers.Add(2)
	safe.Go("kiosk intercom server", func() {
		defer workers.Done()
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			slog.Warn("kiosk intercom stopped", "err", err)
		}
	})
	safe.Go("kiosk intercom advertise", func() { defer workers.Done(); x.advertise(ctx) })
	defer srv.Close()
	for _, stop := range []func(){
		x.watch.Found.Listen(x.announced),
		x.watch.Changed.Listen(x.announced),
		x.watch.Lost.Listen(x.gone),
	} {
		defer stop()
	}
	slog.Info("kiosk intercom on", "port", Port)
	defer slog.Info("kiosk intercom off")
	return x.watch.Run(ctx)
}

func (x *exchange) advertise(ctx context.Context) {
	advertise.Advertise(ctx, "kiosk intercom", func(ips []net.IP) (func(), error) {
		me := x.self()
		v4 := make([]net.IP, 0, len(ips))
		for _, ip := range ips {
			if ip.To4() != nil {
				v4 = append(v4, ip)
			}
		}
		if len(v4) == 0 {
			return nil, peer.ErrNoRoute
		}
		name := "ks-" + me.ID
		srv, err := zeroconf.RegisterProxy(
			name,
			service,
			domain,
			Port,
			name,
			advertise.Strings(v4),
			[]string{
				"id=" + me.ID,
				"name=" + me.Name,
				"version=" + me.Version,
				fmt.Sprintf("port=%d", Port),
				"admin=http://" + v4[0].String(),
				own + "=1",
			},
			nil,
			zeroconf.TTL(ttl),
		)
		if err != nil {
			return nil, err
		}
		return srv.Shutdown, nil
	})
}

func (x *exchange) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/intercom/identity", x.identity)
	mux.HandleFunc("POST /api/intercom/call", x.invited)
	mux.HandleFunc("POST /api/intercom/call/{call}", x.signaled)
	mux.HandleFunc(
		"GET /api/intercom/audio/{call}",
		x.socket(func(f *far) chan *websocket.Conn { return f.voices }),
	)
	mux.HandleFunc(
		"GET /api/intercom/video/{call}",
		x.socket(func(f *far) chan *websocket.Conn {
			if !f.video {
				return nil
			}
			return f.views
		}),
	)
	return mux
}

func (x *exchange) identity(w http.ResponseWriter, r *http.Request) {
	me := x.self()
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	secure, known := x.matching(r.Context(), host)
	if !known {
		// A kiosk keeps what it had after a 429, and asks again the next time.
		reply(w, http.StatusTooManyRequests, answer{Status: "unknown"})
		return
	}
	reply(w, http.StatusOK, identity{
		ID:       me.ID,
		Name:     me.Name,
		Version:  me.Version,
		Enabled:  true,
		Key:      x.sign.fingerprint(),
		DND:      !x.i.options.Settings.Read().Incoming,
		Video:    x.calls.Video(),
		Endpoint: endpoint{Port: x.port, TLS: secure},
	})
}

func (x *exchange) invited(w http.ResponseWriter, r *http.Request) {
	var m invitation
	if !decode(w, r, &m) {
		return
	}
	from, ok := x.sign.verify(bearer(r), m.Call, time.Now())
	switch {
	case !ok || from != m.From.ID:
		reply(w, http.StatusForbidden, answer{Status: "key"})
		return
	case m.Kind != "" && m.Kind != "call" && m.Kind != announcement:
		reply(w, http.StatusOK, answer{Status: "refused"})
		return
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || m.From.Port < 1 || m.From.Port > 65535 {
		reply(w, http.StatusBadRequest, answer{Status: "failed"})
		return
	}
	k := Kiosk{
		ID: m.From.ID, Name: m.From.Name, Version: m.From.Version, Addr: host, Port: m.From.Port,
		Status: Ready,
	}
	if k.Name == "" {
		k.Name = host
	}
	f := x.far(m.Call, k.ID, hostPort(host, k.Port), false)
	f.secure = m.From.TLS
	if m.Kind == announcement {
		reply(w, http.StatusOK, x.hear(f, k.Name))
		return
	}
	f.video = x.calls.Video() && m.Video != nil && m.Video.Camera
	f.keep()
	a := answer{Status: "ringing", Video: f.video}
	switch x.calls.Incoming(f, m.Call, k.peer(), f.video) {
	case "":
	case call.ReasonBusy:
		f.forget()
		a = answer{Status: "busy"}
	default:
		f.forget()
		a = answer{Status: "dnd"}
	}
	reply(w, http.StatusOK, a)
}

func (x *exchange) signaled(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("call")
	f, ok := x.verified(bearer(r), id)
	if !ok {
		reply(w, http.StatusForbidden, answer{Status: "refused"})
		return
	}
	var m signal
	if !decode(w, r, &m) {
		return
	}
	done := false
	switch m.Action {
	case "answer":
		done = f.placed && x.calls.FarAnswered(id)
	case "decline":
		done = x.calls.FarEnded(id, call.ReasonDeclined)
	case "missed":
		done = x.calls.FarEnded(id, call.ReasonUnanswered)
	case "cancel", "hangup":
		done = x.calls.FarEnded(id, call.ReasonHangup)
	}
	if !done {
		reply(w, http.StatusForbidden, answer{Status: "refused"})
		return
	}
	if m.Action != "answer" {
		f.forget()
	}
	reply(w, http.StatusOK, answer{Status: "ok"})
}

func (x *exchange) socket(waiting func(*far) chan *websocket.Conn) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, ok := x.verified(r.URL.Query().Get("token"), r.PathValue("call"))
		if !ok || f.placed || waiting(f) == nil {
			reply(w, http.StatusForbidden, answer{Status: "refused"})
			return
		}
		var up websocket.Upgrader
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			slog.Warn("kiosk call socket", "err", err)
			return
		}
		arrive(waiting(f), conn)
	}
}

func (x *exchange) verified(token, id string) (*far, bool) {
	from, ok := x.sign.verify(token, id, time.Now())
	if !ok {
		return nil, false
	}
	x.mu.Lock()
	f := x.open[id]
	x.mu.Unlock()
	return f, f != nil && f.peer == from
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, bodyMost)).Decode(v); err != nil {
		reply(w, http.StatusBadRequest, answer{Status: "failed"})
		return false
	}
	return true
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("kiosk intercom reply", "err", err)
	}
}
