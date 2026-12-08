package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestCollectionPagesOpenFullWidth(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	for _, view := range []string{"index", "inbox", "queue", "reminders", "refiner", "checklists", "review_deck", "ai_tools"} {
		t.Run(view, func(t *testing.T) {
			page, err := proto.UI().Open(values.Route{View: view})
			if err != nil {
				t.Fatal(err)
			}
			regions := page.Regions()
			if len(regions) != 1 || regions[0].Kind() != values.RegionList || regions[0].ViewKey() != "table" {
				t.Fatalf("%s default regions = %+v", view, regions)
			}
		})
	}
	if got := proto.Config().Settings().Int("index.listWidth", 0); got != 70 {
		t.Fatalf("index.listWidth default = %d, want 70", got)
	}
}

func TestIndexViewAndStyleCycles(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, "")
	page, err := proto.UI().Open(values.Route{View: "index"})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	for _, view := range []string{"cards", "tree", "table"} {
		screen = listKeys(t, proto, screen, "g", "V")
		assertViewStyle(t, screen, view, "sheet", "View: "+view)
	}
	for _, style := range []string{"compact", "editorial", "sheet"} {
		screen = listKeys(t, proto, screen, "g", "S")
		assertViewStyle(t, screen, "table", style, "Style: "+style)
	}
}

func TestShowViewAndStyleCycles(t *testing.T) {
	t.Parallel()
	proto, tasks := openConfiguredPrototype(t, "")
	ref := tasks[0].Ref()
	page, err := proto.UI().Open(values.Route{View: "show", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	assertViewStyle(t, screen, "show", "dossier", "")
	for _, chord := range []string{"S", "V"} {
		for _, style := range []string{"grid", "strip", "dossier"} {
			screen = listKeys(t, proto, screen, "g", chord)
			assertViewStyle(t, screen, "show", style, "")
		}
	}
}

func assertViewStyle(t *testing.T, screen values.Screen, view, style, toast string) {
	t.Helper()
	_, region := screen.Top().Page().FocusedLeaf()
	if gotView, gotStyle := region.ViewKey(), region.ViewStyle(); gotView != view || gotStyle != style {
		t.Fatalf("view/style = %s/%s, want %s/%s; notifications = %+v", gotView, gotStyle, view, style, screen.Notifications())
	}
	if toast != "" && !slices.ContainsFunc(screen.Notifications(), func(entry values.Toast) bool { return entry.Message == toast }) {
		t.Fatalf("notifications = %+v, want %q", screen.Notifications(), toast)
	}
}
