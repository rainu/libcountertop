// Package ksintercom speaks the intercom of Kiosk Satellite devices.
package ksintercom

import (
	"context"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/broadcast"
	"github.com/ygelfand/libcountertop/pkg/media/call"
	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
	"github.com/ygelfand/libcountertop/pkg/network/peer"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const (
	Port    = 6071
	Project = "kiosk-satellite"
	model   = "Kiosk Satellite"
	drawing = "tablet"
	again   = 10 * time.Second
)

type Status string

const (
	Ready        Status = "ready"
	Off          Status = "off"
	DifferentKey Status = "different_key"
	DoNotDisturb Status = "do_not_disturb"
	Unreachable  Status = "unreachable"
	Checking     Status = "checking"
)

func (s Status) Key() string { return "call.kiosk.status." + string(s) }

func (s Status) Label() string { return say.T(s.Key()) }

// Kiosk is a Kiosk Satellite device on the network.
type Kiosk struct {
	ID      string
	Name    string
	Version string
	Addr    string
	Port    int
	Status  Status
	Video   bool
	// Secure is the kiosk's own setting: it takes calls over TLS only.
	Secure bool
	Seen   time.Time

	admin       int
	adminSecure bool
	asked, told time.Time
}

func (k Kiosk) peer() peer.Peer {
	caps := []string{"audio"}
	if k.Video {
		caps = append(caps, "video")
	}
	var blocked string
	if k.Status != Ready {
		blocked = k.Status.Key()
	}
	return peer.Peer{
		Blocked: blocked,
		Caps:    caps,
		ID:      k.ID,
		Name:    k.Name,
		Model:   model,
		Board:   drawing,
		Project: Project,
		Version: k.Version,
		Addrs:   []net.IP{net.ParseIP(k.Addr)},
		Port:    k.Port,
		Seen:    k.Seen,
	}
}

type Options struct {
	Settings interface{ Read() schema.Call }
	Self     func() peer.Peer
	// Open lets the port through the device's firewall, or shuts it.
	Open func(on bool) error
}

// Intercom calls Kiosk Satellite devices and takes their calls, while it is turned on and has a key.
type Intercom struct {
	options Options

	mu    sync.Mutex
	ctx   context.Context
	calls *call.Calls
	key   string
	stop  context.CancelFunc
	now   *exchange
	last  *sync.WaitGroup

	audience broadcast.Audience
}

func New(o Options) *Intercom { return &Intercom{options: o} }

func (i *Intercom) Run(ctx context.Context, calls *call.Calls) error {
	i.mu.Lock()
	i.ctx, i.calls = ctx, calls
	i.mu.Unlock()
	i.Apply()
	<-ctx.Done()
	i.mu.Lock()
	last := i.last
	i.mu.Unlock()
	if last != nil {
		last.Wait()
	}
	return nil
}

func (i *Intercom) wanted() string {
	cfg := i.options.Settings.Read()
	if !cfg.Kiosks {
		return ""
	}
	return strings.TrimSpace(cfg.KioskKey)
}

// Apply follows the settings: on with a key, off without one.
func (i *Intercom) Apply() {
	key := i.wanted()
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.ctx == nil || i.ctx.Err() != nil || key == i.key {
		return
	}
	if i.stop != nil {
		i.stop()
	}
	i.key, i.stop, i.now = key, nil, nil
	if key == "" {
		return
	}
	ctx, stop := context.WithCancel(i.ctx)
	x := i.exchange(ctx, i.calls, key)
	before, running := i.last, &sync.WaitGroup{}
	i.stop, i.now, i.last = stop, x, running
	running.Add(1)
	safe.Go("kiosk intercom", func() {
		defer running.Done()
		if before != nil {
			before.Wait()
		}
		for ctx.Err() == nil {
			if err := x.run(ctx); err != nil {
				slog.Warn("kiosk intercom failed, trying again", "err", err)
				select {
				case <-ctx.Done():
				case <-time.After(again):
				}
			}
		}
	})
}

func (i *Intercom) current() *exchange {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.now
}

// Kiosks lists every kiosk found, whether or not it takes this device's calls.
func (i *Intercom) Kiosks() []Kiosk {
	x := i.current()
	if x == nil {
		return nil
	}
	kiosks := x.list()
	x.glance(kiosks)
	return kiosks
}

func (i *Intercom) Peers() []peer.Peer {
	kiosks := i.Kiosks()
	out := make([]peer.Peer, 0, len(kiosks))
	for _, k := range kiosks {
		out = append(out, k.peer())
	}
	return out
}

// Fresh asks the kiosk now, so what keeps it from being called is current.
func (i *Intercom) Fresh(ctx context.Context, p peer.Peer) peer.Peer {
	x := i.current()
	if p.Project != Project || x == nil {
		return p
	}
	k, ok := x.kiosk(p.ID)
	if !ok {
		return p
	}
	return x.ask(ctx, k).peer()
}

func (i *Intercom) Dial(p peer.Peer, id string) (call.Far, bool) {
	x := i.current()
	if p.Project != Project || x == nil {
		return nil, false
	}
	addr, err := p.Addr()
	if err != nil {
		return nil, false
	}
	return x.far(id, p.ID, addr, true), true
}

func hostPort(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }

func parse(e mdnswatch.Entry) (Kiosk, bool) {
	txt := map[string]string{}
	for _, kv := range e.Text {
		k, v, _ := strings.Cut(kv, "=")
		txt[k] = v
	}
	k := Kiosk{
		ID:      txt["id"],
		Name:    txt["name"],
		Version: txt["version"],
		Seen:    e.Seen,

		admin:       e.Port,
		adminSecure: txt["tls"] == "1",
	}
	if n, err := strconv.Atoi(txt["port"]); err == nil && n > 0 {
		k.admin = n
	}
	if k.Name == "" {
		k.Name = e.Instance
	}
	for _, a := range e.Addrs {
		if a.Is4() {
			k.Addr = a.String()
			break
		}
	}
	return k, k.ID != "" && k.Addr != "" && txt[own] == ""
}
