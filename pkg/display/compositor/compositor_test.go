package compositor

import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"net"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/compositor/internal/androidwlegl"
	"github.com/ygelfand/libcountertop/pkg/display/compositor/internal/wire"
	wlc "github.com/ygelfand/libcountertop/pkg/display/compositor/internal/wlclient"
	"github.com/ygelfand/libcountertop/pkg/display/compositor/internal/xdgclient"
	"github.com/ygelfand/libcountertop/pkg/display/graphicbuffer"
)

type globals map[string]uint32

func (g globals) Global(name uint32, iface string, _ uint32) { g[iface] = name }
func (g globals) GlobalRemove(uint32)                        {}

type xdgEvents struct{ configured chan uint32 }

func (x xdgEvents) Configure(serial uint32) { x.configured <- serial }

type toplevelEvents struct{}

func (toplevelEvents) Configure(_, _ int32, _ []byte) {}
func (toplevelEvents) Close()                         {}
func (toplevelEvents) ConfigureBounds(_, _ int32)     {}
func (toplevelEvents) WmCapabilities([]byte)          {}

type touchEvents struct{ down chan [2]float64 }

func (t touchEvents) Down(_, _ uint32, _ *wlc.Surface, _ int32, x, y wire.Fixed) {
	t.down <- [2]float64{x.Float(), y.Float()}
}
func (touchEvents) Up(_, _ uint32, _ int32)                   {}
func (touchEvents) Motion(_ uint32, _ int32, _, _ wire.Fixed) {}
func (touchEvents) Frame()                                    {}
func (touchEvents) Cancel()                                   {}
func (touchEvents) Shape(_ int32, _, _ wire.Fixed)            {}
func (touchEvents) Orientation(_ int32, _ wire.Fixed)         {}

