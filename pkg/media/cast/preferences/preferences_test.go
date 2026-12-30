package preferences

import (
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestProviderReadsLiveSettingsAndSavesThroughProduct(t *testing.T) {
	live := Settings{YouTube: YouTube{Skip: []string{"intro"}}}
	var saved []string
	p := Provider{
		Read:   func() Settings { return live },
		Prefix: "speaker",
		Save: func(d string, m, v, tv schema.LoungeScreen) error {
			saved = []string{d, m.ID, v.ID, tv.ID, tv.Secret}
			return nil
		},
	}
	if !slices.Equal(p.Settings().YouTube.Skip, []string{"intro"}) {
		t.Fatal(p.Settings())
	}
	live.YouTube.Skip = []string{"outro"}
	if !slices.Equal(p.Settings().YouTube.Skip, []string{"outro"}) {
		t.Fatal("cached preferences")
	}
	tv := schema.LoungeScreen{ID: "t", Secret: "s"}
	if err := p.SaveScreens(
		"d",
		schema.LoungeScreen{ID: "m"},
		schema.LoungeScreen{ID: "v"},
		tv,
	); err != nil ||
		len(saved) != 5 || saved[3] != "t" ||
		saved[4] != "s" {
		t.Fatal(saved, err)
	}
	if p.RequestIDPrefix() != "speaker" {
		t.Fatal(p.RequestIDPrefix())
	}
}

func TestAnEmptyProviderFallsBackToDefaults(t *testing.T) {
	var p Provider
	if !slices.Equal(p.Settings().YouTube.Skip, []string{"sponsor"}) ||
		p.RequestIDPrefix() != "countertop" {
		t.Fatal(p.Settings(), p.RequestIDPrefix())
	}
	if err := p.SaveScreens(
		"d",
		schema.LoungeScreen{},
		schema.LoungeScreen{},
		schema.LoungeScreen{},
	); err != nil {
		t.Fatal(err)
	}
}
