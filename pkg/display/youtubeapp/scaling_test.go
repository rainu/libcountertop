package youtubeapp

import (
	"fmt"
	"strings"
	"testing"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/appearance"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type layoutScreen struct{ s schema.Screen }

func (s *layoutScreen) Read() schema.Screen                 { return s.s }
func (s *layoutScreen) Update(f func(*schema.Screen)) error { f(&s.s); return nil }

func tabShape(l *gogui.Layout, id string) *gogui.Shape {
	if l.Shape != nil && (l.Shape.ID == id || strings.HasSuffix(l.Shape.ID, ":"+id)) {
		return l.Shape
	}
	for i := range l.Children {
		if s := tabShape(&l.Children[i], id); s != nil {
			return s
		}
	}
	return nil
}

func TestYouTubeNavigationAtEveryDisplaySize(t *testing.T) {
	before := gogui.CurrentTheme()
	defer gogui.SetTheme(before)
	defer say.Use("en")
	for _, lang := range []string{"en", "de"} {
		say.Use(lang)
		for _, size := range schema.ScreenSizes() {
			for _, dims := range [][2]int{{1280, 800}, {1024, 600}, {800, 1280}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", lang, size, dims[0], dims[1]), func(t *testing.T) {
					look := appearance.Look("", "", size, schema.FontStyle, theme.Custom{})
					gogui.SetTheme(look)
					section := &identitySection{
						value: schema.YouTubeAccounts{
							Chosen:   "test",
							Accounts: []schema.YouTubeAccount{{ID: "test", Name: "Test account"}},
						},
					}
					opts := Options{
						UI:       widgets.NewUI(&layoutScreen{s: schema.DefaultScreen()}),
						Shell:    shell.New(),
						Accounts: section,
					}
					a := &App{o: opts, accounts: newAccounts(opts), tab: homeTab}
					w := gogui.SimpleWindow(
						"youtube-layout",
						dims[0],
						dims[1],
						&struct{}{},
						func(*gogui.Window) {},
					)
					w.SetTheme(look)
					wide := dims[0] >= dims[1]
					build := func(*gogui.Window) gogui.View {
						// Match the app's fixed viewport and independent content pane without network feeds.
						body := gogui.Column(
							gogui.ContainerCfg{
								ID:         "test-content",
								Sizing:     gogui.FillFill,
								Scrollable: true,
								Content: []gogui.View{
									gogui.Label("Content", gogui.CurrentTheme().TextStyleDef),
								},
							},
						)
						cfg := gogui.ContainerCfg{
							Width:   float32(dims[0]),
							Height:  float32(dims[1]),
							Sizing:  gogui.FixedFixed,
							Padding: gogui.NoPadding,
							Spacing: gogui.NoSpacing,
						}
						if wide {
							cfg.Content = []gogui.View{a.tabs(true), body}
							return gogui.Row(cfg)
						}
						cfg.Content = []gogui.View{body, a.tabs(false)}
						return gogui.Column(cfg)
					}
					root := w.TestRender(build)
					for _, id := range []string{"search", "home", "shorts", "subscriptions", "history", "later", "accounts"} {
						leaf := "youtube-tab-" + id
						beforeTab := a.tab
						found := false
						for attempt := 0; attempt < 3; attempt++ {
							root = w.TestRender(build)
							s := tabShape(root, leaf)
							if s == nil {
								t.Fatalf("missing %s", leaf)
							}
							if s.X >= 0 && s.Y >= 0 && s.X+s.Width <= float32(dims[0])+0.5 &&
								s.Y+s.Height <= float32(dims[1])+0.5 {
								found = true
								break
							}
							rail := widgets.ScrollID(w, "youtube-tabs")
							if wide {
								w.ScrollVerticalTo(
									rail,
									w.ScrollVerticalOffset(rail)+float32(dims[1])/2-s.Y-s.Height/2,
								)
							} else {
								w.ScrollHorizontalTo(
									rail,
									w.ScrollHorizontalOffset(rail)+float32(dims[0])/2-s.X-s.Width/2,
								)
							}
						}
						if !found {
							t.Fatalf("%s unreachable", leaf)
						}
						if a.tab != beforeTab {
							t.Fatal("scroll selected an entry")
						}
						s := tabShape(root, leaf)
						x, y := s.X+s.Width/2, s.Y+s.Height/2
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
						time.Sleep(90 * time.Millisecond)
						w.FrameFn()
						want := map[string]tab{"search": searchTab, "home": homeTab, "shorts": shortsTab, "subscriptions": subscriptionsTab, "history": historyTab, "later": laterTab, "accounts": accountsTab}[id]
						if a.tab != want {
							t.Fatalf("%s did not select its page", leaf)
						}
					}
					if w.ScrollVerticalOffset(widgets.ScrollID(w, "test-content")) != 0 {
						t.Fatal("navigation scrolled content")
					}
				})
			}
		}
	}
}
