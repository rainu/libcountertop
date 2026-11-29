package urlplayer

import (
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

func scopedTrack(p *Player, target string) *track {
	p.fresh()
	t := p.track(cast.Media{ContentID: target}, nil, 0)
	t.snapshot.Store(
		&trackSnapshot{duration: 2 * time.Second, width: 64, height: 64, seekable: true},
	)
	p.cur, p.shown = t, t
	return t
}
func TestScopeDistinguishesNaturalCompletionPauseAndStop(t *testing.T) {
	p := New(Options{Output: &fakeOutput{}})
	target := "https://example.com/video.mp4"
	track := scopedTrack(p, target)
	scope := p.ScopeFor(target)
	if scope == nil {
		t.Fatal("load not claimed")
	}
	if err := p.Pause(); err != nil {
		t.Fatal(err)
	}
	if s := scope.Snapshot(); s.State != "paused" || s.Ended {
		t.Fatal("pause treated as EOF")
	}
	track.Completed()
	if !scope.Snapshot().Ended {
		t.Fatal("EOF not reported")
	}
	scope.Stop()
	if s := scope.Snapshot(); s.State != "idle" || s.Ended {
		t.Fatal("stop retained completion")
	}
}
func TestScopeCannotStopAReplacement(t *testing.T) {
	output := &fakeOutput{}
	p := New(Options{Output: output})
	first := scopedTrack(p, "https://example.com/first.mp4")
	scope := p.ScopeFor("https://example.com/first.mp4")
	second := scopedTrack(p, "https://example.com/second.mp4")
	defer p.Stop()
	first.Completed()
	before := output.calls()
	scope.Stop()
	if scope.Current() || scope.Snapshot().State != "replaced" || p.cur != second ||
		output.calls() != before || p.Snapshot().Ended {
		t.Fatal("stale scope touched another load")
	}
	first.close()
}
func TestScopeRetainsOwnershipAcrossSeekTrackReplacement(t *testing.T) {
	p := New(Options{Output: &fakeOutput{}})
	first := scopedTrack(p, "https://example.com/seek.mp4")
	scope := p.ScopeFor("https://example.com/seek.mp4")
	second := p.track(first.media, nil, time.Second)
	second.snapshot.Store(&trackSnapshot{duration: 2 * time.Second, width: 64, height: 64})
	p.cur, p.shown = second, second
	first.Completed()
	if !scope.Current() || scope.Snapshot().Ended {
		t.Fatal("old seek track ended current playback")
	}
	second.Completed()
	if !scope.Snapshot().Ended {
		t.Fatal("current seek track EOF lost")
	}
	scope.Stop()
	first.close()
}

func TestStaleSeekCannotReplaceAConcurrentNewLoad(t *testing.T) {
	p := New(Options{Output: &fakeOutput{}})
	old := scopedTrack(p, "https://example.com/old.mp4")
	next := p.track(old.media, nil, time.Second)
	current := scopedTrack(p, "https://example.com/new.mp4")
	if p.swapCurrent(old, next, false) || p.cur != current {
		t.Fatal("stale seek replaced a later load")
	}
	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}
	old.close()
}
