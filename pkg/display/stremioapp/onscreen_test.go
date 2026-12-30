package stremioapp

import "testing"

func TestAroundKeepsPostersNearTheScreen(t *testing.T) {
	cases := []struct {
		at, step, room float32
		want           span
	}{
		{0, 100, 800, span{0, 11}},
		{1000, 100, 800, span{8, 21}},
		{250, 100, 300, span{0, 8}},
	}
	for _, c := range cases {
		if got := around(c.at, c.step, c.room); got != c.want {
			t.Errorf("around(%v, %v, %v) = %v, want %v", c.at, c.step, c.room, got, c.want)
		}
	}
	all := around(0, 0, 800)
	if !all.has(0) || !all.has(5000) {
		t.Errorf("no step should take every item: %v", all)
	}
	if (span{2, 4}).has(4) || !(span{2, 4}).has(2) {
		t.Error("span ends")
	}
}
