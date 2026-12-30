package xtream

import (
	"slices"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

func TestSharedPrefix(t *testing.T) {
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{[]string{"USA | NICK JR", "USA | NICKTOONS"}, "USA |"},
		{[]string{"UK: BBC One", "UK: ITV"}, "UK:"},
		{[]string{"USA | A&E", "CA | CTV"}, ""},
		{[]string{"USA | NBC | EAST", "USA | NBC | WEST"}, "USA | NBC |"},
		{[]string{"USA | NBC", "USA |"}, ""},
		{[]string{"CNN", "CNBC"}, ""},
		{[]string{"USA | A&E"}, ""},
	} {
		if got := SharedPrefix(tc.names); got != tc.want {
			t.Errorf("SharedPrefix(%q) = %q, want %q", tc.names, got, tc.want)
		}
	}
	if got := Shown("USA | NICK JR", "USA |"); got != "NICK JR" {
		t.Errorf("Shown = %q, want NICK JR", got)
	}
}

func cats(names ...string) []Category {
	out := make([]Category, len(names))
	for i, n := range names {
		out[i] = Category{ID: n, Name: n}
	}
	return out
}

func labels(nodes []*Node) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.Label
	}
	return out
}

func sample() *Node {
	return Tree(cats(
		"VIP | LA LIGA", "EU | FR | NEWS", "EU | FR | SPORTS", "EU | UK | NEWS",
		"EU | BELGIUM", "AM | USA | NFL", "CNN",
	))
}

func TestEveryBarIsALevel(t *testing.T) {
	root := sample()
	if got := labels(root.Children); !slices.Equal(got, []string{"VIP", "EU", "AM", "CNN"}) {
		t.Fatalf("top %q", got)
	}
	eu := root.Children[1]
	if got := labels(eu.Children); !slices.Equal(got, []string{"FR", "UK", "BELGIUM"}) {
		t.Errorf("EU %q", got)
	}
	if fr := eu.Children[0]; fr.Path != "EU | FR" || len(fr.Children) != 2 ||
		!fr.Children[0].Leaf() {
		t.Errorf("FR %+v", fr)
	}
}

func TestSpacingAndNoBreakSpacesMakeOnePath(t *testing.T) {
	root := Tree(cats("EU|FR | NEWS", "EU | FR | CINEMA", "AM | USA | NFL"))
	fr := root.Children[0].Children[0]
	if fr.Path != "EU | FR" || len(fr.Children) != 2 || fr.Children[1].Path != "EU | FR | CINEMA" {
		t.Errorf("got %+v", fr)
	}
}

func TestALevelEveryCategorySharesIsNotShownButStaysInThePath(t *testing.T) {
	root := Tree(cats("VOD | EN | COMEDY", "VOD | EN | DRAMA", "VOD | SPANISH"))
	if got := labels(root.Children); !slices.Equal(got, []string{"EN", "SPANISH"}) {
		t.Fatalf("top %q", got)
	}
	if root.Children[0].Path != "VOD | EN" {
		t.Errorf("path %q", root.Children[0].Path)
	}
}

func TestEverythingShowsUntilSomethingIsSwitchedOff(t *testing.T) {
	root := sample()
	var p schema.IPTVPick
	if st, on, of := root.State(p); st != AllOn || on != of || of != 7 {
		t.Errorf("state %v %d of %d", st, on, of)
	}
}

func TestSwitchingAGroupOffSwitchesOffEverythingUnderIt(t *testing.T) {
	root := sample()
	p := Flip(schema.IPTVPick{}, "EU", false)
	for _, path := range []string{"EU | FR | NEWS", "EU | UK | NEWS", "EU | BELGIUM"} {
		if Shows(p, path) {
			t.Errorf("%s still shown", path)
		}
	}
	if !Shows(p, "VIP | LA LIGA") || !Shows(p, "CNN") {
		t.Error("outside EU went off")
	}
	if st, _, _ := root.Children[1].State(p); st != AllOff {
		t.Errorf("EU %v", st)
	}
	if st, on, _ := root.State(p); st != SomeOn || on != 3 {
		t.Errorf("everything %v %d", st, on)
	}
}

func TestSwitchingOnInsideAnOffGroupShowsJustThatBranch(t *testing.T) {
	root := sample()
	p := Flip(Flip(schema.IPTVPick{}, "EU", false), "EU | FR", true)
	if !Shows(p, "EU | FR | NEWS") || Shows(p, "EU | UK | NEWS") {
		t.Errorf("pick %+v", p)
	}
	if st, _, _ := root.Children[1].State(p); st != SomeOn {
		t.Errorf("EU %v", st)
	}
}

func TestSwitchingEverythingOffAndOnAgain(t *testing.T) {
	p := Flip(schema.IPTVPick{}, "", false)
	if Shows(p, "CNN") || Shows(p, "EU | FR | NEWS") {
		t.Errorf("off %+v", p)
	}
	p = Flip(Flip(p, "EU | FR", true), "", true)
	if len(p.On) != 0 || len(p.Off) != 0 {
		t.Errorf("back on left %+v", p)
	}
}

