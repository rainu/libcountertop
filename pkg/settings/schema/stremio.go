package schema

import "slices"

const Cinemeta = "https://v3-cinemeta.strem.io/manifest.json"

const OpenSubtitles = "https://opensubtitles-v3.strem.io/manifest.json"

type Stremio struct {
	Addons   []string         `json:"addons,omitempty"`
	Account  string           `json:"account,omitempty"`
	Email    string           `json:"email,omitempty"`
	Watching []StremioWatched `json:"watching,omitempty"`
}

type StremioWatched struct {
	Key     string `json:"key"`
	Type    string `json:"type"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Poster  string `json:"poster,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Title   string `json:"title,omitempty"`
	At      int64  `json:"at"`
	Length  int64  `json:"length,omitempty"`
	When    int64  `json:"when"`
}

func (s Stremio) SignedIn() bool { return s.Account != "" }

func DefaultStremio() Stremio { return Stremio{Addons: []string{Cinemeta}} }

func (s Stremio) Clone() Stremio {
	s.Addons = slices.Clone(s.Addons)
	s.Watching = slices.Clone(s.Watching)
	return s
}