func start(t *testing.T, width, height int) (*wlc.Client, *wlc.Registry, globals, chan *Window) {
	t.Helper()
	dir, err := os.MkdirTemp("", "wl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "run", "wl0")
	c := New(Options{Path: path, Width: width, Height: height})
	opened := make(chan *Window, 1)
	c.Opened.Listen(func(w *Window) { opened <- w })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ran := make(chan error, 1)
	go func() { ran <- c.Run(ctx) }()

	var conn *net.UnixConn
	for range 50 {
		var err error
		if conn, err = net.DialUnix(
			"unix",
			nil,
			&net.UnixAddr{Name: path, Net: "unix"},
		); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if conn == nil {
		select {
		case err := <-ran:
			t.Fatalf("the compositor stopped: %v", err)
		default:
			t.Fatal("the compositor never listened")
		}
	}
	cl := wlc.NewClient(wire.NewConn(conn))
	t.Cleanup(func() { _ = cl.Close() })

	g := globals{}
	reg := cl.Display().GetRegistry()
	reg.Listener = g
	roundTrip(t, cl)
	return cl, reg, g, opened
}

func openWindow(
	t *testing.T,
	cl *wlc.Client,
	reg *wlc.Registry,
	g globals,
	opened chan *Window,
	title string,
) (*wlc.Surface, *Window) {
	t.Helper()
	comp := wlc.BindCompositor(cl, reg, g[wlc.CompositorInterface], 5)
	wm := xdgclient.BindWmBase(cl, reg, g[xdgclient.WmBaseInterface], 5)
	surf := comp.CreateSurface()
	xs := wm.GetXdgSurface(surf)
	configured := make(chan uint32, 4)
	xs.Listener = xdgEvents{configured: configured}
	top := xs.GetToplevel()
	top.Listener = toplevelEvents{}
	top.SetTitle(title)
	surf.Commit()
	roundTrip(t, cl)
	xs.AckConfigure(<-configured)
	return surf, <-opened
}

func TestAWindowShowsItsFramesTitleAndTakesTouch(t *testing.T) {
	const width, height = 64, 40
	cl, reg, g, opened := start(t, width, height)
	comp := wlc.BindCompositor(cl, reg, g[wlc.CompositorInterface], 5)
	shm := wlc.BindShm(cl, reg, g[wlc.ShmInterface], 1)
	seat := wlc.BindSeat(cl, reg, g[wlc.SeatInterface], 7)
	wm := xdgclient.BindWmBase(cl, reg, g[xdgclient.WmBaseInterface], 5)

	touches := touchEvents{down: make(chan [2]float64, 1)}
	seat.GetTouch().Listener = touches

	surf := comp.CreateSurface()
	xs := wm.GetXdgSurface(surf)
	configured := make(chan uint32, 4)
	xs.Listener = xdgEvents{configured: configured}
	top := xs.GetToplevel()
	top.Listener = toplevelEvents{}
	top.SetTitle("dashboard")
	surf.Commit()
	roundTrip(t, cl)
	xs.AckConfigure(<-configured)

	w := <-opened
	if got := w.Title(); got != "dashboard" {
		t.Errorf("the window is titled %q, want %q", got, "dashboard")
	}

	frames := make(chan Frame, 1)
	w.Frames.Listen(func(f Frame) {
		f.Pixels = append([]byte(nil), f.Pixels...)
		frames <- f
	})

	stride := width * 4
	f, err := os.CreateTemp(t.TempDir(), "pool")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(int64(stride * height)); err != nil {
		t.Fatal(err)
	}
	pix, err := syscall.Mmap(
		int(f.Fd()),
		0,
		stride*height,
		syscall.PROT_READ|syscall.PROT_WRITE,
		syscall.MAP_SHARED,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Munmap(pix)
	copy(pix, []byte{0, 0, 0xff, 0xff})
	pool := shm.CreatePool(f, int32(stride*height))
	buf := pool.CreateBuffer(0, width, height, int32(stride), wlc.ShmFormatArgb8888)
	surf.Attach(buf, 0, 0)
	surf.Damage(0, 0, 8, 8)
	surf.Commit()
	roundTrip(t, cl)

	select {
	case got := <-frames:
		if got.Width != width || got.Height != height || got.Stride != stride {
			t.Errorf("the frame is %dx%d stride %d, want %dx%d stride %d",
				got.Width, got.Height, got.Stride, width, height, stride)
		}
		if got.Pixels[2] != 0xff || got.Pixels[0] != 0 {
			t.Errorf("the first pixel is %v, want red", got.Pixels[:4])
		}
		if len(got.Damage) != 1 || got.Damage[0] != image.Rect(0, 0, 8, 8) {
			t.Errorf("the damage is %v, want one 8x8 square", got.Damage)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no frame reached the window")
	}

	w.TouchDown(0, 12.5, 30)
	roundTrip(t, cl)
	select {
	case got := <-touches.down:
		if got != [2]float64{12.5, 30} {
			t.Errorf("the client was touched at %v, want [12.5 30]", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the touch never reached the client")
	}

	drawn := make(chan uint32, 1)
	surf.Frame().Listener = doneEvents{drawn}
	surf.Commit()
	roundTrip(t, cl)
	select {
	case <-drawn:
	default:
		t.Fatal("the window left its frame callback unanswered")
	}
}

type rawObject struct{ id uint32 }

func (o *rawObject) ID() uint32                         { return o.id }
func (o *rawObject) SetID(id uint32)                    { o.id = id }
func (o *rawObject) Dispatch(*wire.MessageBuffer) error { return nil }
func (o *rawObject) Delete()                            {}

type releaseEvents struct{ released chan struct{} }

func (r releaseEvents) Release() { r.released <- struct{}{} }

func graphicBuffer(
	cl *wlc.Client,
	wlegl *rawObject,
	fd *os.File,
	width, height int32,
	ints []int32,
) (*wlc.Buffer, *rawObject) {
	handle := &rawObject{}
	cl.Add(handle)
	raw := make([]byte, 4*len(ints))
	for i, v := range ints {
		binary.LittleEndian.PutUint32(raw[4*i:], uint32(v))
	}
	m := wire.NewMessage(wlegl, 0)
	m.WriteObject(handle)
	m.WriteInt(1)
	m.WriteArray(raw)
	cl.Enqueue(m)
	m = wire.NewMessage(handle, 0)
	m.WriteFile(fd)
	cl.Enqueue(m)
	buf := wlc.NewBuffer(cl)
	cl.Add(buf)
	m = wire.NewMessage(wlegl, 1)
	m.WriteObject(buf)
	m.WriteInt(width)
	m.WriteInt(height)
	m.WriteInt(width)
	m.WriteInt(1)
	m.WriteInt(0x933)
	m.WriteObject(handle)
	cl.Enqueue(m)
	return buf, handle
}

func TestGraphicBuffersReachTheWindowWithTheirHandles(t *testing.T) {
	const width, height = 32, 16
	cl, reg, g, opened := start(t, width, height)
	if g[androidwlegl.WleglInterface] == 0 {
		t.Fatal("the compositor does not advertise android_wlegl")
	}
	wlegl := &rawObject{}
	cl.Add(wlegl)
	reg.Bind(g[androidwlegl.WleglInterface], wire.NewID{
		Interface: androidwlegl.WleglInterface,
		Version:   androidwlegl.WleglVersion,
		ID:        wlegl.ID(),
	})
	surf, w := openWindow(t, cl, reg, g, opened, "engine")

	frames := make(chan Frame, 2)
	w.Frames.Listen(func(f Frame) { frames <- f })
	next := func() Frame {
		t.Helper()
		select {
		case f := <-frames:
			return f
		case <-time.After(2 * time.Second):
			t.Fatal("no frame reached the window")
			return Frame{}
		}
	}

	r, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer wr.Close()

	first, firstHandle := graphicBuffer(cl, wlegl, r, width, height, []int32{7, 8, 9})
	firstReleased := make(chan struct{}, 1)
	first.Listener = releaseEvents{firstReleased}
	surf.Attach(first, 0, 0)
	surf.Commit()
	roundTrip(t, cl)

	f := next()
	if f.Graphic == nil {
		t.Fatal("the frame carries no graphic buffer")
	}
	gb := f.Graphic
	if gb.Width != width || gb.Height != height || gb.Usage != 0x933 {
		t.Errorf("the buffer is %dx%d usage %#x, want %dx%d usage 0x933",
			gb.Width, gb.Height, gb.Usage, width, height)
	}
	if !slices.Equal(gb.Ints, []int32{7, 8, 9}) {
		t.Errorf("the handle ints are %v, want [7 8 9]", gb.Ints)
	}
	if err := gb.WithFds(func(fds []int) error {
		if len(fds) != 1 {
			t.Errorf("the buffer holds %d fds, want 1", len(fds))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{}, 1)
	gb.Closed.Listen(func(struct{}) { closed <- struct{}{} })
	select {
	case <-firstReleased:
		t.Fatal("the buffer on screen was released")
	default:
	}

	second, _ := graphicBuffer(cl, wlegl, r, width, height, []int32{1})
	surf.Attach(second, 0, 0)
	surf.Commit()
	roundTrip(t, cl)
	if f := next(); f.Graphic == nil || f.Graphic == gb {
		t.Fatal("the second commit did not show the second buffer")
	}
	select {
	case <-firstReleased:
	default:
		t.Fatal("the replaced buffer was not released")
	}

	m := wire.NewMessage(firstHandle, 1)
	cl.Enqueue(m)
	first.Destroy()
	roundTrip(t, cl)
	select {
	case <-closed:
	default:
		t.Fatal("destroying the buffer left its graphic open")
	}
	if err := gb.WithFds(
		func([]int) error { return nil },
	); !errors.Is(
		err,
		graphicbuffer.ErrClosed,
	) {
		t.Errorf("a destroyed buffer's fds answer %v, want ErrClosed", err)
	}
}

type doneEvents struct{ done chan uint32 }

func (d doneEvents) Done(at uint32) { d.done <- at }

func roundTrip(t *testing.T, cl *wlc.Client) {
	t.Helper()
	if err := cl.RoundTrip(); err != nil {
		t.Fatal(err)
	}
}
