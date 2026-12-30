package lovelaceview

import (
	"slices"
	"testing"
)

func TestCustomPagesReloadWithTheRest(t *testing.T) {
	f := &Feature{Home: NewView(Options{Name: "home"}), Saver: NewView(Options{Name: "saver"})}
	path := func() string { return "energy" }
	old := f.View("custom-energy", path)
	now := f.View("custom-energy", path)
	all := f.all()
	if len(all) != 3 || !slices.Contains(all, now) || slices.Contains(all, old) {
		t.Fatalf("want home, the screen saver and the newest custom page, got %d", len(all))
	}
}
