package playerview

import (
	"log/slog"
	"sync"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/ui"
)

type largeCover struct {
	mu  sync.Mutex
	id  uint64
	img *ui.Image
}

func (c *largeCover) picture(raw []byte, id uint64) *ui.Image {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(raw) == 0 {
		c.release()
		return nil
	}
	if id == c.id {
		return c.img
	}
	c.release()
	img, err := ui.Decode(raw)
	if err != nil {
		slog.Warn("a cover would not decode", "bytes", len(raw), "err", err)
	}
	c.id, c.img = id, img
	return img
}

func (c *largeCover) release() {
	if c.img != nil {
		for _, kind := range []string{stillKind, squaredKind, backdropKind} {
			gogui.DropImage(imageKey(kind, c.img))
		}
	}
	c.id, c.img = 0, nil
}
