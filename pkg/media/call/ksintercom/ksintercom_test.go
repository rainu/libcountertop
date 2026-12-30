package ksintercom

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/audio/tone"
	"github.com/ygelfand/libcountertop/pkg/media/call"
	"github.com/ygelfand/libcountertop/pkg/media/rtc"
	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
	"github.com/ygelfand/libcountertop/pkg/network/peer"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type settings struct {
	mu sync.Mutex
	v  schema.Call
}

func (s *settings) Read() schema.Call { s.mu.Lock(); defer s.mu.Unlock(); return s.v }

func (s *settings) Update(change func(*schema.Call)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.v)
	return nil
}

type quiet struct{}

func (quiet) MicMuted() bool      { return false }
func (quiet) Watch(func()) func() { return func() {} }
func (quiet) Pause()              {}

type sound struct {
	mic  chan []int16
	mu   sync.Mutex
	peak int16
}

func (s *sound) Frames() (<-chan []int16, func()) { return s.mic, func() {} }

func (s *sound) Play(pcm []int16) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range pcm {
		s.peak = max(s.peak, v)
	}
}

func (s *sound) heard() int16 { s.mu.Lock(); defer s.mu.Unlock(); return s.peak }

func (*sound) Queued() int                               { return 0 }
func (*sound) Lead() time.Duration                       { return 0 }
func (*sound) Claim(string, func(context.Context) error) {}
func (*sound) Duck() func()                              { return func() {} }
func (*sound) Tone(schema.Stream, float64, tone.Sound)   {}

type nobody struct{ me peer.Peer }

func (n nobody) Self() peer.Peer             { return n.me }
func (nobody) Peers() []peer.Peer            { return nil }
func (nobody) Find(string) (peer.Peer, bool) { return peer.Peer{}, false }
func (nobody) Touch(string)                  {}

type device struct {
	x     *exchange
	calls *call.Calls
	sound *sound
	set   *settings
	addr  string
	seen  []mdnswatch.Entry

	// A real kiosk has one encryption setting for everyone; probed counts who asked.
	kiosk  bool
	secure atomic.Bool
	probed atomic.Int32
	slow   chan struct{}
}

func (d *device) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/intercom/identity" {
		d.x.handler().ServeHTTP(w, r)
		return
	}
	d.probed.Add(1)
	if !d.kiosk {
		d.x.handler().ServeHTTP(w, r)
		return
	}
	if d.slow != nil {
		<-d.slow
	}
	reply(w, http.StatusOK, identity{
		ID: d.x.self().ID, Name: d.x.self().Name, Enabled: true, Video: true,
		Key: d.x.sign.fingerprint(), Endpoint: endpoint{Port: d.x.port, TLS: d.secure.Load()},
	})
}

func start(t *testing.T, name, key string) *device { return startWith(t, name, key, nil) }

func startWith(t *testing.T, name, key string, eyes call.Video) *device {
	t.Helper()
	return serve(t, name, key, eyes, func(ln net.Listener, c *tls.Config) net.Listener {
		return listener{ln, c}
	})
}

func serve(
	t *testing.T,
	name, key string,
	eyes call.Video,
	wrap func(net.Listener, *tls.Config) net.Listener,
) *device {
	t.Helper()
	d := &device{
		sound: &sound{mic: make(chan []int16, 64)},
		set:   &settings{v: schema.DefaultCall()},
	}
	me := peer.Peer{ID: "id-" + name, Name: name, Version: "1"}
	i := New(Options{Settings: d.set, Self: func() peer.Peer { return me }})
	d.calls = call.New(call.Dependencies{
		Settings: d.set,
		Peers:    nobody{me},
		Privacy:  quiet{},
		Media:    quiet{},
		Sound:    d.sound,
		Video:    eyes,
		Exchange: i,
	})
	d.x = i.exchange(t.Context(), d.calls, key)
	d.x.entries = func() []mdnswatch.Entry { return d.seen }
	d.x.ring, d.x.tail = 2*frameLength, 100*time.Millisecond
	i.now = d.x
	config, err := serving()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(d.serve))
	srv.Listener = wrap(srv.Listener, config)
	srv.Start()
	t.Cleanup(srv.Close)
	t.Cleanup(d.calls.Close)
	d.addr = strings.TrimPrefix(srv.URL, "http://")
	_, port, _ := net.SplitHostPort(d.addr)
	d.x.port, _ = strconv.Atoi(port)
	return d
}

