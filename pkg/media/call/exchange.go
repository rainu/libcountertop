package call

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/ygelfand/libcountertop/pkg/media/callstatus"
	"github.com/ygelfand/libcountertop/pkg/media/rtc"
	discovery "github.com/ygelfand/libcountertop/pkg/network/peer"
)

// Link carries the sound and picture of a connected call.
type Link interface {
	callstatus.Link
	Mute(on bool)
	CameraOff(on bool)
	RequestKey()
	Stats() rtc.Stats
	Close() error
}

// Far is one call with a device that speaks another intercom protocol.
type Far interface {
	// Open comes before Ring or Connect; the link carries nothing until then.
	Open(m rtc.Media, lost func(Reason)) Link
	// Ring places the call; an empty reason is a device now ringing.
	Ring(ctx context.Context) (Reason, error)
	// Connect joins the voices, answering first when the call came from the far side.
	Connect(ctx context.Context) error
	End(ctx context.Context, reason Reason) error
}

// farPicture is the largest picture a far device is known to take.
var farPicture = Size{Width: 1280, Height: 720}

// Exchange finds, calls and hears from devices that speak another intercom protocol.
type Exchange interface {
	Run(ctx context.Context, calls *Calls) error
	Apply()
	Peers() []discovery.Peer
	// Fresh is the peer as it answers now, or as given when it is not one of the exchange's.
	Fresh(ctx context.Context, p discovery.Peer) discovery.Peer
	Dial(p discovery.Peer, id string) (Far, bool)
}

type farLine struct{ far Far }

func (l farLine) send(ctx context.Context, what string, m envelope) (int, error) {
	if what != "end" {
		return http.StatusNotImplemented, nil
	}
	return http.StatusOK, l.far.End(ctx, m.Reason)
}

func (farLine) stun(context.Context) []string { return nil }

// Peers lists every device this one can call.
func (c *Calls) Peers() []discovery.Peer {
	out := c.options.Peers.Peers()
	if c.options.Exchange == nil {
		return out
	}
	out = append(out, c.options.Exchange.Peers()...)
	slices.SortStableFunc(out, func(a, b discovery.Peer) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

func (c *Calls) Find(id string) (discovery.Peer, bool) {
	if p, ok := c.options.Peers.Find(id); ok || c.options.Exchange == nil {
		return p, ok
	}
	peers := c.options.Exchange.Peers()
	i := slices.IndexFunc(peers, func(p discovery.Peer) bool { return p.ID == id })
	if i < 0 {
		return discovery.Peer{}, false
	}
	return peers[i], true
}

func (c *Calls) fresh(p discovery.Peer) discovery.Peer {
	if c.options.Exchange == nil {
		return p
	}
	ctx, cancel := context.WithTimeout(c.ctx, postWait)
	defer cancel()
	return c.options.Exchange.Fresh(ctx, p)
}

func (c *Calls) lineTo(p discovery.Peer, id string) (line, error) {
	if c.options.Exchange != nil {
		if far, ok := c.options.Exchange.Dial(p, id); ok {
			return farLine{far}, nil
		}
	}
	addr, err := p.URL()
	if err != nil {
		return nil, err
	}
	return peerLine{c: c, base: addr}, nil
}

// Video reports whether this device can show a caller's picture.
func (c *Calls) Video() bool { return c.options.Video != nil }

func (c *Calls) openFar(s *session, far Far) bool {
	m, _ := c.media(s)
	link := far.Open(m, func(r Reason) { c.requestClose(s, r) })
	c.mu.Lock()
	gone := c.now != s
	if !gone {
		s.link = link
	}
	c.mu.Unlock()
	if gone {
		_ = link.Close()
		return false
	}
	c.apply(s)
	return true
}

func (c *Calls) dialFar(s *session, far Far) {
	if !c.openFar(s, far) {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, setupWait)
	reason, err := far.Ring(ctx)
	cancel()
	switch {
	case err != nil:
		c.fail(s, "ring", err)
	case reason != "":
		c.requestClose(s, reason)
	default:
		c.await(s)
	}
}

func (c *Calls) answerFar(s *session, far Far) {
	if c.openFar(s, far) {
		c.join(s, far)
	}
}

func (c *Calls) join(s *session, far Far) {
	ctx, cancel := context.WithTimeout(s.ctx, setupWait)
	defer cancel()
	if err := far.Connect(ctx); err != nil {
		c.fail(s, "connect", err)
		return
	}
	c.apply(s)
	c.talking(s)
}

// Incoming rings for a far device's call; an empty reason is a call now ringing.
func (c *Calls) Incoming(far Far, id string, from discovery.Peer, video bool) Reason {
	switch c.incoming(envelope{Call: id, Video: video}, from, farLine{far}) {
	case http.StatusAccepted:
		return ""
	case http.StatusConflict:
		return ReasonBusy
	}
	return ReasonUnavailable
}

// FarAnswered reports whether the call was waiting for this answer.
func (c *Calls) FarAnswered(id string) bool {
	c.mu.Lock()
	s := c.now
	if s == nil || s.ID != id || s.State != Calling {
		c.mu.Unlock()
		return false
	}
	l, ok := s.line.(farLine)
	c.mu.Unlock()
	if !ok {
		return false
	}
	s.worker("call connect", func() { c.join(s, l.far) })
	return true
}

// FarEnded reports whether the call was still up.
func (c *Calls) FarEnded(id string, reason Reason) bool {
	c.mu.Lock()
	s := c.now
	c.mu.Unlock()
	if s == nil || s.ID != id {
		return false
	}
	slog.Info("call ended by peer", "peer", s.Peer.Name, "reason", reason)
	c.requestClose(s, reason)
	return true
}

func (c *Calls) Refresh() { c.redraw() }
