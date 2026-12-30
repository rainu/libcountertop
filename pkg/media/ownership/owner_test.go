package ownership

import "testing"

type output struct{ name string }

type source struct{ on *output }

func playback(s *source) any { return s.on }

func TestStaleSourceCannotReleaseOrEndReplacement(t *testing.T) {
	o := New(playback)
	on := &output{}
	old, next := &source{on: on}, &source{on: on}
	o.Begin(old)
	o.Begin(next)
	if o.Release(old) {
		t.Fatal("old source released replacement")
	}
	o.End(old)
	if got, held := o.Get(); !held || got != next {
		t.Fatal("replacement lost")
	}
	if _, fresh := o.Begin(next); fresh {
		t.Fatal("old completion ended replacement's session")
	}
	if !o.Release(next) {
		t.Fatal("current source could not release")
	}
}

func TestAnotherPlaybackDisplacesTheOnePlaying(t *testing.T) {
	o := New(playback)
	cast := &source{on: &output{}}
	o.Begin(cast)
	displaced, fresh := o.Begin(&source{on: &output{}})
	if !fresh || len(displaced) != 1 || displaced[0] != cast {
		t.Fatalf("fresh %v, displaced %v", fresh, displaced)
	}
}

func TestTheNextTrackOfOnePlaybackDisplacesNothing(t *testing.T) {
	o := New(playback)
	on := &output{}
	o.Begin(&source{on: on})
	if displaced, fresh := o.Begin(&source{on: on}); fresh || len(displaced) != 0 {
		t.Fatalf("fresh %v, displaced %v for the next track", fresh, displaced)
	}
}

func TestShowingAStandbyDoesNotHideThePlaybackFromATakeover(t *testing.T) {
	o := New(playback)
	tv, cast := &output{name: "iptv"}, &output{name: "cast"}
	iptv := &source{on: tv}
	o.Begin(iptv)
	standby := &source{on: cast}
	o.Set(standby)
	displaced, _ := o.Begin(standby)
	if len(displaced) != 1 || displaced[0] != iptv {
		t.Fatalf("displaced %v, want the playing iptv", displaced)
	}
}

func TestAShownSourceOfAnotherPlaybackIsDisplacedToo(t *testing.T) {
	o := New(playback)
	group := &source{on: &output{name: "group"}}
	o.Set(group)
	displaced, _ := o.Begin(&source{on: &output{name: "cast"}})
	if len(displaced) != 1 || displaced[0] != group {
		t.Fatalf("displaced %v, want the shown group", displaced)
	}
}

func TestPlaybackCallbackCanReadOwner(t *testing.T) {
	var o *Owner[*source]
	o = New(func(s *source) any { o.Get(); return s.on })
	o.Set(&source{on: &output{}})
	o.Begin(&source{on: &output{}})
}
