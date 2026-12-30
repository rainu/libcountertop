package stremio

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func stremioServer(t *testing.T, addons ...string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/create":
			if r.URL.Query().Get("type") != "Create" {
				http.Error(w, "type", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"result":{"success":true,"code":"ABCD",`+
				`"link":"https://evil.example/ABCD","qrcode":"x"}}`)
		case "/api/v2/read":
			if r.URL.Query().Get("code") != "ABCD" || reads.Add(1) < 2 {
				_, _ = io.WriteString(
					w,
					`{"error":{"code":101,"message":"Invalid or expired token"}}`,
				)
				return
			}
			_, _ = io.WriteString(w, `{"result":{"success":true,"authKey":"link-key"}}`)
		case "/api/loginWithToken":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if r.Method != http.MethodPost || body["type"] != "LoginWithToken" ||
				body["token"] != "link-key" {
				_, _ = io.WriteString(w, `{"error":{"code":1,"message":"bad"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"result":{"authKey":"session-key",`+
				`"user":{"email":"me@example.com"}}}`)
		case "/api/addonCollectionGet":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["type"] != "AddonCollectionGet" || body["authKey"] != "session-key" ||
				body["update"] != true {
				_, _ = io.WriteString(w, `{"error":{"code":1,"message":"Session not found"}}`)
				return
			}
			list := make([]string, len(addons))
			for i, a := range addons {
				list[i] = `{"transportUrl":` + quote(a) + `,"manifest":{"id":"x"},"flags":{}}`
			}
			_, _ = io.WriteString(w, `{"result":{"addons":[`+strings.Join(list, ",")+
				`],"lastModified":"2026-12-22T00:00:00Z"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &reads
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestSigningInWithACodeReadsTheAccount(t *testing.T) {
	linkEvery = 10 * time.Millisecond
	t.Cleanup(func() { linkEvery = 3 * time.Second })
	srv, reads := stremioServer(t)
	c := Client{LinkURL: srv.URL, AccountURL: srv.URL}
	code, err := c.AskCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if code.Code != "ABCD" || code.Site != "link.stremio.com" ||
		code.Link != "https://link.stremio.com/ABCD" {
		t.Fatalf("code %+v", code)
	}
	acc, err := c.AwaitCode(t.Context(), code)
	if err != nil {
		t.Fatal(err)
	}
	if acc.Key != "session-key" || acc.Email != "me@example.com" || reads.Load() != 2 {
		t.Fatalf("account %+v after %d reads", acc, reads.Load())
	}
}

func TestTheCodesTokenIsNeverTheAccountKey(t *testing.T) {
	linkEvery = 10 * time.Millisecond
	t.Cleanup(func() { linkEvery = 3 * time.Second })
	var reads, swaps atomic.Int32
	refuse := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/read" {
			reads.Add(1)
			_, _ = io.WriteString(w, `{"result":{"authKey":"link-key"}}`)
			return
		}
		switch {
		case swaps.Add(1) == 1:
			http.Error(w, "busy", http.StatusBadGateway)
		case refuse:
			_, _ = io.WriteString(w, `{"error":{"code":1,"message":"bad"}}`)
		default:
			_, _ = io.WriteString(w, `{"result":{"authKey":"session-key"}}`)
		}
	}))
	defer srv.Close()
	c := Client{LinkURL: srv.URL, AccountURL: srv.URL}
	acc, err := c.AwaitCode(t.Context(), Code{Code: "ABCD"})
	if err != nil || acc.Key != "session-key" || reads.Load() != 1 || swaps.Load() != 2 {
		t.Fatalf("%+v, %v after %d reads, %d swaps", acc, err, reads.Load(), swaps.Load())
	}
	refuse = true
	acc, err = c.AwaitCode(t.Context(), Code{Code: "ABCD"})
	if _, refused := errors.AsType[*apiError](err); !refused || acc.Key != "" {
		t.Fatalf("a refused token gave %+v, %v", acc, err)
	}
}

func TestAnUnusedCodeRunsOut(t *testing.T) {
	linkEvery = 5 * time.Millisecond
	t.Cleanup(func() { linkEvery = 3 * time.Second })
	srv, _ := stremioServer(t)
	c := Client{LinkURL: srv.URL, AccountURL: srv.URL}
	_, err := c.AwaitCode(
		t.Context(),
		Code{Code: "WXYZ", Expires: time.Now().Add(40 * time.Millisecond)},
	)
	if !errors.Is(err, ErrExpired) {
		t.Fatalf("err %v", err)
	}
}

func TestAccountAddonsLeaveOutAddonsOnThisComputer(t *testing.T) {
	srv, _ := stremioServer(t,
		"https://v3-cinemeta.strem.io/manifest.json",
		"http://127.0.0.1:11470/local-addon/manifest.json",
		"https://torrentio.strem.fun/providers=yts/manifest.json",
	)
	c := Client{AccountURL: srv.URL}
	got, err := c.AccountAddons(t.Context(), "session-key")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.Contains(got[1], "torrentio") {
		t.Fatalf("addons %v", got)
	}
	if _, err := c.AccountAddons(t.Context(), "old"); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("old key: %v", err)
	}
}

func TestServiceSignsInAndTakesTheAccountsAddons(t *testing.T) {
	linkEvery = 10 * time.Millisecond
	t.Cleanup(func() { linkEvery = 3 * time.Second })
	reachable = func(string) bool { return true }
	t.Cleanup(func() { reachable = usable })
	meta, _ := addonServer(t, "cinemeta.json", nil)
	srv, _ := stremioServer(t, meta.URL+"/cfg/manifest.json", meta.URL+"/cfg/manifest.json")
	settings := &memory{c: schema.Stremio{Addons: []string{schema.Cinemeta}}}
	s := New(Options{
		Settings: settings, LinkAPI: srv.URL, AccountAPI: srv.URL,
		Limits: func() Limits { return Limits{Tallest: 1080} },
	})
	s.SignIn()
	if !s.Signing() {
		t.Fatal("not signing in")
	}
	eventually(t, "the sign-in", func() bool { return !s.Signing() })
	eventually(t, "the account's addons", func() bool {
		busy, at, _, _ := s.Synced()
		return !busy && !at.IsZero()
	})
	c := settings.Read()
	if c.Account != "session-key" || c.Email != "me@example.com" || s.Email() != "me@example.com" {
		t.Fatalf("settings %+v", c)
	}
	if len(c.Addons) != 1 || !strings.HasPrefix(c.Addons[0], meta.URL) {
		t.Fatalf("addons %v", c.Addons)
	}
	eventually(t, "reading the new addons", func() bool { return s.Status() == Ready })
	s.SignOut()
	c = settings.Read()
	if s.SignedIn() || c.Account != "" || len(c.Addons) != 1 {
		t.Fatalf("after signing out %+v", c)
	}
}
