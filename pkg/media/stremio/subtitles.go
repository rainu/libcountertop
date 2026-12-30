package stremio

import (
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/subtitles"
	"github.com/ygelfand/libcountertop/pkg/say"
)

const (
	subtitleTime  = 15 * time.Second
	subtitleKinds = 8
)

func wanted() []string { return []string{say.Chosen(), say.English.String()} }

func Tracks(found []Subtitle) []subtitles.Track {
	tracks := make([]subtitles.Track, 0, len(found))
	for _, s := range found {
		tracks = append(tracks, subtitles.Track{URL: s.URL, Lang: s.Lang, Label: s.Label})
	}
	return subtitles.Sort(tracks, wanted(), subtitleKinds)
}
