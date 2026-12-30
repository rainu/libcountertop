package stremio

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

const manifestFile = "/manifest.json"

const (
	ResourceCatalog   = "catalog"
	ResourceMeta      = "meta"
	ResourceStream    = "stream"
	ResourceSubtitles = "subtitles"
)

type Addon struct {
	Base     string
	Manifest Manifest
}

func Base(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", ErrNoAddress
	}
	if rest, ok := strings.CutPrefix(address, "stremio://"); ok {
		address = "https://" + rest
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("stremio: %q is not an addon address", Hide(address))
	}
	// Torrentio keeps its settings in the path with characters such as | that re-encoding changes.
	if i := strings.IndexAny(address, "?#"); i >= 0 {
		address = address[:i]
	}
	address = strings.TrimRight(address, "/")
	address = strings.TrimSuffix(address, manifestFile)
	return strings.TrimRight(address, "/"), nil
}

func Hide(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" {
		return "addon"
	}
	return u.Host
}

func (a Addon) Name() string {
	if a.Manifest.Name != "" {
		return a.Manifest.Name
	}
	return Hide(a.Base)
}

func (a Addon) Serves(resource, kind, id string) bool {
	for _, r := range a.Manifest.Resources {
		if r.Name != resource {
			continue
		}
		types, prefixes := r.Types, r.IDPrefixes
		if len(types) == 0 {
			types = a.Manifest.Types
		}
		if r.Types == nil && r.IDPrefixes == nil {
			prefixes = a.Manifest.IDPrefixes
		}
		if kind != "" && !slices.Contains(types, kind) {
			continue
		}
		if resource == ResourceCatalog || len(prefixes) == 0 || id == "" {
			return true
		}
		for _, p := range prefixes {
			if strings.HasPrefix(id, p) {
				return true
			}
		}
	}
	return false
}

func (a Addon) Rows() []Catalog {
	var out []Catalog
	for _, c := range a.Manifest.Catalogs {
		if !c.Needs() {
			out = append(out, c)
		}
	}
	return out
}

func (a Addon) Searches() []Catalog {
	var out []Catalog
	for _, c := range a.Manifest.Catalogs {
		if !c.Takes("search") {
			continue
		}
		only := true
		for _, e := range c.Extra {
			if e.IsRequired && e.Name != "search" {
				only = false
			}
		}
		if only {
			out = append(out, c)
		}
	}
	return out
}
