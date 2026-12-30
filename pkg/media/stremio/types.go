package stremio

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

type Manifest struct {
	ID            string        `json:"id"`
	Version       string        `json:"version"`
	Name          string        `json:"name"`
	Description   string        `json:"description"`
	Logo          string        `json:"logo,omitempty"`
	Types         []string      `json:"types"`
	IDPrefixes    []string      `json:"idPrefixes,omitempty"`
	Resources     []Resource    `json:"resources"`
	Catalogs      []Catalog     `json:"catalogs"`
	BehaviorHints ManifestHints `json:"behaviorHints,omitzero"`
}

type ManifestHints struct {
	Adult                 bool `json:"adult,omitempty"`
	Configurable          bool `json:"configurable,omitempty"`
	ConfigurationRequired bool `json:"configurationRequired,omitempty"`
}

type Resource struct {
	Name       string   `json:"name"`
	Types      []string `json:"types,omitempty"`
	IDPrefixes []string `json:"idPrefixes,omitempty"`
}

func (r *Resource) UnmarshalJSON(b []byte) error {
	var name string
	if err := json.Unmarshal(b, &name); err == nil {
		*r = Resource{Name: name}
		return nil
	}
	type plain Resource
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*r = Resource(p)
	return nil
}

type Catalog struct {
	Type  string  `json:"type"`
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Extra []Extra `json:"extra,omitempty"`
}

type Extra struct {
	Name       string   `json:"name"`
	IsRequired bool     `json:"isRequired,omitempty"`
	Options    []string `json:"options,omitempty"`
}

func (c Catalog) Takes(name string) bool {
	for _, e := range c.Extra {
		if e.Name == name {
			return true
		}
	}
	return false
}

func (c Catalog) Needs() bool {
	for _, e := range c.Extra {
		if e.IsRequired {
			return true
		}
	}
	return false
}

type Preview struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	Poster      string   `json:"poster,omitempty"`
	PosterShape string   `json:"posterShape,omitempty"`
	Background  string   `json:"background,omitempty"`
	Logo        string   `json:"logo,omitempty"`
	Description string   `json:"description,omitempty"`
	ReleaseInfo text     `json:"releaseInfo,omitempty"`
	Rating      text     `json:"imdbRating,omitempty"`
	Genres      []string `json:"genres,omitempty"`
}

type Meta struct {
	Preview
	Runtime  string  `json:"runtime,omitempty"`
	Released string  `json:"released,omitempty"`
	Videos   []Video `json:"videos,omitempty"`
}

type Video struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Name      string `json:"name,omitempty"`
	Released  string `json:"released,omitempty"`
	Season    number `json:"season,omitempty"`
	Episode   number `json:"episode,omitempty"`
	Thumbnail string `json:"thumbnail,omitempty"`
	Overview  string `json:"overview,omitempty"`
}

func (v Video) Label() string {
	if v.Title != "" {
		return v.Title
	}
	return v.Name
}

func (m Meta) Seasons() []int {
	seen := map[int]bool{}
	var out []int
	for _, v := range m.Videos {
		s := int(v.Season)
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b int) int {
		if (a == 0) != (b == 0) {
			return cmp.Compare(b, a)
		}
		return cmp.Compare(a, b)
	})
	return out
}

func (m Meta) Episodes(season int) []Video {
	var out []Video
	for _, v := range m.Videos {
		if int(v.Season) == season {
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(a, b Video) int { return cmp.Compare(a.Episode, b.Episode) })
	return out
}

type Stream struct {
	URL           string      `json:"url,omitempty"`
	YouTube       string      `json:"ytId,omitempty"`
	InfoHash      string      `json:"infoHash,omitempty"`
	FileIdx       *int        `json:"fileIdx,omitempty"`
	NZB           string      `json:"nzbUrl,omitempty"`
	ExternalURL   string      `json:"externalUrl,omitempty"`
	Name          string      `json:"name,omitempty"`
	Title         string      `json:"title,omitempty"`
	Description   string      `json:"description,omitempty"`
	Subtitles     []Subtitle  `json:"subtitles,omitempty"`
	BehaviorHints StreamHints `json:"behaviorHints,omitzero"`
}

func (s Stream) About() string {
	if s.Description != "" {
		return s.Description
	}
	return s.Title
}

type StreamHints struct {
	NotWebReady  bool          `json:"notWebReady,omitempty"`
	BingeGroup   string        `json:"bingeGroup,omitempty"`
	Filename     string        `json:"filename,omitempty"`
	VideoSize    int64         `json:"videoSize,omitempty"`
	ProxyHeaders *ProxyHeaders `json:"proxyHeaders,omitempty"`
}

type ProxyHeaders struct {
	Request  map[string]string `json:"request,omitempty"`
	Response map[string]string `json:"response,omitempty"`
}

type Subtitle struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Lang  string `json:"lang"`
	Label string `json:"label,omitempty"`
}

type number int

func (n *number) UnmarshalJSON(b []byte) error {
	b = bytes.Trim(b, `"`)
	if len(b) == 0 || string(b) == "null" {
		*n = 0
		return nil
	}
	f, err := strconv.ParseFloat(string(b), 64)
	if err != nil {
		*n = 0
		return nil
	}
	*n = number(f)
	return nil
}

type text string

func (t *text) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*t = text(s)
		return nil
	}
	*t = text(strings.Trim(string(b), `"`))
	if *t == "null" {
		*t = ""
	}
	return nil
}

func (t text) String() string { return string(t) }
