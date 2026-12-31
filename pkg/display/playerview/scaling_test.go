package playerview

import (
	"fmt"
	"strings"
	"testing"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/appearance"
	"github.com/ygelfand/libcountertop/pkg/display/geometry"
	"github.com/ygelfand/libcountertop/pkg/display/screen"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/videopage"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func scaledFind(l *gogui.Layout, leaf string) *gogui.Shape {
	if l.Shape != nil && (l.Shape.ID == leaf || strings.HasSuffix(l.Shape.ID, ":"+leaf)) {
		return l.Shape
	}
	for i := range l.Children {
		if s := scaledFind(&l.Children[i], leaf); s != nil {
			return s
		}
	}
	return nil
}

func TestVideoControlsAtEveryDisplaySize(t *testing.T) {
	before := gogui.CurrentTheme()
	defer gogui.SetTheme(before)
	defer say.Use("en")
	for _, lang := range []string{"en", "de"} {
		say.Use(lang)
		for _, size := range schema.ScreenSizes() {
			for _, dims := range [][2]int{{1280, 800}, {1024, 600}, {800, 480}, {600, 1024}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", lang, size, dims[0], dims[1]), func(t *testing.T) {
					look := appearance.Look("", "", size, schema.FontStyle, theme.Custom{})
					gogui.SetTheme(look)
					section := &screenSection{s: schema.DefaultScreen()}
					section.s.Size = size
					brightness := screen.New(
						screen.Options{
							Settings:  section,
							Backlight: func(int) error { return nil },
							UISize:    func() string { return size },
						},
					)
					stack := shell.New()
					mixer := &mediaMixer{
						levels: map[schema.Stream]int{
							schema.StreamMedia: 70,
							schema.StreamVoice: 43,
						},
						muted: map[schema.Stream]bool{},
					}
					pv := New(
						Dependencies{
							Shell:       stack,
							UI:          widgets.NewUI(section),
							MediaVolume: mixer,
							PictureSize: func() int { return 30 },
						},
					)
					p := videopage.New(videoControls{playing{now: nowplaying.Now{
						Playing: true,
						Title:   "A deliberately long test video heading that must not displace controls",
						Artist:  "A long subtitle",
						Length:  time.Minute,
						Can:     nowplaying.CanPause | nowplaying.CanStop | nowplaying.CanNext | nowplaying.CanPrevious,
					}}}, videopage.Dependencies{Shell: stack, Brightness: brightness})
					p.FloatWith(func(geometry.Rect) {})
					p.SetPicture(true)
					p.Reveal()
					w := gogui.SimpleWindow(
						"scaled-video",
						dims[0],
						dims[1],
						&struct{}{},
						func(*gogui.Window) {},
					)
					w.SetTheme(look)
					build := func(w *gogui.Window) gogui.View { return pv.Video(w, p) }
					root := w.TestRender(build)
					for _, id := range []string{"video-brightness", "video-brightness-mode", "video-volume", "video-volume-mute", "video-heading", "seek", "video-0", "video-1", "video-2", "video-3", "video-4", "video-5", "video-6"} {
						s := scaledFind(root, id)
						if s == nil {
							t.Fatalf("missing %s", id)
						}
						if s.Width <= 0 || s.Height <= 0 || s.X < -0.5 || s.Y < -0.5 ||
							s.X+s.Width > float32(dims[0])+0.5 ||
							s.Y+s.Height > float32(dims[1])+0.5 {
							t.Errorf(
								"%s outside viewport: (%g,%g) %gx%g",
								id,
								s.X,
								s.Y,
								s.Width,
								s.Height,
							)
						}
					}
					if t.Failed() {
						return
					}
					click := func(id string, at float32) {
						s := scaledFind(w.TestRender(build), id)
						x, y := s.X+s.Width/2, s.Y+s.Height*at
						w.EventFn(
							&gogui.Event{
								Type:        gogui.EventMouseDown,
								MouseButton: gogui.MouseLeft,
								MouseX:      x,
								MouseY:      y,
							},
						)
						w.EventFn(
							&gogui.Event{
								Type:        gogui.EventMouseUp,
								MouseButton: gogui.MouseLeft,
								MouseX:      x,
								MouseY:      y,
							},
						)
						w.TestRender(build)
					}
					click("video-brightness", 0.25)
					if brightness.VideoBrightness().Backlight <= 50 ||
						brightness.VideoBrightness().Mode != schema.ModeManual {
						t.Fatal("brightness inaccessible")
					}
					click("video-volume", 0.75)
					if mixer.Level(schema.StreamMedia) >= 50 {
						t.Fatal("volume inaccessible")
					}
					if mixer.Level(schema.StreamVoice) != 43 ||
						section.s.Backlight != schema.DefaultScreen().Backlight {
						t.Fatal("wrong profile changed")
					}
				})
			}
		}
	}
}

