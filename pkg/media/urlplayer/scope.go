package urlplayer

import "sync/atomic"

type playbackScope struct{ ended atomic.Bool }

// Scope binds control to one load, preserving its identity across seek operations.
// A subsequent load cannot be stopped or mistaken for completion of this scope.
type Scope struct {
	player   *Player
	identity *playbackScope
}

func (p *Player) ScopeFor(target string) *Scope {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur == nil || p.cur.media.URL() != target || p.cur.scope == nil ||
		p.cur.scope != p.scope {
		return nil
	}
	return &Scope{player: p, identity: p.scope}
}

func (s *Scope) Current() bool {
	s.player.mu.Lock()
	defer s.player.mu.Unlock()
	return s.player.scope == s.identity
}

func (s *Scope) Snapshot() Snapshot {
	if !s.Current() {
		return Snapshot{State: "replaced"}
	}
	result := s.player.Snapshot()
	if !s.Current() {
		return Snapshot{State: "replaced"}
	}
	return result
}

func (s *Scope) Stop() {
	p := s.player
	p.mu.Lock()
	own := p.scope == s.identity
	if own {
		p.failed = false
		p.failure = ""
	}
	p.mu.Unlock()
	if !own {
		return
	}
	p.stopScoped(nil, s.identity, p.o.Output.Stop)
	if s.Current() {
		if output, ok := p.o.Output.(interface{ DismissIdle() }); ok {
			output.DismissIdle()
		}
	}
}
