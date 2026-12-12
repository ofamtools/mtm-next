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

	fresh, screen := reopenChecklist(t, store.DBPath(), route)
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
	items := regions[1].(values.Map)
	items["source"] = values.Map{"from": "query", "kind": "task"}
	outline := items["outline"].(values.Map)
	outline["levelConfigs"] = []any{values.Map{"templateRef": "checklist.item"}}
	outline["defaultConfig"] = values.Map{"templateRef": "record.title"}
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

func TestChecklistOutlineKeyboard(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	screen := pickPrototypePage(t, proto, mountPickerOrigin(t, proto), "checklists")
	screen = fillCanvasInput(t, proto, screen, "a", "Release")
	screen = listKeys(t, proto, screen, "enter")
	route := screen.ActiveRoute()
	other := mustCreate(t, proto.Records(), "checklist", values.Map{"title": "Other"})
	unrelated := mustCreate(t, proto.Records(), "checklist_item", values.Map{"title": "Outside", "parent": other.Ref(), "order": 7})
	screen, _ = insertOutlineRow(t, proto, screen, "o", "Prepare")
	screen, _ = insertOutlineRow(t, proto, screen, "A", "Sign")
	screen, _ = insertOutlineRow(t, proto, screen, "O", "Build")
	screen, _ = insertOutlineRow(t, proto, screen, "o", "Test")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Prepare", "Build", "Test", "Sign")
	if saved := loadPrototypeRecord(t, proto, *route.Ref); saved.Field("totalCount").DisplayText() != "4" {
		t.Errorf("total after inline inserts = %s", saved.Field("totalCount").DisplayText())
	}
	screen = listKeys(t, proto, screen, "K")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Prepare", "Test", "Build", "Sign")
	screen = listKeys(t, proto, screen, "shift+tab")
	if rows := assertInlineOutlineTree(t, proto, screen, 3); len(rows) != 2 || rows[1].Label != "☐ Test" {
		t.Fatalf("outdent: %+v", rows)
	}
	screen = listKeys(t, proto, screen, "tab", "r")
	assertOutlineInput(t, screen, "Test")
	screen = listKeys(t, proto, screen, "ctrl+u")
	screen = submitOutlineInput(t, proto, screen, "Verify")
	screen = listKeys(t, proto, screen, "space", "g", "g", "z", "a")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Prepare")
	screen = listKeys(t, proto, screen, "z", "a", "x")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Prepare", "Build", "Sign", "Verify")

	fresh, screen := reopenChecklist(t, store.DBPath(), route)
	rows := assertInlineOutlineTree(t, fresh, screen, 0)
	if len(rows) != 1 || rows[0].Label != "☑ Prepare" || len(rows[0].Children) != 3 || rows[0].Children[2].Label != "☑ Verify" {
		t.Fatalf("reopened: %+v", rows)
	}
	checklist, err := fresh.Checklists().Open(*route.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if progress := checklist.Progress(); progress.DoneCount() != 2 || progress.TotalCount() != 4 {
		t.Fatalf("progress: %s", progress.Label())
	}
	if saved := loadPrototypeRecord(t, fresh, unrelated.Ref()); saved.Field("order").DisplayText() != "7" {
		t.Fatal("outline reordered an item in another checklist")
	}
	screen = listKeys(t, fresh, screen, "d")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Build", "Sign", "Verify")
}

func reopenChecklist(t *testing.T, dbPath string, route values.Route) (*subsystems.Prototype, values.Screen) {
	t.Helper()
	reopened, err := data.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	fresh := subsystems.NewPrototype(reopened, nil)
	page, err := fresh.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	return fresh, fresh.UI().Mount(page)
}

func TestChecklistOutlineInsertAfterSortedRefresh(t *testing.T) {
	for _, source := range []string{"related", "query"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			store, proto := openPrototypeStore(t)
			root := mustCreate(t, proto.Records(), "checklist", values.Map{"title": "Release"}).Ref()
			// Storage order is the reverse of the saved outline order.
			last := mustCreate(t, proto.Records(), "checklist_item", values.Map{"parent": root, "title": "Build", "order": 2})
			mustCreate(t, proto.Records(), "checklist_item", values.Map{"parent": root, "title": "Review", "order": 1})
			cfg := mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: "checklist_items"})
			regions := cfg.Raw()["regions"].([]any)
			regions[1].(values.Map)["source"].(values.Map)["from"] = source
			mustSet(t, cfg, "regions", regions)
			route := values.Route{View: "checklist_items", Ref: &root}
			page, err := proto.UI().Open(route)
			if err != nil {
				t.Fatal(err)
			}
			screen := proto.UI().Mount(page)
			screen = commandCollection(t, proto, screen, "list.sortBy", values.Args{"field": "title"})
			mustSet(t, last, "title", "Publish")
			screen, _ = collectionEvent(t, proto, screen, values.LayoutEvent{})
			assertTitles(t, collectionRegion(t, screen).Nav(), "Publish", "Review")
			screen = commandCollection(t, proto, screen, "list.sortBy", values.Args{"field": ""})
			assertTitles(t, collectionRegion(t, screen).Nav(), "Review", "Publish")
			screen = commandCollection(t, proto, screen, "list.sortBy", values.Args{"field": "order"})
			screen = listKeys(t, proto, screen, "g", "g", "O", "T", "e", "s", "t")
			if rows := assertInlineOutlineTree(t, proto, screen, 0); rows[0].Label != "Test▌" {
				t.Fatalf("draft: %+v", rows)
			}
			screen = listKeys(t, proto, screen, "enter")
			assertTitles(t, collectionRegion(t, screen).Nav(), "Test", "Review", "Publish")
			_, reopened := reopenChecklist(t, store.DBPath(), route)
			assertTitles(t, collectionRegion(t, reopened).Nav(), "Test", "Review", "Publish")
		})
	}
}
