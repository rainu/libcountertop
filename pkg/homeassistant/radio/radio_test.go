package radio

import (
	"encoding/json"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/homeassistant"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type section struct{ saved schema.Radio }

func (s *section) Read() schema.Radio { return s.saved }

func (s *section) Update(change func(*schema.Radio)) error {
	change(&s.saved)
	return nil
}

func TestAStationThatWillNotPlayCanBeUnstarred(t *testing.T) {
	dead := schema.Station{ID: "media-source://radio_browser/dead", Title: "FIP"}
	live := schema.Station{ID: "media-source://radio_browser/live", Title: "France Info"}
	s := &section{schema.Radio{
		Favorites: []schema.Station{dead, live}, Last: live.ID, LastTitle: live.Title,
	}}
	ha := homeassistant.New(homeassistant.Settings{})
	defer ha.Close()
	r := New(Options{Controller: ha, MAC: func() string { return "" }, Settings: s})

	if err := r.Play(dead); err == nil {
		t.Fatal("playing with no Home Assistant gave no error")
	}
	if got := r.Settings(); got.Last != dead.ID || got.LastTitle != dead.Title {
		t.Fatalf("selected %q %q, want the station that was tapped", got.Last, got.LastTitle)
	}
	if err := r.Favorite(dead); err != nil {
		t.Fatal(err)
	}
	if got := r.Settings(); got.Favorite(dead.ID) || !got.Favorite(live.ID) {
		t.Errorf("favorites %+v, want only %s", got.Favorites, live.Title)
	}
}

func TestParse(t *testing.T) {
	raw := json.RawMessage(`{"t": "Popular", "n": 3, "i": [
		["Jazz FM", "media-source://radio_browser/abc", true, false, "https://x/logo.png"],
		["By Category", "media-source://radio_browser/tag", false, true, ""],
		["broken", "", true, false, ""],
		["short"]
	]}`)
	got, err := parse(raw)
	if err != nil {
		t.Fatalf("parse gave %v", err)
	}
	want := Page{Title: "Popular", Total: 3, Items: []Item{
		{
			Title:    "Jazz FM",
			ID:       "media-source://radio_browser/abc",
			Playable: true,
			Thumb:    "https://x/logo.png",
		},
		{Title: "By Category", ID: "media-source://radio_browser/tag", Expandable: true},
	}}
	if got.Title != want.Title || got.Total != want.Total || len(got.Items) != len(want.Items) {
		t.Fatalf("parse = %+v, want %+v", got, want)
	}
	for i := range want.Items {
		if got.Items[i] != want.Items[i] {
			t.Errorf("item %d = %+v, want %+v", i, got.Items[i], want.Items[i])
		}
	}
	if _, err := parse(json.RawMessage(`[]`)); err == nil {
		t.Error("parse of a list gave no error")
	}
}
