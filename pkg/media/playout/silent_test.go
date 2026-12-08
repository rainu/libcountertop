package playout

import (
	"testing"
	"time"
)

func TestSilentQueueUsesElapsedTimeAndRetainsPauseTail(t *testing.T) {
	now := time.Unix(100, 0)
	q := &silentQueue{now: func() time.Time { return now }}
	q.Play(make([]int16, 9600))
	if q.Queued() != 4800 {
		t.Fatal("wrong frame count")
	}
	now = now.Add(25 * time.Millisecond)
	if q.Queued() != 3600 {
		t.Fatal("clock did not consume frames")
	}
	tail := q.Take()
	if len(tail) != 7200 || q.Queued() != 0 {
		t.Fatal("pause tail was not taken")
	}
	now = now.Add(time.Hour)
	q.Play(tail)
	if q.Queued() != 3600 {
		t.Fatal("resume did not preserve tail")
	}
	q.Drain()
	if q.Queued() != 0 {
		t.Fatal("drain failed")
	}
}

func TestSilentQueueSpeedPreservesElapsedAudioAndResets(t *testing.T) {
	now := time.Unix(100, 0)
	q := &silentQueue{now: func() time.Time { return now }}
	q.Play(make([]int16, 9600))
	now = now.Add(25 * time.Millisecond)
	q.Speed(2)
	if q.Queued() != 3600 {
		t.Fatal("speed retroactively changed queued frames")
	}
	now = now.Add(25 * time.Millisecond)
	if q.Queued() != 1200 {
		t.Fatal("double speed did not consume double frames")
	}
	q.Speed(1)
	now = now.Add(25 * time.Millisecond)
	if q.Queued() != 0 {
		t.Fatal("normal speed did not resume")
	}
}

func TestSilentQueueDuckingDoesNotChangeClockOrPauseTail(t *testing.T) {
	now := time.Unix(100, 0)
	var q Queue = &silentQueue{now: func() time.Time { return now }}
	q.Play(make([]int16, 9600))
	q.Duck(.25)
	now = now.Add(25 * time.Millisecond)
	if q.Queued() != 3600 {
		t.Fatal("ducking changed the discard clock")
	}
	q.Duck(1)
	tail := q.Take()
	if len(tail) != 7200 || q.Queued() != 0 {
		t.Fatal("ducking changed the silent pause tail")
	}
	for _, sample := range tail {
		if sample != 0 {
			t.Fatal("silent queue produced audio")
		}
	}
}
