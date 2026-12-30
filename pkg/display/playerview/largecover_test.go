package playerview

import (
	"testing"

	gogui "github.com/go-gui-org/go-gui/gui"
)

func TestOnlyTheShownLargeCoverIsKept(t *testing.T) {
	var c largeCover
	first := c.picture(jpegCover(t, 64, 64), 101)
	if first == nil {
		t.Fatal("the cover did not decode")
	}
	if again := c.picture(jpegCover(t, 64, 64), 101); again != first {
		t.Error("the same cover was decoded again")
	}
	square := Squared(first)
	backdrop := Backdrop(first)

	if next := c.picture(jpegCover(t, 32, 32), 102); next == nil || next == first {
		t.Fatal("the next track's cover did not replace the last one")
	}
	for _, src := range []string{square, backdrop} {
		if _, ok := gogui.LookupImage(src); ok {
			t.Errorf("%s is still registered after the cover changed", src)
		}
	}

	if c.picture(nil, 0) != nil || c.img != nil {
		t.Error("a cover is still kept with nothing playing")
	}
}
