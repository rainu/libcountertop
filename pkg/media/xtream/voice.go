package xtream

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/actions"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	ActionName = "iptv"
	Ending     = "actions.iptv.ending"
)

func (s *Service) VoiceAction(plain func() bool, except ...string) actions.Action {
	trigger := func(key string, when func() bool, except []string) actions.Trigger {
		return actions.Trigger{
			Key:    "actions.iptv.sentence." + key,
			Args:   map[string]string{"operation": "watch"},
			When:   when,
			Except: except,
		}
	}
	return actions.Action{
		Name:  ActionName,
		Title: say.T("actions.iptv"),
		Args: []esphome.Arg{
			{
				Name:        "operation",
				Type:        esphome.ArgString,
				Description: "watch.",
				Example:     "watch",
			},
			{
				Name:        "channel",
				Type:        esphome.ArgString,
				Description: "Channel name or number.",
				Example:     "BBC One HD",
			},
		},
		Triggers: []actions.Trigger{
			trigger("watch_service", nil, nil),
			trigger("watch", plain, append([]string{Ending}, except...)),
		},
		Run: s.watch,
	}
}

func (s *Service) watch(c esphome.Call) (string, error) {
	said := strings.TrimSpace(c.String("channel"))
	if said == "" {
		return say.Speak("actions.iptv.channel"), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTime)
	defer cancel()
	ch, err := s.Channel(ctx, said)
	switch {
	case errors.Is(err, ErrNoAccount):
		return say.Speak("actions.iptv.account"), nil
	case errors.Is(err, ErrNoChannel):
		return say.SpeakF("actions.iptv.unknown", map[string]any{"Channel": said}), nil
	case err != nil:
		slog.Warn("iptv watch: no channel list", "err", err)
		return say.Speak("actions.iptv.failed"), nil
	}
	safe.Go("iptv watch", func() {
		if err := s.Play(ch); err != nil {
			slog.Warn("iptv watch failed", "channel", ch.Name, "err", err)
		}
	})
	return say.SpeakF("actions.iptv.playing", map[string]any{"Channel": ch.Name}), nil
}
