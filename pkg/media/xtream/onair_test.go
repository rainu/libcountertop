package xtream

import (
	"testing"
	"time"
)

func TestTheProgrammeOnAirIsTheOneSpanningNow(t *testing.T) {
	at := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)
	guide := []Programme{
		{Title: "News", Start: at.Add(-2 * time.Hour), End: at.Add(-time.Hour)},
		{Title: "Film", Start: at.Add(-time.Hour), End: at},
		{Title: "Late show", Start: at, End: at.Add(time.Hour)},
	}
	if p, ok := airing(guide, at); !ok || p.Title != "Late show" {
		t.Fatalf("on air at the boundary: %q, %v", p.Title, ok)
	}
	if p, ok := airing(guide, at.Add(-time.Minute)); !ok || p.Title != "Film" {
		t.Fatalf("on air a minute before: %q, %v", p.Title, ok)
	}
	if _, ok := airing(guide, at.Add(2*time.Hour)); ok {
		t.Fatal("found a programme after the guide ends")
	}
}
