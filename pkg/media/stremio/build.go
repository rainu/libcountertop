package stremio

import (
	"strconv"

	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/runtime/product"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

func Build(
	p product.Context,
	settings storage.Section[schema.Stremio],
	player PlayerOptions,
	limits Limits,
) *Service {
	if player.HTTP == nil {
		player.HTTP = fetch.Client(0)
	}
	if player.Changed == nil {
		player.Changed = p.Redraw
	}
	limits.Tallest = Standard(limits.Tallest)
	s := New(Options{
		Agent:     p.Agent(),
		Settings:  settings,
		Device:    p.Screen,
		HTTP:      fetch.Client(callTime),
		Player:    player,
		Fallback:  schema.Cinemeta,
		Subtitles: schema.OpenSubtitles,
		Limits:    func() Limits { return limits },
		Redraw:    p.Redraw,
	})
	p.Settings.Add(s.Settings())
	return s
}

func Standard(lines int) int {
	for _, h := range []int{2160, 1440, 1080, 720, 576, 480} {
		if lines >= h {
			return h
		}
	}
	return lines
}

func itoa(n int) string { return strconv.Itoa(n) }
