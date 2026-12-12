package subsystems_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func mustLoadRecord(t *testing.T, proto *subsystems.Prototype, ref values.Ref) values.Record {
	t.Helper()
	rec, err := proto.Records().Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestScopedUndoRefusesUnrelatedScreenBatch(t *testing.T) {
	_, proto := openPrototypeStore(t)
	var tasks []values.Record
	var patches []values.PropertyPatch
	for i := range 12 {
		rec, err := proto.Records().Create("task", values.Map{
			"title":    fmt.Sprintf("Task %02d", i),
			"priority": "P2",
		})
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, rec)
		patches = append(patches, values.NewPropertyPatch(rec.Ref(), values.Map{"priority": "P0"}))
	}
	if err := proto.Records().PatchMany(patches); err != nil {
		t.Fatal(err)
	}

	// Open the unrelated Bindings index page (reproduces the live bug report).
	bindingsPage, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "binding"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(bindingsPage)

	// 1. Default record.confirmUndo=true refuses to open undo or touch tasks.
	screen = listKeys(t, proto, screen, "u")
	if screen.Top().Z() != 0 {
		t.Fatalf("unrelated screen u opened overlay %s", screen.ActiveRoute().View)
	}
	if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool {
		return strings.Contains(n.Message, "Nothing on this screen to undo")
	}) {
		t.Fatalf("expected scoped undo refusal toast, got %+v", screen.Notifications())
	}
	for _, task := range tasks {
		loaded := mustLoadRecord(t, proto, task.Ref())
		if got := loaded.Field("priority").DisplayText(); got != "P0" {
			t.Fatalf("confirmed u unexpectedly undid %s: priority=%q, want P0", task.Ref(), got)
		}
	}

	// 2. Immediate mode (record.confirmUndo=false) also refuses unrelated batch.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "record.confirmUndo"}), "value", false)
	screen = listKeys(t, proto, screen, "c")
	screen = listKeys(t, proto, screen, "u")
	if screen.Top().Z() != 0 {
		t.Fatalf("immediate u opened unexpected overlay %s", screen.ActiveRoute().View)
	}
	if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool {
		return strings.Contains(n.Message, "Nothing on this screen to undo")
	}) {
		t.Fatalf("expected immediate scoped undo refusal toast, got %+v", screen.Notifications())
	}
	for _, task := range tasks {
		loaded := mustLoadRecord(t, proto, task.Ref())
		if got := loaded.Field("priority").DisplayText(); got != "P0" {
			t.Fatalf("immediate u unexpectedly undid %s: priority=%q, want P0", task.Ref(), got)
		}
	}
}

func TestScopedUndoRefusesUnrelatedRecordOnShowPage(t *testing.T) {
	store, proto := openPrototypeStore(t)
	// Seed beta under a distinct actor so beta has no undoable actor history of its own.
	var seedActor = data.ChangeSet{}.Actor
	seedActor.Kind = "system"
	seedActor.ID = "seed"
	betaRaw, _, err := store.Create(data.CreateInput{Kind: "task", Fields: map[string]any{"title": "Beta Stable"}}, seedActor)
	if err != nil {
		t.Fatal(err)
	}
	alpha, err := proto.Records().Create("task", values.Map{"title": "Alpha Before"})
	if err != nil {
		t.Fatal(err)
	}
	mustSet(t, alpha, "title", "Alpha Edited")

	betaRef := values.Ref{Kind: betaRaw.Kind, ID: betaRaw.ID}
	showPage, err := proto.UI().Open(values.Route{View: "show", Ref: &betaRef})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(showPage)

	// Confirm mode refuses to undo alpha while showing beta (beta has no own actor changes).
	screen = listKeys(t, proto, screen, "u")
	if screen.Top().Z() != 0 {
		t.Fatalf("show(beta) u opened overlay %s for alpha", screen.ActiveRoute().View)
	}
	if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool {
		return strings.Contains(n.Message, "Nothing on this screen to undo")
	}) {
		t.Fatalf("show(beta) expected scoped refusal toast, got %+v", screen.Notifications())
	}
	if got := mustLoadRecord(t, proto, alpha.Ref()).Title(); got != "Alpha Edited" {
		t.Fatalf("show(beta) u modified alpha: title=%q", got)
	}

	// Immediate mode also refuses.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "record.confirmUndo"}), "value", false)
	screen = listKeys(t, proto, screen, "u")
	if got := mustLoadRecord(t, proto, alpha.Ref()).Title(); got != "Alpha Edited" {
		t.Fatalf("show(beta) immediate u modified alpha: title=%q", got)
	}
}

