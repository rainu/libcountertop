package androidwlegl

import (
	"fmt"
	"os"

	wl "github.com/ygelfand/libcountertop/pkg/display/compositor/internal/wayland"
	"github.com/ygelfand/libcountertop/pkg/display/compositor/internal/wire"
)

const (
	WleglInterface  = "android_wlegl"
	WleglVersion    = 1
	HandleInterface = "android_wlegl_handle"
	HandleVersion   = 1
)

type WleglListener interface {
	CreateHandle(id *Handle, numFds int32, ints []byte)
	CreateBuffer(id *wl.Buffer, width, height, stride, format, usage int32, handle *Handle)
}

type Wlegl struct {
	Listener WleglListener
	OnDelete func()

	state wire.State
	id    uint32
}

func NewWlegl(state wire.State) *Wlegl {
	return &Wlegl{state: state}
}

func BindWlegl(state wire.State, id wire.NewID) *Wlegl {
	obj := NewWlegl(state)
	obj.SetID(id.ID)
	state.Add(obj)
	return obj
}

func (obj *Wlegl) State() wire.State {
	return obj.state
}

func (obj *Wlegl) Dispatch(msg *wire.MessageBuffer) error {
	switch msg.Op() {
	case 0:
		id := NewHandle(obj.state)
		id.SetID(msg.ReadUint())
		obj.state.Add(id)
		numFds := msg.ReadInt()
		ints := msg.ReadArray()
		if err := msg.Err(); err != nil {
			return err
		}
		if obj.Listener == nil {
			return nil
		}
		obj.Listener.CreateHandle(id, numFds, ints)
		return nil

	case 1:
		id := wl.NewBuffer(obj.state)
		id.SetID(msg.ReadUint())
		obj.state.Add(id)
		width := msg.ReadInt()
		height := msg.ReadInt()
		stride := msg.ReadInt()
		format := msg.ReadInt()
		usage := msg.ReadInt()
		handle, _ := obj.state.Get(msg.ReadUint()).(*Handle)
		if err := msg.Err(); err != nil {
			return err
		}
		if obj.Listener == nil {
			return nil
		}
		obj.Listener.CreateBuffer(id, width, height, stride, format, usage, handle)
		return nil
	}

	return wire.UnknownOpError{
		Interface: WleglInterface,
		Type:      "request",
		Op:        msg.Op(),
	}
}

func (obj *Wlegl) ID() uint32 {
	return obj.id
}

func (obj *Wlegl) SetID(id uint32) {
	obj.id = id
}

func (obj *Wlegl) Delete() {
	if obj.OnDelete != nil {
		obj.OnDelete()
	}
}

func (obj *Wlegl) String() string {
	return fmt.Sprintf("%v(%v)", WleglInterface, obj.id)
}

func (obj *Wlegl) MethodName(op uint16) string {
	switch op {
	case 0:
		return "create_handle"
	case 1:
		return "create_buffer"
	}
	return "unknown method"
}

func (obj *Wlegl) Interface() string {
	return WleglInterface
}

func (obj *Wlegl) Version() uint32 {
	return WleglVersion
}

type HandleListener interface {
	AddFd(fd *os.File)
	Destroy()
}

type Handle struct {
	Listener HandleListener
	OnDelete func()

	state wire.State
	id    uint32
}

func NewHandle(state wire.State) *Handle {
	return &Handle{state: state}
}

func (obj *Handle) State() wire.State {
	return obj.state
}

func (obj *Handle) Dispatch(msg *wire.MessageBuffer) error {
	switch msg.Op() {
	case 0:
		fd := msg.ReadFile()
		if err := msg.Err(); err != nil {
			return err
		}
		if obj.Listener == nil {
			_ = fd.Close()
			return nil
		}
		obj.Listener.AddFd(fd)
		return nil

	case 1:
		if err := msg.Err(); err != nil {
			return err
		}
		if obj.Listener == nil {
			return nil
		}
		obj.Listener.Destroy()
		return nil
	}

	return wire.UnknownOpError{
		Interface: HandleInterface,
		Type:      "request",
		Op:        msg.Op(),
	}
}

func (obj *Handle) ID() uint32 {
	return obj.id
}

func (obj *Handle) SetID(id uint32) {
	obj.id = id
}

func (obj *Handle) Delete() {
	if obj.OnDelete != nil {
		obj.OnDelete()
	}
}

func (obj *Handle) String() string {
	return fmt.Sprintf("%v(%v)", HandleInterface, obj.id)
}

func (obj *Handle) MethodName(op uint16) string {
	switch op {
	case 0:
		return "add_fd"
	case 1:
		return "destroy"
	}
	return "unknown method"
}

func (obj *Handle) Interface() string {
	return HandleInterface
}

func (obj *Handle) Version() uint32 {
	return HandleVersion
}
