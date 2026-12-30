package mix

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestBusClearsAndCountsOneStreamAlone(t *testing.T) {
	var b Bus
	b.Push(schema.StreamMedia, []int16{1, 2, 3, 4})
	b.Push(schema.StreamVoice, []int16{5, 6})

	if got := b.StreamLen(schema.StreamVoice); got != 2 {
		t.Errorf("voice holds %d samples, want 2", got)
	}
	b.ClearStream(schema.StreamMedia)
	if got := b.StreamLen(schema.StreamMedia); got != 0 {
		t.Errorf("media holds %d samples after clearing it, want 0", got)
	}
	if got := b.StreamLen(schema.StreamVoice); got != 2 {
		t.Errorf("voice holds %d samples after clearing media, want 2", got)
	}
}

func TestBusCountsTheMediaPlayedAtEverySpeed(t *testing.T) {
	const rate, channels, period = 48000, 2, 1024
	sound := make([]int16, 3*rate*channels)
	for f := range len(sound) / channels {
		v := int16(8000 * math.Sin(2*math.Pi*220*float64(f)/rate))
		sound[f*channels], sound[f*channels+1] = v, v
	}
	for _, speed := range []float64{0.5, 1.5, 2} {
		var b Bus
		b.Push(schema.StreamMedia, slices.Clone(sound))
		out := make([]int32, period*channels)
		at := uint64(0)
		play := func(periods int, speed float64) {
			t.Helper()
			before := b.Pulled(schema.StreamMedia)
			for range periods {
				b.Next(at, out)
				at += period
			}
			got := float64(b.Pulled(schema.StreamMedia)-before) / channels
			if want := float64(periods*period) * speed; math.Abs(got-want) > rate/20 {
				t.Errorf("at %vx %v frames of media went by, want %v", speed, got, want)
			}
			total := b.Pulled(schema.StreamMedia) + uint64(b.StreamLen(schema.StreamMedia))
			if total != uint64(len(sound)) {
				t.Errorf("at %vx %d samples are accounted for, want %d", speed, total, len(sound))
			}
		}
		play(10, 1)
		b.SetSpeed(schema.StreamMedia, speed, rate, channels)
		play(20, speed)
		b.Push(schema.StreamMedia, b.Take(schema.StreamMedia))
		play(20, speed)
		b.SetSpeed(schema.StreamMedia, 1, rate, channels)
		play(10, 1)
		if b.held(schema.StreamMedia).stretch != nil {
			t.Error("normal speed still goes through the stretcher")
		}
		for range 200 {
			b.Next(at, out)
			at += period
		}
		if left := b.StreamLen(schema.StreamMedia); left != 0 {
			t.Errorf("%d samples were never played", left)
		}
	}
}

func TestBusScalesEachStreamByItsOwnGain(t *testing.T) {
	var b Bus
	b.SetGain(schema.StreamMedia, 0.5)
	b.SetGain(schema.StreamVoice, 0.25)
	b.Push(schema.StreamMedia, []int16{1000, 1000})
	b.Push(schema.StreamVoice, []int16{400, 400})

	out := make([]int32, 2)
	queued, rendered := b.Next(0, out)

	if want := []int32{600, 600}; !slices.Equal(out, want) {
		t.Errorf("mixed %v, want %v", out, want)
	}
	if queued != 2 || rendered {
		t.Errorf("queued %d rendered %t, want 2 and false", queued, rendered)
	}
}

func TestBusPartsHandEachPlayingStreamOverUnscaled(t *testing.T) {
	var b Bus
	b.SetGain(schema.StreamMedia, 0.5)
	b.SetGain(schema.StreamVoice, 0.25)
	b.SetGain(schema.StreamAlerts, 1)
	b.Mute(schema.StreamVoice, true)
	b.Push(schema.StreamMedia, []int16{1000, 1000})
	b.Push(schema.StreamVoice, []int16{400, 400})
	b.Attach(steady(7))

	parts, queued, rendered := b.Parts(0, 2)
	if queued != 2 || !rendered {
		t.Errorf("queued %d rendered %t, want 2 and true", queued, rendered)
	}
	got := map[schema.Stream][]Part{}
	for _, p := range parts {
		got[p.Stream] = append(got[p.Stream], p)
	}
	if len(got[schema.StreamAlerts]) != 0 {
		t.Error("a stream with nothing queued was handed over")
	}
	if v := got[schema.StreamVoice]; len(v) != 1 || v[0].Level != 0 || v[0].Samples[0] != 400 {
		t.Errorf("muted voice %+v, want its samples at level 0", v)
	}
	media := got[schema.StreamMedia]
	if len(media) != 2 {
		t.Fatalf("media parts %+v, want the queue and the source", media)
	}
	for _, p := range media {
		if p.Level != 0.5 || (p.Samples[0] != 1000 && p.Samples[0] != 7) {
			t.Errorf("media part %+v, want unscaled samples at level 0.5", p)
		}
	}
}

