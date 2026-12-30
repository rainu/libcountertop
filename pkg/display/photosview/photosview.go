package photosview

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/photos"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/apps"
	"github.com/ygelfand/libcountertop/pkg/display/gpu"
	"github.com/ygelfand/libcountertop/pkg/display/interaction"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/photoframe"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

const (
	forever = 100 * 365 * 24 * time.Hour
	tick    = time.Second
)

type Options struct {
	Palette       func() theme.Theme
	Shell         *shell.Shell
	Photos        photoframe.Source
	Settings      storage.Section[schema.Photos]
	Page          func() shell.View
	GPU           *gpu.Renderer
	Display       photoframe.Display
	PlayVideo     func(photos.Picture) error
	AutoplayVideo func(photos.Picture) (VideoSession, error)
}

// A nonzero-sized identity is required: pointers to empty structs may alias.
type App struct{ _ byte }

func (*App) Covers() bool { return true }

func (*App) Timeout() time.Duration { return forever }

type View struct {
	o            Options
	app          *App
	frame        *photoframe.Frame
	stage        *photoframe.Stage
	presses      *interaction.Presses
	ticking      atomic.Bool
	stepMu       sync.Mutex
	starting     bool
	videoMu      sync.Mutex
	video        VideoSession
	handledVideo int
	advanceVideo bool
	videoFailed  time.Time
}

func New(o Options) *View {
	v := &View{
		o:            o,
		app:          &App{},
		frame:        photoframe.New("app", o.Photos),
		presses:      interaction.New(),
		handledVideo: -1,
	}
	v.frame.Changed.Listen(func(int) { o.Shell.Redraw(); v.run() })
	o.Shell.Changed.Listen(func(shell.Change) { v.run() })
	v.stage = photoframe.NewStage(v.frame, photoframe.StageOptions{
		GPU:     o.GPU,
		Display: o.Display,
		Visible: func() bool { return o.Shell.Visible(v.app) },
	})
	return v
}

func (v *View) App() apps.App {
	return apps.App{
		ID:   schema.AppPhotos,
		Name: func() string { return say.T("photos.app") },
		Icon: "mdi:image-multiple",
		Open: func() {
			v.o.Shell.Push(v.app)
			v.frame.Next(time.Now())
			v.run()
		},
	}
}

func (v *View) Screen(s shell.View) *navigation.Screen {
	if s != v.app {
		return nil
	}
	return &navigation.Screen{View: s, Clear: true, Fixed: true, Build: v.build}
}

func (v *View) run() {
	if v.ticking.Swap(true) {
		return
	}
	time.AfterFunc(tick, func() {
		v.ticking.Store(false)
		if !v.step(time.Now()) {
			return
		}
		v.run()
	})
}

func (v *View) build(w *gogui.Window) gogui.View {
	vw, vh := w.WindowSize()
	whole := ui.Rect{W: vw, H: vh}
	content := []gogui.View{}
	cfg := v.o.Settings.Read()
	look := photoframe.Look{
		Back:   theme.Color{},
		Fit:    cfg.AppFit,
		Change: cfg.AppChange,
		Span:   cfg.AppEvery.After(),
	}
	back := gogui.ColorTransparent
	if !v.stage.Keep(whole, look) {
		back = gogui.RGB(0, 0, 0)
	}
	if _, ok := v.frame.Current(); !ok {
		content = append(content, widgets.Placed(whole, gogui.Column(gogui.ContainerCfg{
			Sizing:  gogui.FillFill,
			HAlign:  gogui.HAlignCenter,
			VAlign:  gogui.VAlignMiddle,
			Content: []gogui.View{gogui.Label(say.T("photos.status.empty"), widgets.Secondary())},
		})))
	}
	if cfg.AppDetails {
		if line, ok := v.frame.Details(w, whole, v.o.Palette().On(true), cfg.AppChange); ok {
			content = append(content, line)
		}
	}
	content = append(content, photoframe.Taps(whole, func(forward bool) {
		if forward {
			v.frame.Next(time.Now())
			return
		}
		v.frame.Previous(time.Now())
	})...)
	if pic, ok := v.frame.Showing(); ok && pic.URL != "" {
		label := say.T("photos.feed.play")
		if v.o.PlayVideo == nil && v.o.AutoplayVideo == nil {
			label = say.T("photos.feed.no_player")
		}
		content = append(
			content,
			widgets.Placed(ui.Rect{X: vw / 4, Y: vh / 3, W: vw / 2, H: vh / 3},
				v.presses.Pressable(gogui.Column, gogui.ContainerCfg{
					ID:      "photos-feed-play",
					Sizing:  gogui.FillFill,
					HAlign:  gogui.HAlignCenter,
					VAlign:  gogui.VAlignMiddle,
					Content: []gogui.View{gogui.Label(label, widgets.Secondary())},
				}, func(e gogui.EventCtx) {
					if v.o.AutoplayVideo != nil {
						shot, _ := v.frame.Current()
						v.startVideo(pic, shot.Version, time.Now(), true)
					} else if v.o.PlayVideo != nil {
						_ = v.o.PlayVideo(pic)
					}
					e.Consume()
				})),
		)
	}
	level := v.o.Shell.Controls()
	if _, ok := v.frame.Current(); !ok {
		level = 1
	}
	content = append(
		content,
		widgets.LeaveCorner(
			v.presses.Pressable,
			"photos-close",
			widgets.CornerFloating,
			level,
			func() { v.o.Shell.Remove(v.app) },
		),
	)
	if v.o.Page != nil {
		content = append(
			content,
			widgets.SettingsCorner(
				v.presses.Pressable,
				"photos-settings",
				vw,
				widgets.CornerFloating,
				level,
				func() { v.o.Shell.OpenSettings(v.o.Page()) },
			),
		)
	}
	return gogui.Column(gogui.ContainerCfg{
		ID:      "photos-app",
		Sizing:  gogui.FillFill,
		Padding: gogui.NoPadding,
		Color:   back,
		Content: content,
	})
}
