package subsystems_test

import (
	"fmt"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func stepAndSettle(t *testing.T, proto *subsystems.Prototype, screen values.Screen, keys ...string) values.Screen {
	t.Helper()
	for _, key := range keys {
		ev := values.KeyEvent{Key: key, Text: key}
		if len(key) > 1 {
			ev = values.KeyEvent{Key: key}
		}
		var effects []values.Effect
		screen, effects = collectionEvent(t, proto, screen, ev)
		for _, fx := range effects {
			if fx.Kind == values.EffectPreviewSettle {
				screen, _ = collectionEvent(t, proto, screen, fx.AsSettleEvent())
			}
		}
	}
	return screen
}

func selectExplorerNoun(t *testing.T, proto *subsystems.Prototype, screen values.Screen, kind string) values.Screen {
	t.Helper()
	if screen.Top().Page().FocusID() != "explorer/nouns" {
		screen = stepAndSettle(t, proto, screen, "shift+tab")
	}
	screen = stepAndSettle(t, proto, screen, "g", "g")
	nouns, ok := screen.Top().Page().RegionByID("explorer/nouns")
	if !ok {
		t.Fatal("missing explorer/nouns region")
	}
	rows := nouns.Nav().VisibleItems().Items()
	for i, row := range rows {
		if row.NamedKind() == kind || row.Ref().ID == kind {
			for range i {
				screen = stepAndSettle(t, proto, screen, "j")
			}
			if preview, ok := screen.Top().Page().RegionByID("explorer/preview"); ok && preview.PreviewKind() != kind {
				if _, _, token, pending := preview.PendingPreview(); pending {
					screen, _ = collectionEvent(t, proto, screen, values.SettleEvent{
						RegionID: preview.ID(), Kind: kind, Token: token,
					})
				}
			}
			return screen
		}
	}
	t.Fatalf("explorer missing noun %q among %d rows", kind, len(rows))
	return screen
}

func applyModalQueryControls(t *testing.T, proto *subsystems.Prototype, screen values.Screen, filterQuery, sortField string, sortDesc bool, groupField, hideCol string) values.Screen {
	t.Helper()
	screen = listKeys(t, proto, screen, "g", "f")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "l", "l", "space")
	screen = prototypeKey(t, proto, screen, "paste", filterQuery)
	screen = listKeys(t, proto, screen, "ctrl+k")
	screen = listKeys(t, proto, screen, "s")
	screen = typeQueryBadgeFilter(t, proto, screen, sortField)
	screen = listKeys(t, proto, screen, "ctrl+n", "space")
	if sortDesc {
		screen = listKeys(t, proto, screen, "ctrl+n", "d")
	}
	screen = listKeys(t, proto, screen, "ctrl+k")
	screen = listKeys(t, proto, screen, "g")
	screen = typeQueryBadgeFilter(t, proto, screen, groupField)
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = listKeys(t, proto, screen, "v")
	screen = typeQueryBadgeFilter(t, proto, screen, hideCol)
	return listKeys(t, proto, screen, "ctrl+n", "space", "enter")
}

func assertPreviewQueryIntact(t *testing.T, screen values.Screen, wantKind, wantQuery, wantSortField string, wantDesc bool, wantGroup, wantHidden string, wantTitles ...string) {
	t.Helper()
	if got := screen.ActiveRoute().Key(); got != "explorer" {
		t.Fatalf("active route = %q, want explorer", got)
	}
	if got := screen.Top().Page().FocusID(); got != "explorer/preview" {
		t.Fatalf("focused region = %q, want explorer/preview", got)
	}
	preview, ok := screen.Top().Page().RegionByID("explorer/preview")
	if !ok {
		t.Fatal("missing explorer/preview region")
	}
	if preview.PreviewKind() != wantKind {
		t.Fatalf("preview kind = %q, want %q", preview.PreviewKind(), wantKind)
	}
	nav := preview.Nav()
	filterRules := nav.Filter().Rules()
	if !nav.Filter().Active() || len(filterRules) != 2 || filterRules[0].Field != "archiveStatus" || filterRules[1].Field != "title" ||
		len(filterRules[1].Alternatives) != 1 || filterRules[1].Alternatives[0].Value != wantQuery {
		t.Fatalf("preview filter = %+v, want title rule %q", nav.Filter(), wantQuery)
	}
	rules := nav.SortRules()
	if len(rules) != 1 || rules[0].Field != wantSortField || rules[0].Desc != wantDesc {
		t.Fatalf("preview sort rules = %+v, want [{Field:%s Desc:%t}]", rules, wantSortField, wantDesc)
	}
	if nav.GroupField() != wantGroup {
		t.Fatalf("preview group field = %q, want %q", nav.GroupField(), wantGroup)
	}
	if got := nav.HiddenColumns(); len(got) != 1 || got[0] != wantHidden {
		t.Fatalf("preview hidden columns = %v, want [%s]", got, wantHidden)
	}
	assertTitles(t, nav, wantTitles...)
}

