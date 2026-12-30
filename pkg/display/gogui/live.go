package gogui

import (
	"image"
	"slices"
	"sync"
	"unsafe"

	"github.com/ygelfand/libcountertop/pkg/display/graphicbuffer"
)

const (
	livePrefix = "mem:live:"
	maxDirty   = 32
)

type GraphicSink interface {
	Graphic(id uint32, g *graphicbuffer.Buffer) error
	Drop(id uint32) error
}

type Live struct {
	key string

	mu      sync.Mutex
	w, h    int
	pix     []byte
	dirty   []image.Rectangle
	fresh   bool
	graphic *graphicbuffer.Buffer
}

func (l *Live) Show(g *graphicbuffer.Buffer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.graphic = g
}

func (l *Live) shown() *graphicbuffer.Buffer {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.graphic
}

var lives sync.Map

func NewLive(key string) *Live {
	l := &Live{key: key}
	lives.Store(key, l)
	return l
}

func (l *Live) Src() string { return livePrefix + l.key }

func (l *Live) Write(w, h int, r image.Rectangle, rgba []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w != l.w || h != l.h {
		l.w, l.h = w, h
		l.pix = make([]byte, w*h*4)
		l.fresh = true
	}
	r = r.Intersect(image.Rect(0, 0, w, h))
	if r.Empty() || len(rgba) < r.Dx()*r.Dy()*4 {
		return
	}
	row := r.Dx() * 4
	for y := r.Min.Y; y < r.Max.Y; y++ {
		at := (y*w + r.Min.X) * 4
		copy(l.pix[at:at+row], rgba[(y-r.Min.Y)*row:])
	}
	l.mark(r)
}

func (l *Live) mark(r image.Rectangle) {
	if slices.ContainsFunc(l.dirty, r.In) {
		return
	}
	if len(l.dirty) == maxDirty {
		for _, d := range l.dirty {
			r = r.Union(d)
		}
	}
	l.dirty = slices.DeleteFunc(l.dirty, func(d image.Rectangle) bool { return d.In(r) })
	l.dirty = append(l.dirty, r)
}

func (l *Live) WriteBGRA(w, h int, r image.Rectangle, bgra []byte, stride int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.graphic != nil {
		l.graphic = nil
		l.fresh = true
	}
	if w != l.w || h != l.h {
		l.w, l.h = w, h
		l.pix = make([]byte, w*h*4)
		l.fresh = true
	}
	r = r.Intersect(image.Rect(0, 0, w, h))
	if r.Empty() || stride < r.Max.X*4 || len(bgra) < (r.Max.Y-1)*stride+r.Max.X*4 {
		return
	}
	n := r.Dx()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		in := words(bgra[y*stride+r.Min.X*4:], n)
		out := words(l.pix[(y*w+r.Min.X)*4:], n)
		for i, v := range in {
			out[i] = 0xff000000 | v&0xff00 | v>>16&0xff | v&0xff<<16
		}
	}
	l.mark(r)
}

func words(b []byte, n int) []uint32 {
	return unsafe.Slice((*uint32)(unsafe.Pointer(unsafe.SliceData(b[:n*4]))), n)
}

func (l *Live) take(upload func(w, h int, r image.Rectangle, pix []byte) error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.w == 0 {
		return
	}
	if l.fresh {
		l.dirty = append(l.dirty[:0], image.Rect(0, 0, l.w, l.h))
	}
	for i, r := range l.dirty {
		if upload(l.w, l.h, r, l.cut(r)) != nil {
			l.dirty = slices.Delete(l.dirty, 0, i)
			return
		}
	}
	l.dirty = l.dirty[:0]
	l.fresh = false
}

func (l *Live) cut(r image.Rectangle) []byte {
	if r.Dx() == l.w {
		return l.pix[r.Min.Y*l.w*4 : r.Max.Y*l.w*4]
	}
	row := r.Dx() * 4
	pix := make([]byte, row*r.Dy())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		at := (y*l.w + r.Min.X) * 4
		copy(pix[(y-r.Min.Y)*row:], l.pix[at:at+row])
	}
	return pix
}

func (r *Renderer) graphicPicture(g *graphicbuffer.Buffer) picture {
	if id, ok := r.graphics[g]; ok {
		return picture{id: id, ok: true}
	}
	gs, ok := r.sink.(GraphicSink)
	if !ok {
		return picture{}
	}
	id := r.imageID()
	if err := gs.Graphic(id, g); err != nil {
		r.free = append(r.free, id)
		return picture{}
	}
	r.graphics[g] = id
	g.Closed.Listen(func(struct{}) {
		r.closedMu.Lock()
		r.closed = append(r.closed, g)
		r.closedMu.Unlock()
		r.poke()
	})
	return picture{id: id, ok: true}
}

func (r *Renderer) dropClosed() {
	r.closedMu.Lock()
	gone := r.closed
	r.closed = nil
	r.closedMu.Unlock()
	gs, _ := r.sink.(GraphicSink)
	for _, g := range gone {
		id, ok := r.graphics[g]
		if !ok {
			continue
		}
		delete(r.graphics, g)
		if gs != nil {
			_ = gs.Drop(id)
		}
		r.free = append(r.free, id)
	}
}

func (r *Renderer) livePicture(src string) picture {
	v, ok := lives.Load(src[len(livePrefix):])
	if !ok {
		return picture{}
	}
	l := v.(*Live)
	if g := l.shown(); g != nil {
		return r.graphicPicture(g)
	}
	id, ok := r.live[src]
	if !ok {
		id = r.imageID()
		r.live[src] = id
		l.mu.Lock()
		l.fresh = true
		l.mu.Unlock()
	}
	l.take(func(w, h int, at image.Rectangle, pix []byte) error {
		return r.sink.Texture(id, w, h, at.Min.X, at.Min.Y, at.Dx(), at.Dy(), pix)
	})
	return picture{id: id, ok: true}
}
