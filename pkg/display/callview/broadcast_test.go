package callview

import (
	"strings"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/broadcast"
	"github.com/ygelfand/libcountertop/pkg/say"
)

func TestTheBroadcastPageSaysWhoHearsIt(t *testing.T) {
	heard, away := reached([]broadcast.Ear{
		{Name: "Office", State: broadcast.Listening},
		{Name: "Hall", State: broadcast.Listening},
		{Name: "Attic", State: broadcast.Away},
		{Name: "Porch", State: broadcast.Calling},
	})
	if !strings.Contains(heard, "Hall, Office") || strings.Contains(heard, "Porch") {
		t.Errorf("heard by %q", heard)
	}
	if !strings.Contains(away, "Attic") {
		t.Errorf("not heard by %q", away)
	}
	if got, _ := reached([]broadcast.Ear{{Name: "Hall"}}); got != say.T("broadcast.connecting") {
		t.Errorf("while connecting it says %q", got)
	}
	got, _ := reached([]broadcast.Ear{{Name: "Hall", State: broadcast.Away}})
	if got != say.T("broadcast.nobody") {
		t.Errorf("with nobody listening it says %q", got)
	}
}
