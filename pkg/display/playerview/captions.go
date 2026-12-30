package playerview

import (
	"sync"
	"time"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/captions"
	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/media/subtitles"
)

const (
	captionsOn  = "mdi:closed-caption"
	captionsOff = "mdi:closed-caption-outline"
	captionLate = 20 * time.Millisecond
)

type captionTimer struct {
	mu sync.Mutex
	t  *time.Timer
}

func playingCaptions(t any) (subtitles.Playing, bool) {
	c, ok := t.(interface {
		Captions() (subtitles.Playing, bool)
	})
	if !ok {
		return subtitles.Playing{}, false
	}
	p, ok := c.Captions()
	return p, ok && p.Captions != nil
}

func captionControl(t any) (videoControl, bool) {
	p, ok := playingCaptions(t)
	if !ok {
		return videoControl{}, false
	}
	tracks, chosen, _ := p.Captions.State(p.Key)
	if len(tracks) == 0 {
		return videoControl{}, false
	}
	glyph := captionsOff
	if chosen >= 0 {
		glyph = captionsOn
	}
	return videoControl{
		glyph:  icons.Glyph(icons.Named(glyph)),
		family: icons.Family,
		do: func() {
			next := chosen + 1
			if next >= len(tracks) {
				next = -1
			}
			p.Captions.Choose(p.Key, next)
		},
	}, true
}

func (pv *Renderer) captionLine(w *gogui.Window, t any, vw, vh int, shown bool) gogui.View {
	p, ok := playingCaptions(t)
	if !ok {
		return nil
	}
	text, until, changes := p.Captions.Line(p.Key, p.At)
	if changes {
		pv.redrawIn(until + captionLate)
	}
	return captions.Line(w, text, vw, vh, shown)
}

func (pv *Renderer) redrawIn(d time.Duration) {
	c := &pv.captionTimer
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.t != nil {
		c.t.Stop()
	}
	c.t = time.AfterFunc(d, pv.options.Shell.Redraw)
}
