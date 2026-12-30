package xtream

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	lineMost  = 1 << 20
	idBits    = 1<<53 - 1
	ungrouped = "-"
)

var (
	ErrPlaylist = errors.New("xtream: that address is not a channel playlist")
	errLong     = errors.New("xtream: that playlist is too long")
)

var attribute = regexp.MustCompile(`([A-Za-z0-9_-]+)="([^"]*)"`)

type playlist struct {
	address string

	asking sync.Mutex

	mu sync.Mutex
	at time.Time
	lineup
}

type lineup struct {
	channels   []Channel
	categories []Category
	streams    map[int64]string
	ids        map[string]int64
}

func NewPlaylistClient(address string, h *http.Client) (*Client, error) {
	s := strings.TrimSpace(address)
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("xtream: the playlist needs an http or https address")
	}
	return &Client{list: &playlist{address: u.String()}, http: h}, nil
}

func (c *Client) refresh(ctx context.Context) error {
	l := c.list
	l.asking.Lock()
	defer l.asking.Unlock()
	if l.fresh() {
		return nil
	}
	got, err := c.download(ctx)
	if err != nil {
		return err
	}
	l.mu.Lock()
	l.lineup, l.at = got, time.Now()
	l.mu.Unlock()
	return nil
}

func (l *playlist) fresh() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.at.IsZero() && time.Since(l.at) < listStale
}

func (c *Client) download(ctx context.Context) (lineup, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.list.address, nil)
	if err != nil {
		return lineup{}, errors.New("xtream: playlist: bad address")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return lineup{}, fmt.Errorf("xtream: playlist: %w", unnamed(err, c.list.address))
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return lineup{}, ErrSignIn
	default:
		return lineup{}, fmt.Errorf("xtream: playlist: %s", resp.Status)
	}
	body := &io.LimitedReader{R: resp.Body, N: answerMost}
	got, err := readPlaylist(body, resp.Request.URL)
	if body.N <= 0 {
		return lineup{}, errLong
	}
	return got, err
}

// A failed lookup or certificate names the host even without the URL.
func unnamed(err error, address string) error {
	said := fetch.Bare(err).Error()
	addresses := []string{address}
	if u, ok := errors.AsType[*url.Error](err); ok {
		addresses = append(addresses, u.URL)
	}
	for _, a := range addresses {
		if u, bad := url.Parse(a); bad == nil && u.Hostname() != "" {
			said = strings.ReplaceAll(said, u.Hostname(), "…")
		}
	}
	return errors.New(said)
}

func (c *Client) listed(ctx context.Context, category string) ([]Channel, error) {
	if err := c.refresh(ctx); err != nil {
		return nil, err
	}
	c.list.mu.Lock()
	defer c.list.mu.Unlock()
	out := make([]Channel, 0, len(c.list.channels))
	for _, ch := range c.list.channels {
		if category == "" || ch.Category == category {
			out = append(out, ch)
		}
	}
	return out, nil
}

func (c *Client) listedCategories(ctx context.Context) ([]Category, error) {
	if err := c.refresh(ctx); err != nil {
		return nil, err
	}
	c.list.mu.Lock()
	defer c.list.mu.Unlock()
	return append([]Category(nil), c.list.categories...), nil
}

func (l *playlist) stream(channel int64) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.streams[channel]
}

func (l *playlist) channel(stream string) (int64, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	id, ok := l.ids[stream]
	return id, ok
}

func (c *Client) liveType(stream string) string {
	if c.list == nil {
		return liveType
	}
	if u, err := url.Parse(stream); err == nil && strings.EqualFold(path.Ext(u.Path), ".m3u8") {
		return liveType
	}
	return ""
}

func readPlaylist(r io.Reader, from *url.URL) (lineup, error) {
	var (
		out   = lineup{streams: map[int64]string{}, ids: map[string]int64{}}
		seen  = map[string]bool{}
		next  Channel
		group string
		begun bool
	)
	lines := bufio.NewScanner(r)
	lines.Buffer(nil, lineMost)
	for lines.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(lines.Text(), "\ufeff"))
		if !begun && line != "" {
			if !strings.HasPrefix(line, "#EXTM3U") {
				return lineup{}, ErrPlaylist
			}
			begun = true
			continue
		}
		switch {
		case strings.HasPrefix(line, "#EXT-X-"):
			return lineup{}, ErrPlaylist
		case strings.HasPrefix(line, "#EXTINF:"):
			next, group = entry(line)
			continue
		case strings.HasPrefix(line, "#EXTGRP:"):
			if group == "" {
				group = strings.TrimSpace(strings.TrimPrefix(line, "#EXTGRP:"))
			}
			continue
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		}
		ch, label := next, group
		next, group = Channel{}, ""
		at, err := from.Parse(line)
		if err != nil || (at.Scheme != "http" && at.Scheme != "https") || ch.Name == "" ||
			recorded(at) {
			continue
		}
		stream := at.String()
		ch.ID = identity(ch.Name)
		if _, taken := out.streams[ch.ID]; taken {
			ch.ID = identity(ch.Name + "\n" + label + "\n" + stream)
		}
		if _, taken := out.streams[ch.ID]; taken {
			continue
		}
		ch.Category = label
		if label == "" {
			ch.Category, label = ungrouped, say.T("iptv.ungrouped")
		}
		if !seen[ch.Category] {
			seen[ch.Category] = true
			out.categories = append(out.categories, Category{ID: ch.Category, Name: label})
		}
		out.streams[ch.ID] = stream
		if _, known := out.ids[stream]; !known {
			out.ids[stream] = ch.ID
		}
		out.channels = append(out.channels, ch)
	}
	if err := lines.Err(); err != nil {
		return lineup{}, fmt.Errorf("xtream: playlist: %w", fetch.Bare(err))
	}
	if len(out.channels) == 0 {
		return lineup{}, ErrPlaylist
	}
	return out, nil
}

// Providers list movies and episodes in the same file as the channels.
func recorded(stream *url.URL) bool {
	switch strings.ToLower(path.Ext(stream.Path)) {
	case ".mp4", ".mkv", ".avi", ".mov", ".m4v", ".wmv":
		return true
	}
	return false
}

func entry(line string) (Channel, string) {
	var ch Channel
	var group string
	for _, m := range attribute.FindAllStringSubmatch(line, -1) {
		value := strings.TrimSpace(m[2])
		switch strings.ToLower(m[1]) {
		case "tvg-logo":
			ch.Logo = value
		case "tvg-chno":
			ch.Number, _ = strconv.Atoi(value)
		case "group-title":
			group, _, _ = strings.Cut(value, ";")
			group = strings.TrimSpace(group)
		}
	}
	_, name, _ := strings.Cut(attribute.ReplaceAllString(line, ""), ",")
	ch.Name = strings.TrimSpace(name)
	return ch, group
}

func identity(s string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return max(int64(h.Sum64()&idBits), 1)
}