func TestExplorerPreservesFilterSortFocusAcrossJumpTabAndNounSwitch(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	for _, title := range []string{"Alpha keep", "Zeta keep", "Gamma drop"} {
		if _, err := proto.Records().Create("context", values.Map{"title": title, "contextKind": "url", "value": "https://example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, title := range []string{"Task one", "Task two"} {
		if _, err := proto.Records().Create("task", values.Map{"title": title}); err != nil {
			t.Fatal(err)
		}
	}

	tasksPage, err := proto.UI().Open(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(tasksPage)

	// Open Explorer, select context, focus Preview, apply filter + descending sort.
	screen = commandCollection(t, proto, screen, "app.openExplorer", nil)
	screen = selectExplorerNoun(t, proto, screen, "context")
	screen = stepAndSettle(t, proto, screen, "tab")
	screen = applyModalQueryControls(t, proto, screen, "keep", "title", true, "contextKind", "value")
	assertPreviewQueryIntact(t, screen, "context", "keep", "title", true, "contextKind", "value", "Zeta keep", "Alpha keep")

	// Open the second matching context in its default view, then jump back.
	screen = stepAndSettle(t, proto, screen, "j")
	selected, ok := collectionRegion(t, screen).Selected()
	if !ok || selected.Title() != "Alpha keep" {
		t.Fatalf("selected before enter = %v (%t), want Alpha keep", selected.Title(), ok)
	}
	show := stepAndSettle(t, proto, screen, "enter")
	if show.ActiveRoute().View != "context_item" || show.ActiveRoute().Ref == nil || *show.ActiveRoute().Ref != selected.Ref() {
		t.Fatalf("enter opened %s, want context_item:%s", show.FormatSummary(), selected.Ref())
	}

	back := stepAndSettle(t, proto, show, "ctrl+o")
	assertPreviewQueryIntact(t, back, "context", "keep", "title", true, "contextKind", "value", "Zeta keep", "Alpha keep")
	if cur, ok := collectionRegion(t, back).Selected(); !ok || cur.Ref() != selected.Ref() {
		t.Fatalf("cursor after ctrl+o = %v (%t), want %s", cur.Ref(), ok, selected.Ref())
	}

	// Ctrl+I jumps forward; Ctrl+O restores Explorer with its state intact.
	forward := stepAndSettle(t, proto, back, "ctrl+i")
	if forward.ActiveRoute().Key() != show.ActiveRoute().Key() {
		t.Fatalf("ctrl+i opened %q, want %q", forward.ActiveRoute().Key(), show.ActiveRoute().Key())
	}
	backAgain := stepAndSettle(t, proto, forward, "ctrl+o")
	assertPreviewQueryIntact(t, backAgain, "context", "keep", "title", true, "contextKind", "value", "Zeta keep", "Alpha keep")

	// Switch to Tasks, then back to Explorer: filter, sort, group, visibility, and focus stay intact.
	onTasks := commandCollection(t, proto, backAgain, "app.openTasks", nil)
	if onTasks.ActiveRoute().Key() != proto.TasksRoute().Key() {
		t.Fatalf("app.openTasks opened %q, want %q", onTasks.ActiveRoute().Key(), proto.TasksRoute().Key())
	}
	reopened := commandCollection(t, proto, onTasks, "app.openExplorer", nil)
	assertPreviewQueryIntact(t, reopened, "context", "keep", "title", true, "contextKind", "value", "Zeta keep", "Alpha keep")

	// Switch Explorer noun selection to task, then back to context: context filter, sort, group, visibility restore.
	onTaskNoun := selectExplorerNoun(t, proto, reopened, "task")
	if preview, ok := onTaskNoun.Top().Page().RegionByID("explorer/preview"); !ok || preview.PreviewKind() != "task" {
		t.Fatalf("expected task preview, got %+v", preview.PreviewKind())
	}
	backToContext := selectExplorerNoun(t, proto, onTaskNoun, "context")
	backToContext = stepAndSettle(t, proto, backToContext, "tab")
	assertPreviewQueryIntact(t, backToContext, "context", "keep", "title", true, "contextKind", "value", "Zeta keep", "Alpha keep")

	createPortalRecord(t, proto, "note", values.Map{"title": "Unrelated to the preview"})
	backToContext, effects := backToContext.SyncPreviews(0)
	if len(effects) != 0 {
		t.Fatalf("unrelated write scheduled preview work: %v", effects)
	}
	assertPreviewQueryIntact(t, backToContext, "context", "keep", "title", true, "contextKind", "value", "Zeta keep", "Alpha keep")

	// Star the context record (bumping storeRev), then Ctrl+O back to Explorer:
	// live data refreshes while preserving the active filter, sort, group, and visibility.
	editShow := stepAndSettle(t, proto, backToContext, "enter")
	starred := stepAndSettle(t, proto, editShow, "s")
	if starred.StoreRev() == backToContext.StoreRev() {
		t.Fatal("expected s on context to bump storeRev")
	}
	afterEdit := stepAndSettle(t, proto, starred, "ctrl+o")
	assertPreviewQueryIntact(t, afterEdit, "context", "keep", "title", true, "contextKind", "value", "Zeta keep", "Alpha keep")
}

func TestIndexPreservesFilterPageAndCursorAcrossJumpBackAndTabReopen(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	root, err := proto.Records().Create("task", values.Map{"title": "Root task"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 60 {
		if _, err := proto.Records().Create("task", values.Map{
			"title":  fmt.Sprintf("Child %02d", i),
			"parent": root.Ref(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "tasks.defaultView"}), "value", "table")

	page, err := proto.UI().Open(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)

	// Filter to children (60 rows -> 2 pages), go to Page 2, move cursor down twice.
	screen = applyTextFieldQuery(t, proto, screen, []string{"/"}, "parent", "nonempty", "")
	screen = listKeys(t, proto, screen, ">", "j", "j")
	nav := collectionRegion(t, screen).Nav()
	if !nav.Filter().Active() || nav.Items().TotalItems() != 60 || nav.Items().PageNumber() != 2 || nav.Window().Cursor != 2 {
		t.Fatalf("setup mismatch: filter=%+v total=%d page=%d cursor=%d", nav.Filter(), nav.Items().TotalItems(), nav.Items().PageNumber(), nav.Window().Cursor)
	}
	selected, ok := nav.Selected()
	if !ok {
		t.Fatal("expected selected task on page 2")
	}

	// Open show via Enter, then Ctrl+O back to index:task.
	show := listKeys(t, proto, screen, "enter")
	if show.ActiveRoute().View != "show" || show.ActiveRoute().Ref == nil || *show.ActiveRoute().Ref != selected.Ref() {
		t.Fatalf("enter opened %s, want show:%s", show.FormatSummary(), selected.Ref())
	}
	back := listKeys(t, proto, show, "ctrl+o")
	if back.ActiveRoute().Key() != "index:task" {
		t.Fatalf("ctrl+o opened %q, want index:task", back.ActiveRoute().Key())
	}
	backNav := collectionRegion(t, back).Nav()
	if !backNav.Filter().Active() || backNav.Items().TotalItems() != 60 || backNav.Items().PageNumber() != 2 || backNav.Window().Cursor != 2 {
		t.Fatalf("after ctrl+o: filter=%+v total=%d page=%d cursor=%d, want active total 60 page 2 cursor 2",
			backNav.Filter(), backNav.Items().TotalItems(), backNav.Items().PageNumber(), backNav.Window().Cursor)
	}
	if cur, ok := backNav.Selected(); !ok || cur.Ref() != selected.Ref() {
		t.Fatalf("after ctrl+o selected = %v (%t), want %s", cur.Ref(), ok, selected.Ref())
	}

	// Edit on show (bumping storeRev), then Ctrl+O back: filter, Page 2, and updated record all hold.
	show2 := listKeys(t, proto, back, "enter")
	starred := listKeys(t, proto, show2, "s")
	backEdited := listKeys(t, proto, starred, "ctrl+o")
	editedNav := collectionRegion(t, backEdited).Nav()
	if !editedNav.Filter().Active() || editedNav.Items().TotalItems() != 60 || editedNav.Items().PageNumber() != 2 {
		t.Fatalf("after edit + ctrl+o: filter=%+v total=%d page=%d, want active total 60 page 2",
			editedNav.Filter(), editedNav.Items().TotalItems(), editedNav.Items().PageNumber())
	}
	if cur, ok := editedNav.Selected(); !ok || cur.Ref() != selected.Ref() || cur.Field("starStatus").DisplayText() != "starred" {
		t.Fatalf("after edit + ctrl+o selected = %v (star=%q), want %s starred",
			cur.Ref(), cur.Field("starStatus").DisplayText(), selected.Ref())
	}

	// Re-open via Explorer -> Tasks: filter and Page 2 still hold.
	reopened := commandCollection(t, proto, backEdited, "app.openExplorer", nil)
	reopened = commandCollection(t, proto, reopened, "app.openTasks", nil)
	reopenedNav := collectionRegion(t, reopened).Nav()
	if !reopenedNav.Filter().Active() || reopenedNav.Items().TotalItems() != 60 || reopenedNav.Items().PageNumber() != 2 {
		t.Fatalf("after 3 -> 1: filter=%+v total=%d page=%d, want active total 60 page 2",
			reopenedNav.Filter(), reopenedNav.Items().TotalItems(), reopenedNav.Items().PageNumber())
	}
	if got := reopenedNav.VisibleItems().Len(); got != 10 {
		t.Fatalf("page 2 row count = %d, want 10 (60 filtered items)", got)
	}
}
