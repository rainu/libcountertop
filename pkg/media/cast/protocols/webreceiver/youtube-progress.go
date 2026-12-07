package webreceiver

import (
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/urlplayer"
)

const (
	youtubeProgressGrace   = 5 * time.Second
	youtubeProgressTimeout = 30 * time.Second
)

// A responsive official page is not proof of decoder/output progress. Track the
// output clock and presented-frame counter independently: advancing audio must
// not hide a frozen picture, nor may queued video hide a stopped audio clock.
// This is per-load, volatile health, not a setting or a source-URL diagnostic.
type youtubeProgressHealth struct {
	started            bool
	previous           urlplayer.Snapshot
	clockAt, pictureAt time.Time
}

func (h *youtubeProgressHealth) check(
	now time.Time,
	s urlplayer.Snapshot,
) (urlplayer.Snapshot, string) {
	if s.Ended || (s.State != "playing" && s.State != "loading") {
		*h = youtubeProgressHealth{}
		return s, ""
	}
	if !h.started {
		h.started = true
		h.previous = s
		h.clockAt, h.pictureAt = now, now
	}
	// A backwards seek or a new decoder/ad resets the relevant observation too.
	if s.Position != h.previous.Position {
		h.clockAt = now
	}
	video := s.Width > 0 && s.Height > 0
	if !video || s.Frames != h.previous.Frames ||
		s.Width != h.previous.Width || s.Height != h.previous.Height {
		h.pictureAt = now
	}
	h.previous = s
	clockStall, pictureStall := now.Sub(h.clockAt), now.Sub(h.pictureAt)
	if clockStall >= youtubeProgressTimeout {
		return s, "YouTube playback stopped advancing for 30 seconds. Try again or choose another video"
	}
	if video && pictureStall >= youtubeProgressTimeout {
		return s,
			"YouTube video frames stopped advancing for 30 seconds. Try again or choose another video"
	}
	if clockStall >= youtubeProgressGrace || (video && pictureStall >= youtubeProgressGrace) {
		s.State = "loading"
	}
	return s, ""
}
