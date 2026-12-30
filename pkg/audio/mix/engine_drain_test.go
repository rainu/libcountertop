package mix

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestLaneDrainInvalidatesOnlyItsTelemetryAndQueue(t *testing.T) {
	e := NewEngine(Format{Rate: 48000, Channels: 2, Period: 480}, nil)
	e.Push(schema.StreamVoice, []int16{1, 2})
	e.Push(schema.StreamMedia, []int16{3, 4})
	var calls []schema.Stream
	e.Drained = func(s schema.Stream) { calls = append(calls, s) }
	e.Lane(schema.StreamVoice).Drain()
	if len(calls) != 1 || calls[0] != schema.StreamVoice || e.StreamLen(schema.StreamVoice) != 0 ||
		e.StreamLen(schema.StreamMedia) != 2 {
		t.Fatal("lane drain lost stream isolation", calls)
	}
}
