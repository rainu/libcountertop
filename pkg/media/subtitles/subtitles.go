package subtitles

import (
	"errors"
	"strings"
	"time"

	"golang.org/x/text/language"
)

type Cue struct {
	Start, End time.Duration
	Text       string
}

var ErrNoCues = errors.New("subtitles: the file has no cues")

func Showing(cues []Cue, at time.Duration) string {
	var on []string
	for _, c := range cues {
		if c.Start > at {
			break
		}
		if c.End > at {
			on = append(on, c.Text)
		}
	}
	return strings.Join(on, "\n")
}

func nextChange(cues []Cue, at time.Duration) (time.Duration, bool) {
	var next time.Duration
	found := false
	take := func(t time.Duration) {
		if t > at && (!found || t < next) {
			next, found = t, true
		}
	}
	for _, c := range cues {
		if c.Start > at {
			take(c.Start)
			break
		}
		take(c.End)
	}
	return next, found
}

func Language(code string) string {
	code = strings.TrimSpace(code)
	if code == "" {
		return ""
	}
	tag, err := language.Parse(code)
	if err != nil {
		return strings.ToLower(code)
	}
	base, _ := tag.Base()
	return base.String()
}
