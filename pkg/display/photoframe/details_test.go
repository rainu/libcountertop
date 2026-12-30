package photoframe

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/media/photos"
)

func TestDetailsShowWhatThePhotoHas(t *testing.T) {
	may := time.Date(2020, time.May, 31, 23, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		pic  photos.Picture
		want []string
	}{
		{"place and date", photos.Picture{Place: "Lisbon, Portugal", Taken: may}, []string{"Lisbon, Portugal", "May 2020"}},
		{"date alone", photos.Picture{Taken: may}, []string{"May 2020"}},
		{"place alone", photos.Picture{Place: "Lisbon"}, []string{"Lisbon"}},
		{"neither", photos.Picture{}, nil},
	} {
		if got := details(c.pic); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDetailsStayUntilTheNextPhotoIsDrawn(t *testing.T) {
	f := New("test", nil)
	first, second := photos.Picture{
		ID:    "1",
		Place: "Lisbon",
	}, photos.Picture{
		ID:    "2",
		Place: "Paris",
	}
	f.history = []photos.Picture{first, second}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	redrawn := 0
	f.Changed.Listen(func(int) { redrawn++ })

	f.put(img, 0, time.Now())
	f.land(f.version)
	f.land(f.version)
	if f.staged.Place != "Lisbon" || redrawn != 1 {
		t.Fatalf("on stage %q after %d redraws, want Lisbon after 1", f.staged.Place, redrawn)
	}
	old := f.version
	f.put(img, 1, time.Now())
	f.land(old)
	if f.staged.Place != "Lisbon" {
		t.Errorf("the text went to %q before the photo did", f.staged.Place)
	}
	f.land(f.version)
	if f.staged.Place != "Paris" {
		t.Errorf("with the second photo drawn the text is %q", f.staged.Place)
	}
	f.Drop()
	f.land(f.version)
	if f.staged.Place != "" {
		t.Errorf("with no photo the text is %q", f.staged.Place)
	}
}

func TestDetailsTakeTheClearestCorner(t *testing.T) {
	area := ui.Rect{W: 1000, H: 600}
	bottomLeft := ui.Rect{Y: 400, W: 500, H: 200}
	bottom := ui.Rect{Y: 400, W: 1000, H: 200}
	for _, c := range []struct {
		name  string
		avoid []ui.Rect
		want  ui.Rect
		right bool
	}{
		{"nothing in the way", nil, ui.Rect{X: 20, Y: 540, W: 200, H: 40}, false},
		{"clock bottom left", []ui.Rect{bottomLeft}, ui.Rect{X: 780, Y: 540, W: 200, H: 40}, true},
		{"clock along the bottom", []ui.Rect{bottom}, ui.Rect{X: 20, Y: 20, W: 200, H: 40}, false},
		{
			"clock along the bottom, weather top left",
			[]ui.Rect{bottom, {W: 400, H: 200}},
			ui.Rect{X: 780, Y: 20, W: 200, H: 40},
			true,
		},
		{
			"clock along the bottom, microphone muted",
			[]ui.Rect{bottom, {W: 70, H: 70}},
			ui.Rect{X: 780, Y: 20, W: 200, H: 40},
			true,
		},
		{"a clock over everything", []ui.Rect{area}, ui.Rect{X: 20, Y: 540, W: 200, H: 40}, false},
	} {
		if at, right := corner(area, 200, 40, 20, c.avoid); at != c.want || right != c.right {
			t.Errorf("%s: %+v right=%v, want %+v right=%v", c.name, at, right, c.want, c.right)
		}
	}
	half := ui.Rect{X: 500, W: 500, H: 600}
	if at, _ := corner(half, 200, 40, 20, []ui.Rect{bottomLeft}); at.X != 520 || at.Y != 540 {
		t.Errorf("in the right half it sits at %+v", at)
	}
}
