package screencmd

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAllocatorsMergesEachProcessDumpsBiggestFirst(t *testing.T) {
	events := []json.RawMessage{
		json.RawMessage(`{"ph":"M","pid":7,"name":"process_name","args":{"name":"Renderer"}}`),
		json.RawMessage(`{"ph":"M","pid":3,"name":"process_name","args":{"name":"Browser"}}`),
		json.RawMessage(`{"ph":"v","pid":7,"args":{"dumps":{"process_totals":{
			"peak_resident_set_size":"10000000","private_footprint_bytes":"8000000"}}}}`),
		json.RawMessage(`{"ph":"v","pid":3,"args":{"dumps":{"process_totals":{
			"peak_resident_set_size":"4000000","private_footprint_bytes":"2000000"}}}}`),
		json.RawMessage(`{"ph":"v","pid":7,"args":{"dumps":{"allocators":{
			"v8":{"attrs":{"size":{"type":"scalar","units":"bytes","value":"5000000"}}},
			"blink_gc":{"attrs":{"size":{"type":"scalar","units":"bytes","value":"1200000"}}},
			"blink_gc/main":{"attrs":{"size":{"type":"scalar","units":"bytes","value":"1000000"}}},
			"tiny":{"attrs":{"size":{"type":"scalar","units":"bytes","value":"10"}}},
			"objects":{"attrs":{"object_count":{"type":"scalar","units":"objects","value":"ff"}}}
		}}}}`),
		json.RawMessage(`{"ph":"v","pid":3,"args":{"dumps":{"allocators":{
			"malloc":{"attrs":{"size":{"type":"scalar","units":"bytes","value":"1600000"}}}}}}}`),
		json.RawMessage(`{"ph":"v","pid":3,"args":{"dumps":{"allocators":{
			"global":{"attrs":{"size":{"type":"scalar","units":"bytes","value":"3000000"}}}}}}}`),
	}
	got := allocators(events)
	want := "pid 7 Renderer  footprint 128.0 MB  peak resident 256.0 MB\n" +
		"  v8                     80.0 MB\n" +
		"  blink_gc               18.0 MB\n" +
		"pid 3 Browser  footprint 32.0 MB  peak resident 64.0 MB\n" +
		"  global                 48.0 MB\n" +
		"  malloc                 22.0 MB\n"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(allocators(nil), "no memory dump") {
		t.Error("an empty trace said nothing")
	}
}
