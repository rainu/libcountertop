package xtream

import "net/http"

type agent struct {
	base http.RoundTripper
	name func() string
}

func (a agent) RoundTrip(r *http.Request) (*http.Response, error) {
	name := a.name()
	if name == "" {
		return a.base.RoundTrip(r)
	}
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", name)
	return a.base.RoundTrip(r)
}

func named(c *http.Client, name func() string) *http.Client {
	out := *c
	base := out.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	out.Transport = agent{base: base, name: name}
	return &out
}
