package playback

import (
	"context"
	"io"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cenc"
	"github.com/ygelfand/libcountertop/pkg/media/nowplaying"
)

const (
	RGBA uint32 = 'R' | 'G'<<8 | 'B'<<16 | 'A'<<24
	H264 uint32 = 'H' | '2'<<8 | '6'<<16 | '4'<<24
	HEVC uint32 = 'H' | 'E'<<8 | 'V'<<16 | 'C'<<24
	VP9  uint32 = 'V' | 'P'<<8 | '9'<<16 | '0'<<24

	MPEG4 uint32 = 'M' | 'P'<<8 | '4'<<16 | 'V'<<24
)

type Branded interface {
	Logo() string
}

type Badged interface {
	Brand() nowplaying.Brand
}

type Seeker interface {
	Seek(to time.Duration)
}

type Fast interface {
	Fast()
}

// Paced is a source with a speed of its own; 1 is normal.
type Paced interface {
	Pace() float64
}

// Repacer is an output that plays a source again at its Pace after that changed.
type Repacer interface {
	Repace(src Source)
}

type Placer interface {
	Place() (at time.Duration, ok bool)
}

// Completer is notified only after natural EOF has drained, never on Stop or failure.
type Completer interface{ Completed() }
type Artwork interface {
	Artwork() []byte
}

type Failer interface {
	Fail(err error)
}

type Backdrop interface {
	Backdrop(src string, width, height int)
}

type Mark struct {
	From, To time.Duration
	RGB      uint32
}

type Marked interface {
	Marks() []Mark
}

type Target struct {
	Width, Height int
	Tallest       int
	Fastest       int

	DecodeWidth, DecodeHeight int
}

type Waiter interface {
	Waiting(w bool)
}

type Pictures interface {
	Pictured() bool
	Pictures(ctx context.Context) (webm io.ReadCloser, from time.Duration, err error)
}

type Picture struct {
	Codec         uint32
	Width, Height int
	Next          func(context.Context) (data []byte, at time.Duration, err error)
	Size          func() (width, height int)
	Sparse        bool
	Session       uint32
	Sealed        func(context.Context) (data []byte, at time.Duration, crypt *cenc.Crypt, err error)
	Played        func(shown, dropped int)
}

type Live interface {
	Live(ctx context.Context) (Picture, error)
}

type ReadAhead interface {
	ReadAhead() time.Duration
}

type Attendant interface {
	Attend(s *Session)
	Failed(err error)
}

type Player interface {
	Play(src Source)
	Stop(src Source)
	Handoff(src Source)
}

type Pauser interface {
	Pause(src Source)
	Resume(src Source)
}

type Clock interface {
	Position(src Source) (at time.Duration, paused bool)
	Behind(src Source) time.Duration
}

type Output interface {
	Attendant
	Player
	Pauser
	Clock
	Changed(src Source)
}

type Session struct {
	Label    string
	Logo     string
	Pictured bool
}

type Stream interface {
	Read(ctx context.Context, pcm []int16) (int, error)
	Start() time.Duration
}

type Described interface {
	Showing() Showing
	Label() string
}

type Transport interface {
	Play()
	Pause()
	Stop()
}

// Navigation supplies host-owned queue controls to an otherwise unchanged player page.
// State reports next/previous availability; callbacks must not block the UI thread.
type Navigation struct {
	State    func() (next, previous bool)
	Next     func()
	Previous func()
}

type Skipper interface {
	Next()
	Previous()
}

type Source interface {
	Stream
	Described
	Transport
	Skipper
}

type Showing struct {
	Title  string
	Artist string
	Album  string

	Art string

	Mark string

	Length   time.Duration
	Earliest time.Duration
	Edge     time.Duration

	LiveWithin time.Duration

	Break *nowplaying.Break

	HasNext, HasPrevious bool
	NoPause              bool
	Short                bool

	Upcoming []Upcoming
}

type Upcoming struct {
	Title  string
	Artist string
	Length time.Duration
	Art    string

	Play func()
}
