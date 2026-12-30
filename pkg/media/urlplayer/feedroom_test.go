package urlplayer

import (
	"testing"
	"time"
)

// pictures makes n one-second groups of ten 10-byte pictures, the first of each a keyframe.
func pictures(from, n int) *lane {
	l := &lane{video: true}
	for i := range n * 10 {
		at := time.Duration(from)*time.Second + time.Duration(i)*100*time.Millisecond
		l.samples = append(l.samples, fed{
			sample: sample{video: true, data: make([]byte, 10), at: at, key: i%10 == 0},
			dts:    at,
			end:    at + 100*time.Millisecond,
		})
	}
	return l
}

func TestAFullLaneDropsWhatWasPlayed(t *testing.T) {
	for _, c := range []struct {
		name        string
		lane        *lane
		at          time.Duration
		room        int
		first, last time.Duration
	}{
		{"with room to spare", pictures(0, 10), 8 * time.Second, 2000, 0, 10 * time.Second},
		{"only as much as is needed", pictures(0, 10), 8 * time.Second, 700, 4 * time.Second, 10 * time.Second},
		{"never what is still to play", pictures(0, 10), 2500 * time.Millisecond, 300, 2 * time.Second, 10 * time.Second},
		{"the far end after a skip back", pictures(100, 10), 0, 500, 100 * time.Second, 104 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.lane.trim(c.at, c.room)
			got := c.lane.buffered()
			if len(got) != 1 || got[0].Start != c.first || got[0].End != c.last {
				t.Fatalf("buffered %v, want %v to %v", got, c.first, c.last)
			}
			if !c.lane.samples[0].key {
				t.Error("what is left does not start at a keyframe")
			}
		})
	}
}

func TestTrimTellsWhichLanesAreFull(t *testing.T) {
	f := NewFeed()
	f.lanes[1] = &lane{
		samples: []fed{
			{sample: sample{data: make([]byte, soundRoom), key: true}, end: time.Second},
		},
	}
	f.lanes[2] = pictures(0, 3)
	got := f.Trim(0)
	if !got[1].Full || got[2].Full {
		t.Errorf("sound full %v, pictures full %v", got[1].Full, got[2].Full)
	}
	if len(got[2].Buffered) != 1 || got[2].Buffered[0].End != 3*time.Second {
		t.Errorf("pictures buffered %v", got[2].Buffered)
	}
}
