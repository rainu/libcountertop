package idleview

import (
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/ui"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

// VideoSession belongs only to the saver; it must not control foreground media.
type VideoSession interface {
	State() string
	Stop()
}
type mediaConfig struct {
	enabled bool
	source  schema.PhotoSource
	url     string
}

const mediaErrorDelay = 5 * time.Second

func (v *View) stopMediaLocked() {
	if v.media != nil {
		v.media.Stop()
		v.media = nil
	}
}
func (v *View) stopMedia() {
	v.mediaMu.Lock()
	defer v.mediaMu.Unlock()
	v.stopMediaLocked()
}
func (v *View) area(n int) ui.Rect {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.areas[n]
}
func (v *View) resetMediaFrames() {
	v.mu.Lock()
	stages, frames := v.stages, v.frames
	v.mu.Unlock()
	for n, s := range stages {
		if s != nil {
			s.Close()
		}
		if frames[n] != nil {
			frames[n].Reset()
		}
	}
	v.mediaFailed = [2]time.Time{}
	v.mediaAdvance = [2]bool{}
}

func (v *View) nextMedia(n int, now time.Time) {
	v.mediaAdvance[n] = !v.Frame(n).Next(now)
	v.mediaFailed[n] = time.Time{}
}
func (v *View) turnPhotos(cfg Settings, now time.Time) {
	v.mediaMu.Lock()
	defer v.mediaMu.Unlock()
	if !v.options.Shell.Visible(v) || v.Night().Quiet() || cfg.Idle.ScreenOff() {
		v.stopMediaLocked()
		return
	}
	next := mediaConfig{cfg.Photos.Feed.Enabled, cfg.Photos.SaverSource, cfg.Photos.Feed.URL}
	if v.mediaConfigured && v.mediaConfig != next {
		v.stopMediaLocked()
		v.resetMediaFrames()
	}
	v.mediaConfig, v.mediaConfigured = next, true
	slots := Chosen(cfg.Idle)
	enabled := next.enabled &&
		(next.source == schema.SourceFeed || next.source == schema.SourceMixed)
	if v.media != nil {
		n := v.mediaSlot
		shot, ok := v.Frame(n).Current()
		switch {
		case !enabled || n >= len(slots) || !slots[n].Photos() || !ok || shot.Version != v.mediaVersion:
			v.stopMediaLocked()
		default:
			switch v.media.State() {
			case "ended":
				v.stopMediaLocked()
				v.nextMedia(n, now)
				v.mediaRound = (n + 1) % len(slots)
			case "error", "idle", "stopped", "replaced":
				v.stopMediaLocked()
				v.mediaFailed[n] = now
				v.mediaRound = (n + 1) % len(slots)
			}
		}
	}
	for k := range slots {
		n := (v.mediaRound + k) % len(slots)
		if !slots[n].Photos() {
			continue
		}
		f := v.Frame(n)
		if f == nil {
			continue
		}
		if v.mediaAdvance[n] {
			if !f.Next(now) {
				continue
			}
			v.mediaAdvance[n] = false
		}
		pic, ok := f.Showing()
		if !ok {
			f.Next(now)
			pic, ok = f.Showing()
		}
		if !ok {
			continue
		}
		if pic.URL == "" {
			if f.Due(now, cfg.Idle.PhotoEvery.After()) {
				f.Next(now)
			}
			continue
		}
		if !v.mediaFailed[n].IsZero() {
			if now.Sub(v.mediaFailed[n]) >= mediaErrorDelay {
				v.nextMedia(n, now)
			}
			continue
		}
		if !enabled || v.options.AutoplayVideo == nil {
			v.nextMedia(n, now)
			continue
		}
		if v.media != nil {
			continue
		} // At most one hardware decoder, even with two photo slots.
		shot, _ := f.Current()
		session, err := v.options.AutoplayVideo(pic, func() ui.Rect { return v.area(n) })
		if err != nil || session == nil {
			v.mediaFailed[n] = now
			continue
		}
		v.media, v.mediaSlot, v.mediaVersion = session, n, shot.Version
		v.unstage(n)
	}
}
