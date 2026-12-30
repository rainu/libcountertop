package customdashboards

import "testing"

type cover struct{ whole bool }

func (c *cover) Covers() bool { return c.whole }

func opens(t *testing.T, d *Dashboards) *Dashboard {
	t.Helper()
	b := d.list[0]
	d.o.Shell.Push(b)
	b.page.Set(true)
	t.Cleanup(func() { b.page.Set(false) })
	return b
}

func state(t *testing.T, when string, b *Dashboard, on, shown bool) {
	t.Helper()
	if b.page.On() != on || b.page.Shown() != shown {
		t.Fatalf("%s: loaded %t, drawing %t; want %t, %t",
			when, b.page.On(), b.page.Shown(), on, shown)
	}
}

func TestLeavingClosesAPageByDefault(t *testing.T) {
	d := rig(t)
	change(t, d, "custom1_dashboard", "energy")
	b := opens(t, d)
	d.o.Shell.Remove(b)
	state(t, "left", b, false, true)
}

func TestAKeptPageStaysLoaded(t *testing.T) {
	d := rig(t)
	change(t, d, "custom1_dashboard", "energy")
	change(t, d, "custom1_kept", "on")
	b := opens(t, d)
	state(t, "open", b, true, true)

	over := &cover{whole: true}
	d.o.Shell.Push(over)
	state(t, "covered", b, true, false)
	d.o.Shell.Remove(over)
	state(t, "uncovered", b, true, true)

	d.o.Shell.Remove(b)
	state(t, "left", b, true, false)
	d.o.Shell.Push(b)
	state(t, "reopened", b, true, true)
}

func TestAKeptPageRestsUnderAStackOfViews(t *testing.T) {
	d := rig(t)
	change(t, d, "custom1_dashboard", "energy")
	change(t, d, "custom1_kept", "on")
	b := opens(t, d)
	d.o.Shell.Push(&cover{})
	state(t, "partly covered", b, true, true)
	d.o.Shell.Push(&cover{whole: true})
	state(t, "covered", b, true, false)
}

func TestTurningKeptOffClosesAHiddenPage(t *testing.T) {
	d := rig(t)
	change(t, d, "custom1_dashboard", "energy")
	change(t, d, "custom1_kept", "on")
	b := opens(t, d)
	change(t, d, "custom1_kept", "off")
	state(t, "turned off while open", b, true, true)

	change(t, d, "custom1_kept", "on")
	d.o.Shell.Remove(b)
	change(t, d, "custom1_kept", "off")
	state(t, "turned off while hidden", b, false, true)
}

func TestRemovingASlotClosesItsKeptPage(t *testing.T) {
	d := rig(t)
	change(t, d, "custom1_dashboard", "energy")
	change(t, d, "custom1_kept", "on")
	b := opens(t, d)
	d.o.Shell.Remove(b)
	change(t, d, "custom1_dashboard", "")
	if b.page.On() {
		t.Fatal("a removed dashboard is still loaded")
	}
	if len(d.o.Shell.Views()) != 0 || d.list[0] != nil {
		t.Fatal("the slot is still there")
	}
}
