package detect

import (
	"errors"
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/inference/wake"
)

type fakeSlots struct {
	used    map[int]string
	cleared []int
	refuse  string
}

func (f *fakeSlots) Use(n int, m wake.Model) error {
	if m.ID == f.refuse {
		return errors.New("refused")
	}
	f.used[n] = m.ID
	return nil
}

func (f *fakeSlots) Clear(n int) {
	f.cleared = append(f.cleared, n)
	delete(f.used, n)
}

func (f *fakeSlots) Loaded(n int) (wake.Model, bool) {
	id, ok := f.used[n]
	return wake.Model{ID: id}, ok
}

func TestChooseKeepsEachWordInItsSlot(t *testing.T) {
	f := &fakeSlots{used: map[int]string{}, refuse: "broken"}
	models := []wake.Model{{ID: "a"}, {ID: "b"}, {ID: "broken"}}

	c := &Chooser{Engine: f, Count: 5}
	accepted, loaded := c.Choose(models, []string{"", "b", "missing", "broken"})

	if !slices.Equal(accepted, []string{"", "b", "", "", ""}) {
		t.Errorf("accepted %q", accepted)
	}
	if !slices.Equal(loaded, []int{1}) {
		t.Errorf("loaded %v, want [1]", loaded)
	}
	if !slices.Equal(f.cleared, []int{0, 4}) {
		t.Errorf("cleared %v", f.cleared)
	}
}

func TestAWordThatWillNotLoadKeepsTheOneRunning(t *testing.T) {
	f := &fakeSlots{used: map[int]string{0: "a", 1: "b"}, refuse: "broken"}
	models := []wake.Model{{ID: "a"}, {ID: "b"}, {ID: "broken"}}

	c := &Chooser{Engine: f, Count: 2}
	accepted, loaded := c.Choose(models, []string{"broken", "missing"})

	if !slices.Equal(accepted, []string{"a", "b"}) {
		t.Errorf("accepted %q, want the words already running", accepted)
	}
	if !slices.Equal(loaded, []int{0, 1}) {
		t.Errorf("loaded %v, want [0 1]", loaded)
	}
	if len(f.cleared) > 0 {
		t.Errorf("cleared %v, want nothing", f.cleared)
	}
}

func TestAWordStillDownloadingLeavesItsSlotEmptyAndComesInWhenReady(t *testing.T) {
	f := &fakeSlots{used: map[int]string{0: "a"}}
	pending := map[string]bool{"new": true}
	c := &Chooser{Engine: f, Count: 1, Pending: func(id string) bool { return pending[id] }}

	accepted, loaded := c.Choose([]wake.Model{{ID: "a"}}, []string{"new"})
	if !slices.Equal(accepted, []string{"new"}) || len(loaded) != 0 {
		t.Fatalf("accepted %q loaded %v while downloading", accepted, loaded)
	}
	if _, ok := f.used[0]; ok {
		t.Fatalf("slot still running %q while its word downloads", f.used[0])
	}

	delete(pending, "new")
	accepted, _ = c.Choose([]wake.Model{{ID: "a"}, {ID: "new"}}, []string{"new"})
	if !slices.Equal(accepted, []string{"new"}) || f.used[0] != "new" {
		t.Errorf("accepted %q running %q after the download", accepted, f.used[0])
	}
}

func TestAFailedDownloadPutsBackTheWordThatWasRunning(t *testing.T) {
	f := &fakeSlots{used: map[int]string{0: "a"}}
	pending := map[string]bool{"new": true}
	c := &Chooser{Engine: f, Count: 1, Pending: func(id string) bool { return pending[id] }}

	c.Choose([]wake.Model{{ID: "a"}}, []string{"new"})
	c.Choose([]wake.Model{{ID: "a"}}, []string{"new"})
	delete(pending, "new")
	accepted, loaded := c.Choose([]wake.Model{{ID: "a"}}, []string{"new"})

	if !slices.Equal(accepted, []string{"a"}) || !slices.Equal(loaded, []int{0}) ||
		f.used[0] != "a" {
		t.Errorf("accepted %q loaded %v running %q", accepted, loaded, f.used[0])
	}
}
