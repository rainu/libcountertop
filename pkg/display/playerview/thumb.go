package playerview

import (
	"fmt"
	"image"
	"log/slog"
	"math"

	gogui "github.com/go-gui-org/go-gui/gui"
	xdraw "golang.org/x/image/draw"

	"github.com/ygelfand/libcountertop/pkg/media/picture"
)

func thumbnail(raw []byte, id uint64, w, h float32, square bool) (string, image.Point, bool) {
	box := image.Pt(int(math.Ceil(float64(w))), int(math.Ceil(float64(h))))
	if len(raw) == 0 || box.X <= 0 || box.Y <= 0 {
		return "", image.Point{}, false
	}
	key := fmt.Sprintf("thumb/%x/%dx%d/%t", id, box.X, box.Y, square)
	src := "mem:" + key
	if have, ok := gogui.LookupImage(src); ok {
		return src, image.Pt(have.W, have.H), true
	}
	img, err := picture.Decode(raw, box, picture.Smooth)
	if err != nil {
		slog.Debug("a queued cover would not decode", "bytes", len(raw), "err", err)
		return "", image.Point{}, false
	}
	crop := img.Bounds()
	if crop.Empty() {
		return "", image.Point{}, false
	}
	if square {
		edge := min(crop.Dx(), crop.Dy())
		crop = image.Rect(0, 0, edge, edge).
			Add(crop.Min).
			Add(image.Pt((crop.Dx()-edge)/2, (crop.Dy()-edge)/2))
	}
	scale := min(
		float64(box.X)/float64(crop.Dx()),
		float64(box.Y)/float64(crop.Dy()),
		1,
	)
	size := image.Pt(
		max(int(float64(crop.Dx())*scale), 1),
		max(int(float64(crop.Dy())*scale), 1),
	)
	out := image.NewNRGBA(image.Rectangle{Max: size})
	xdraw.ApproxBiLinear.Scale(out, out.Rect, img, crop, xdraw.Src, nil)
	return gogui.UseImage(key, size.X, size.Y, out.Pix), size, true
}
