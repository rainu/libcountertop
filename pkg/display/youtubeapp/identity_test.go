package youtubeapp

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/youtube"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type identitySection struct {
	mu    sync.Mutex
	value schema.YouTubeAccounts
}

func (s *identitySection) Read() schema.YouTubeAccounts {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.value.Clone()
}
func (s *identitySection) Update(f func(*schema.YouTubeAccounts)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.value)
	return nil
}

func TestSharedNativeResetRetiresURLVisitor(t *testing.T) {
	section := &identitySection{value: schema.YouTubeAccounts{
		Chosen: schema.YouTubeAnonymous, Visitor: "synthetic-old",
	}}
	provider := NewAccountProvider(http.DefaultClient, section)
	gui := newAccounts(Options{Identity: provider, Accounts: section})
	old := provider.Profile()
	if old != gui.profile() || old.ID() != "synthetic-old" {
		t.Fatal("identity not shared")
	}
	anon := gui.anonymousSession()
	gui.reset()
	fresh := provider.Profile()
	if fresh == old || fresh.ID() != "" || fresh != gui.profile() {
		t.Fatal("native reset retained URL identity")
	}
	if gui.anonymousSession() == anon {
		t.Fatal("anonymous session retained after reset")
	}
	if err := section.Update(
		func(y *schema.YouTubeAccounts) { y.Visitor = "synthetic-new" },
	); err != nil {
		t.Fatal(err)
	}
	if got := provider.Profile(); got == fresh || got.ID() != "synthetic-new" {
		t.Fatal("stored identity change not reconciled")
	}
}

func TestSharedSignedInSessionAndRemoval(t *testing.T) {
	acc := schema.YouTubeAccount{ID: "test", Client: "synthetic"}
	section := &identitySection{
		value: schema.YouTubeAccounts{Chosen: acc.ID, Accounts: []schema.YouTubeAccount{acc}},
	}
	provider := NewAccountProvider(http.DefaultClient, section)
	gui := newAccounts(Options{Identity: provider, Accounts: section})
	session := gui.session(acc)
	if provider.Account() != session || gui.chosen() != session {
		t.Fatal("duplicate session cache")
	}
	if provider.Profile() != nil {
		t.Fatal("signed-in choice exposed anonymous profile")
	}
	signed := youtube.NewSession(http.DefaultClient, youtube.Account{})
	provider.remember(acc, signed)
	if provider.Account() != signed {
		t.Fatal("fresh sign-in session not shared")
	}
	gui.remove(acc.ID)
	if provider.Account() != nil {
		t.Fatal("removed account still used")
	}
}

func TestConcurrentNativeResetAndURLProfile(t *testing.T) {
	section := &identitySection{value: schema.YouTubeAccounts{Chosen: schema.YouTubeAnonymous}}
	provider := NewAccountProvider(http.DefaultClient, section)
	gui := newAccounts(Options{Identity: provider, Accounts: section})
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			gui.reset()
		}
	})
	wg.Go(func() {
		for range 100 {
			provider.Profile()
			provider.Account()
			gui.anonymousSession()
		}
	})
	wg.Wait()
	gui.reset()
	if provider.Profile().ID() != "" {
		t.Fatal("reset failed")
	}
}

type identityTransport func(*http.Request) (*http.Response, error)

func (f identityTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLateAnonymousResponseCannotUndoReset(t *testing.T) {
	section := &identitySection{value: schema.YouTubeAccounts{Chosen: schema.YouTubeAnonymous}}
	entered, finish := make(chan struct{}), make(chan struct{})
	client := &http.Client{
		Transport: identityTransport(func(*http.Request) (*http.Response, error) {
			close(entered)
			<-finish
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{},
				Body: io.NopCloser(
					strings.NewReader(`{"responseContext":{"visitorData":"synthetic-retired"}}`),
				),
			}, nil
		}),
	}
	provider := NewAccountProvider(client, section)
	old := provider.anonymousSession()
	done := make(chan struct{})
	go func() { defer close(done); _, _ = old.Search(context.Background(), "test") }()
	<-entered
	provider.reset()
	close(finish)
	<-done
	if section.Read().Visitor != "" || provider.Profile().ID() != "" {
		t.Fatal("late pre-reset response restored identity")
	}
}
