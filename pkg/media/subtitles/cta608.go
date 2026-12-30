package subtitles

import (
	"slices"
	"strings"
	"time"

	"github.com/Eyevinn/go-608/carriage"
	"github.com/Eyevinn/go-608/cta608"
)

const (
	reorderWindow = 500 * time.Millisecond
	heldOpen      = 10 * time.Second
)

type Broadcast struct {
	Heard func(Cue)

	dec  cta608.Decoder
	held []fieldPairs
	open *Cue
}

type fieldPairs struct {
	at    time.Duration
	pairs []byte
}

func (b *Broadcast) Frame(at time.Duration, units [][]byte) {
	if field1, _, err := carriage.FieldPairs(
		units,
		carriage.CodecAVC,
	); err == nil &&
		len(field1) > 0 {
		i, _ := slices.BinarySearchFunc(b.held, at, func(f fieldPairs, t time.Duration) int {
			return int(f.at - t)
		})
		b.held = slices.Insert(b.held, i, fieldPairs{at: at, pairs: field1})
	}
	b.release(at - reorderWindow)
}

func (b *Broadcast) release(upTo time.Duration) {
	n := 0
	for ; n < len(b.held) && b.held[n].at <= upTo; n++ {
		f := b.held[n]
		if err := b.dec.Feed(f.pairs); err != nil {
			continue
		}
		if b.dec.Changed() {
			b.shown(f.at, screenText(b.dec.Screen()))
		}
	}
	b.held = slices.Delete(b.held, 0, n)
}

func (b *Broadcast) shown(at time.Duration, text string) {
	if b.open != nil {
		b.open.End = at
		b.heard(*b.open)
		b.open = nil
	}
	if text == "" {
		return
	}
	b.open = &Cue{Start: at, End: at + heldOpen, Text: text}
	b.heard(*b.open)
}

func (b *Broadcast) heard(c Cue) {
	if b.Heard != nil {
		b.Heard(c)
	}
}

func screenText(s cta608.Screen) string {
	lines := make([]string, 0, len(s.Rows))
	for _, r := range s.Rows {
		var line strings.Builder
		end := -1
		for _, run := range r.Runs {
			if end >= 0 && run.Column > end {
				line.WriteByte(' ')
			}
			line.WriteString(run.Text)
			end = run.Column + len([]rune(run.Text))
		}
		if t := strings.Join(strings.Fields(line.String()), " "); t != "" {
			lines = append(lines, t)
		}
	}
	return strings.Join(lines, "\n")
}