func (d *device) peer() peer.Peer {
	return Kiosk{
		ID: d.x.self().ID, Name: d.x.self().Name, Addr: "127.0.0.1", Port: d.x.port, Status: Ready,
	}.peer()
}

func (d *device) state() string {
	c, ok := d.calls.Now()
	if !ok {
		return "idle"
	}
	return c.State.String()
}

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("never: %s", what)
}

func loud(d *device, level int16) {
	pcm := make([]int16, rtc.FrameSamples)
	for i := range pcm {
		pcm[i] = level
	}
	for range 16 {
		d.sound.mic <- pcm
	}
}

func TestACallCarriesVoiceBothWaysAndHangsUp(t *testing.T) {
	a, b := start(t, "kitchen", "secret"), start(t, "hall", "secret")
	if err := a.calls.Start(b.peer(), true); err != nil {
		t.Fatal(err)
	}
	wait(t, "the other side rings", func() bool { return b.state() == "ringing" })
	if c, _ := b.calls.Now(); c.Peer.Name != "kitchen" || c.Video {
		t.Errorf("rings as %q with video %v", c.Peer.Name, c.Video)
	}
	b.calls.Answer()
	wait(t, "both talk", func() bool { return a.state() == "talking" && b.state() == "talking" })
	loud(a, 9000)
	loud(b, 5000)
	wait(t, "voice arrives both ways", func() bool {
		return b.sound.heard() > 6000 && a.sound.heard() > 3000
	})
	b.calls.Mute(true)
	wait(t, "the mute shows on the other side", func() bool {
		c, _ := a.calls.Now()
		return c.RemoteMuted
	})
	a.calls.Hangup()
	wait(t, "both idle", func() bool { return a.state() == "idle" && b.state() == "idle" })
	wait(t, "nothing is kept", func() bool {
		a.x.mu.Lock()
		defer a.x.mu.Unlock()
		b.x.mu.Lock()
		defer b.x.mu.Unlock()
		return len(a.x.open) == 0 && len(b.x.open) == 0
	})
}

func TestDecliningAndGivingUpReachTheOtherSide(t *testing.T) {
	a, b := start(t, "kitchen", "secret"), start(t, "hall", "secret")
	for _, end := range []*device{b, a} {
		if err := a.calls.Start(b.peer(), false); err != nil {
			t.Fatal(err)
		}
		wait(t, "ringing", func() bool { return b.state() == "ringing" })
		end.calls.Hangup()
		wait(t, "both idle", func() bool { return a.state() == "idle" && b.state() == "idle" })
	}
}

func TestAKioskCallAlwaysRings(t *testing.T) {
	a, b := start(t, "kitchen", "secret"), start(t, "hall", "secret")
	_ = b.set.Update(func(c *schema.Call) { c.AutoAnswer = true })
	if err := a.calls.Start(b.peer(), false); err != nil {
		t.Fatal(err)
	}
	wait(t, "ringing", func() bool { return b.state() == "ringing" })
	time.Sleep(50 * time.Millisecond)
	if b.state() != "ringing" {
		t.Errorf("auto-answer took it: %s", b.state())
	}
	if now, _ := b.calls.Now(); !now.Peer.Callable() {
		t.Errorf("the caller is shown as blocked by %q", now.Peer.Blocked)
	}
}