func TestScopedUndoRefusesOffScreenBulkPatchOnFilteredIndex(t *testing.T) {
	_, proto := openPrototypeStore(t)
	var tasks []values.Record
	var patches []values.PropertyPatch
	for i := range 10 {
		rec, err := proto.Records().Create("task", values.Map{
			"title":    fmt.Sprintf("BatchItem-%02d", i),
			"priority": "P2",
		})
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, rec)
		patches = append(patches, values.NewPropertyPatch(rec.Ref(), values.Map{"priority": "P1"}))
	}
	if err := proto.Records().PatchMany(patches); err != nil {
		t.Fatal(err)
	}

	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page).UpdateFocusedRegion(func(region values.Region) values.Region {
		return region.AcceptFilter("BatchItem-00")
	})
	if got := collectionRegion(t, screen).Nav().VisibleItems().Len(); got != 1 {
		t.Fatalf("filtered index visible items = %d, want 1", got)
	}

	// Confirm mode refuses to silently unpatch 9 off-screen tasks.
	screen = listKeys(t, proto, screen, "u")
	if screen.Top().Z() != 0 {
		t.Fatalf("filtered index u opened overlay %s for off-screen bulk patch", screen.ActiveRoute().View)
	}
	for _, task := range tasks {
		if got := mustLoadRecord(t, proto, task.Ref()).Field("priority").DisplayText(); got != "P1" {
			t.Fatalf("filtered index u modified %s: priority=%q, want P1", task.Ref(), got)
		}
	}

	// Immediate mode also refuses.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "record.confirmUndo"}), "value", false)
	screen = listKeys(t, proto, screen, "u")
	for _, task := range tasks {
		if got := mustLoadRecord(t, proto, task.Ref()).Field("priority").DisplayText(); got != "P1" {
			t.Fatalf("filtered index immediate u modified %s: priority=%q, want P1", task.Ref(), got)
		}
	}
}

