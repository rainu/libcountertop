package ksintercom

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/call"
	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
)

func (d *device) entry(text ...string) mdnswatch.Entry {
	me := d.x.self()
	return mdnswatch.Entry{
		Instance: "ks-" + me.ID,
		Port:     d.x.port,
		Addrs:    []netip.Addr{netip.MustParseAddr("127.0.0.1")},
		Text: append([]string{
			"id=" + me.ID, "name=" + me.Name, "port=" + strconv.Itoa(d.x.port),
		}, text...),
	}
}

// home is one of our displays and a kiosk that hear each other's announcements.
func home(t *testing.T, secure bool) (ours, kiosk *device, oe, ke *eyes) {
	t.Helper()
	oe, ke = newEyes(), newEyes()
	ours = startWith(t, "display", "secret", oe)
	var admin []string
	wrap := func(ln net.Listener, c *tls.Config) net.Listener { return listener{ln, c} }
	if secure {
		wrap, admin = tls.NewListener, []string{"tls=1"}
	}
	kiosk = serve(t, "kiosk", "secret", ke, wrap)
	kiosk.kiosk = true
	kiosk.secure.Store(secure)
	ours.seen = []mdnswatch.Entry{kiosk.entry(admin...)}
	kiosk.seen = []mdnswatch.Entry{ours.entry()}
	return ours, kiosk, oe, ke
}

func age(x *exchange, id string, by time.Duration) {
	x.mu.Lock()
	defer x.mu.Unlock()
	k := x.answers[id]
	k.asked = time.Now().Add(-by)
	x.answers[id] = k
}

func TestCallsWithAKioskWhateverItsEncryption(t *testing.T) {
	for _, secure := range []bool{false, true} {
		for _, theirs := range []bool{false, true} {
			ours, kiosk, oe, ke := home(t, secure)
			from, to := ours, kiosk
			if theirs {
				from, to = kiosk, ours
			}
			if err := from.calls.Start(to.seeing(), true); err != nil {
				t.Fatal(err)
			}
			wait(t, "ringing", func() bool { return to.state() == "ringing" })
			to.calls.Answer()
			wait(t, "both talk", func() bool {
				return from.state() == "talking" && to.state() == "talking"
			})
			loud(from, 9000)
			oe.film <- key(0)
			ke.film <- key(0)
			wait(t, "voice and pictures arrive", func() bool {
				return to.sound.heard() > 6000 && len(oe.seen()) > 0 && len(ke.seen()) > 0
			})
			to.calls.Hangup()
			wait(t, "both idle", func() bool {
				return from.state() == "idle" && to.state() == "idle"
			})
		}
	}
}

func TestAChangedSettingIsMatchedWhenTheKioskAsks(t *testing.T) {
	ours, kiosk, _, _ := home(t, false)
	told := func() bool {
		k, _ := kiosk.x.kiosk("id-display")
		id, status, err := kiosk.x.identify(t.Context(), k)
		if err != nil || status != http.StatusOK {
			t.Fatal(status, err)
		}
		return id.Endpoint.TLS
	}
	if told() {
		t.Fatal("a kiosk without encryption was told we use it")
	}
	kiosk.secure.Store(true)
	age(ours.x, "id-kiosk", 2*askAgain)
	if !told() {
		t.Error("the kiosk was told the setting it had before")
	}
}

func TestACallAsksFirst(t *testing.T) {
	ours, kiosk, _, _ := home(t, false)
	k, _ := ours.x.kiosk("id-kiosk")
	ours.x.ask(t.Context(), k)
	was := kiosk.probed.Load()
	if err := ours.calls.Start(kiosk.seeing(), false); err != nil {
		t.Fatal(err)
	}
	wait(t, "ringing", func() bool { return kiosk.state() == "ringing" })
	if kiosk.probed.Load() != was+1 {
		t.Errorf("asked %d times before the call", kiosk.probed.Load()-was)
	}
}

func TestKiosksAreAskedOnlyWhenSomeoneLooks(t *testing.T) {
	ours, kiosk, _, _ := home(t, false)
	time.Sleep(50 * time.Millisecond)
	if n := kiosk.probed.Load(); n != 0 {
		t.Fatalf("asked %d times with nobody looking", n)
	}
	if got := ours.x.i.Kiosks(); len(got) != 1 || got[0].Status != Checking {
		t.Errorf("before an answer it shows %+v", got)
	}
	wait(t, "ready", func() bool {
		k, _ := ours.x.kiosk("id-kiosk")
		return k.Status == Ready && k.Video
	})
	for range 50 {
		ours.x.i.Kiosks()
	}
	time.Sleep(50 * time.Millisecond)
	if n := kiosk.probed.Load(); n != 1 {
		t.Errorf("asked %d times within an answer's life", n)
	}
	age(ours.x, "id-kiosk", 2*answerLife)
	ours.x.i.Kiosks()
	wait(t, "asked again once the answer is old", func() bool { return kiosk.probed.Load() == 2 })
}

