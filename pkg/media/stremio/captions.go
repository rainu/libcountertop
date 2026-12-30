package stremio

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/ygelfand/libcountertop/pkg/media/subtitles"
	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
)

type captions struct {
	key    string
	stream string
	tracks []subtitles.Track
}

func (p *Player) Playing() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.playing == nil {
		return "", false
	}
	return p.playing.key, true
}

func (p *Player) Subtitles() (tracks []subtitles.Track, chosen int, busy bool) {
	p.mu.Lock()
	player, stream := p.player, p.captions.stream
	p.mu.Unlock()
	if player == nil || stream == "" {
		return nil, -1, false
	}
	return player.Captions().State(stream)
}

func setupCaptions(player *urlplayer.Player, client *http.Client) {
	c := player.Captions()
	c.Wanted = wanted
	c.Read = func(ctx context.Context, t subtitles.Track) ([]subtitles.Cue, error) {
		return subtitles.Read(ctx, client, t)
	}
}

func (p *Player) started(player *urlplayer.Player, key, stream string) {
	p.mu.Lock()
	if p.captions.key != key {
		p.captions.key, p.captions.tracks = key, nil
	}
	p.captions.stream = stream
	tracks := p.captions.tracks
	p.mu.Unlock()
	c := player.Captions()
	c.Start(stream)
	if tracks != nil {
		c.Offer(stream, tracks)
	}
}

func (p *Player) offer(key string, tracks []subtitles.Track) {
	p.mu.Lock()
	if p.playing == nil || p.playing.key != key {
		p.mu.Unlock()
		return
	}
	if p.captions.key != key {
		p.captions.key, p.captions.stream = key, ""
	}
	p.captions.tracks = tracks
	player, stream := p.player, p.captions.stream
	p.mu.Unlock()
	slog.Info("stremio subtitles found", "tracks", len(tracks))
	if player != nil && stream != "" {
		player.Captions().Offer(stream, tracks)
	}
}
