package volume

type Channel interface {
	Level() int
	Set(int)
	Watch(func(int)) func()
}

type Service[S comparable] interface {
	Level(S) int
	Set(S, int)
	Watch(S, func(int)) func()
}

type channel[S comparable] struct {
	service Service[S]
	stream  S
}

func For[S comparable](service Service[S], stream S) Channel {
	return channel[S]{service: service, stream: stream}
}

func (v channel[S]) Level() int                     { return v.service.Level(v.stream) }
func (v channel[S]) Set(level int)                  { v.service.Set(v.stream, level) }
func (v channel[S]) Watch(changed func(int)) func() { return v.service.Watch(v.stream, changed) }

type Mutable interface {
	Channel
	Muted() bool
	Mute(on bool)
}

type MutableService[S comparable] interface {
	Service[S]
	Muted(S) bool
	Mute(S, bool)
}

type mutable[S comparable] struct {
	channel[S]
	service MutableService[S]
}

func Muting[S comparable](service MutableService[S], stream S) Mutable {
	return mutable[S]{channel: channel[S]{service: service, stream: stream}, service: service}
}

func (v mutable[S]) Muted() bool  { return v.service.Muted(v.stream) }
func (v mutable[S]) Mute(on bool) { v.service.Mute(v.stream, on) }

type Stepped interface {
	Step() int
	Set(int)
	WatchVolume(func(int)) func()
}

type stepped struct {
	service Stepped
	count   int
}

func Steps(service Stepped, count int) Channel {
	if count <= 0 {
		panic("volume: steps must be positive")
	}
	return stepped{service: service, count: count}
}
func (v stepped) Level() int    { return v.service.Step() * 100 / v.count }
func (v stepped) Set(level int) { v.service.Set((min(max(level, 0), 100)*v.count + 50) / 100) }
func (v stepped) Watch(changed func(int)) func() {
	return v.service.WatchVolume(func(step int) { changed(step * 100 / v.count) })
}
