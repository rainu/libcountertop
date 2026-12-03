package playoutscreen

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
	"github.com/ygelfand/libcountertop/pkg/media/playout"
)

type navigationProbe struct{ playout.Controls }

func (navigationProbe) Now() nowplaying.Now {
	return nowplaying.Now{Can: nowplaying.CanPause | nowplaying.CanNext | nowplaying.CanPrevious}
}
func TestNativeNavigationCapabilitiesAndCallbacks(t *testing.T) {
	next, previous := true, false
	n, p := 0, 0
	c := navigating{
		marked{navigationProbe{}},
		&playback.Navigation{
			State:    func() (bool, bool) { return next, previous },
			Next:     func() { n++ },
			Previous: func() { p++ },
		},
	}
	if v := c.Now(); !v.Can.Has(nowplaying.CanNext) || v.Can.Has(nowplaying.CanPrevious) ||
		!v.Can.Has(nowplaying.CanPause) {
		t.Fatal(v)
	}
	c.Next()
	next, previous = false, true
	if v := c.Now(); v.Can.Has(nowplaying.CanNext) || !v.Can.Has(nowplaying.CanPrevious) {
		t.Fatal(v)
	}
	c.Previous()
	if n != 1 || p != 1 {
		t.Fatal("native controls not routed")
	}
	next, previous = false, false
	if v := c.Now(); v.Can.Has(nowplaying.CanNext) || v.Can.Has(nowplaying.CanPrevious) {
		t.Fatal("stale queue controls")
	}
}
