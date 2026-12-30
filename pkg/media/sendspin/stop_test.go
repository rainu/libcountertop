package sendspin

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
)

type card struct {
	ended, released []nowplaying.Source
	began           []nowplaying.Source
}

func (c *card) Began(s nowplaying.Source)   { c.began = append(c.began, s) }
func (c *card) Ended(s nowplaying.Source)   { c.ended = append(c.ended, s) }
func (c *card) Release(s nowplaying.Source) { c.released = append(c.released, s) }
func (c *card) External(nowplaying.Source)  {}
func (c *card) Changed()                    {}

func TestSendspinOffersStop(t *testing.T) {
	p := New(Dependencies{Settings: &memory{}, Media: &card{}})

	if !p.Now().Can.Has(nowplaying.CanStop) {
		t.Error("the player should offer stop, so the mini player can be closed")
	}
}

func TestStopHandsBackThePlayerCard(t *testing.T) {
	c := &card{}
	p := New(Dependencies{Settings: &memory{}, Media: c})
	p.plays(track{Title: "Warm & Cold", Artist: "Mindr"})
	p.grouped("paused")

	p.Stop()

	if len(c.ended) != 1 || c.ended[0] != nowplaying.Source(p) ||
		len(c.released) != 1 || c.released[0] != nowplaying.Source(p) {
		t.Errorf(
			"after stop: ended %v, released %v, want the player once each",
			c.ended,
			c.released,
		)
	}
}
