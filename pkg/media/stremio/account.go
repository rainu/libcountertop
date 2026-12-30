package stremio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	LinkAPI    = "https://link.stremio.com"
	AccountAPI = "https://api.strem.io"
	linkSite   = "link.stremio.com"
	linkLife   = 5 * time.Minute
)

var linkEvery = 3 * time.Second

var (
	ErrExpired   = errors.New("stremio: the sign-in code ran out")
	ErrSignedOut = errors.New("stremio: the account sign-in ended")
)

type Code struct {
	Code    string
	Site    string
	Link    string
	Expires time.Time
}

type Account struct {
	Key   string
	Email string
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *apiError) Error() string {
	return fmt.Sprintf("stremio account: %d %s", e.Code, e.Message)
}

func (c Client) linkBase() string {
	if c.LinkURL != "" {
		return strings.TrimRight(c.LinkURL, "/")
	}
	return LinkAPI
}

func (c Client) accountBase() string {
	if c.AccountURL != "" {
		return strings.TrimRight(c.AccountURL, "/")
	}
	return AccountAPI
}

func (c Client) AskCode(ctx context.Context) (Code, error) {
	var r struct {
		Result *struct {
			Code string `json:"code"`
			Link string `json:"link"`
		} `json:"result"`
		Code  string    `json:"code"`
		Link  string    `json:"link"`
		Error *apiError `json:"error"`
	}
	if err := c.fetch(ctx, c.linkBase()+"/api/v2/create?type=Create", &r); err != nil {
		return Code{}, err
	}
	if r.Error != nil {
		return Code{}, r.Error
	}
	code, link := r.Code, r.Link
	if r.Result != nil {
		code, link = r.Result.Code, r.Result.Link
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return Code{}, errors.New("stremio: asking for a sign-in code: empty reply")
	}
	if u, err := url.Parse(link); err != nil || u.Scheme != "https" || u.Host != linkSite {
		link = "https://" + linkSite + "/" + url.PathEscape(code)
	}
	return Code{Code: code, Site: linkSite, Link: link, Expires: time.Now().Add(linkLife)}, nil
}

func (c Client) readCode(ctx context.Context, code string) (string, error) {
	var r struct {
		Result *struct {
			AuthKey string `json:"authKey"`
		} `json:"result"`
		Error *apiError `json:"error"`
	}
	address := c.linkBase() + "/api/v2/read?type=Read&code=" + url.QueryEscape(code)
	if err := c.fetch(ctx, address, &r); err != nil {
		return "", err
	}
	if r.Result != nil && r.Result.AuthKey != "" {
		return r.Result.AuthKey, nil
	}
	// Stremio answers 101 both for a code still waiting and for one that ran out.
	return "", nil
}

func (c Client) AwaitCode(ctx context.Context, code Code) (Account, error) {
	tick := time.NewTicker(linkEvery)
	defer tick.Stop()
	var token string
	for {
		if !code.Expires.IsZero() && time.Now().After(code.Expires) {
			return Account{}, ErrExpired
		}
		select {
		case <-ctx.Done():
			return Account{}, ctx.Err()
		case <-tick.C:
		}
		acc, err := c.tryCode(ctx, code.Code, &token)
		if ctx.Err() != nil {
			return Account{}, ctx.Err()
		}
		if _, refused := errors.AsType[*apiError](err); refused {
			return Account{}, err
		}
		if err == nil && acc.Key != "" {
			return acc, nil
		}
	}
}

func (c Client) tryCode(ctx context.Context, code string, token *string) (Account, error) {
	ctx, cancel := context.WithTimeout(ctx, linkEvery*3)
	defer cancel()
	if *token == "" {
		got, err := c.readCode(ctx, code)
		if err != nil || got == "" {
			return Account{}, err
		}
		*token = got
	}
	return c.SignIn(ctx, *token)
}

func (c Client) SignIn(ctx context.Context, token string) (Account, error) {
	var r struct {
		Result *struct {
			AuthKey string `json:"authKey"`
			User    struct {
				Email string `json:"email"`
			} `json:"user"`
		} `json:"result"`
		Error *apiError `json:"error"`
	}
	body := map[string]string{"type": "LoginWithToken", "token": token}
	err := c.call(ctx, http.MethodPost, c.accountBase()+"/api/loginWithToken", body, &r)
	switch {
	case err != nil:
		return Account{}, err
	case r.Error != nil:
		return Account{}, r.Error
	case r.Result == nil || r.Result.AuthKey == "":
		return Account{}, errors.New("stremio account: no account key in the reply")
	}
	return Account{Key: r.Result.AuthKey, Email: r.Result.User.Email}, nil
}

func (c Client) AccountAddons(ctx context.Context, key string) ([]string, error) {
	var r struct {
		Result *struct {
			Addons []struct {
				TransportURL string `json:"transportUrl"`
			} `json:"addons"`
		} `json:"result"`
		Error *apiError `json:"error"`
	}
	body := map[string]any{"type": "AddonCollectionGet", "authKey": key, "update": true}
	err := c.call(ctx, http.MethodPost, c.accountBase()+"/api/addonCollectionGet", body, &r)
	if err != nil {
		return nil, err
	}
	if r.Error != nil {
		if r.Error.Code == 1 || strings.Contains(strings.ToLower(r.Error.Message), "session") {
			return nil, ErrSignedOut
		}
		return nil, r.Error
	}
	if r.Result == nil {
		return nil, errors.New("stremio account: no addon list in the reply")
	}
	var out []string
	for _, a := range r.Result.Addons {
		if reachable(a.TransportURL) {
			out = append(out, strings.TrimSpace(a.TransportURL))
		}
	}
	return out, nil
}

var reachable = usable

func usable(address string) bool {
	base, err := Base(address)
	if err != nil {
		return false
	}
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	switch h := u.Hostname(); {
	case h == "localhost", h == "127.0.0.1", h == "::1", strings.HasPrefix(h, "127."):
		return false
	}
	return true
}
