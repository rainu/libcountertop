package playerview

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	backend "github.com/ygelfand/libcountertop/pkg/display/gogui"
	"github.com/ygelfand/libcountertop/pkg/display/screen"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/display/videopage"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type screenSection struct{ s schema.Screen }

func (c *screenSection) Read() schema.Screen { return c.s }

func (c *screenSection) Update(change func(*schema.Screen)) error {
	change(&c.s)
	return nil
}

type quiet struct{}

func (quiet) Play()     {}
func (quiet) Pause()    {}
func (quiet) Stop()     {}
func (quiet) Next()     {}
func (quiet) Previous() {}

type playing struct{ now nowplaying.Now }

func (p playing) Now() nowplaying.Now            { return p.now }
func (playing) Named() string                    { return "AirPlay" }
func (playing) From() nowplaying.Kind            { return nowplaying.FromCast }
func (playing) Transport() nowplaying.Controller { return quiet{} }
func (playing) Open()                            {}

type drawn struct{ frames int }

func (*drawn) Program(int, string, string) error                          { return nil }
func (*drawn) Texture(uint32, int, int, int, int, int, int, []byte) error { return nil }
func (d *drawn) Frame(int, [4]float32, []float32, []uint32) (uint32, uint32, error) {
	d.frames++
	return 0, 0, nil
}