func TestConfirmUndoPreviewShowsCurrentAndResetToValues(t *testing.T) {
	_, proto := openPrototypeStore(t)
	alpha, err := proto.Records().Create("task", values.Map{
		"title":    "Old",
		"priority": "P2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Records().PatchMany([]values.PropertyPatch{
		values.NewPropertyPatch(alpha.Ref(), values.Map{"title": "New", "priority": "P0"}),
	}); err != nil {
		t.Fatal(err)
	}

	ref := alpha.Ref()
	showPage, err := proto.UI().Open(values.Route{View: "show", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(showPage)

	// Press u -> opens confirm_undo with live current & reset-to values.
	screen = listKeys(t, proto, screen, "u")
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "confirm_undo" {
		t.Fatalf("u did not open confirm_undo: view=%q Z=%d", screen.ActiveRoute().View, screen.Top().Z())
	}
	page := screen.Top().Page()
	preview, ok := page.RegionByID(page.Route().Key() + "/preview")
	if !ok {
		t.Fatal("confirm_undo missing preview region")
	}
	if !preview.Focusable() {
		t.Fatal("confirm_undo preview region must be focusable for scrolling long diffs")
	}
	md := preview.Markdown()
	for _, want := range []string{"# Undo ChangeSet #", "title", "New", "Old", "priority", "P0", "P2", "Current Value", "Reset To"} {
		if !strings.Contains(md, want) {
			t.Errorf("confirm_undo preview missing %q:\n%s", want, md)
		}
	}

	// Default focus is on choices with Cancel first and Undo #N second.
	focused, ok := page.FocusedRegion()
	if !ok || !strings.HasSuffix(focused.ID(), "/choices") {
		t.Fatalf("confirm_undo default focus = %q, want choices", focused.ID())
	}
	choices := focused.Nav().VisibleItems().Items()
	if len(choices) != 2 || choices[0].Title() != "Cancel" || !strings.HasPrefix(choices[1].Title(), "Undo #") {
		t.Fatalf("confirm_undo choices = %v", choices)
	}

	// Tab focuses scrollable preview and returns to choices cleanly.
	screen = listKeys(t, proto, screen, "tab")
	if cur, _ := screen.Top().Page().FocusedRegion(); !strings.HasSuffix(cur.ID(), "/preview") {
		t.Fatalf("tab did not focus preview: %q", cur.ID())
	}
	screen = listKeys(t, proto, screen, "tab")
	if cur, _ := screen.Top().Page().FocusedRegion(); !strings.HasSuffix(cur.ID(), "/choices") {
		t.Fatalf("second tab did not return to choices: %q", cur.ID())
	}

	// Default enter (Cancel) closes overlay without changing values.
	screen = listKeys(t, proto, screen, "enter")
	if screen.Top().Z() != 0 {
		t.Fatal("Cancel did not close confirm_undo")
	}
	got := mustLoadRecord(t, proto, alpha.Ref())
	if got.Title() != "New" || got.Field("priority").DisplayText() != "P0" {
		t.Fatalf("Cancel modified record: title=%q priority=%q", got.Title(), got.Field("priority").DisplayText())
	}

	// u, j, enter executes pinned undo and restores both Old and P2.
	screen = listKeys(t, proto, screen, "u", "j", "enter")
	if screen.Top().Z() != 0 {
		t.Fatal("Undo confirmation did not close overlay")
	}
	got = mustLoadRecord(t, proto, alpha.Ref())
	if got.Title() != "Old" || got.Field("priority").DisplayText() != "P2" {
		t.Fatalf("confirmed undo did not restore values: title=%q priority=%q", got.Title(), got.Field("priority").DisplayText())
	}
}

func TestScopedUndoOptOutSetting(t *testing.T) {
	_, proto := openPrototypeStore(t)
	alpha, err := proto.Records().Create("task", values.Map{"title": "Before"})
	if err != nil {
		t.Fatal(err)
	}
	mustSet(t, alpha, "title", "After One")

	bindingsPage, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "binding"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(bindingsPage)

	// Default records.scopedUndo=true refuses from index:binding.
	if !proto.Config().Settings().Bool("records.scopedUndo", false) {
		t.Fatal("records.scopedUndo must default to enabled")
	}
	screen = listKeys(t, proto, screen, "u")
	if got := mustLoadRecord(t, proto, alpha.Ref()).Title(); got != "After One" {
		t.Fatalf("default scopedUndo undid off-screen task: title=%q", got)
	}

	// Explicit args {"scope": "global"} restores global undo even when scopedUndo=true.
	screen, _ = collectionEvent(t, proto, screen, values.CommandEvent{Command: values.Command{
		Verb: "records.undo",
		Args: values.Args{"scope": "global"},
	}})
	if got := mustLoadRecord(t, proto, alpha.Ref()).Title(); got != "Before" {
		t.Fatalf("scope=global undo failed: title=%q, want Before", got)
	}

	// Turning records.scopedUndo=false restores global undo on u (with confirm preview).
	mustSet(t, alpha, "title", "After Two")
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "records.scopedUndo"}), "value", false)
	screen = listKeys(t, proto, screen, "u")
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "confirm_undo" {
		t.Fatalf("records.scopedUndo=false did not open confirm_undo: view=%q Z=%d", screen.ActiveRoute().View, screen.Top().Z())
	}
	screen = listKeys(t, proto, screen, "j", "enter")
	if got := mustLoadRecord(t, proto, alpha.Ref()).Title(); got != "Before" {
		t.Fatalf("records.scopedUndo=false confirmed undo failed: title=%q, want Before", got)
	}
}
