package xtream

import (
	"github.com/ygelfand/libcountertop/pkg/fetch"
	"github.com/ygelfand/libcountertop/pkg/runtime/product"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

func Build(
	p product.Context,
	settings storage.Section[schema.IPTV],
	player PlayerOptions,
) *Service {
	name := func() string { return settings.Read().UserAgent }
	if player.HTTP == nil {
		player.HTTP = fetch.Client(0)
	}
	player.HTTP = named(player.HTTP, name)
	if player.Changed == nil {
		player.Changed = p.Redraw
	}
	s := New(Options{
		Settings: settings,
		HTTP:     named(fetch.Client(callTime), name),
		Player:   player,
		Redraw:   p.Redraw,
	})
	p.Settings.Add(s.Settings())
	return s
}
