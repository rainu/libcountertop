package schema

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/settings/storage"
)

type product struct {
	Shared
	Own int `json:"own"`
}

func TestSharedFlattensIntoTheEmbeddingStruct(t *testing.T) {
	data, err := json.Marshal(product{Shared: DefaultShared()})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	want := []string{
		"access",
		"airplay",
		"alerts",
		"api",
		"apps",
		"bluetooth",
		"calendar",
		"call",
		"camera",
		"cameras",
		"cast",
		"certs",
		"clock",
		"dashboards",
		"diag",
		"dial",
		"doorbell",
		"feedback",
		"frontend",
		"home",
		"home_alarm",
		"idle",
		"iptv",
		"lock",
		"lovelace",
		"mealie",
		"media",
		"network",
		"own",
		"photos",
		"poster",
		"radio",
		"rtsp",
		"screen",
		"sendspin",
		"stremio",
		"thermostat",
		"time",
		"todo",
		"tv",
		"twitch",
		"update",
		"visual",
		"voice",
		"wake",
		"weather",
	}
	got := make([]string, 0, len(top))
	for key := range top {
		got = append(got, key)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("top-level keys = %v, want %v", got, want)
	}
}

func TestSectionsReachTheSharedFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st, err := storage.Load(path, product{Shared: DefaultShared()}, nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	sections := NewSections(
		func() *storage.Store[product] { return st },
		func(p *product) *Shared { return &p.Shared },
	)

	if err := sections.Writer().API().Adopted(true); err != nil {
		t.Fatalf("Adopted: %v", err)
	}
	if !sections.API.Read().Adopted {
		t.Error("the API section did not read back the write")
	}

	again, err := storage.Load(path, product{Shared: DefaultShared()}, nil)
	if err != nil {
		t.Fatalf("reloading: %v", err)
	}
	if !again.Get().API.Adopted {
		t.Error("the write did not reach the file")
	}
}

func TestSharedCloneOwnsCalendarColors(t *testing.T) {
	original := DefaultShared()
	original.Calendar.Colors = map[string]string{"calendar.synthetic": "#123456"}
	copy := original.Clone()
	copy.Calendar.Colors["calendar.synthetic"] = "#abcdef"
	if original.Calendar.Colors["calendar.synthetic"] != "#123456" {
		t.Fatal("calendar snapshot changed stored colors")
	}
}
