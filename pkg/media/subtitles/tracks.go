package subtitles

import (
	"slices"
	"sort"
	"strconv"
	"strings"
)

type Track struct {
	URL   string
	Lang  string
	Label string
}

func (t Track) InVideo() bool { return t.URL == "" }

func Sort(found []Track, wanted []string, most int) []Track {
	seen := map[string]bool{}
	var out []Track
	for _, t := range found {
		if t.URL == "" || seen[t.URL] {
			continue
		}
		seen[t.URL] = true
		t.Lang = Language(t.Lang)
		out = append(out, t)
	}
	rank := func(t Track) int {
		if i := slices.IndexFunc(
			wanted,
			func(w string) bool { return Language(w) == t.Lang },
		); i >= 0 {
			return i
		}
		return len(wanted)
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	if most > 0 && len(out) > most {
		out = out[:most]
	}
	return out
}

func Names(tracks []Track, language func(code string) string) []string {
	count := map[string]int{}
	for _, t := range tracks {
		count[Language(t.Lang)]++
	}
	seen := map[string]int{}
	out := make([]string, len(tracks))
	for i, t := range tracks {
		lang := Language(t.Lang)
		seen[lang]++
		name := language(t.Lang)
		switch {
		case name == "":
			name = t.Label
		case t.Label != "" && !strings.EqualFold(t.Label, t.Lang):
			name += " · " + t.Label
		case count[lang] > 1:
			name += " " + strconv.Itoa(seen[lang])
		}
		out[i] = name
	}
	return out
}

func sortCues(cues []Cue) {
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].Start < cues[j].Start })
}
