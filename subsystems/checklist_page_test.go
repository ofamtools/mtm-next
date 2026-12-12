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
	assertLabel := func(want string) {
		t.Helper()
		for _, node := range proto.UI().Project(screen).Nodes() {
			if node.Kind == "tree" {
				rows := decodeOutlineRows(t, node.Props["nodes"])
				if len(rows) == 1 && rows[0].Label == want {
					return
				}
				t.Fatalf("tree labels = %+v, want %q", rows, want)
			}
		}
		t.Fatal("checklist did not render as an outline")
	}
	assertLabel("☐ Verify release")
	screen = listKeys(t, proto, screen, "space")
	assertLabel("☑ Verify release")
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
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "outline.view"}), "value", "table")
	table, err := proto.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	items := collectionRegion(t, proto.UI().Mount(table))
	if items.ViewKey() != "table" {
		t.Fatalf("outline.view did not switch to table: %s", items.ViewKey())
	}
	assertTitles(t, items.Nav(), "Verify release", "Remove this item")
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

func TestChecklistOutlineReusedForTasks(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	root := mustCreate(t, proto.Records(), "task", values.Map{"title": "Release"}).Ref()
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Review", "parent": root})
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Unrelated"})
	page := mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: "checklist_items"})
	regions := page.Raw()["regions"].([]any)
	regions[1].(values.Map)["source"] = values.Map{"from": "query", "kind": "task"}
	mustSet(t, page, "regions", regions)
	opened, err := proto.UI().Open(values.Route{View: "checklist_items", Ref: &root})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(opened)
	assertTitles(t, collectionRegion(t, screen).Nav(), "Release", "Review")
	for _, node := range proto.UI().Project(screen).Nodes() {
		if node.Kind != "tree" {
			continue
		}
		rows := decodeOutlineRows(t, node.Props["nodes"])
		if len(rows) != 1 || rows[0].Label != "☐ Release" || len(rows[0].Children) != 1 || rows[0].Children[0].Label != "Review" {
			t.Fatalf("task hierarchy and level templates: %+v", rows)
		}
		return
	}
	t.Fatal("task outline was not rendered")
}