func TestFlippingANodeForgetsTheFlipsUnderIt(t *testing.T) {
	p := Flip(Flip(schema.IPTVPick{}, "EU | FR", false), "EU | UK | NEWS", false)
	p = Flip(p, "EU", false)
	if !slices.Equal(p.Off, []string{"EU"}) || len(p.On) != 0 {
		t.Errorf("pick %+v", p)
	}
	p = Flip(p, "EU", true)
	if len(p.Off) != 0 || len(p.On) != 0 {
		t.Errorf("on again %+v", p)
	}
}

func TestANewCategoryFollowsItsNearestSwitch(t *testing.T) {
	p := Flip(Flip(schema.IPTVPick{}, "EU", false), "EU | FR", true)
	if !Shows(p, "EU | FR | CINEMA") || Shows(p, "EU | DE | NEWS") || !Shows(p, "AS | IN | HINDI") {
		t.Errorf("pick %+v", p)
	}
}

func TestPickedKeepsOnlyShownBranches(t *testing.T) {
	root := sample()
	got := root.Picked(Flip(schema.IPTVPick{}, "EU | UK", false))
	eu := got.Children[1]
	if !slices.Equal(labels(eu.Children), []string{"FR", "BELGIUM"}) {
		t.Errorf("EU %q", labels(eu.Children))
	}
	if none := root.Picked(Flip(schema.IPTVPick{}, "", false)); len(none.Children) != 0 {
		t.Errorf("all off kept %q", labels(none.Children))
	}
}

func TestTrailWalksFromTheTop(t *testing.T) {
	root := sample()
	trail := root.Trail("EU | FR")
	if got := labels(trail); !slices.Equal(got, []string{"", "EU", "FR"}) {
		t.Errorf("trail %q", got)
	}
	if root.Trail("EU | XX") != nil {
		t.Error("found a path that is not there")
	}
}

func TestMatchingKeepsHitsAndTheirParents(t *testing.T) {
	got := sample().Matching("news")
	if !slices.Equal(labels(got.Children), []string{"EU"}) ||
		!slices.Equal(labels(got.Children[0].Children), []string{"FR", "UK"}) {
		t.Errorf("got %q", labels(got.Children))
	}
	if fr := sample().Matching("fr"); len(fr.Children[0].Children[0].Children) != 2 {
		t.Error("a matching group lost its categories")
	}
}

func TestChannelsOutsideThePickAreLeftOut(t *testing.T) {
	paths := LeafPaths(Tree(cats("EU | FR | NEWS", "EU | UK | NEWS", "AM | NFL")))
	all := []Channel{
		{ID: 1, Name: "France 24", Category: "EU | FR | NEWS"},
		{ID: 2, Name: "BBC News", Category: "EU | UK | NEWS"},
	}
	offered := pickedChannels(all, paths, Flip(schema.IPTVPick{}, "EU | UK", false))
	if len(offered) != 1 || offered[0].ID != 1 {
		t.Fatalf("offered %+v", offered)
	}
	if got := FavoritesOf(offered, []string{"2", "1"}); len(got) != 1 || got[0].ID != 1 {
		t.Errorf("favorites %+v", got)
	}
}

func TestStarredChannelsComeFirstThenTheRestInOrder(t *testing.T) {
	got := StarredFirst([]Channel{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}, []string{"3", "9", "1"})
	ids := make([]int64, len(got))
	for i, c := range got {
		ids[i] = c.ID
	}
	if !slices.Equal(ids, []int64{3, 1, 2, 4}) {
		t.Errorf("got %v", ids)
	}
}

func TestArrangingFavoritesKeepsHiddenOnesInTheirPlaces(t *testing.T) {
	for _, c := range []struct {
		saved, shown, want []string
	}{
		{[]string{"1", "2", "3"}, []string{"3", "1", "2"}, []string{"3", "1", "2"}},
		{[]string{"1", "9", "2", "3"}, []string{"3", "2", "1"}, []string{"3", "9", "2", "1"}},
		{[]string{"1", "2"}, []string{"2", "7", "1"}, []string{"2", "1"}},
		{[]string{"1", "2", "3"}, []string{"2"}, []string{"1", "2", "3"}},
	} {
		if got := arranged(c.saved, c.shown); !slices.Equal(got, c.want) {
			t.Errorf("saved %v shown %v: got %v, want %v", c.saved, c.shown, got, c.want)
		}
	}
}

func TestFavoritesKeepTheOrderTheyWereStarredIn(t *testing.T) {
	got := FavoritesOf([]Channel{{ID: 1}, {ID: 2}, {ID: 3}}, []string{"3", "1"})
	if len(got) != 2 || got[0].ID != 3 || got[1].ID != 1 {
		t.Errorf("got %+v", got)
	}
}
