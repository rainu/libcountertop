package firmwareview

import (
	"bytes"
	"image"
	"testing"

	backend "github.com/ygelfand/libcountertop/pkg/display/gogui"
	"github.com/ygelfand/libcountertop/pkg/tessera/firmware"
)

func TestApplyShowsADrawingOnlyWhenItsPixelsChange(t *testing.T) {
	const w, h = 6, 4
	f := &feed{live: backend.NewLive("firmwareview-test")}
	drawing := func(r image.Rectangle, pixel byte) *firmware.Drawing {
		return &firmware.Drawing{
			Width: w, Height: h,
			Areas:  []image.Rectangle{r},
			Pixels: bytes.Repeat([]byte{pixel}, r.Dx()*r.Dy()*2),
		}
	}
	if !f.apply(drawing(image.Rect(0, 0, w, h), 0)) {
		t.Error("the first picture was not shown")
	}
	part := image.Rect(1, 1, 3, 3)
	if f.apply(drawing(part, 0)) {
		t.Error("the same pixels drawn again were shown again")
	}
	if !f.apply(drawing(part, 7)) {
		t.Error("changed pixels were not shown")
	}
	for y := range h {
		for x := range w {
			want := byte(0)
			if image.Pt(x, y).In(part) {
				want = 7
			}
			if got := f.kept[(y*w+x)*2]; got != want {
				t.Errorf("kept pixel %d,%d is %d, want %d", x, y, got, want)
			}
		}
	}
}

func TestToRGBAExpandsEveryChannelToFullRange(t *testing.T) {
	cases := []struct {
		pixel uint16
		want  [4]byte
	}{
		{0xffff, [4]byte{0xff, 0xff, 0xff, 0xff}},
		{0x0000, [4]byte{0, 0, 0, 0xff}},
		{0xf800, [4]byte{0xff, 0, 0, 0xff}},
		{0x07e0, [4]byte{0, 0xff, 0, 0xff}},
		{0x001f, [4]byte{0, 0, 0xff, 0xff}},
	}
	for _, c := range cases {
		var got [4]byte
		toRGBA(got[:], []byte{byte(c.pixel), byte(c.pixel >> 8)})
		if got != c.want {
			t.Errorf("%#04x: %v, want %v", c.pixel, got, c.want)
		}
	}
}
