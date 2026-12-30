package plex

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type memory struct {
	mu sync.Mutex
	at schema.Plex
}

func (m *memory) Read() schema.Plex {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.at
}

func (m *memory) Update(change func(*schema.Plex)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(&m.at)
	return nil
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSigningInChoosingAProfileAndBrowsing(t *testing.T) {
	a, _ := rig(t)
	settings := &memory{}
	s := New(Options{Settings: settings, Identity: Identity{Product: "Test"}, HTTP: a.HTTP})
	s.Open()
	if s.Status() != SignedOut {
		t.Fatalf("status %v before signing in, want signed out", s.Status())
	}
	s.SignIn()
	eventually(t, "the code", func() bool { pin, _, _ := s.Code(); return pin.Code == "WXYZ" })
	eventually(t, "the profile choice", func() bool { return s.Status() == Choosing })
	if settings.Read().Token != "account-token" || settings.Read().Client == "" {
		t.Errorf("saved %+v, want the account token and a client id", settings.Read())
	}
	kid := s.Profiles()[1]
	if err := s.Choose(kid, "0000"); !errors.Is(err, ErrPIN) {
		t.Errorf("wrong PIN gave %v, want ErrPIN", err)
	}
	if err := s.Choose(kid, "1234"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the connection", func() bool { return s.Status() == Ready })
	if got := settings.Read(); got.ProfileToken != "kid-token" || got.Server != "m1" {
		t.Errorf("saved %+v, want the profile token and the server", got)
	}
	eventually(t, "the home rows", func() bool { _, loaded, _ := s.Home(); return loaded })
	hubs, _, err := s.Home()
	if err != nil || len(hubs) == 0 || hubs[0].Items[0].RatingKey != "42" {
		t.Errorf("home %+v, %v", hubs, err)
	}
}

func TestAFailedLoadIsTriedAgain(t *testing.T) {
	loaded := make(chan struct{}, 4)
	s := New(Options{Redraw: func() { loaded <- struct{}{} }})
	s.library = &Library{}
	calls := 0
	which := func() *shelf[Item] { return keyed(s.details, "305861") }
	get := func(context.Context, *Library) ([]Item, int, error) {
		calls++
		return nil, 0, errors.New("server did not answer")
	}

	_, _, _ = load(s, which, get)
	<-loaded
	if _, done, err := load(s, which, get); !done || err == nil || calls != 1 {
		t.Fatalf("right after a failure: loaded %v, err %v, calls %d", done, err, calls)
	}

	s.mu.Lock()
	s.details["305861"].at = time.Now().Add(-retryAfter - time.Second)
	s.mu.Unlock()
	_, _, _ = load(s, which, get)
	<-loaded
	if calls != 2 {
		t.Fatalf("a failure older than %v was not tried again: calls %d", retryAfter, calls)
	}

	s.mu.Lock()
	s.connected = true
	s.mu.Unlock()
	s.Retry()
	<-loaded
	s.mu.Lock()
	_, kept := s.details["305861"]
	s.mu.Unlock()
	if kept {
		t.Error("Retry kept the failed item")
	}
}
