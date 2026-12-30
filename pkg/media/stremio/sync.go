package stremio

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const syncEvery = 30 * time.Minute

type signing struct {
	on      bool
	asking  bool
	code    Code
	problem error
	stop    context.CancelFunc
}

type syncing struct {
	busy    bool
	at      time.Time
	count   int
	problem error
}

func (s *Service) SignedIn() bool { return s.o.Settings.Read().SignedIn() }

func (s *Service) Email() string { return s.o.Settings.Read().Email }

func (s *Service) Signing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sign.on
}

func (s *Service) Code() (Code, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sign.code, s.sign.asking, s.sign.problem
}

func (s *Service) SignIn() {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	if s.sign.stop != nil {
		s.sign.stop()
	}
	s.sign = signing{on: true, asking: true, stop: cancel}
	s.mu.Unlock()
	s.redraw()
	safe.Go("stremio sign-in", func() { s.signIn(ctx) })
}

func (s *Service) signIn(ctx context.Context) {
	asking, cancel := context.WithTimeout(ctx, callTime)
	code, err := s.client.AskCode(asking)
	cancel()
	if err != nil {
		s.signFailed(ctx, err)
		return
	}
	s.mu.Lock()
	s.sign.code, s.sign.asking = code, false
	s.mu.Unlock()
	s.redraw()
	acc, err := s.client.AwaitCode(ctx, code)
	if err != nil {
		s.signFailed(ctx, err)
		return
	}
	if err := s.o.Settings.Update(func(c *schema.Stremio) {
		c.Account, c.Email = acc.Key, acc.Email
	}); err != nil {
		s.signFailed(ctx, err)
		return
	}
	slog.Info("stremio account signed in")
	s.mu.Lock()
	s.sign = signing{}
	s.mu.Unlock()
	s.redraw()
	s.Sync()
}

func (s *Service) signFailed(ctx context.Context, err error) {
	if ctx.Err() != nil && !errors.Is(err, ErrExpired) {
		return
	}
	slog.Warn("stremio sign-in", "err", err)
	s.mu.Lock()
	s.sign.asking, s.sign.problem, s.sign.code = false, err, Code{}
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) CancelSignIn() {
	s.mu.Lock()
	if s.sign.stop != nil {
		s.sign.stop()
	}
	s.sign = signing{}
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) SignOut() {
	if err := s.o.Settings.Update(
		func(c *schema.Stremio) { c.Account, c.Email = "", "" },
	); err != nil {
		slog.Error("clearing the stremio sign-in failed", "err", err)
	}
	s.mu.Lock()
	s.synced = syncing{}
	s.mu.Unlock()
	s.redraw()
}

func (s *Service) Synced() (busy bool, at time.Time, count int, problem error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.synced.busy, s.synced.at, s.synced.count, s.synced.problem
}

func (s *Service) Sync() {
	key := s.o.Settings.Read().Account
	if key == "" {
		return
	}
	s.mu.Lock()
	if s.synced.busy {
		s.mu.Unlock()
		return
	}
	s.synced.busy = true
	s.mu.Unlock()
	s.redraw()
	safe.Go("stremio sync", func() { s.sync(key) })
}

func (s *Service) sync(key string) {
	ctx, cancel := context.WithTimeout(context.Background(), callTime)
	list, err := s.client.AccountAddons(ctx, key)
	cancel()
	list = first(list)
	if err == nil && len(list) == 0 {
		err = errors.New("stremio account: the account has no addons this display can read")
	}
	if err != nil {
		slog.Warn("stremio sync", "err", err)
		s.mu.Lock()
		s.synced.busy, s.synced.problem = false, err
		s.mu.Unlock()
		s.redraw()
		return
	}
	before := s.o.Settings.Read().Addons
	changed := !slices.Equal(before, list)
	if changed {
		if err := s.o.Settings.Update(func(c *schema.Stremio) { c.Addons = list }); err != nil {
			slog.Warn("stremio sync", "err", err)
			s.mu.Lock()
			s.synced.busy, s.synced.problem = false, err
			s.mu.Unlock()
			s.redraw()
			return
		}
	}
	slog.Info("stremio sync", "addons", len(list), "changed", changed)
	s.mu.Lock()
	s.synced = syncing{at: time.Now(), count: len(list)}
	s.mu.Unlock()
	if changed {
		s.knobs.PublishFrom(s.o.Settings.Read())
		s.forget()
		s.Open()
		return
	}
	s.redraw()
}

func (s *Service) due() bool {
	if !s.SignedIn() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.synced.busy && (s.synced.at.IsZero() || time.Since(s.synced.at) > syncEvery)
}

func first(list []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, a := range list {
		if len(out) == addonsMost {
			break
		}
		if a == "" || len(a) > addressMost || strings.ContainsAny(a, " \t\r\n") {
			continue
		}
		base, err := Base(a)
		if err != nil || seen[base] {
			continue
		}
		seen[base] = true
		out = append(out, a)
	}
	return out
}