func TestBusAppliesAGainChangeToWhatIsAlreadyQueued(t *testing.T) {
	var b Bus
	b.Push(schema.StreamMedia, []int16{1000, 1000, 1000, 1000})

	out := make([]int32, 2)
	b.Next(0, out)
	b.SetGain(schema.StreamMedia, 0.5)
	b.Next(0, out)

	if want := []int32{500, 500}; !slices.Equal(out, want) {
		t.Errorf("after the change %v, want %v", out, want)
	}
}

func TestBusMuteSilencesOneStreamAndKeepsItsGain(t *testing.T) {
	var b Bus
	b.SetGain(schema.StreamMedia, 0.5)
	b.Mute(schema.StreamMedia, true)
	b.Push(schema.StreamMedia, []int16{1000, 1000})
	b.Push(schema.StreamFeedback, []int16{100, 100})

	out := make([]int32, 2)
	b.Next(0, out)
	if want := []int32{100, 100}; !slices.Equal(out, want) {
		t.Errorf("muted mix %v, want %v", out, want)
	}
	if !b.Muted(schema.StreamMedia) || b.Muted(schema.StreamFeedback) {
		t.Error("mute reached the wrong stream")
	}

	b.Mute(schema.StreamMedia, false)
	if got := b.Gain(schema.StreamMedia); got != 0.5 {
		t.Errorf("unmuted gain %v, want 0.5", got)
	}
}

func TestBusMutingMainSilencesEveryStream(t *testing.T) {
	var b Bus
	b.Mute(schema.StreamMain, true)
	b.Push(schema.StreamMedia, []int16{1000, 1000})
	b.Push(schema.StreamAlerts, []int16{100, 100})

	out := make([]int32, 2)
	b.Next(0, out)
	if want := []int32{0, 0}; !slices.Equal(out, want) {
		t.Errorf("mix with main muted %v, want %v", out, want)
	}

	b.Mute(schema.StreamMain, false)
	b.Push(schema.StreamAlerts, []int16{100, 100})
	b.Next(0, out)
	if want := []int32{100, 100}; !slices.Equal(out, want) {
		t.Errorf("mix with main unmuted %v, want %v", out, want)
	}
}

func TestBusTakeReturnsSamplesUnscaled(t *testing.T) {
	var b Bus
	b.SetGain(schema.StreamMedia, 0.5)
	b.Push(schema.StreamMedia, []int16{1000, 1000})

	kept := b.Take(schema.StreamMedia)
	b.Push(schema.StreamMedia, kept)

	out := make([]int32, 2)
	b.Next(0, out)
	if want := []int32{500, 500}; !slices.Equal(out, want) {
		t.Errorf("replayed %v, want %v once scaled", out, want)
	}
}

func TestBusTakeLeavesOtherStreams(t *testing.T) {
	var b Bus
	b.Push(schema.StreamMedia, []int16{1, 2})
	b.Push(schema.StreamAlerts, []int16{3, 4, 5})

	if got := b.Take(schema.StreamMedia); !slices.Equal(got, []int16{1, 2}) {
		t.Errorf("took %v", got)
	}
	if got := b.Len(); got != 3 {
		t.Errorf("len %d, want the alerts still queued", got)
	}
	b.Clear()
	if got := b.Len(); got != 0 {
		t.Errorf("len %d after clear", got)
	}
}

type steady int16

func (s steady) Render(_ uint64, out []int16) {
	for i := range out {
		out[i] = int16(s)
	}
}

func TestBusScalesTheAttachedSourceAsMedia(t *testing.T) {
	var b Bus
	b.SetGain(schema.StreamMedia, 0.5)
	b.Attach(steady(800))

	out := make([]int32, 2)
	queued, rendered := b.Next(0, out)
	if want := []int32{400, 400}; !slices.Equal(out, want) {
		t.Errorf("rendered %v, want %v", out, want)
	}
	if queued != 0 || !rendered {
		t.Errorf("queued %d rendered %t, want 0 and true", queued, rendered)
	}
}

func TestBusOverlayMixesWithinOneStream(t *testing.T) {
	var b Bus
	b.Push(schema.StreamFeedback, []int16{10, 10})
	b.Overlay(schema.StreamFeedback, []int16{5, 5, 5})

	out := make([]int32, 3)
	b.Next(0, out)
	if want := []int32{15, 15, 5}; !slices.Equal(out, want) {
		t.Errorf("overlaid %v, want %v", out, want)
	}
}

func TestBusHearsWhatItRendered(t *testing.T) {
	var b Bus
	out := make([]int32, 2)
	if b.Heard(schema.StreamVoice, time.Minute) {
		t.Fatal("heard voice before any was pushed")
	}

	b.Push(schema.StreamVoice, []int16{1, 1})
	b.Next(0, out)
	if !b.Heard(schema.StreamVoice, time.Minute) || b.Heard(schema.StreamMedia, time.Minute) {
		t.Error("after voice played, want voice heard and media not")
	}
	if b.Heard(schema.StreamVoice, 0) {
		t.Error("voice heard within no time at all")
	}

	b.Attach(steady(1))
	b.Next(0, out)
	if !b.Heard(schema.StreamMedia, time.Minute) {
		t.Error("an attached source did not count as media")
	}
}
