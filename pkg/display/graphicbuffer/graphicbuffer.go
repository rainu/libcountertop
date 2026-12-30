package graphicbuffer

import (
	"errors"
	"os"
	"sync"

	"github.com/ygelfand/libcountertop/pkg/hook"
)

var ErrClosed = errors.New("graphicbuffer: closed")

type Buffer struct {
	Width, Height, Stride int
	Format, Usage         int32
	Ints                  []int32

	Closed hook.Hook[struct{}]

	mu     sync.Mutex
	fds    []*os.File
	closed bool
}

func New(width, height, stride int, format, usage int32, fds []*os.File, ints []int32) *Buffer {
	return &Buffer{
		Width:  width,
		Height: height,
		Stride: stride,
		Format: format,
		Usage:  usage,
		Ints:   ints,
		fds:    fds,
	}
}

func (b *Buffer) WithFds(fn func(fds []int) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return ErrClosed
	}
	fds := make([]int, len(b.fds))
	for i, f := range b.fds {
		fds[i] = int(f.Fd())
	}
	return fn(fds)
}

func (b *Buffer) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	fds := b.fds
	b.fds = nil
	b.mu.Unlock()
	for _, f := range fds {
		_ = f.Close()
	}
	b.Closed.Emit(struct{}{})
}