// A queue, live-edge row and bottom dock may exceed even a landscape viewport.
// The center must scroll, without moving or hiding either essential fader.
func TestCrowdedVideoBandDoesNotDisplaceFaders(t *testing.T) {
	before := gogui.CurrentTheme()
	defer gogui.SetTheme(before)
	for _, size := range schema.ScreenSizes() {
		for _, dims := range [][2]int{{1280, 800}, {800, 480}} {
			t.Run(fmt.Sprintf("%s/%dx%d", size, dims[0], dims[1]), func(t *testing.T) {
				look := appearance.Look("", "", size, schema.FontStyle, theme.Custom{})
				gogui.SetTheme(look)
				section := &screenSection{s: schema.DefaultScreen()}
				brightness := screen.New(
					screen.Options{
						Settings:  section,
						Backlight: func(int) error { return nil },
						UISize:    func() string { return size },
					},
				)
				stack := shell.New()
				mixer := &mediaMixer{
					levels: map[schema.Stream]int{schema.StreamMedia: 70},
					muted:  map[schema.Stream]bool{},
				}
				pv := New(
					Dependencies{
						Shell:       stack,
						UI:          widgets.NewUI(section),
						MediaVolume: mixer,
						Dock:        func() schema.Edge { return schema.EdgeBottom },
					},
				)
				now := nowplaying.Now{
					Title:      "Crowded player",
					Artist:     "Subtitle",
					Playing:    true,
					Length:     time.Minute,
					LiveWithin: time.Second,
					Edge:       time.Minute,
					Can:        nowplaying.CanPause | nowplaying.CanStop,
				}
				for range 20 {
					now.Queue = append(
						now.Queue,
						nowplaying.Track{Title: "Next video", Artist: "Creator"},
					)
				}
				p := videopage.New(
					videoControls{playing{now: now}},
					videopage.Dependencies{Shell: stack, Brightness: brightness},
				)
				p.SetPicture(true)
				p.Reveal()
				stack.ShowDock(time.Minute)
				w := gogui.SimpleWindow(
					"crowded-video",
					dims[0],
					dims[1],
					&struct{}{},
					func(*gogui.Window) {},
				)
				w.SetTheme(look)
				build := func(w *gogui.Window) gogui.View { return pv.Video(w, p) }
				root := w.TestRender(build)
				band := scaledFind(root, "video-band")
				if band.Y < -0.5 || band.Y+band.Height > float32(dims[1])-pv.railRoom()+0.5 {
					t.Fatalf("unbounded center: %+v", band)
				}
				for _, leaf := range []string{"video-brightness", "video-volume", "video-brightness-mode", "video-volume-mute"} {
					s := scaledFind(root, leaf)
					if s == nil || s.X < 0 || s.Y < 0 || s.X+s.Width > float32(dims[0])+0.5 ||
						s.Y+s.Height > float32(dims[1])-pv.railRoom()+0.5 {
						t.Fatalf("%s displaced: %+v", leaf, s)
					}
				}
				for _, leaf := range []string{"video-0", "video-1", "video-2", "video-3", "video-live", "seek"} {
					found := false
					for attempt := 0; attempt < 3; attempt++ {
						root = w.TestRender(build)
						target := scaledFind(root, leaf)
						band = scaledFind(root, "video-band")
						if target == nil {
							t.Fatalf("missing %s", leaf)
						}
						if target.Y >= band.Y && target.Y+target.Height <= band.Y+band.Height+0.5 {
							found = true
							break
						}
						id := widgets.ScrollID(w, "video:video-controls:video-band")
						w.ScrollVerticalTo(
							id,
							w.ScrollVerticalOffset(
								id,
							)+band.Y+band.Height/2-target.Y-target.Height/2,
						)
					}
					if !found {
						t.Fatalf("%s unreachable in crowded center", leaf)
					}
				}
			})
		}
	}
}