func TestAnotherKeyDoesNotRing(t *testing.T) {
	a, b := start(t, "kitchen", "secret"), start(t, "hall", "other")
	if err := a.calls.Start(b.peer(), false); err != nil {
		t.Fatal(err)
	}
	wait(t, "the caller gives up", func() bool { return a.state() == "idle" })
	if b.state() != "idle" {
		t.Errorf("it rang: %s", b.state())
	}
}

func TestATokenWorksOnceForItsOwnCall(t *testing.T) {
	now := time.Now()
	s := newSigner("secret")
	token := s.token("c1", "kitchen", now)
	if _, ok := s.verify(token, "c2", now); ok {
		t.Error("taken for another call")
	}
	if _, ok := newSigner("other").verify(token, "c1", now); ok {
		t.Error("taken under another key")
	}
	if _, ok := s.verify(token, "c1", now.Add(tokenLife+time.Second)); ok {
		t.Error("taken after it expired")
	}
	if from, ok := s.verify(token, "c1", now); !ok || from != "kitchen" {
		t.Errorf("refused, from %q", from)
	}
	if _, ok := s.verify(token, "c1", now); ok {
		t.Error("taken twice")
	}
}

func TestOnlyTheCallersVoiceIsLetIn(t *testing.T) {
	a, b := start(t, "kitchen", "secret"), start(t, "hall", "secret")
	if err := a.calls.Start(b.peer(), false); err != nil {
		t.Fatal(err)
	}
	wait(t, "ringing", func() bool { return b.state() == "ringing" })
	c, _ := b.calls.Now()
	token := newSigner("secret").token(c.ID, "someone-else", time.Now())
	resp, err := http.Get("http://" + b.addr + "/api/intercom/audio/" + c.ID + "?token=" + token)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("another device's voice: %d", resp.StatusCode)
	}
}

func TestKiosksShowWhyTheyCannotBeCalled(t *testing.T) {
	x := &exchange{sign: newSigner("secret")}
	mine := x.sign.fingerprint()
	for _, c := range []struct {
		id   identity
		want Status
	}{
		{identity{Enabled: true, Key: mine}, Ready},
		{identity{Key: mine}, Off},
		{identity{Enabled: true, Key: "deadbeef"}, DifferentKey},
		{identity{Enabled: true, Key: mine, Endpoint: endpoint{TLS: true}}, Ready},
		{identity{Enabled: true, Key: mine, DND: true}, DoNotDisturb},
	} {
		if got := x.standing(c.id); got != c.want {
			t.Errorf("%+v reads %s, want %s", c.id, got, c.want)
		}
	}
}

func TestAnAnnouncementReadsAsAKiosk(t *testing.T) {
	k, ok := parse(mdnswatch.Entry{
		Instance: "ks-abc",
		Port:     2324,
		Addrs:    []netip.Addr{netip.MustParseAddr("fe80::1"), netip.MustParseAddr("10.0.0.7")},
		Text:     []string{"id=abc", "name=Hall", "version=2026.12.41", "port=2325"},
	})
	if !ok || k.ID != "abc" || k.Name != "Hall" || k.Addr != "10.0.0.7" || k.admin != 2325 {
		t.Errorf("%+v, %v", k, ok)
	}
	if _, ok := parse(mdnswatch.Entry{Instance: "x"}); ok {
		t.Error("an entry with no id passed")
	}
}

func TestItIsOffWithoutTheSwitchOrAKey(t *testing.T) {
	set := &settings{v: schema.DefaultCall()}
	i := New(Options{Settings: set})
	for _, c := range []struct {
		on   bool
		key  string
		want string
	}{{false, "k", ""}, {true, "  ", ""}, {true, " k ", "k"}} {
		set.v.Kiosks, set.v.KioskKey = c.on, c.key
		if got := i.wanted(); got != c.want {
			t.Errorf("on %v key %q runs with %q", c.on, c.key, got)
		}
	}
}
