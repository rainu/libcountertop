package playerview

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	gogui "github.com/go-gui-org/go-gui/gui"
)

func jpegCover(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 90, A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAQueuedCoverIsKeptAtTheSizeItIsDrawn(t *testing.T) {
	src, size, ok := thumbnail(jpegCover(t, 512, 512), 7, 100, 100, true)
	if !ok {
		t.Fatal("the cover did not decode")
	}
	if size != image.Pt(100, 100) {
		t.Errorf("kept at %v, drawn at 100x100", size)
	}
	have, ok := gogui.LookupImage(src)
	if !ok || len(have.Pix) != 100*100*4 {
		t.Errorf("registered %d bytes, want %d", len(have.Pix), 100*100*4)
	}
}

func TestAWideQueuedCoverIsCroppedSquare(t *testing.T) {
	_, size, ok := thumbnail(jpegCover(t, 640, 360), 8, 90, 90, true)
	if !ok || size != image.Pt(90, 90) {
		t.Errorf("got %v %v, want a 90x90 square", size, ok)
	}
}

func TestAQueuedCoverForAVideoCardKeepsItsShape(t *testing.T) {
	_, size, ok := thumbnail(jpegCover(t, 640, 360), 9, 200, 200, false)
	if !ok || size != image.Pt(200, 112) {
		t.Errorf("got %v %v, want 200x112", size, ok)
	}
}
