package subsystems_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func openRecordIndex(t *testing.T, p *subsystems.Prototype, kind string) values.Screen {
	t.Helper()
	page, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: kind}})
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func TestContextActionsAndDefaultSettings(t *testing.T) {
	_, p := openPrototypeStore(t)
	path := artifactFile(t, "example.json", "{}")
	previousDir := p.Filesystem().CurrentDir()
	t.Cleanup(func() {
		if err := p.Filesystem().CD(previousDir); err != nil {
			t.Error(err)
		}
	})
	record := mustCreate(t, p.Records(), "context", values.Map{
		"title": "Context file", "contextKind": "file", "value": path,
	})
	index := openRecordIndex(t, p, "context")
	picker := listKeys(t, p, index, "enter")
	if picker.ActiveRoute().View != "modal.picker" || picker.Top().Z() != 1 {
		t.Fatalf("Enter opened %s", picker.FormatSummary())
	}
	choices := collectionRegion(t, picker).Nav()
	assertTitles(t, choices, "Open", "Open with…", "Yank value", "Yank property…", "Reveal in Files", "Mark read", "Relate…", "Inspect properties (Show)")
	handlers := listKeys(t, p, picker, "j", "enter")
	if handlers.ActiveRoute().View != "artifact_handlers" || collectionRegion(t, handlers).Nav().VisibleItems().Len() == 0 {
		t.Fatalf("Open with did not list compatible handlers: %s", handlers.FormatSummary())
	}
	picker = listKeys(t, p, index, "enter", "j", "j", "j", "enter")
	if picker.ActiveRoute().View != "yank_picker" {
		t.Fatalf("Yank property opened %s", picker.FormatSummary())
	}
	reveal := listKeys(t, p, index, "enter", "j", "j", "j", "j", "enter")
	if reveal.ActiveRoute().View != "files" {
		t.Fatalf("Reveal opened %s", reveal.FormatSummary())
	}
	index = listKeys(t, p, index, "enter", "j", "j", "j", "j", "j", "enter")
	if unread, present := mustLoadRecord(t, p, record.Ref()).Field("unread").AsBool(); !present || unread {
		t.Fatal("Mark read did not update the original context item")
	}
	picker = listKeys(t, p, index, "enter")
	found := slices.ContainsFunc(collectionRegion(t, picker).Nav().VisibleItems().Items(), func(rec values.Record) bool {
		return rec.Title() == "Mark unread"
	})
	if !found {
		t.Fatal("picker did not reflect the changed read state")
	}
	for _, key := range []string{"S", "context.defaultAction", "record.openView"} {
		var show values.Screen
		if key == "S" {
			show = listKeys(t, p, index, key)
		} else {
			setSetting(t, p, "context.defaultAction", "pickAction")
			setSetting(t, p, key, "show")
			show = listKeys(t, p, index, "enter")
		}
		if show.ActiveRoute().View != "show" || show.ActiveRoute().Ref == nil || *show.ActiveRoute().Ref != record.Ref() {
			t.Fatalf("%s opened %s", key, show.FormatSummary())
		}
	}
	setSetting(t, p, "record.openView", "primary")
	setSetting(t, p, "context.defaultAction", "open")
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Referenced task"})
	refItem := mustCreate(t, p.Records(), "context", values.Map{
		"title": "Context reference", "contextKind": "ref", "value": task.Ref().String(),
	})
	refs, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{
		Kind: "context", Where: values.Map{"id": refItem.Ref().ID},
	}})
	if err != nil {
		t.Fatal(err)
	}
	opened := listKeys(t, p, p.UI().Mount(refs), "enter")
	if opened.ActiveRoute().Ref == nil || *opened.ActiveRoute().Ref != task.Ref() {
		t.Fatalf("open default did not follow the reference: %s", opened.FormatSummary())
	}

}