func cover(t *testing.T, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestTheBackdropIsTheCoverDimmed(t *testing.T) {
	img := ui.Picture(cover(t, color.NRGBA{R: 255, G: 255, B: 255, A: 255}), 9001)
	if img == nil {
		t.Fatal("the test cover did not decode")
	}
	src := Backdrop(img)
	if src == "" || !gogui.HasImage(src[len("mem:"):]) {
		t.Fatalf("backdrop %q was not registered", src)
	}
	small := shrink(img, 64, 64)
	for range blurPasses {
		small = blur(small, backdropW, backdropH, 1, 0)
		small = blur(small, backdropW, backdropH, 0, 1)
	}
	for i, v := range small {
		if v < 254.9 || v > 255.1 {
			t.Fatalf("channel %d of a white cover blurred to %v", i, v)
		}
	}
}

func TestThePlayerDrawsBothWays(t *testing.T) {
	now := nowplaying.Now{
		Playing: true,
		Title:   "Night Shift",
		Artist:  "Lucy Dacus",
		Album:   "Historian",
		Art:     cover(t, color.NRGBA{R: 160, G: 30, B: 30, A: 255}),
		ArtID:   9002,
		Elapsed: 3 * time.Second,
		Length:  6*time.Minute + 31*time.Second,
		Can:     nowplaying.CanPause | nowplaying.CanNext | nowplaying.CanPrevious | nowplaying.CanStop,
		Queue: []nowplaying.Track{
			{Title: "Souvenir", Artist: "Lucy Dacus", Length: 3*time.Minute + 32*time.Second},
			{
				Title:  "A very long track title that has to be cut short to fit its row",
				Artist: "Someone",
				Art:    cover(t, color.NRGBA{R: 20, G: 90, B: 160, A: 255}),
				ArtID:  9003,
			},
		},
	}
	for _, size := range []struct{ w, h int }{{1280, 800}, {800, 1280}} {
		presentation := widgets.NewUI(&screenSection{s: schema.DefaultScreen()})
		presentation.Reset()
		p := New(Dependencies{
			Player: playing{now: now},
			Shell:  shell.New(),
			UI:     presentation,
		})
		w := gogui.SimpleWindow("player", size.w, size.h, &struct{}{}, func(w *gogui.Window) {
			w.SetView(p.Body)
		})
		sink := &drawn{}
		r, err := backend.New(sink, w)
		if err != nil {
			t.Fatal(err)
		}
		w.Config.OnInit(w)
		if _, err := r.Render(w); err != nil {
			t.Fatalf("%dx%d: %v", size.w, size.h, err)
		}
		if sink.frames == 0 {
			t.Errorf("%dx%d drew nothing", size.w, size.h)
		}
	}
}

type videoControls struct{ playing }

func (videoControls) Label() string         { return "Test video" }
func (videoControls) Seek(time.Duration)    {}
func (videoControls) CanSeek() bool         { return true }
func (videoControls) Kind() nowplaying.Kind { return nowplaying.FromCast }
func (videoControls) Play()                 {}
func (videoControls) Pause()                {}
func (videoControls) Stop()                 {}
func (videoControls) Next()                 {}
func (videoControls) Previous()             {}

type mediaMixer struct {
	levels map[schema.Stream]int
	muted  map[schema.Stream]bool
}

func (m *mediaMixer) Level(s schema.Stream) int     { return m.levels[s] }
func (m *mediaMixer) Set(s schema.Stream, n int)    { m.levels[s] = n }
func (m *mediaMixer) Muted(s schema.Stream) bool    { return m.muted[s] }
func (m *mediaMixer) Mute(s schema.Stream, on bool) { m.muted[s] = on }

func TestVideoBrightnessControlsRenderBothOrientationsAndModes(t *testing.T) {
	for _, lang := range []string{"en", "de"} {
		say.Use(lang)
		for _, size := range []struct{ w, h int }{{1280, 800}, {800, 1280}, {1024, 600}, {600, 1024}} {
			for _, mode := range []schema.ScreenMode{schema.ModeAuto, schema.ModeManual} {
				c := &screenSection{s: schema.DefaultScreen()}
				c.s.VideoMode = mode
				brightness := screen.New(
					screen.Options{
						Settings:  c,
						Backlight: func(int) error { return nil },
						UISize:    func() string { return schema.UISizeMedium },
					},
				)
				presentation := widgets.NewUI(c)
				presentation.Reset()
				stack := shell.New()
				mixer := &mediaMixer{
					levels: map[schema.Stream]int{schema.StreamMedia: 70, schema.StreamVoice: 43},
					muted:  map[schema.Stream]bool{},
				}
				p := New(Dependencies{Shell: stack, UI: presentation, MediaVolume: mixer})
				video := videopage.New(
					videoControls{
						playing{
							now: nowplaying.Now{
								Title:   "Test video",
								Playing: true,
								Length:  time.Minute,
								Can:     nowplaying.CanPause | nowplaying.CanStop,
							},
						},
					},
					videopage.Dependencies{Shell: stack, Brightness: brightness},
				)
				video.SetPicture(true)
				video.Reveal()
				w := gogui.SimpleWindow(
					"video",
					size.w,
					size.h,
					&struct{}{},
					func(w *gogui.Window) {
						w.SetView(func(w *gogui.Window) gogui.View { return p.Video(w, video) })
					},
				)
				sink := &drawn{}
				renderer, err := backend.New(sink, w)
				if err != nil {
					t.Fatal(err)
				}
				w.Config.OnInit(w)
				if _, err := renderer.Render(w); err != nil {
					t.Fatalf("%s %dx%d %s: %v", lang, size.w, size.h, mode, err)
				}
				if sink.frames == 0 {
					t.Fatal("video drew nothing")
				}
				// Geometry coordinates alone also pass for RotatedBox, but the
				// device backend does not rotate rectangle slider parts. Assert
				// the emitted tracks themselves are tall, thin side rectangles.
				tracks := 0
				railHeight := videoFaderHeight(size.h)
				for _, cmd := range w.Renderers() {
					side := cmd.X < videoRailWidth() || cmd.X > float32(size.w)-videoRailWidth()
					if side && cmd.W > 0 && cmd.W < reach() && cmd.H > railHeight*0.7 {
						tracks++
					}
				}
				if tracks < 2 {
					t.Fatalf("want two native vertical track rectangles, got %d", tracks)
				}
				id := "video:video-controls:video-brightness-rail:video-brightness-controls:video-brightness"
				x0, y0, ok := w.LocalToWindow(id, reach()/2, railHeight*0.8)
				x1, y1, endOK := w.LocalToWindow(id, reach()/2, railHeight*0.2)
				if !ok || !endOK || x0 != x1 || y1 >= y0 {
					t.Fatalf("brightness must rise vertically: (%v,%v) -> (%v,%v), found=%v/%v",
						x0, y0, x1, y1, ok, endOK)
				}
				if x0 >= float32(size.w)/2 || x0 <= 0 ||
					y1 < 0 || y0 > float32(size.h) {
					t.Fatalf("brightness outside left side: (%v,%v) -> (%v,%v)", x0, y0, x1, y1)
				}
				for _, at := range []float32{0.25, 0.75} {
					length := videoFaderHeight(size.h)
					x, y, found := w.LocalToWindow(id, reach()/2, length*(1-at))
					if !found {
						t.Fatal("slider disappeared")
					}
					w.EventFn(&gogui.Event{
						Type: gogui.EventMouseDown, MouseButton: gogui.MouseLeft,
						MouseX: x, MouseY: y,
					})
					w.EventFn(&gogui.Event{
						Type: gogui.EventMouseUp, MouseButton: gogui.MouseLeft,
						MouseX: x, MouseY: y,
					})
					got := brightness.VideoBrightness()
					if (at < 0.5 && got.Backlight >= 50) ||
						(at > 0.5 && got.Backlight <= 50) || got.Mode != schema.ModeManual {
						t.Fatalf("vertical selection %v: %+v", at, got)
					}
					if c.s.Backlight != schema.DefaultScreen().Backlight {
						t.Fatal("video slider changed non-video brightness")
					}
					if _, err := renderer.Render(w); err != nil {
						t.Fatal(err)
					}
				}

				volumeID := "video:video-controls:video-volume-rail:video-volume-controls:video-volume"
				click := func(id string, at float32, slider bool) {
					t.Helper()
					x, y, found := w.LocalToWindow(id, reach()/2, reach()/2)
					if slider {
						length := videoFaderHeight(size.h)
						x, y, found = w.LocalToWindow(id, reach()/2, length*(1-at))
					}
					if !found {
						t.Fatalf("missing control %s", id)
					}
					w.EventFn(&gogui.Event{
						Type: gogui.EventMouseDown, MouseButton: gogui.MouseLeft,
						MouseX: x, MouseY: y,
					})
					w.EventFn(&gogui.Event{
						Type: gogui.EventMouseUp, MouseButton: gogui.MouseLeft,
						MouseX: x, MouseY: y,
					})
					if !slider {
						time.Sleep(90 * time.Millisecond)
						w.FrameFn()
					}
					if _, err := renderer.Render(w); err != nil {
						t.Fatal(err)
					}
				}
				vx0, vy0, found := w.LocalToWindow(volumeID, reach()/2, railHeight*0.8)
				vx1, vy1, foundEnd := w.LocalToWindow(volumeID, reach()/2, railHeight*0.2)
				if !found || !foundEnd || vx0 != vx1 || vy1 >= vy0 || vx0 <= float32(size.w)/2 {
					t.Fatalf("media rail not vertical on right: %v,%v -> %v,%v", vx0, vy0, vx1, vy1)
				}
				muteID := "video:video-controls:video-volume-rail:video-volume-controls:video-volume-mute"
				// Both faders share the bottom band with the title/seek controls;
				// their icon buttons sit below the tracks, not above the picture.
				modeID := "video:video-controls:video-brightness-rail:video-brightness-controls:" +
					"video-brightness-mode"
				_, brightnessTop, _ := w.LocalToWindow(id, 0, 0)
				_, volumeTop, _ := w.LocalToWindow(volumeID, 0, 0)
				_, muteY, muteOK := w.LocalToWindow(muteID, 0, 0)
				_, modeY, modeOK := w.LocalToWindow(modeID, 0, 0)
				bandX, bandY, bandOK := w.LocalToWindow("video:video-controls:video-band", 0, 0)
				_, headingY, headingOK := w.LocalToWindow(
					"video:video-controls:video-band:video-heading", 0, 0)
				if !muteOK || !modeOK || !bandOK || !headingOK || muteY <= vy0 || modeY <= y0 ||
					muteY != modeY || brightnessTop != volumeTop ||
					railHeight < min(float32(size.h)*0.25, reach()*4.5) ||
					y1 < float32(size.h)*0.5 || vy1 < float32(size.h)*0.5 ||
					brightnessTop < headingY-reach() || brightnessTop > headingY+reach() ||
					bandX <= x0 || bandX >= vx0 || bandY < float32(size.h)*0.3 {
					t.Fatalf(
						"band: volume=%v icon=%v brightness=%v icon=%v band=(%v,%v) top=%v heading=%v found=%v",
						vy0,
						muteY,
						y0,
						modeY,
						bandX,
						bandY,
						brightnessTop,
						headingY,
						headingOK,
					)
				}
				click(muteID, 0, false)
				if !mixer.Muted(schema.StreamMedia) || mixer.Level(schema.StreamMedia) != 70 {
					t.Fatal("mute lost media level")
				}
				click(muteID, 0, false)
				if mixer.Muted(schema.StreamMedia) {
					t.Fatal("unmute failed")
				}
				for _, at := range []float32{0.25, 0.75} {
					mixer.Mute(schema.StreamMedia, true)
					click(volumeID, at, true)
					level := mixer.Level(schema.StreamMedia)
					if mixer.Muted(schema.StreamMedia) || (at < 0.5 && level >= 50) ||
						(at > 0.5 && level <= 50) {
						t.Fatalf(
							"media slider %v: level=%d muted=%v",
							at,
							level,
							mixer.Muted(schema.StreamMedia),
						)
					}
				}
				if mixer.Level(schema.StreamVoice) != 43 || mixer.Muted(schema.StreamVoice) {
					t.Fatal("media rail changed voice")
				}
				// Exercise actual finger events with a frame between moves,
				// not only the mouse-click compatibility path.
				finger := func(kind gogui.EventType, x, y float32) {
					w.EventFn(&gogui.Event{Type: kind, NumTouches: 1,
						Touches: [8]gogui.TouchPoint{{
							Identifier: 42, PosX: x, PosY: y,
							ToolType: gogui.TouchToolFinger, Changed: true,
						}},
					})
					w.FrameFn()
					if _, err := renderer.Render(w); err != nil {
						t.Fatal(err)
					}
				}
				drag := func(id string) {
					t.Helper()
					length := videoFaderHeight(size.h)
					x, y, ok := w.LocalToWindow(id, reach()/2, length*0.8)
					if !ok {
						t.Fatal("missing native touch fader")
					}
					finger(gogui.EventTouchesBegan, x, y)
					for i := 1; i <= 8; i++ {
						finger(gogui.EventTouchesMoved, x, y-length*0.6*float32(i)/8)
					}
					finger(gogui.EventTouchesEnded, x, y-length*0.6)
				}
				drag(volumeID)
				if mixer.Level(schema.StreamMedia) < 60 {
					t.Fatal("finger pan did not raise media level")
				}
				drag(id)
				if brightness.VideoBrightness().Backlight < 60 {
					t.Fatal("finger pan did not raise brightness")
				}
				click(modeID, 0, false)
				if brightness.VideoBrightness().Mode != schema.ModeAuto {
					t.Fatal("sun did not enable auto")
				}
				click(modeID, 0, false)
				if brightness.VideoBrightness().Mode != schema.ModeManual {
					t.Fatal("sun did not disable auto")
				}
				video.Conceal()
				w.InvalidateLayout()
				if _, err := renderer.Render(w); err != nil {
					t.Fatal(err)
				}
				if _, _, visible := w.LocalToWindow(id, 0, 0); visible {
					t.Fatal("brightness rail remained after concealing controls")
				}
				if _, _, visible := w.LocalToWindow(volumeID, 0, 0); visible {
					t.Fatal("media rail remained visible")
				}
				stack.Close()
				p.Close()
			}
		}
	}
	say.Use("en")
}
