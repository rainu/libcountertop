package surface

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

func TestNativeCodecNumbersKeepMPEG4AndRGBASeparate(t *testing.T) {
	raw, err := os.ReadFile("../../../native/surface/protocol.h")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"MPEG4": MPEG4, "RGBA": RGBA} {
		m := regexp.MustCompile("(?m)^#define CODEC_" + name + " ([0-9]+)$").FindSubmatch(raw)
		if len(m) != 2 {
			t.Fatal("missing native codec", name)
		}
		got, _ := strconv.Atoi(string(m[1]))
		if got != want {
			t.Fatalf("%s native=%d go=%d", name, got, want)
		}
	}
	if MPEG4 != 5 || RGBA == MPEG4 {
		t.Fatal("upstream codec identity or fork raw path collided")
	}
}
