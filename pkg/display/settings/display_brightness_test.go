package settings

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/display/screen"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/say"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type brightnessMemory[T any] struct{ value T }

func (m *brightnessMemory[T]) Read() T                 { return m.value }
func (m *brightnessMemory[T]) Update(f func(*T)) error { f(&m.value); return nil }

func TestDeviceDisplaySettingsEditBothProfiles(t *testing.T) {
	for _, lang := range []string{"en", "de"} {
		say.Use(lang)
		state := &brightnessMemory[schema.Screen]{value: schema.DefaultScreen()}
		state.value.Backlight = 31
		control := screen.New(screen.Options{
			Settings:  state,
			Backlight: func(int) error { return nil },
			UISize:    func() string { return schema.UISizeLarge },
		})
		stack := shell.New()
		pages := NewBasicPages(BasicDependencies{
			Screen: control, Shell: stack, UISize: func() string { return schema.UISizeLarge },
			Preferences: Preferences{
				Screen: state,
				Clock:  &brightnessMemory[schema.Clock]{},
				Idle:   &brightnessMemory[schema.Idle]{},
				Visual: &brightnessMemory[schema.Visual]{},
				Poster: &brightnessMemory[schema.Poster]{},
			},
		})
		page := pages.Display()
		change := func(name string, level int) {
			t.Helper()
			rows, acts := page.Build()
			for i, row := range rows {
				if row.Label == say.T(name) {
					acts[i](level)
					return
				}
			}
			t.Fatalf("%s: device settings missing %s", lang, name)
		}
		change("screen.setting.video.backlight", 83)
		c := state.Read()
		if c.VideoBacklight != 83 || c.VideoMode != schema.ModeAuto || c.Backlight != 31 {
			t.Fatal(c)
		}
		change("screen.setting.video.auto", 0)
		if c := state.Read(); c.VideoMode != schema.ModeManual || c.Mode != schema.ModeAuto {
			t.Fatal(c)
		}
		if err := control.SetVideoBrightness(56); err != nil {
			t.Fatal(err)
		}
		rows, _ := page.Build()
		for _, row := range rows {
			if row.Label == say.T("screen.setting.video.backlight") && row.Level != 56 {
				t.Fatal("player value not reflected")
			}
			if row.Label == say.T("screen.setting.video.auto") && row.On {
				t.Fatal("player mode not reflected")
			}
		}
		change("screen.setting.backlight", 24)
		change("screen.setting.auto", 0)
		if c := state.Read(); c.Backlight != 24 || c.Mode != schema.ModeManual ||
			c.VideoBacklight != 56 {
			t.Fatal(c)
		}
		stack.Close()
	}
	say.Use("en")
}