func TestAKioskThatCannotBeCalledIsListedWithTheReason(t *testing.T) {
	ours, kiosk, _, _ := home(t, false)
	ours.x.sign = newSigner("another key")
	p, ok := ours.calls.Find("id-kiosk")
	if !ok || p.Callable() || p.Blocked != Checking.Key() {
		t.Errorf("before an answer: listed %v, blocked by %q", ok, p.Blocked)
	}
	wait(t, "the reason", func() bool {
		p, _ = ours.calls.Find("id-kiosk")
		return p.Blocked == DifferentKey.Key()
	})
	if err := ours.calls.Start(p, false); !errors.Is(err, call.ErrBlocked) {
		t.Errorf("calling it gave %v", err)
	}
	ours.x.sign = newSigner("secret")
	if p = ours.x.i.Fresh(t.Context(), p); !p.Callable() {
		t.Errorf("with the right key it is still blocked by %q", p.Blocked)
	}
	ours.x.i.now = nil
	if got := ours.calls.Peers(); len(got) != 0 {
		t.Errorf("turned off it still lists %d", len(got))
	}
	_ = kiosk
}

func TestOurOwnDevicesAreNotKiosks(t *testing.T) {
	a, b := start(t, "kitchen", "secret"), start(t, "hall", "secret")
	a.seen = []mdnswatch.Entry{b.entry(own + "=1")}
	if got := a.x.list(); len(got) != 0 {
		t.Errorf("listed %+v", got)
	}
}

func TestAKioskAskingWhileItIsAskedGetsItsOwnSetting(t *testing.T) {
	ours, kiosk, _, _ := home(t, true)
	kiosk.slow = make(chan struct{})
	k, _ := ours.x.kiosk("id-kiosk")
	ours.x.later(k)
	wait(t, "the kiosk is being asked", func() bool { return kiosk.probed.Load() == 1 })

	type told struct {
		id     identity
		status int
		err    error
	}
	got := make(chan told, 1)
	us, _ := kiosk.x.kiosk("id-display")
	go func() {
		id, status, err := kiosk.x.identify(context.Background(), us)
		got <- told{id, status, err}
	}()
	wait(t, "it asks us", func() bool { return ours.probed.Load() == 1 })
	close(kiosk.slow)
	if g := <-got; g.err != nil || g.status != http.StatusOK || !g.id.Endpoint.TLS {
		t.Errorf("told TLS %v, status %d, %v", g.id.Endpoint.TLS, g.status, g.err)
	}
	if n := kiosk.probed.Load(); n != 1 {
		t.Errorf("the kiosk was asked %d times", n)
	}
}

func TestAKioskNotFoundYetIsToldToAskAgain(t *testing.T) {
	ours, kiosk, _, _ := home(t, true)
	found := ours.seen
	ours.seen = nil
	us, _ := kiosk.x.kiosk("id-display")
	if _, status, err := kiosk.x.identify(t.Context(), us); err != nil ||
		status != http.StatusTooManyRequests {
		t.Errorf("before it is found: status %d, %v", status, err)
	}
	ours.seen = found
	id, status, err := kiosk.x.identify(t.Context(), us)
	if err != nil || status != http.StatusOK || !id.Endpoint.TLS {
		t.Errorf("once found: status %d, TLS %v, %v", status, id.Endpoint.TLS, err)
	}
}

func TestOnePortTakesPlainAndEncrypted(t *testing.T) {
	d, _, _, _ := home(t, false)
	for _, secure := range []bool{false, true} {
		resp, err := client.Get(scheme("http", secure) + "://" + d.addr + "/api/intercom/identity")
		if err != nil {
			t.Fatalf("secure %v: %v", secure, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || (resp.TLS != nil) != secure {
			t.Errorf("secure %v: status %d, over TLS %v", secure, resp.StatusCode, resp.TLS != nil)
		}
	}
}

func TestASilentConnectionDoesNotHoldUpOthers(t *testing.T) {
	d := start(t, "display", "secret")
	idle, err := net.DialTimeout("tcp", d.addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	resp, err := client.Get("http://" + d.addr + "/api/intercom/identity")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}
