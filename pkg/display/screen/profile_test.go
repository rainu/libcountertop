package screen

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

func effective(t *testing.T, s *Screen, level int, mode schema.ScreenMode) {
	t.Helper()
	s.FollowBrightness(func(c schema.Screen, _ uint64) {
		if c.Backlight != level || c.Mode != mode {
			t.Fatalf("effective %d/%s, want %d/%s", c.Backlight, c.Mode, level, mode)
		}
	})
}
func TestVideoProfilesAreIndependentAndScoped(t *testing.T) {
	s, r := panel(t)
	requireProfileSave(t, s.Set("auto", "off"))
	requireProfileSave(t, s.Set("backlight", "31"))
	requireProfileSave(t, s.Set("video.auto", "off"))
	requireProfileSave(t, s.Set("video.backlight", "82"))
	effective(t, s, 31, schema.ModeManual)
	release := s.HoldVideo()
	effective(t, s, 82, schema.ModeManual)
	if got := r.lit[len(r.lit)-1]; got != 82 {
		t.Fatalf("video applied %d", got)
	}
	if err := s.SetVideoBrightness(54); err != nil {
		t.Fatal(err)
	}
	if c := r.saved(); c.Backlight != 31 || c.Mode != schema.ModeManual || c.VideoBacklight != 54 ||
		c.VideoMode != schema.ModeManual {
		t.Fatal(c)
	}
	// Inactive settings edits must not drive the non-video profile during video.
	requireProfileSave(t, s.Set("backlight", "27"))
	s.SetMode(schema.ModeAuto)
	effective(t, s, 54, schema.ModeManual)
	if got := r.lit[len(r.lit)-1]; got != 54 {
		t.Fatal(got)
	}
	s.SetMode(schema.ModeManual)
	second := s.HoldVideo()
	release()
	release()
	effective(t, s, 54, schema.ModeManual)
	second()
	effective(t, s, 27, schema.ModeManual)
	if got := r.lit[len(r.lit)-1]; got != 27 {
		t.Fatal(got)
	}
	next := s.HoldVideo()
	effective(t, s, 54, schema.ModeManual)
	next()
}
func TestVideoModeAndSettingsShareOneProfile(t *testing.T) {
	s, r := panel(t)
	requireProfileSave(t, s.Set("backlight", "23"))
	requireProfileSave(t, s.Set("auto", "on"))
	release := s.HoldVideo()
	defer release()
	requireProfileSave(t, s.SetVideoMode(schema.ModeAuto))
	requireProfileSave(t, s.Set("video.backlight", "90"))
	effective(t, s, 90, schema.ModeAuto)
	requireProfileSave(t, s.SetVideoBrightness(43))
	effective(t, s, 43, schema.ModeManual)
	if got := r.saved(); got.Backlight != 23 || got.Mode != schema.ModeAuto {
		t.Fatal(got)
	}
	if err := s.SetVideoMode("bad"); err == nil {
		t.Fatal("invalid mode accepted")
	}
	requireProfileSave(t, s.SetVideoMode(schema.ModeAuto))
	effective(t, s, 43, schema.ModeAuto)
	requireProfileSave(t, s.Set("video.auto", "off"))
	effective(t, s, 43, schema.ModeManual)
	if err := s.Set("video.backlight", "101"); err == nil {
		t.Fatal("out of range accepted")
	}
}
func TestProfilesPersistAndLegacyNonVideoIsPreserved(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(file, []byte(`{"backlight":29,"mode":"manual"}`), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := storage.Load(file, schema.DefaultScreen(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c := st.Get(); c.Backlight != 29 || c.Mode != schema.ModeManual || c.VideoBacklight != 70 ||
		c.VideoMode != schema.ModeAuto {
		t.Fatal(c)
	}
	if err := st.Update(
		func(c *schema.Screen) { c.VideoBacklight = 77; c.VideoMode = schema.ModeManual },
	); err != nil {
		t.Fatal(err)
	}
	loaded, err := storage.Load(file, schema.DefaultScreen(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if c := loaded.Get(); c.Backlight != 29 || c.Mode != schema.ModeManual ||
		c.VideoBacklight != 77 ||
		c.VideoMode != schema.ModeManual {
		t.Fatal(c)
	}
}

func TestBlankingOverridesBothProfilesWithoutRewritingThem(t *testing.T) {
	s, r := panel(t)
	requireProfileSave(t, s.Set("auto", "off"))
	requireProfileSave(t, s.Set("backlight", "31"))
	requireProfileSave(t, s.Set("video.auto", "off"))
	requireProfileSave(t, s.Set("video.backlight", "82"))
	release := s.HoldVideo()
	s.SetPower(false)
	if r.lit[len(r.lit)-1] != 0 {
		t.Fatal(r.lit)
	}
	sampled := false
	s.FollowBrightness(func(schema.Screen, uint64) { sampled = true })
	if sampled {
		t.Fatal("automatic sample can unblank the panel")
	}
	requireProfileSave(t, s.SetVideoBrightness(63))
	release()
	if r.lit[len(r.lit)-1] != 0 {
		t.Fatal("profile change unblanked", r.lit)
	}
	if c := r.saved(); c.Backlight != 31 || c.VideoBacklight != 63 {
		t.Fatal(c)
	}
	s.SetPower(true)
	if r.lit[len(r.lit)-1] != 31 {
		t.Fatal("wake did not restore normal", r.lit)
	}
}

func TestSettingCallbacksCanReconcileTheVideoLease(t *testing.T) {
	s, _ := panel(t)
	stop := s.Restyled.Listen(func(schema.Screen) { release := s.HoldVideo(); release() })
	defer stop()
	done := make(chan error, 1)
	go func() { done <- s.Set("video.auto", "off") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("settings hook deadlocked on the profile lock")
	}
}

func requireProfileSave(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
