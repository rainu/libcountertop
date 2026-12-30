package stremio

import (
	"log/slog"
	"slices"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

const watchingMost = 20

type Watched = schema.StremioWatched

func (s *Service) Watching() []Watched { return s.o.Settings.Read().Watching }

func Opens(w Watched) Preview {
	return Preview{ID: w.ID, Type: w.Type, Name: w.Name, Poster: w.Poster}
}

func Left(w Watched) time.Duration {
	if w.Length <= w.At {
		return 0
	}
	return time.Duration(w.Length-w.At) * time.Second
}

func (s *Service) place(key string) (at, length time.Duration) {
	for _, w := range s.Watching() {
		if w.Key == key {
			return time.Duration(w.At) * time.Second, time.Duration(w.Length) * time.Second
		}
	}
	return 0, 0
}

func (s *Service) keep(key string, m Meta, v *Video, at, length time.Duration) {
	err := s.o.Settings.Update(func(c *schema.Stremio) {
		list := slices.DeleteFunc(slices.Clone(c.Watching), func(w Watched) bool {
			return w.Key == key
		})
		if at > 0 && m.ID != "" {
			w := Watched{
				Key: key, Type: m.Type, ID: m.ID, Name: m.Name, Poster: m.Poster,
				At: int64(at / time.Second), Length: int64(length / time.Second),
				When: time.Now().Unix(),
			}
			if w.Type == "" {
				w.Type = "movie"
				if v != nil {
					w.Type = "series"
				}
			}
			if v != nil {
				w.Season, w.Episode, w.Title = int(v.Season), int(v.Episode), v.Label()
				if v.Thumbnail != "" && w.Poster == "" {
					w.Poster = v.Thumbnail
				}
				list = slices.DeleteFunc(list, func(o Watched) bool { return o.ID == m.ID })
			}
			list = append([]Watched{w}, list...)
		}
		if len(list) > watchingMost {
			list = list[:watchingMost]
		}
		c.Watching = list
	})
	if err != nil {
		slog.Warn("stremio keeping the place", "err", err)
	}
	s.redraw()
}
