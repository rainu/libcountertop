package stremio

import (
	"context"
	"errors"
	"strings"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/actions"
	"github.com/ygelfand/libcountertop/pkg/match"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	ActionName = "stremio"
	Ending     = "actions.stremio.ending"

	voiceWait = 8 * time.Second
	readyWait = 5 * time.Second
)

var errNoAddons = errors.New("stremio: no addons")

type Show struct {
	Item   Preview
	Season int
}

func (s *Service) VoiceAction(plain func() bool, except ...string) actions.Action {
	trigger := func(key string, when func() bool, except []string) actions.Trigger {
		return actions.Trigger{
			Key:    "actions.stremio.sentence." + key,
			Args:   map[string]string{"operation": "open"},
			When:   when,
			Except: except,
		}
	}
	return actions.Action{
		Name:  ActionName,
		Title: say.T("actions.stremio"),
		Args: []esphome.Arg{
			{
				Name:        "operation",
				Type:        esphome.ArgString,
				Description: "open.",
				Example:     "open",
			},
			{
				Name:        "title",
				Type:        esphome.ArgString,
				Description: "The film or series name.",
				Example:     "Dune",
			},
		},
		Triggers: []actions.Trigger{
			trigger("open_service", nil, nil),
			trigger("open", plain, append([]string{Ending}, except...)),
		},
		Run: s.voice,
	}
}

func (s *Service) voice(c esphome.Call) (string, error) {
	said := strings.TrimSpace(c.String("title"))
	if said == "" {
		return say.Speak("actions.stremio.which"), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), voiceWait)
	defer cancel()
	show, err := s.Find(ctx, said)
	switch {
	case errors.Is(err, errNoAddons):
		return say.Speak("actions.stremio.noaddons"), nil
	case errors.Is(err, ErrNotFound):
		return say.SpeakF("actions.stremio.unknown", map[string]any{"Title": said}), nil
	case err != nil:
		return say.Speak("actions.stremio.failed"), nil
	}
	s.Asked.Emit(show)
	return say.SpeakF("actions.stremio.opening", map[string]any{"Title": show.Item.Name}), nil
}

func (s *Service) Find(ctx context.Context, said string) (Show, error) {
	watching := s.Watching()
	var seen []match.Candidate
	for i, w := range watching {
		seen = append(seen, match.Candidate{Key: itoa(i), Name: w.Name})
	}
	if key, ok := match.Best(said, seen); ok {
		for i, w := range watching {
			if itoa(i) == key {
				season := -1
				if w.Episode > 0 {
					season = w.Season
				}
				return Show{Item: Opens(w), Season: season}, nil
			}
		}
	}
	if err := s.ready(ctx); err != nil {
		return Show{}, err
	}
	hits, err := s.searchAll(ctx, said)
	if err != nil {
		return Show{}, err
	}
	var found []Preview
	var names []match.Candidate
	for _, h := range hits {
		for _, it := range h.Items {
			names = append(names, match.Candidate{Key: itoa(len(found)), Name: it.Name})
			found = append(found, it)
		}
	}
	if len(found) == 0 {
		return Show{}, ErrNotFound
	}
	pick := found[0]
	if key, ok := match.Closest(said, names); ok {
		for i := range found {
			if itoa(i) == key {
				pick = found[i]
			}
		}
	}
	return Show{Item: pick, Season: -1}, nil
}

func (s *Service) ready(ctx context.Context) error {
	if len(s.o.Settings.Read().Addons) == 0 {
		return errNoAddons
	}
	s.Open()
	wait, cancel := context.WithTimeout(ctx, readyWait)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		switch s.Status() {
		case Ready:
			return nil
		case Unreachable:
			if err := s.Problem(); err != nil {
				return err
			}
			return errors.New("stremio: the addons are unreachable")
		}
		select {
		case <-wait.Done():
			return wait.Err()
		case <-tick.C:
		}
	}
}
