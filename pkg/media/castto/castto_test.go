package castto

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/castsender"
	"github.com/ygelfand/libcountertop/pkg/network/mdnswatch"
)

type knob struct {
	level int
	muted bool
}

func (k *knob) Level() int             { return k.level }
func (k *knob) Set(level int)          { k.level = level }
func (k *knob) Watch(func(int)) func() { return func() {} }
func (k *knob) Muted() bool            { return k.muted }
func (k *knob) Mute(on bool)           { k.muted = on }

func TestTheTargetsVolumeAndMuteShowHere(t *testing.T) {
	k := &knob{level: 30}
	r := &Remote{caster: &Caster{o: Options{Volume: k}}}
	level, muted := 0.7, true
	r.follow(cast.Volume{Level: &level, Muted: &muted})
	if k.level != 70 || !k.muted {
		t.Fatalf("level %d muted %v", k.level, k.muted)
	}
	unmuted := false
	r.follow(cast.Volume{Muted: &unmuted})
	if k.level != 70 || k.muted {
		t.Fatalf("level %d muted %v after unmute", k.level, k.muted)
	}
}

func TestATargetComesFromTheCastRecords(t *testing.T) {
	got, ok := target(mdnswatch.Entry{
		Instance: "Chromecast-abc",
		Port:     8009,
		Addrs:    []netip.Addr{netip.MustParseAddr("fe80::1"), netip.MustParseAddr("10.0.0.7")},
		Text:     []string{"id=abc123", "md=Chromecast", "fn=Living room TV", "rs=", "ca=4101"},
	})
	want := Target{
		ID:           "abc123",
		Name:         "Living room TV",
		Model:        "Chromecast",
		Addr:         netip.MustParseAddrPort("10.0.0.7:8009"),
		Capabilities: 4101,
	}
	if !ok || got != want || !got.ShowsVideo() {
		t.Fatalf("target %+v, %v; want %+v", got, ok, want)
	}
}

func TestASpeakerShowsNoVideo(t *testing.T) {
	got, _ := target(mdnswatch.Entry{
		Port:  8009,
		Addrs: []netip.Addr{netip.MustParseAddr("10.0.0.8")},
		Text:  []string{"id=spk", "fn=Kitchen speaker", "ca=2052"},
	})
	if got.ShowsVideo() {
		t.Fatalf("%+v shows video", got)
	}
}

func TestMergeKeepsTheShownOrderAndAppendsNewDevices(t *testing.T) {
	shown := []Target{{ID: "b", Name: "B"}, {ID: "a", Name: "A"}}
	found := []Target{{ID: "a", Name: "A renamed"}, {ID: "c", Name: "C"}}
	got := Merge(shown, found)
	want := []Target{{ID: "b", Name: "B"}, {ID: "a", Name: "A renamed"}, {ID: "c", Name: "C"}}
	if len(got) != len(want) {
		t.Fatalf("merged %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("merged %+v, want %+v", got, want)
		}
	}
}

func TestADeviceWithNoIPv4AddressIsNoTarget(t *testing.T) {
	if _, ok := target(mdnswatch.Entry{
		Port:  8009,
		Addrs: []netip.Addr{netip.MustParseAddr("fe80::1")},
		Text:  []string{"id=abc", "fn=TV"},
	}); ok {
		t.Fatal("an IPv6-only device became a target")
	}
}

func TestACastHandsOnWhatItWasGivenFromWhereItIs(t *testing.T) {
	given := Handoff{
		Media:    cast.Media{ContentID: "http://tv.example/live/101.m3u8"},
		At:       time.Minute,
		Pictured: true,
	}
	r := &Remote{handed: given}
	r.state = castsender.State{Media: cast.MediaStatus{
		PlayerState: cast.StatePaused,
		CurrentTime: 600,
	}}
	h, ok := r.Cast()
	if !ok || h.Media.ContentID != given.Media.ContentID || !h.Pictured ||
		h.At != 10*time.Minute {
		t.Fatalf("handed %+v, %v", h, ok)
	}
}

func TestTheCardShowsWhatTheDeviceReports(t *testing.T) {
	media := &cast.Media{
		ContentID:  "http://tv.example/movie.mp4",
		StreamType: cast.StreamBuffered,
		Duration:   3600,
		Metadata:   cast.Metadata{Title: "Movie", Subtitle: "Part one"},
	}
	r := &Remote{target: Target{Name: "Living room TV"}}
	r.state = castsender.State{Media: cast.MediaStatus{
		PlayerState: cast.StatePaused,
		CurrentTime: 600,
		Media:       media,
	}}
	r.at = time.Now().Add(-time.Minute)

	now := r.Now()
	if !now.Paused || now.Playing || now.Elapsed != 10*time.Minute {
		t.Fatalf("paused %v playing %v at %v", now.Paused, now.Playing, now.Elapsed)
	}
	if now.Title != "Movie" || now.Artist != "Part one" || now.Length != time.Hour {
		t.Fatalf("now %+v", now)
	}
	if r.Label() != "Living room TV" || !r.CanSeek() {
		t.Fatalf("label %q, seeks %v", r.Label(), r.CanSeek())
	}

	r.state.Media.PlayerState = cast.StatePlaying
	if now := r.Now(); now.Elapsed < 11*time.Minute || !now.Playing {
		t.Fatalf("a playing cast did not move on: %v", now.Elapsed)
	}

	media.StreamType = cast.StreamLive
	if r.CanSeek() {
		t.Fatal("a live stream offered seeking")
	}
}
