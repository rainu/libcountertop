package photosview

import (
	"slices"
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/shell"

	"github.com/ygelfand/libcountertop/pkg/media/photos"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

// VideoSession is scoped to one video load, including seeks. Stopping it must
// never stop playback that subsequently replaced it.
type VideoSession interface {
	State() string
	Foreground() bool
	Stop()
}

const videoErrorDelay = 5 * time.Second

func (v *View) present() bool { return slices.Contains(v.o.Shell.Views(), shell.View(v.app)) }

func (v *View) step(now time.Time) bool {
	v.stepMu.Lock()
	defer v.stepMu.Unlock()
	visible := v.o.Shell.Visible(v.app)
	if !v.present() {
		v.cancelVideo()
		return false
	}
	cfg := v.o.Settings.Read()
	enabled := cfg.Feed.Enabled &&
		(cfg.AppSource == schema.SourceFeed || cfg.AppSource == schema.SourceMixed)
	v.videoMu.Lock()
	session := v.video
	failed, handled, advance := v.videoFailed, v.handledVideo, v.advanceVideo
	v.videoMu.Unlock()
	if session != nil {
		shot, _ := v.frame.Current()
		if shot.Version != handled {
			v.cancelVideo()
			return true
		}
		if !enabled || (!visible && !session.Foreground()) {
			v.cancelVideo()
			return visible
		}
		switch session.State() {
		case "ended":
			v.cancelVideo()
			if v.o.Shell.Visible(v.app) {
				v.nextAfterVideo(now)
			}
		case "error":
			v.cancelVideo()
			v.videoMu.Lock()
			v.videoFailed = now
			v.videoMu.Unlock()
		case "idle", "stopped", "replaced":
			v.cancelVideo()
		}
		return true
	}
	if !visible {
		v.cancelVideo()
		return false
	}
	if advance {
		shot, _ := v.frame.Current()
		if !enabled || shot.Version != handled {
			v.videoMu.Lock()
			v.advanceVideo = false
			v.videoMu.Unlock()
		} else {
			v.nextAfterVideo(now)
			return true
		}
	}
	pic, _ := v.frame.Showing()
	shot, _ := v.frame.Current()
	if pic.URL != "" && v.o.AutoplayVideo != nil && enabled {
		if !failed.IsZero() && shot.Version == handled {
			if now.Sub(failed) >= videoErrorDelay {
				v.videoMu.Lock()
				v.videoFailed = time.Time{}
				v.videoMu.Unlock()
				v.nextAfterVideo(now)
			}
		} else {
			v.startVideo(pic, shot.Version, now, false)
		}
		return true
	}
	if every := cfg.AppEvery.After(); every > 0 && pic.URL == "" && v.frame.Due(now, every) {
		v.frame.Next(now)
	}
	return true
}

func (v *View) cancelVideo() {
	v.videoMu.Lock()
	session := v.video
	v.video, v.videoFailed, v.advanceVideo = nil, time.Time{}, false
	v.videoMu.Unlock()
	if session != nil {
		session.Stop()
	}
}

func (v *View) startVideo(pic photos.Picture, version int, now time.Time, manual bool) {
	current, ok := v.frame.Current()
	if !ok || pic.URL == "" || current.Version != version || current.ID != pic.ID {
		return
	}
	v.videoMu.Lock()
	if (!manual && v.handledVideo == version) || v.video != nil || v.starting {
		v.videoMu.Unlock()
		return
	}
	v.handledVideo, v.videoFailed, v.advanceVideo = version, time.Time{}, false
	v.starting = true
	defer func() { v.videoMu.Lock(); v.starting = false; v.videoMu.Unlock() }()
	v.videoMu.Unlock()
	if !v.o.Shell.Visible(v.app) {
		return
	}
	session, err := v.o.AutoplayVideo(pic)
	if err != nil || session == nil {
		v.videoMu.Lock()
		v.videoFailed = now
		v.videoMu.Unlock()
		return
	}
	shot, _ := v.frame.Current()
	if !v.present() || (!v.o.Shell.Visible(v.app) && !session.Foreground()) ||
		shot.Version != version {
		session.Stop()
		return
	}
	v.videoMu.Lock()
	if v.handledVideo != version || v.video != nil {
		v.videoMu.Unlock()
		session.Stop()
		return
	}
	v.video = session
	v.videoMu.Unlock()
}

// A short final clip can finish before the next provider tick has refilled the
// feed. Keep retrying the handoff without replaying the completed clip.
func (v *View) nextAfterVideo(now time.Time) {
	v.videoMu.Lock()
	v.advanceVideo = true
	v.videoMu.Unlock()
	if v.frame.Next(now) {
		v.videoMu.Lock()
		v.advanceVideo = false
		v.videoMu.Unlock()
	}
}