func TestConfiguredRecordEnterRouteAndAction(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Configured task"})
	_, err := p.Config().Create("route", values.Map{"path": "task.fixture-view", "subjectKind": "task", "pageTemplate": "edit", "isDefault": true, "priority": -20})
	if err != nil {
		t.Fatal(err)
	}
	index := openRecordIndex(t, p, "task")
	edit := listKeys(t, p, index, "enter")
	if edit.ActiveRoute().View != "edit" || edit.ActiveRoute().Ref == nil || *edit.ActiveRoute().Ref != task.Ref() {
		t.Fatalf("configured route opened %s", edit.FormatSummary())
	}
	_, err = p.Config().Create("route", values.Map{"path": "task.fixture-action", "scope": "record-action", "subjectKind": "task", "verb": "record.pickAction", "isDefault": true})
	if err != nil {
		t.Fatal(err)
	}
	picker := listKeys(t, p, index, "enter")
	if picker.ActiveRoute().View != "modal.picker" {
		t.Fatalf("configured verb opened %s", picker.FormatSummary())
	}
	assertTitles(t, collectionRegion(t, picker).Nav(),
		"Open", "Yank value", "Yank property…",
		"Send to agent", "Reply to agent", "Agent conversation", "Peek at live pane", "Choose agent profile", "Ask Q&A",
		"Mark read", "Relate…", "Inspect properties (Show)",
	)
	edit = listKeys(t, p, picker, "enter")
	if edit.ActiveRoute().View != "edit" {
		t.Fatalf("Open choice opened %s", edit.FormatSummary())
	}
}

func TestConfirmMarkAllReadUsesVisibleUnreadSnapshot(t *testing.T) {
	_, p := openPrototypeStore(t)
	create := func(title string, unread bool) values.Ref {
		return mustCreate(t, p.Records(), "context", values.Map{
			"title": title, "contextKind": "code", "value": title, "unread": unread,
		}).Ref()
	}
	first, second := create("Visible alpha", true), create("Visible beta", true)
	read, hidden := create("Visible already read", false), create("Hidden", true)
	index := openRecordIndex(t, p, "context")
	index = index.UpdateRegion(collectionRegion(t, index).ID(), func(region values.Region) values.Region {
		return region.AcceptFilter("Visible")
	})
	if got := collectionRegion(t, index).Nav().VisibleItems().Len(); got != 3 {
		t.Fatalf("filtered rows = %d, want 3", got)
	}
	confirm := commandCollection(t, p, index, "records.confirmMarkAllRead", nil)
	if confirm.ActiveRoute().View != "modal.picker" || !strings.Contains(collectionRegion(t, confirm).Title(), "2 visible unread") {
		t.Fatalf("unexpected confirmation %s", confirm.FormatSummary())
	}
	assertTitles(t, collectionRegion(t, confirm).Nav(), "Cancel", "Mark all as read")
	index = listKeys(t, p, confirm, "esc")
	assertUnread := func(ref values.Ref, want bool) {
		t.Helper()
		if got, present := mustLoadRecord(t, p, ref).Field("unread").AsBool(); !present || got != want {
			t.Errorf("%s unread = %v (%v), want %v", ref, got, present, want)
		}
	}
	assertUnread(first, true)
	assertUnread(second, true)
	confirm = listKeys(t, p, index, "g", "K")
	if confirm.ActiveRoute().View != "modal.picker" {
		t.Fatalf("g K opened %s", confirm.FormatSummary())
	}
	late := create("Visible late arrival", true)
	closed := listKeys(t, p, confirm, "j", "enter")
	if closed.Top().Z() != 0 {
		t.Fatalf("confirmation stayed open: %s", closed.FormatSummary())
	}
	assertUnread(first, false)
	assertUnread(second, false)
	assertUnread(read, false)
	assertUnread(hidden, true)
	assertUnread(late, true)
}

