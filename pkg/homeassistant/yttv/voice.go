package yttv

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/actions"
	"github.com/ygelfand/libcountertop/pkg/match"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/voice"
)

const (
	ActionName = "youtube_tv"
	Ending     = "actions.youtube_tv.ending"
)

func (g *Guide) VoiceAction(plain func() bool, except ...string) actions.Action {
	trigger := func(key, operation string, when func() bool, except []string) actions.Trigger {
		return actions.Trigger{
			Key:    "actions.youtube_tv.sentence." + key,
			Args:   map[string]string{"operation": operation},
			When:   when,
			Except: except,
		}
	}
	return actions.Action{
		Name:  ActionName,
		Title: say.T("actions.youtube_tv"),
		Args: []esphome.Arg{
			{
				Name:        "operation",
				Type:        esphome.ArgString,
				Description: "watch.",
				Example:     "watch",
			},
			{Name: "channel", Type: esphome.ArgString, Example: "ESPN"},
			{
				Name:        "device",
				Type:        esphome.ArgString,
				Description: "For watch; empty plays here, or on the default device.",
			},
		},
		Triggers: []actions.Trigger{
			trigger("watch_service", "watch", nil, nil),
			trigger("watch_on", "watch", plain, append([]string{Ending}, except...)),
			trigger("watch", "watch", plain, append([]string{Ending}, except...)),
		},
		Run: g.voice,
	}
}

func (g *Guide) voice(c esphome.Call) (string, error) {
	said := strings.TrimSpace(c.String("channel"))
	named := strings.TrimSpace(c.String("device"))
	if said == "" {
		return say.Speak("actions.youtube_tv.channel"), nil
	}
	channels, tvs, err, _ := g.Load()
	if len(channels) == 0 {
		slog.Warn("youtube tv voice: no channel guide", "err", err)
		return say.Speak("tv.failed"), nil
	}

	now := time.Now()
	if named == "" {
		said, named = splitDevice(said, tvs)
	}
	var tv TV
	if named != "" {
		found, ok := findTV(tvs, named)
		if !ok {
			slog.Debug("youtube tv voice: not one of its tvs, passing", "device", named)
			return "", nil
		}
		tv = found
	}
	channel, ok := findChannel(channels, said, now)
	if !ok {
		return say.SpeakF("actions.youtube_tv.unknown", map[string]any{"Channel": said}), nil
	}
	if named == "" {
		var reply string
		if tv, reply = g.target(tvs); reply != "" {
			return reply, nil
		}
	}
	return g.watch(channel, tv, now), nil
}

func (g *Guide) watch(channel Channel, tv TV, now time.Time) string {
	safe.Go("youtube tv cast", func() {
		ctx, cancel := context.WithTimeout(context.Background(), askTime)
		defer cancel()
		if err := g.Cast(ctx, tv.Entity, channel); err != nil {
			slog.Warn(
				"youtube tv cast failed",
				"device", tv.Entity,
				"channel", channel.Name,
				"err", err,
			)
		}
	})
	key, data := "actions.youtube_tv.watching", map[string]any{
		"Channel": channel.Name,
		"Device":  label(tv),
	}
	if g.Mine(tv) {
		key = "actions.youtube_tv.here"
	}
	if a, ok := channel.At(now); ok && a.Title != "" {
		data["Show"] = a.Title
		return say.SpeakF(key, data)
	}
	return say.SpeakF(key+".channel", data)
}

func (g *Guide) target(tvs []TV) (TV, string) {
	for _, tv := range tvs {
		if g.Mine(tv) {
			return tv, ""
		}
	}
	if entity := g.Default(); entity != "" {
		for _, tv := range tvs {
			if tv.Entity == entity {
				return tv, ""
			}
		}
		return TV{Entity: entity}, ""
	}
	return TV{}, say.Speak("actions.youtube_tv.nowhere")
}

func label(tv TV) string {
	if tv.Name != "" {
		return tv.Name
	}
	return tv.Entity
}

func findChannel(channels []Channel, said string, now time.Time) (Channel, bool) {
	var candidates []match.Candidate
	for _, c := range channels {
		names := []string{c.Name, c.Station}
		if a, ok := c.At(now); ok {
			names = append(names, a.Title)
		}
		for _, name := range names {
			if name != "" {
				candidates = append(candidates, match.Candidate{Key: c.Key(), Name: name})
			}
		}
	}
	key, ok := match.Closest(said, candidates)
	if !ok {
		slog.Debug("youtube tv voice: no channel or show matched", "said", said)
		return Channel{}, false
	}
	i := slices.IndexFunc(channels, func(c Channel) bool { return c.Key() == key })
	return channels[i], true
}

func findTV(tvs []TV, said string) (TV, bool) {
	candidates := make([]match.Candidate, 0, len(tvs))
	for _, tv := range tvs {
		candidates = append(candidates, match.Candidate{Key: tv.Entity, Name: label(tv)})
	}
	entity, ok := match.Best(said, candidates)
	if !ok {
		return TV{}, false
	}
	i := slices.IndexFunc(tvs, func(tv TV) bool { return tv.Entity == entity })
	return tvs[i], true
}

func splitDevice(said string, tvs []TV) (channel, device string) {
	words := strings.Fields(said)
	connectors := voice.Current().Connectors()
	for i := len(words) - 2; i > 0; i-- {
		if !slices.Contains(connectors, strings.ToLower(words[i])) {
			continue
		}
		rest := strings.Join(words[i+1:], " ")
		if _, ok := findTV(tvs, rest); ok {
			return strings.Join(words[:i], " "), rest
		}
	}
	return said, ""
}
