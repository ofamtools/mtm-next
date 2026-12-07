package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestChecklistPagePersistsKeyboardChanges(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	screen := pickPrototypePage(t, proto, mountPickerOrigin(t, proto), "checklists")
	screen = fillCanvasInput(t, proto, screen, "a", "Release checklist")
	assertSelection(t, collectionRegion(t, screen).Nav(), "Release checklist")
	screen = listKeys(t, proto, screen, "enter")
	route := screen.ActiveRoute()
	if route.View != "checklist_items" || route.Ref == nil {
		t.Fatalf("Enter did not open checklist items: %s", screen.FormatSummary())
	}

	screen = fillCanvasInput(t, proto, screen, "a", "Verify release")
	assertSelection(t, collectionRegion(t, screen).Nav(), "Verify release")
	screen = listKeys(t, proto, screen, "space")
	assertChecked := func(screen values.Screen, want bool) {
		t.Helper()
		item, _ := collectionRegion(t, screen).Nav().Selected()
		if checked, ok := item.Field("checked").AsBool(); !ok || checked != want {
			t.Fatalf("selected item checked = %v (present %v), want %v", checked, ok, want)
		}
	}
	assertChecked(screen, true)
	screen = listKeys(t, proto, screen, "x")
	assertChecked(screen, false)
	screen = listKeys(t, proto, screen, "x")
	screen = fillCanvasInput(t, proto, screen, "a", "Remove this item")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Verify release", "Remove this item")
	screen = listKeys(t, proto, screen, "j", "d")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Verify release")

	reopened, err := data.Open(store.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	fresh := subsystems.NewPrototype(reopened, nil)
	page, err := fresh.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	screen = fresh.UI().Mount(page)
	assertTitles(t, collectionRegion(t, screen).Nav(), "Verify release")
	assertChecked(screen, true)
	checklist, err := fresh.Checklists().Open(*route.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if progress := checklist.Progress(); progress.DoneCount() != 1 || progress.TotalCount() != 1 || checklist.Status() != "done" {
		t.Fatalf("persisted checklist = %s, %s", progress.Label(), checklist.Status())
	}
}
