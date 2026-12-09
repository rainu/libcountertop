package screen

import (
	"fmt"
	"log/slog"
	"sync"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/theme"
	"github.com/ygelfand/libcountertop/pkg/hook"
	"github.com/ygelfand/libcountertop/pkg/say"
	setting "github.com/ygelfand/libcountertop/pkg/settings"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

type Options struct {
	Settings  storage.Section[schema.Screen]
	DeviceID  uint32
	Backlight func(level int) error
	UISize    func() string
}

type Screen struct {
	Themed hook.Hook[theme.Theme]

	Restyled hook.Hook[schema.Screen]

	options Options
	table   *Table
	knobs   *setting.Controls[schema.Screen]
	level   *esphome.Sensor

	mu      sync.Mutex
	current theme.Theme

	profileMu          sync.Mutex
	blank              bool
	videoHolds         int
	brightnessRevision uint64
	lit                int
}

func New(options Options) *Screen {
	s := &Screen{options: options, lit: -1, current: theme.Default()}
	s.table = NewTable(options.UISize)
	s.knobs = &setting.Controls[schema.Screen]{
		Table:  s.table,
		Device: options.DeviceID,
		Read:   options.Settings.Read,
		Save:   s.save,
	}
	s.level = &esphome.Sensor{
		Base: esphome.Base{
			ObjectID: "screen_brightness",
			DeviceID: options.DeviceID,
			Name:     "Screen brightness",
			Icon:     "mdi:brightness-percent",
			Category: esphome.CategoryDiagnostic,
		},
		Unit:       "%",
		StateClass: esphome.StateClassMeasurement,
	}
	return s
}

func (s *Screen) Name() string { return "screen" }

func (s *Screen) Table() *Table { return s.table }

func (s *Screen) Settings() *setting.Controls[schema.Screen] { return s.knobs }

func (s *Screen) Entities() []esphome.Entity {
	return append(s.knobs.Entities(), s.level)
}

func (s *Screen) knob(name string) esphome.Entity { return s.knobs.Entity(name) }

func (s *Screen) Restore(c schema.Screen) {
	if c.Mode != schema.ModeAuto {
		s.applyBacklight(c.Backlight)
	}

	s.Use(c.Theme)
	s.knobs.PublishFrom(c)
}

func (s *Screen) Theme() theme.Theme {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

func (s *Screen) Use(name string) {
	at := s.options.Settings.Read()
	t, ok := theme.Resolve(style.Theme(at.Style, name), at.Custom)
	if !ok {
		slog.Warn("no such theme", "theme", name)
		return
	}

	s.mu.Lock()
	changed := s.current != t
	s.current = t
	s.mu.Unlock()

	at.Theme = t.Name
	s.knobs.PublishFrom(at)

	if changed {
		s.Themed.Emit(t)
	}
}

func (s *Screen) SetBacklight(level int) {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	s.brightnessRevision++
	settled := max(0, min(level, 100))
	if !s.blank && s.videoHolds == 0 && s.options.Settings.Read().Mode != schema.ModeAuto {
		settled = s.applyBacklight(settled)
	}

	if err := s.options.Settings.Update(
		func(c *schema.Screen) { c.Backlight = settled },
	); err != nil {
		slog.Error("saving a setting failed", "setting", "backlight", "err", err)
	}
	s.knobs.Publish()
}

func (s *Screen) Lit(percent int) {
	s.mu.Lock()
	same := s.lit == percent
	s.lit = percent
	s.mu.Unlock()

	if !same {
		s.level.Set(float32(percent))
	}
}

func (s *Screen) applyBacklight(level int) int {
	level = max(0, min(level, 100))

	if err := s.options.Backlight(level); err != nil {
		slog.Error("setting the backlight failed", "level", level, "err", err)
		return s.options.Settings.Read().Backlight
	}

	s.Lit(level)
	return level
}

func (s *Screen) saveProfile(row Setting, value string) (schema.Screen, error) {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	now := s.options.Settings.Read()
	if err := row.Write(&now, value); err != nil {
		return now, err
	}
	if err := s.options.Settings.Update(func(c *schema.Screen) { *c = now }); err != nil {
		return now, err
	}
	s.brightnessRevision++
	s.applyProfile(now)
	return now, nil
}
func (s *Screen) save(row Setting, value string) error {
	now, err := s.saveProfile(row, value)
	if err != nil {
		return err
	}
	// Hooks may change the foreground view and acquire/release a video lease.
	// Never invoke them while holding the profile lock.
	if now.Language != "" && now.Language != say.Chosen() {
		say.Use(now.Language)
	}
	s.Use(now.Theme)
	s.Restyled.Emit(now)
	return nil
}

func (s *Screen) Set(name, value string) error {
	row, err := s.table.Row(name)
	if err != nil {
		return err
	}
	if err := s.save(row, value); err != nil {
		return err
	}
	s.knobs.Publish()
	return nil
}

func (s *Screen) SetDrawer(edge schema.Edge) {
	if err := s.options.Settings.Update(func(c *schema.Screen) { c.Drawer = edge }); err != nil {
		slog.Error("saving a setting failed", "setting", "drawer", "err", err)
	}
	s.knobs.Publish()
}

func (s *Screen) SetDockHide(v schema.Delay) {
	if err := s.options.Settings.Update(func(c *schema.Screen) { c.DockHide = v }); err != nil {
		slog.Error("saving a setting failed", "setting", "drawer.hide", "err", err)
	}
	s.knobs.Publish()
}

func (s *Screen) SetMode(mode schema.ScreenMode) {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	s.brightnessRevision++
	if err := s.options.Settings.Update(func(c *schema.Screen) { c.Mode = mode }); err != nil {
		slog.Error("saving a setting failed", "setting", "auto", "err", err)
	}

	if !s.blank && s.videoHolds == 0 && mode == schema.ModeManual {
		s.applyBacklight(s.options.Settings.Read().Backlight)
	}
	s.knobs.Publish()
}

// effective returns a copy; runtime switching never rewrites either saved profile.
func (s *Screen) effective(c schema.Screen) schema.Screen {
	if s.videoHolds > 0 {
		c.Backlight, c.Mode = c.VideoBacklight, c.VideoMode
	}
	return c
}
func (s *Screen) applyProfile(c schema.Screen) {
	if s.blank {
		s.applyBacklight(0)
		return
	}
	c = s.effective(c)
	if c.Mode == schema.ModeManual {
		s.applyBacklight(c.Backlight)
	}
}

// FollowBrightness serializes an automatic sample with profile changes, so an
// in-flight sample cannot overwrite a just-restored manual profile.
func (s *Screen) FollowBrightness(f func(schema.Screen, uint64)) {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	if !s.blank {
		f(s.effective(s.options.Settings.Read()), s.brightnessRevision)
	}
}

// HoldVideo is a scoped, idempotent lease, safe across overlapping players.
func (s *Screen) HoldVideo() func() {
	s.profileMu.Lock()
	s.videoHolds++
	s.brightnessRevision++
	s.applyProfile(s.options.Settings.Read())
	s.profileMu.Unlock()
	return sync.OnceFunc(func() {
		s.profileMu.Lock()
		defer s.profileMu.Unlock()
		s.videoHolds--
		s.brightnessRevision++
		s.applyProfile(s.options.Settings.Read())
	})
}
func (s *Screen) VideoBrightness() schema.BrightnessProfile {
	c := s.options.Settings.Read()
	return schema.BrightnessProfile{Backlight: c.VideoBacklight, Mode: c.VideoMode}
}

// A direct player slider adjustment selects manual mode, unlike the settings
// slider, which can also tune the automatic profile's bias.
func (s *Screen) SetVideoBrightness(level int) error {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	if err := s.options.Settings.Update(func(c *schema.Screen) {
		c.VideoBacklight = max(0, min(100, level))
		c.VideoMode = schema.ModeManual
	}); err != nil {
		return err
	}
	s.brightnessRevision++
	s.applyProfile(s.options.Settings.Read())
	s.knobs.Publish()
	return nil
}
func (s *Screen) SetVideoMode(mode schema.ScreenMode) error {
	if mode != schema.ModeAuto && mode != schema.ModeManual {
		return fmt.Errorf("invalid brightness mode %q", mode)
	}
	value := "off"
	if mode == schema.ModeAuto {
		value = "on"
	}
	return s.Set("video.auto", value)
}

// SetPower temporarily blanks the panel without changing either saved profile.
// Profile switches and automatic samples remain suppressed until explicitly woken.
func (s *Screen) SetPower(on bool) {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	s.blank = !on
	s.brightnessRevision++
	s.applyProfile(s.options.Settings.Read())
}
