package schema

import (
	"maps"
	"slices"
)

func (w Wake) Clone() Wake {
	w.Words = slices.Clone(w.Words)
	return w
}

func (c Cast) Clone() Cast {
	c.YouTube.Skip = slices.Clone(c.YouTube.Skip)
	return c
}

func (c Camera) Clone() Camera {
	c.Settings = maps.Clone(c.Settings)
	return c
}

func (t TV) Clone() TV {
	t.Favorites = slices.Clone(t.Favorites)
	return t
}

func (c Calendar) Clone() Calendar {
	c.Colors = maps.Clone(c.Colors)
	return c
}

func (m Media) Clone() Media {
	if m.PicturePlace != nil {
		place := *m.PicturePlace
		m.PicturePlace = &place
	}
	return m
}

func (h Home) Clone() Home {
	h.Control = maps.Clone(h.Control)
	h.Group = maps.Clone(h.Group)
	h.Picks = maps.Clone(h.Picks)
	for key, p := range h.Picks {
		h.Picks[key] = p.Clone()
	}
	h.Rings = h.Rings.Clone()
	return h
}
