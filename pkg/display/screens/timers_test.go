package screens

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/assistant/timer"
	"github.com/ygelfand/libcountertop/pkg/display/navigation"
	"github.com/ygelfand/libcountertop/pkg/display/shell"
	"github.com/ygelfand/libcountertop/pkg/display/timerapp"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestOnlyARingingTimerShowsOverTheTimersPage(t *testing.T) {
	sh, timers := shell.New(), timer.New(timer.Options{})
	defer sh.Close()
	a := &App{o: Options{
		Shell:  sh,
		Timers: timers,
		Settings: func() Settings {
			return Settings{Screen: schema.Screen{Timer: schema.TimerFull}}
		},
	}}
	a.nav = &navigation.Nav{For: func(v shell.View) *Screen { return &Screen{View: v} }}

	home := &timerapp.Home{}
	timers.RingSilently()
	defer timers.Stop()
	if !a.timerCovers() {
		t.Fatal("a ringing timer does not show off the Timers page")
	}
	sh.Push(home)
	if !a.timersPage() {
		t.Fatal("the Timers page is open and not recognised")
	}
	if !a.timerCovers() {
		t.Error("a ringing timer is hidden on the Timers page")
	}
	sh.Remove(home)
	if a.timersPage() {
		t.Error("the Timers page still counts as open after it closed")
	}
}
