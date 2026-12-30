package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/fetch"
)

var (
	ErrNoAddress = errors.New("stremio: no addon address")
	ErrNotFound  = errors.New("stremio: the addon has nothing for this")
)

const (
	replyMost  = 8 << 20
	askingTime = 15 * time.Second
)

type Client struct {
	HTTP                *http.Client
	Agent               string
	LinkURL, AccountURL string
}

type Pair struct{ Name, Value string }

func (c Client) Manifest(ctx context.Context, address string) (Addon, error) {
	base, err := Base(address)
	if err != nil {
		return Addon{}, err
	}
	var m Manifest
	if err := c.fetch(ctx, base+manifestFile, &m); err != nil {
		return Addon{}, err
	}
	if m.ID == "" || len(m.Resources) == 0 {
		return Addon{}, fmt.Errorf("stremio: %s: not an addon manifest", Hide(base))
	}
	return Addon{Base: base, Manifest: m}, nil
}

func (c Client) Catalog(
	ctx context.Context,
	a Addon,
	cat Catalog,
	skip int,
	search string,
) ([]Preview, error) {
	return c.Page(ctx, a, cat, Page{Skip: skip, Search: search})
}

type Page struct {
	Skip          int
	Search, Genre string
}

func (c Client) Page(ctx context.Context, a Addon, cat Catalog, pg Page) ([]Preview, error) {
	skip, search := pg.Skip, pg.Search
	var extra []Pair
	if pg.Genre != "" {
		extra = append(extra, Pair{"genre", pg.Genre})
	}
	if search != "" {
		extra = append(extra, Pair{"search", search})
	}
	if skip > 0 {
		extra = append(extra, Pair{"skip", strconv.Itoa(skip)})
	}
	var r struct {
		Metas []Preview `json:"metas"`
	}
	if err := c.fetch(ctx, a.address(ResourceCatalog, cat.Type, cat.ID, extra), &r); err != nil {
		return nil, err
	}
	out := r.Metas[:0]
	for _, m := range r.Metas {
		if m.ID != "" && m.Name != "" {
			if m.Type == "" {
				m.Type = cat.Type
			}
			out = append(out, m)
		}
	}
	return out, nil
}

func (c Client) Meta(ctx context.Context, a Addon, kind, id string) (Meta, error) {
	var r struct {
		Meta *Meta `json:"meta"`
	}
	if err := c.fetch(ctx, a.address(ResourceMeta, kind, id, nil), &r); err != nil {
		return Meta{}, err
	}
	if r.Meta == nil || r.Meta.ID == "" {
		return Meta{}, ErrNotFound
	}
	return *r.Meta, nil
}

func (c Client) Streams(ctx context.Context, a Addon, kind, id string) ([]Stream, error) {
	var r struct {
		Streams []Stream `json:"streams"`
	}
	if err := c.fetch(ctx, a.address(ResourceStream, kind, id, nil), &r); err != nil {
		return nil, err
	}
	return r.Streams, nil
}

type Found struct {
	Addon   Addon
	Streams []Stream
	Err     error
}

func (c Client) AllStreams(
	ctx context.Context,
	addons []Addon,
	kind, id string,
	wait time.Duration,
) []Found {
	if wait <= 0 {
		wait = askingTime
	}
	var asked []Addon
	for _, a := range addons {
		if a.Serves(ResourceStream, kind, id) {
			asked = append(asked, a)
		}
	}
	out := make([]Found, len(asked))
	var wg sync.WaitGroup
	for i, a := range asked {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, wait)
			defer cancel()
			s, err := c.Streams(ctx, a, kind, id)
			out[i] = Found{Addon: a, Streams: s, Err: err}
		})
	}
	wg.Wait()
	return out
}

func (c Client) Subtitles(
	ctx context.Context,
	a Addon,
	kind, id string,
	size int64,
	file string,
) ([]Subtitle, error) {
	var extra []Pair
	if size > 0 {
		extra = append(extra, Pair{"videoSize", strconv.FormatInt(size, 10)})
	}
	if file != "" {
		extra = append(extra, Pair{"filename", file})
	}
	var r struct {
		Subtitles []Subtitle `json:"subtitles"`
	}
	if err := c.fetch(ctx, a.address(ResourceSubtitles, kind, id, extra), &r); err != nil {
		return nil, err
	}
	return r.Subtitles, nil
}

func (a Addon) address(resource, kind, id string, extra []Pair) string {
	var b strings.Builder
	b.WriteString(a.Base)
	for _, part := range []string{resource, kind, id} {
		b.WriteByte('/')
		b.WriteString(url.PathEscape(part))
	}
	if len(extra) > 0 {
		b.WriteByte('/')
		for i, p := range extra {
			if i > 0 {
				b.WriteByte('&')
			}
			b.WriteString(component(p.Name))
			b.WriteByte('=')
			b.WriteString(component(p.Value))
		}
	}
	b.WriteString(".json")
	return b.String()
}

func component(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

func (c Client) fetch(ctx context.Context, address string, out any) error {
	return c.call(ctx, http.MethodGet, address, nil, out)
}

func (c Client) call(ctx context.Context, method, address string, body any, out any) error {
	var sent io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		sent = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, sent)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	// Torrentio answers Go's default User-Agent with a 403.
	if c.Agent != "" {
		req.Header.Set("User-Agent", c.Agent)
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("stremio: %s: %w", Hide(address), fetch.Bare(err))
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, replyMost))
		return ErrNotFound
	case res.StatusCode >= 300:
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, replyMost))
		return fmt.Errorf("stremio: %s: HTTP %d", Hide(address), res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, replyMost)).Decode(out); err != nil {
		return fmt.Errorf("stremio: %s: unreadable reply: %w", Hide(address), err)
	}
	return nil
}
