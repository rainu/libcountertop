package ksintercom

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

const (
	tokenLife = time.Minute
	tokenMost = 2 * time.Minute
)

type claims struct {
	Call    string `json:"intercom"`
	From    string `json:"from"`
	Nonce   string `json:"n"`
	Expires int64  `json:"exp"`
}

// signer makes and checks the one-use tokens that carry the shared intercom key.
type signer struct {
	key string

	mu   sync.Mutex
	used map[string]time.Time
}

func newSigner(key string) *signer { return &signer{key: key, used: map[string]time.Time{}} }

func (s *signer) fingerprint() string {
	sum := sha256.Sum256([]byte(s.key))
	return hex.EncodeToString(sum[:])[:8]
}

func (s *signer) mac(payload string) string {
	h := hmac.New(sha256.New, []byte("intercom:"+s.key))
	h.Write([]byte(payload))
	return base64.URLEncoding.EncodeToString(h.Sum(nil))
}

func (s *signer) token(call, from string, now time.Time) string {
	nonce := make([]byte, 12)
	rand.Read(nonce)
	body, err := json.Marshal(claims{
		Call:    call,
		From:    from,
		Nonce:   hex.EncodeToString(nonce),
		Expires: now.Add(tokenLife).UnixMilli(),
	})
	if err != nil {
		return ""
	}
	payload := base64.URLEncoding.EncodeToString(body)
	return payload + "." + s.mac(payload)
}

// verify spends the token and returns who signed it.
func (s *signer) verify(token, call string, now time.Time) (from string, ok bool) {
	payload, sig, found := strings.Cut(token, ".")
	if !found || !hmac.Equal([]byte(sig), []byte(s.mac(payload))) {
		return "", false
	}
	raw, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		return "", false
	}
	var c claims
	if json.Unmarshal(raw, &c) != nil || c.Call != call || c.From == "" {
		return "", false
	}
	expires := time.UnixMilli(c.Expires)
	if !expires.After(now) || expires.After(now.Add(tokenMost)) {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for t, until := range s.used {
		if !until.After(now) {
			delete(s.used, t)
		}
	}
	if _, spent := s.used[token]; spent {
		return "", false
	}
	s.used[token] = expires
	return c.From, true
}