func TestMarkAllReadInPaneRecent(t *testing.T) {
	_, p := openPrototypeStore(t)
	pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Pane with recent items"})
	document := mustCreate(t, p.Records(), "document", values.Map{"title": "Recent document", "pane": pane.Ref()})
	page, err := p.UI().Open(pane.Route("pane-recent"))
	if err != nil {
		t.Fatal(err)
	}
	recent := p.UI().Mount(page)
	assertCollectionHas(t, recent, document.Ref(), true)
	done := listKeys(t, p, recent, "g", "K", "j", "enter")
	if done.Top().Z() != 0 || done.ActiveRoute().View != "pane-recent" {
		t.Fatalf("mark-all-read left the recent collection: %s", done.FormatSummary())
	}
	read := mustLoadRecord(t, p, document.Ref()).Field("readAt").DisplayText()
	if _, err := time.Parse(time.RFC3339Nano, read); err != nil {
		t.Fatalf("recent document readAt = %q: %v", read, err)
	}
	// Read items stay in Recent by default.
	assertCollectionHas(t, done, document.Ref(), true)

	// Opting in to panes.recentHideRead hides them.
	setSetting(t, p, "panes.recentHideRead", true)
	reloaded, err := p.UI().Open(pane.Route("pane-recent"))
	if err != nil {
		t.Fatal(err)
	}
	assertCollectionHas(t, p.UI().Mount(reloaded), document.Ref(), false)
}

func TestUniversalMarkReadInPaneRecentAndRecordPicker(t *testing.T) {
	_, p := openPrototypeStore(t)
	pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Live worker"})
	doc := mustCreate(t, p.Records(), "document", values.Map{"title": "Design note", "pane": pane.Ref()})
	svc := mustCreate(t, p.Records(), "service", values.Map{"title": "Dev server", "url": "http://127.0.0.1:8080", "pane": pane.Ref()})

	setSetting(t, p, "panes.recentHideRead", true)
	page, err := p.UI().Open(pane.Route("pane-recent"))
	if err != nil {
		t.Fatal(err)
	}
	recent := p.UI().Mount(page)
	assertCollectionHas(t, recent, doc.Ref(), true)
	assertCollectionHas(t, recent, svc.Ref(), true)

	// With hide-read on, pressing m marks the focused item read and removes it from Recent (even on
	// nouns like service that do not declare a schema readAt field).
	firstRef, ok := collectionRegion(t, recent).Nav().Selected()
	if !ok {
		t.Fatal("expected selected item in pane-recent")
	}
	afterFirst := listKeys(t, p, recent, "m")
	if values.RecordIsUnread(mustLoadRecord(t, p, firstRef.Ref())) {
		t.Fatalf("%s remained unread after pressing m", firstRef.Ref())
	}
	assertCollectionHas(t, afterFirst, firstRef.Ref(), false)

	// Pressing m on the remaining item removes it too.
	secondRef, ok := collectionRegion(t, afterFirst).Nav().Selected()
	if !ok {
		t.Fatal("expected second item in pane-recent")
	}
	afterSecond := listKeys(t, p, afterFirst, "m")
	if values.RecordIsUnread(mustLoadRecord(t, p, secondRef.Ref())) {
		t.Fatalf("%s remained unread after pressing m", secondRef.Ref())
	}
	assertCollectionHas(t, afterSecond, secondRef.Ref(), false)

	// Marking unread via record-picker brings the item back into Recent.
	setSetting(t, p, "panes.recentHideRead", false)
	showAll, err := p.UI().Open(pane.Route("pane-recent"))
	if err != nil {
		t.Fatal(err)
	}
	mountedAll := p.UI().Mount(showAll)
	picker := commandCollection(t, p, mountedAll, "record.pickAction", nil)
	foundUnread := slices.ContainsFunc(collectionRegion(t, picker).Nav().VisibleItems().Items(), func(rec values.Record) bool {
		return rec.Title() == "Mark unread"
	})
	if !foundUnread {
		t.Fatal("universal record-picker missing Mark unread on read item")
	}
	restored := listKeys(t, p, mountedAll, "m")
	if !values.RecordIsUnread(mustLoadRecord(t, p, firstRef.Ref())) && !values.RecordIsUnread(mustLoadRecord(t, p, secondRef.Ref())) {
		t.Fatal("pressing m on read item did not mark it unread again")
	}
	_ = restored
}
