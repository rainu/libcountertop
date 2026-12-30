package firmware

import (
	"bytes"
	"encoding/binary"
	"image"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
)

func (f *Frame) draw(r image.Rectangle, pixel byte) {
	w, _ := f.Size()
	seq := atomic.AddUint32(f.word(8), 1)
	at := recentAt + int(seq/2%recent)*8
	atomic.StoreUint32(f.word(at), uint32(r.Min.X)|uint32(r.Min.Y)<<16)
	atomic.StoreUint32(f.word(at+4), uint32(r.Dx())|uint32(r.Dy())<<16)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := f.mem[headerSize+(y*w+r.Min.X)*2:][:r.Dx()*2]
		for i := range row {
			row[i] = pixel
		}
	}
	atomic.AddUint32(f.word(8), 1)
}

func TestReadTakesOnlyWhatWasDrawnSince(t *testing.T) {
	const width, height = 40, 30
	f, err := mapFrame(filepath.Join(t.TempDir(), "frame"), width, height)
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	atomic.StoreUint32(f.word(4), width|height<<16)
	all := image.Rect(0, 0, width, height)
	top, low, inside := image.Rect(2, 1, 12, 4), image.Rect(20, 25, 40, 30), image.Rect(3, 1, 5, 3)

	var d Drawing
	read := func(name string, whole bool, want ...image.Rectangle) {
		t.Helper()
		if !f.Read(&d, whole) {
			t.Fatalf("%s: nothing read", name)
		}
		if !slices.Equal(d.Areas, want) {
			t.Errorf("%s: areas %v, want %v", name, d.Areas, want)
		}
		var pixels []byte
		for _, r := range want {
			for y := r.Min.Y; y < r.Max.Y; y++ {
				pixels = append(pixels, f.mem[headerSize+(y*width+r.Min.X)*2:][:r.Dx()*2]...)
			}
		}
		if !bytes.Equal(d.Pixels, pixels) {
			t.Errorf("%s: pixels differ from the shared picture", name)
		}
	}

	f.draw(top, 1)
	read("first", false, all)
	f.draw(top, 2)
	f.draw(low, 3)
	f.draw(inside, 4)
	read("two areas and one inside", false, top, low)
	read("nothing new", false)
	read("asked for whole", true, all)
	for range recent {
		f.draw(top, 5)
	}
	read("as many as are remembered", false, top)
	for range recent + 1 {
		f.draw(top, 6)
	}
	read("fell behind", false, all)
	f.draw(all, 7)
	read("redrawn", false, all)
	atomic.StoreUint32(f.word(4), height|width<<16)
	f.draw(image.Rect(0, 0, 4, 4), 8)
	if !f.Read(&d, false) ||
		!slices.Equal(d.Areas, []image.Rectangle{image.Rect(0, 0, height, width)}) {
		t.Errorf("turned: areas %v, want the whole picture", d.Areas)
	}
}

func TestReadLeavesAnUnfinishedDrawForLater(t *testing.T) {
	const width, height = 40, 30
	f, err := mapFrame(filepath.Join(t.TempDir(), "frame"), width, height)
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	atomic.StoreUint32(f.word(4), width|height<<16)
	var d Drawing
	if !f.Read(&d, true) {
		t.Fatal("nothing read")
	}
	r := image.Rect(1, 1, 5, 5)
	f.draw(r, 1)
	before := d.Seq
	atomic.AddUint32(f.word(8), 1)
	if f.Read(&d, false) || d.Seq != before {
		t.Errorf("read a picture mid-draw, seq %d -> %d", before, d.Seq)
	}
	atomic.AddUint32(f.word(8), ^uint32(0))
	if !f.Read(&d, false) || !slices.Equal(d.Areas, []image.Rectangle{r}) {
		t.Errorf("areas %v, want %v", d.Areas, r)
	}
}

func lvglRotate(x, y, width, height, rotation int) (int, int) {
	switch rotation {
	case 90:
		return y, width - x - 1
	case 180:
		return width - x - 1, height - y - 1
	case 270:
		return height - y - 1, x
	}
	return x, y
}

func TestTouchInvertsLVGLRotation(t *testing.T) {
	const width, height = 600, 1024
	f, err := mapFrame(filepath.Join(t.TempDir(), "frame"), width, height)
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	for _, rotation := range []int{0, 90, 180, 270} {
		atomic.StoreUint32(f.word(20), uint32(rotation))
		lw, lh := width, height
		if rotation == 90 || rotation == 270 {
			lw, lh = height, width
		}
		for _, p := range [][2]int{{0, 0}, {lw - 1, 0}, {0, lh - 1}, {lw - 1, lh - 1}, {123, 45}} {
			f.Touch(p[0], p[1], true)
			raw := atomic.LoadUint32(f.word(12))
			var b [4]byte
			binary.LittleEndian.PutUint32(b[:], raw)
			px, py := int(binary.LittleEndian.Uint16(b[0:])), int(binary.LittleEndian.Uint16(b[2:]))
			gx, gy := lvglRotate(px, py, width, height, rotation)
			if gx != p[0] || gy != p[1] {
				t.Errorf(
					"rotation %d: touch %v landed at panel (%d,%d), LVGL sees (%d,%d)",
					rotation,
					p,
					px,
					py,
					gx,
					gy,
				)
			}
		}
	}
	f.Touch(0, 0, false)
	if atomic.LoadUint32(f.word(16)) != 0 {
		t.Error("release left the panel touched")
	}
}
