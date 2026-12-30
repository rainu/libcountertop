package call

import (
	"errors"
	"testing"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type callSettings struct {
	value schema.Call
	err   error
}

func (s *callSettings) Read() schema.Call { return s.value }
func (s *callSettings) Update(change func(*schema.Call)) error {
	if s.err != nil {
		return s.err
	}
	change(&s.value)
	return nil
}

func TestFailedCallSettingPublishesSavedValue(t *testing.T) {
	settings := &callSettings{value: schema.DefaultCall(), err: errors.New("write failed")}
	c := New(Dependencies{Settings: settings})
	t.Cleanup(c.Close)
	c.Restore(settings.Read())
	c.SetIncoming(false)
	if !advertised(c, "incoming") || !settings.Read().Incoming {
		t.Fatal("failed save changed the advertised or persisted incoming setting")
	}
	settings.err = nil
	c.SetAutoVideo(true)
	if !settings.Read().Incoming || !advertised(c, "auto_video") {
		t.Fatal("changing auto video lost another setting or was not published")
	}
}

func TestKioskCallsAlwaysHaveAKey(t *testing.T) {
	settings := &callSettings{value: schema.DefaultCall()}
	c := New(Dependencies{Settings: settings})
	t.Cleanup(c.Close)
	c.Restore(settings.Read())
	if settings.Read().KioskKey != "" {
		t.Fatal("a key was made with kiosk calls off")
	}
	c.SetKiosks(true)
	first := settings.Read().KioskKey
	if len(first) < kioskKeyLeast {
		t.Fatalf("turning it on made a key of %d characters", len(first))
	}
	c.SetKiosks(false)
	c.SetKiosks(true)
	if settings.Read().KioskKey != first {
		t.Error("turning it off and on replaced the key")
	}
	c.SetKioskKey("too short")
	if settings.Read().KioskKey != first {
		t.Error("a short key was saved")
	}
	c.SetKioskKey("a key from the other kiosk")
	if settings.Read().KioskKey != "a key from the other kiosk" {
		t.Error("the other kiosk's key was not saved")
	}
	c.SetKioskKey("")
	if got := settings.Read().KioskKey; len(got) < kioskKeyLeast || got == first {
		t.Error("clearing the key did not make a new one")
	}
	settings.value.KioskKey = ""
	c.Restore(settings.Read())
	if settings.Read().KioskKey == "" {
		t.Error("a device that was on without a key started without one")
	}
}

func advertised(c *Calls, name string) bool {
	return c.Controls().Entity(name).(*esphome.Switch).Get()
}
