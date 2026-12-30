package urlplayer

import "github.com/ygelfand/libcountertop/pkg/media/subtitles"

func (p *Player) Captions() *subtitles.Captions { return &p.captions }

// Subtitle shows cues over what is loaded, or takes them away when there are none.
func (p *Player) Subtitle(cues []subtitles.Cue) {
	var key string
	p.mu.Lock()
	if p.cur != nil {
		key = p.cur.media.URL()
	}
	p.mu.Unlock()
	p.captions.Give(key, cues)
}
