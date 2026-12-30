package xtream

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func (s *Service) Tree() (*Node, bool, error) {
	cats, loaded, err := s.Categories()
	return Tree(cats), loaded, err
}

func (s *Service) Pick() schema.IPTVPick { return s.o.Settings.Read().Live.Clone() }

func (s *Service) Flip(path string, on bool) error {
	err := s.o.Settings.Update(func(c *schema.IPTV) { c.Live = Flip(c.Live, path, on) })
	s.redraw()
	return err
}

func (s *Service) Favorites() []string {
	return slices.Clone(s.o.Settings.Read().Favorites)
}

func (s *Service) SetFavorite(channel int64, on bool) error {
	id := strconv.FormatInt(channel, 10)
	err := s.o.Settings.Update(func(c *schema.IPTV) {
		has := slices.Contains(c.Favorites, id)
		switch {
		case on && !has:
			c.Favorites = append(slices.Clone(c.Favorites), id)
		case !on && has:
			c.Favorites = flip(c.Favorites, id)
		}
	})
	s.redraw()
	return err
}

func (s *Service) ArrangeFavorites(shown []int64) error {
	ids := make([]string, len(shown))
	for i, id := range shown {
		ids[i] = strconv.FormatInt(id, 10)
	}
	err := s.o.Settings.Update(func(c *schema.IPTV) { c.Favorites = arranged(c.Favorites, ids) })
	s.redraw()
	return err
}

func arranged(saved, shown []string) []string {
	moving := make(map[string]bool, len(shown))
	for _, id := range shown {
		moving[id] = slices.Contains(saved, id)
	}
	next := slices.DeleteFunc(slices.Clone(shown), func(id string) bool { return !moving[id] })
	out := slices.Clone(saved)
	for i, id := range out {
		if moving[id] && len(next) > 0 {
			out[i], next = next[0], next[1:]
		}
	}
	return out
}

func (s *Service) Offered() ([]Channel, bool, error) {
	all, loaded, err := s.Channels("")
	if !loaded {
		return nil, loaded, err
	}
	pick := s.Pick()
	if len(pick.Off) == 0 {
		return all, loaded, err
	}
	root, ready, terr := s.Tree()
	if !ready {
		return nil, ready, terr
	}
	return pickedChannels(all, LeafPaths(root), pick), loaded, err
}

func (s *Service) FavoriteChannels() ([]Channel, bool, error) {
	offered, loaded, err := s.Offered()
	if !loaded {
		return nil, loaded, err
	}
	return FavoritesOf(offered, s.Favorites()), loaded, err
}

func StarredFirst(offered []Channel, ids []string) []Channel {
	return append(
		FavoritesOf(offered, ids),
		slices.DeleteFunc(slices.Clone(offered), func(c Channel) bool {
			return slices.Contains(ids, strconv.FormatInt(c.ID, 10))
		})...)
}

func FavoritesOf(offered []Channel, ids []string) []Channel {
	at := make(map[string]Channel, len(offered))
	for _, ch := range offered {
		at[strconv.FormatInt(ch.ID, 10)] = ch
	}
	var out []Channel
	for _, id := range ids {
		if ch, ok := at[id]; ok {
			out = append(out, ch)
		}
	}
	return out
}

func pickedChannels(all []Channel, paths map[string]string, pick schema.IPTVPick) []Channel {
	if len(pick.Off) == 0 {
		return all
	}
	return slices.DeleteFunc(slices.Clone(all), func(ch Channel) bool {
		path, ok := paths[ch.Category]
		return !ok || !Shows(pick, path)
	})
}

func (s *Service) prune(all []Channel) {
	have := make(map[string]bool, len(all))
	for _, ch := range all {
		have[strconv.FormatInt(ch.ID, 10)] = true
	}
	ids := s.Favorites()
	kept := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !have[id] })
	if len(kept) == len(ids) {
		return
	}
	if err := s.o.Settings.Update(func(c *schema.IPTV) { c.Favorites = kept }); err != nil {
		slog.Warn("iptv favorites", "err", err)
	}
}

func (s *Service) offered(ctx context.Context, c *Client, all []Channel) []Channel {
	pick := s.Pick()
	if len(pick.Off) == 0 {
		return all
	}
	cats, err := s.liveCategories(ctx, c)
	if err != nil {
		slog.Warn("iptv categories for voice", "err", err)
		return all
	}
	return pickedChannels(all, LeafPaths(Tree(cats)), pick)
}

func (s *Service) liveCategories(ctx context.Context, c *Client) ([]Category, error) {
	s.mu.Lock()
	sh := s.categories
	if sh.loaded && sh.err == nil {
		items := sh.items
		s.mu.Unlock()
		return items, nil
	}
	s.mu.Unlock()
	got, err := c.LiveCategories(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if !sh.busy {
		sh.items, sh.err, sh.at, sh.loaded = got, nil, time.Now(), true
	}
	s.mu.Unlock()
	return got, nil
}
