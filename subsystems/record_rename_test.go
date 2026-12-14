package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestRecordRenameBindingGatedByTitleSchema(t *testing.T) {
	t.Parallel()
	p, _ := openConfiguredPrototype(t, t.TempDir())

	lane, err := p.Records().Create("lane", values.Map{"title": "Original Lane", "laneStatus": "planned"})
	if err != nil {
		t.Fatal(err)
	}
	tag, err := p.Records().Create("tag", values.Map{"name": "infra"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Noun WITH title in schema (lane): exposes record.rename and r opens Rename input + saves.
	lanePage, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "lane"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(lanePage)
	selectedLane, ok := collectionRegion(t, screen).Selected()
	if !ok {
		t.Fatal("missing selected lane in index")
	}
	screen = listKeys(t, p, screen, "r")
	region, ok := screen.Top().Page().FocusedRegion()
	if !ok {
		t.Fatal("missing focused region on lane index")
	}
	ti, hasInput := region.Input()
	if !hasInput || ti.Label() != "Rename" || ti.Value() != selectedLane.Title() {
		t.Fatalf("expected Rename input prefilled with %q, got hasInput=%v label=%q value=%q", selectedLane.Title(), hasInput, ti.Label(), ti.Value())
	}
	screen = listKeys(t, p, screen, "ctrl+u")
	screen = prototypeKey(t, p, screen, "paste", "Renamed Lane")
	screen = listKeys(t, p, screen, "enter")
	loadedLane, err := p.Records().Load(selectedLane.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if got := loadedLane.Title(); got != "Renamed Lane" {
		t.Fatalf("lane title after r rename = %q, want %q", got, "Renamed Lane")
	}

	// 2. Noun WITH title on Show/detail page: r also works.
	showPage, err := p.UI().Open(values.Route{View: "show", Ref: &values.Ref{Kind: lane.Ref().Kind, ID: lane.Ref().ID}})
	if err != nil {
		t.Fatal(err)
	}
	showScreen := p.UI().Mount(showPage)
	showScreen = listKeys(t, p, showScreen, "r")
	showScreen = listKeys(t, p, showScreen, "ctrl+u")
	showScreen = prototypeKey(t, p, showScreen, "paste", "Renamed From Show")
	showScreen = listKeys(t, p, showScreen, "enter")
	loadedLane, err = p.Records().Load(lane.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if got := loadedLane.Title(); got != "Renamed From Show" {
		t.Fatalf("lane title after Show r rename = %q, want %q", got, "Renamed From Show")
	}

	// 3. Noun WITHOUT title in schema (tag): does NOT expose record.rename and r does NOT open Rename input.
	tagPage, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "tag"}})
	if err != nil {
		t.Fatal(err)
	}
	tagScreen := p.UI().Mount(tagPage)
	loadedTag, err := p.Records().Load(tag.Ref())
	if err != nil {
		t.Fatal(err)
	}
	var tagCaps []string
	for _, c := range loadedTag.Capabilities() {
		tagCaps = append(tagCaps, c.Name)
	}
	if slices.Contains(tagCaps, "record.rename") {
		t.Fatalf("tag without title schema field should not expose record.rename: %v", tagCaps)
	}
	tagAfter := listKeys(t, p, tagScreen, "r")
	if reg, ok := tagAfter.Top().Page().FocusedRegion(); ok {
		if ti, has := reg.Input(); has {
			t.Fatalf("pressing r on tag opened unexpected input: label=%q value=%q", ti.Label(), ti.Value())
		}
	}
}
