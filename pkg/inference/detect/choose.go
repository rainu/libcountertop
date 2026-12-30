package detect

import (
	"log/slog"
	"sync"

	"github.com/ygelfand/libcountertop/pkg/inference/wake"
)

type Slots interface {
	Use(int, wake.Model) error
	Clear(int)
	Loaded(int) (wake.Model, bool)
}

type Chooser struct {
	Engine  Slots
	Count   int
	Pending func(id string) bool

	mu     sync.Mutex
	parked map[int]wake.Model
}

func (c *Chooser) Choose(models []wake.Model, ids []string) (accepted []string, loaded []int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.parked == nil {
		c.parked = map[int]wake.Model{}
	}
	accepted = make([]string, c.Count)
	for slot := range c.Count {
		if slot >= len(ids) || ids[slot] == "" {
			c.Engine.Clear(slot)
			delete(c.parked, slot)
			continue
		}
		id := ids[slot]

		if c.Pending != nil && c.Pending(id) {
			if was, ok := c.Engine.Loaded(slot); ok && was.ID != id {
				c.parked[slot] = was
			}
			c.Engine.Clear(slot)
			slog.Info("waiting for a wake word to download", "slot", slot+1, "id", id)
			accepted[slot] = id
			continue
		}

		m, ok := wake.Find(models, id)
		if !ok {
			slog.Warn("a chosen wake word is not on the device", "slot", slot+1, "id", id)
		} else if err := c.Engine.Use(slot, m); err != nil {
			slog.Error("loading a wake word failed", "slot", slot+1, "id", m.ID, "err", err)
		} else {
			accepted[slot] = m.ID
			loaded = append(loaded, slot)
			delete(c.parked, slot)
			continue
		}

		if was, ok := c.parked[slot]; ok {
			delete(c.parked, slot)
			if err := c.Engine.Use(slot, was); err == nil {
				slog.Info(
					"putting back the wake word that was running",
					"slot",
					slot+1,
					"id",
					was.ID,
				)
				accepted[slot] = was.ID
				loaded = append(loaded, slot)
			}
			continue
		}
		if was, ok := c.Engine.Loaded(slot); ok {
			slog.Info("keeping the wake word already running", "slot", slot+1, "id", was.ID)
			accepted[slot] = was.ID
			loaded = append(loaded, slot)
		}
	}
	return accepted, loaded
}

func LogInstalled(ours []wake.Model) {
	slog.Info("wake words installed", "count", len(ours),
		"openwakeword", len(wake.OfKind(ours, wake.KindOpenWakeWord)),
		"microwakeword", len(wake.OfKind(ours, wake.KindMicroWakeWord)),
		"pryon", len(wake.OfKind(ours, wake.KindPryon)),
		"gemini", len(wake.OfKind(ours, wake.KindGemini)))
}
