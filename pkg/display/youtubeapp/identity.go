package youtubeapp

import (
	"log/slog"
	"net/http"
	"sync"

	"github.com/ygelfand/libcountertop/pkg/media/youtube"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

// AccountProvider is the shared native identity for GUI and URL playback.
// It owns only in-memory caches; the existing settings section remains canonical.
type AccountProvider struct {
	mu            sync.Mutex
	client        *http.Client
	section       storage.Section[schema.YouTubeAccounts]
	sessions      map[string]cachedSession
	visitor       *youtube.Visitor
	visitorStored string
	anonymous     *youtube.Session
	generation    uint64
}

type cachedSession struct {
	account schema.YouTubeAccount
	session *youtube.Session
}

func NewAccountProvider(
	client *http.Client,
	section storage.Section[schema.YouTubeAccounts],
) *AccountProvider {
	return &AccountProvider{client: client, section: section, sessions: map[string]cachedSession{}}
}

// Profile follows the native anonymous choice, including identity resets.
func (p *AccountProvider) Profile() *youtube.Visitor {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.section.Read().Anonymous() {
		return nil
	}
	return p.visitorLocked()
}

// Account returns the very same cached signed-in session used by the native UI.
func (p *AccountProvider) Account() *youtube.Session {
	p.mu.Lock()
	defer p.mu.Unlock()
	acc, ok := p.section.Read().Current()
	if !ok {
		return nil
	}
	return p.sessionLocked(acc)
}

func (p *AccountProvider) visitorLocked() *youtube.Visitor {
	stored := p.section.Read().Visitor
	if p.visitor == nil || p.visitorStored != stored {
		p.generation++
		generation := p.generation
		p.anonymous = nil
		p.visitorStored = stored
		p.visitor = youtube.NewVisitor(stored, func(id string) {
			p.mu.Lock()
			defer p.mu.Unlock()
			// An in-flight pre-reset request must not restore a retired identity.
			if generation != p.generation {
				return
			}
			if err := p.section.Update(func(y *schema.YouTubeAccounts) {
				if y.Visitor == stored {
					y.Visitor = id
					p.visitorStored = id
				}
			}); err != nil {
				slog.Warn("youtube accounts", "err", err)
			}
		})
	}
	return p.visitor
}

func (p *AccountProvider) anonymousSession() *youtube.Session {
	p.mu.Lock()
	defer p.mu.Unlock()
	visitor := p.visitorLocked()
	if p.anonymous == nil {
		p.anonymous = youtube.Anonymous(p.client, visitor)
	}
	return p.anonymous
}

func (p *AccountProvider) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.generation++
	p.visitor, p.anonymous = nil, nil
	if err := p.section.Update(func(y *schema.YouTubeAccounts) { y.Visitor = "" }); err != nil {
		slog.Warn("youtube accounts", "err", err)
	}
}

func (p *AccountProvider) forget(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.sessions, id)
}

func (p *AccountProvider) session(acc schema.YouTubeAccount) *youtube.Session {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sessionLocked(acc)
}

func (p *AccountProvider) sessionLocked(acc schema.YouTubeAccount) *youtube.Session {
	if cached, ok := p.sessions[acc.ID]; ok && cached.account == acc {
		return cached.session
	}
	session := youtube.NewSession(p.client, youtube.Account{
		Client: youtube.Client{ID: acc.Client, Secret: acc.Secret}, Refresh: acc.Refresh,
	})
	p.sessions[acc.ID] = cachedSession{acc, session}
	return session
}

func (p *AccountProvider) remember(acc schema.YouTubeAccount, session *youtube.Session) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sessions[acc.ID] = cachedSession{acc, session}
}
