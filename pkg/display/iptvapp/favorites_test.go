package iptvapp

import (
	"slices"
	"testing"
)

func TestADraggedFavoriteLandsWhereTheFingerStops(t *testing.T) {
	for _, c := range []struct {
		from int
		dy   float32
		want int
	}{
		{1, 0, 1},
		{1, 24, 1},
		{1, 26, 2},
		{1, 120, 3},
		{2, -110, 0},
		{0, -50, 0},
	} {
		f := &Favorites{from: c.from, dy: c.dy, pitch: 50}
		if from, to := f.lifted(4); from != c.from || to != c.want {
			t.Errorf("from %d moved %v: got %d→%d, want %d", c.from, c.dy, from, to, c.want)
		}
	}
	if from, _ := (&Favorites{from: -1, pitch: 50}).lifted(4); from != -1 {
		t.Error("nothing held still reports a drag")
	}
}

func TestMovingAFavoriteShiftsTheOthers(t *testing.T) {
	list := []string{"a", "b", "c", "d"}
	if got := movedTo(list, 0, 2); !slices.Equal(got, []string{"b", "c", "a", "d"}) {
		t.Errorf("down: %v", got)
	}
	if got := movedTo(list, 3, 1); !slices.Equal(got, []string{"a", "d", "b", "c"}) {
		t.Errorf("up: %v", got)
	}
	if !slices.Equal(list, []string{"a", "b", "c", "d"}) {
		t.Errorf("the original list changed: %v", list)
	}
}

func TestTapsRightAfterADropAreIgnored(t *testing.T) {
	f := NewFavorites(nil)
	if f.settling() {
		t.Fatal("settling before anything was dragged")
	}
	f.drop(nil)
	if !f.settling() {
		t.Error("a tap right after the drop would unstar the channel")
	}
}
