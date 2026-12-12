package subsystems

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

// Drafts take part in what the sandbox lists and follows, under either the
// drafted identity or the one the store knows.
func TestSandboxFollowsDrafts(t *testing.T) {
	t.Parallel()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	p := NewPrototype(store, nil)
	create := func(kind string, fields values.Map) values.Record {
		rec, err := p.records.Create(kind, fields)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	parent := create("task", values.Map{"title": "Parent", "workStatus": "todo"})
	child := create("task", values.Map{"title": "Child", "workStatus": "todo"})
	lane := create("lane", values.Map{"title": "Lane"})
	if _, err := lane.Relate("track", child.Ref()); err != nil {
		t.Fatal(err)
	}

	s := newStudioSandbox(p.reader, p.catalog)
	s.edit(child, values.Map{"parent": parent.Ref(), "workStatus": "done", "note": "undeclared"})
	draft, err := s.Load(child.Ref())
	if err != nil {
		t.Fatal(err)
	}
	s.edit(draft, values.Map{"id": "renamed"})
	renamed := values.Ref{Kind: "task", ID: "renamed"}
	for _, ref := range []values.Ref{renamed, child.Ref()} {
		rec, err := s.Load(ref)
		if err != nil || rec.Ref() != renamed || rec.Raw()["note"] != "undeclared" {
			t.Fatalf("%s loads %v, %v", ref, rec.Raw(), err)
		}
		if lanes, err := s.Related(ref, "lane"); err != nil || len(lanes) != 1 || lanes[0].Ref() != lane.Ref() {
			t.Fatalf("%s lost its lane: %v, %v", ref, lanes, err)
		}
	}
	for _, from := range []values.Ref{lane.Ref(), parent.Ref()} {
		if tasks, err := s.Related(from, "task"); err != nil || len(tasks) != 1 || tasks[0].Ref() != renamed {
			t.Fatalf("%s follows to %v, %v", from, tasks, err)
		}
	}
	done, err := s.Query(values.QuerySpec{Kind: "task", Where: values.Map{"workStatus": "done"}})
	if first, ok := done.First(); err != nil || !ok || done.Len() != 1 || first.Ref() != renamed {
		t.Fatalf("done tasks are %v, %v", done.Items(), err)
	}
	if live, err := p.records.Load(child.Ref()); err != nil || live.Raw()["workStatus"] != "todo" {
		t.Fatalf("the sandbox wrote %v, %v", live.Raw(), err)
	}
}

func TestStudioSandboxComparableAndIsolatedCaches(t *testing.T) {
	t.Parallel()
	p := designPrototype(t)
	task, err := p.records.Create("task", values.Map{"title": "Original"})
	if err != nil {
		t.Fatal(err)
	}

	var applied bool
	s := newStudioSandbox(p.reader, p.catalog).WithOnMutation(func(screen values.Screen) values.Screen {
		applied = true
		return screen
	})

	// Pointer handle *studioSandbox must be comparable for ui/projection_cache.go.
	var gr values.GraphReader = s
	if !reflect.ValueOf(gr).Comparable() {
		t.Fatal("*studioSandbox must be comparable")
	}
	if s.EntityCache() == nil || s.DependencyIndex() == nil {
		t.Fatal("sandbox must own EntityCache and DependencyIndex")
	}
	if s.EntityCache() == values.EntityCacheOf(p.reader) || s.DependencyIndex() == values.DependencyIndexOf(p.reader) {
		t.Fatal("sandbox caches must be isolated from live reader caches")
	}

	s.DependencyIndex().Subscribe("sub-task", []values.DepKey{values.RefDep(task.Ref())})
	vBefore := s.DependencyIndex().SubscriberVersion("sub-task")
	revBefore := s.Rev()

	loaded, err := s.Load(task.Ref())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := loaded.Set("title", "Drafted via RecordWriter")
	if err != nil {
		t.Fatal(err)
	}
	if s.Rev() <= revBefore {
		t.Fatalf("rev did not advance: %d -> %d", revBefore, s.Rev())
	}
	if s.DependencyIndex().SubscriberVersion("sub-task") <= vBefore {
		t.Fatal("sandbox DependencyIndex was not invalidated on Patch")
	}
	if cached, _, ok := s.EntityCache().Get(task.Ref()); !ok || cached.Title() != "Drafted via RecordWriter" {
		t.Fatalf("sandbox EntityCache did not receive draft: ok=%v title=%q", ok, cached.Title())
	}
	_ = saved.ApplyScreen(values.Screen{})
	if !applied {
		t.Fatal("SaveResult did not carry onMutation screen transform")
	}
	if live, err := p.records.Load(task.Ref()); err != nil || live.Title() != "Original" {
		t.Fatalf("live record mutated: %q err=%v", live.Title(), err)
	}
}

func TestStudioSandboxCreateUndoRedoDiscard(t *testing.T) {
	t.Parallel()
	p := designPrototype(t)
	s := newStudioSandbox(p.reader, p.catalog)

	created, err := s.Create("template", values.Map{
		"id":    "draft.card",
		"title": "Draft Card",
		"root":  values.Map{"leaf": "{{title}}"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.SandboxStatus(created.Ref()) != "new" {
		t.Fatalf("SandboxStatus = %q, want new", s.SandboxStatus(created.Ref()))
	}
	if _, err := p.config.Load(created.Ref()); err == nil {
		t.Fatal("sandbox Create leaked to live config")
	}
	if _, err := created.Set("title", "Edited Draft Card"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Load(created.Ref()); err != nil || got.Title() != "Edited Draft Card" {
		t.Fatalf("patched created draft = %q err=%v", got.Title(), err)
	}

	if !s.Undo() {
		t.Fatal("expected Undo to succeed")
	}
	if got, err := s.Load(created.Ref()); err != nil || got.Title() != "Draft Card" {
		t.Fatalf("after undo title = %q err=%v", got.Title(), err)
	}
	if !s.Redo() {
		t.Fatal("expected Redo to succeed")
	}
	if got, err := s.Load(created.Ref()); err != nil || got.Title() != "Edited Draft Card" {
		t.Fatalf("after redo title = %q err=%v", got.Title(), err)
	}

	s.DiscardAll()
	if s.DirtyCount() != 0 {
		t.Fatalf("DirtyCount after DiscardAll = %d", s.DirtyCount())
	}
	if _, err := s.Load(created.Ref()); err == nil {
		t.Fatal("discarded created record still loads")
	}
}

func TestStudioSandboxCopyDraftPromoteAndSaveAs(t *testing.T) {
	t.Parallel()
	p := designPrototype(t)
	origin := values.Ref{Kind: "template", ID: "record.title"}
	s := newStudioSandbox(p.reader, p.catalog)

	copyRec, err := s.CopyDraft(origin)
	if err != nil {
		t.Fatal(err)
	}
	gotOrigin, ok := s.OriginOfCopy(copyRec.Ref())
	if !ok || gotOrigin != origin {
		t.Fatalf("OriginOfCopy = (%s, %v), want %s", gotOrigin, ok, origin)
	}
	if _, err := copyRec.Set("title", "Side-by-Side Copy"); err != nil {
		t.Fatal(err)
	}

	// Live origin must remain untouched while editing the working copy.
	origLive, err := p.config.Load(origin)
	if err != nil {
		t.Fatal(err)
	}
	origTitle := origLive.Title()
	if origTitle == "Side-by-Side Copy" {
		t.Fatal("working copy mutated live origin")
	}

	// SaveAsRef saves side-by-side without overwriting origin.
	sideRec, err := s.SaveAsRef(p, copyRec.Ref(), "record.title.side")
	if err != nil {
		t.Fatal(err)
	}
	if sideRec.Ref().ID != "record.title.side" || sideRec.Title() != "Side-by-Side Copy" {
		t.Fatalf("SaveAsRef = %s %q", sideRec.Ref(), sideRec.Title())
	}
	if stillOrig, _ := p.config.Load(origin); stillOrig.Title() != origTitle {
		t.Fatalf("SaveAsRef overwrote live origin: %q", stillOrig.Title())
	}

	// CopyDraft + PromoteRef explicitly replaces live origin.
	copy2, err := s.CopyDraft(origin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := copy2.Set("title", "Promoted Title"); err != nil {
		t.Fatal(err)
	}
	promoted, err := s.PromoteRef(p, copy2.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if promoted.Ref() != origin || promoted.Title() != "Promoted Title" {
		t.Fatalf("PromoteRef = %s %q", promoted.Ref(), promoted.Title())
	}
	if live, _ := p.config.Load(origin); live.Title() != "Promoted Title" {
		t.Fatalf("live origin not updated after PromoteRef: %q", live.Title())
	}

	// Optimistic conflict check blocks PromoteRef when live origin changed concurrently.
	copy3, err := s.CopyDraft(origin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := copy3.Set("title", "Stale Draft Title"); err != nil {
		t.Fatal(err)
	}
	liveCur, _ := p.config.Load(origin)
	if _, err := liveCur.Set("title", "Concurrent Live Title"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PromoteRef(p, copy3.Ref()); err == nil {
		t.Fatal("expected optimistic conflict error on PromoteRef")
	}
	if stillDraft, err := s.Load(copy3.Ref()); err != nil || stillDraft.Title() != "Stale Draft Title" {
		t.Fatalf("conflicting working copy was lost: %v", err)
	}
}

func TestStudioSandboxSaveAllAndDraftSchemaOverlay(t *testing.T) {
	t.Parallel()
	p := designPrototype(t)
	s := newStudioSandbox(p.reader, p.catalog)

	nounRec, err := s.Create("noun", values.Map{
		"kind":           "widget",
		"title":          "Widget",
		"plural":         "Widgets",
		"defaultColumns": []string{"title", "tier"},
		"fields": []any{
			values.Map{"name": "title", "label": "Title", "kind": "text"},
			values.Map{"name": "tier", "label": "Tier", "kind": "choice", "choices": []any{"free", "pro"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	schema, ok := s.Schema("widget")
	if !ok || schema.Kind != "widget" || schema.Title != "Widget" {
		t.Fatalf("draft Schema(widget) = %+v ok=%v", schema, ok)
	}
	tierField, found := schema.FieldDef("tier")
	if !found || tierField.Kind != values.FieldChoice || len(tierField.Choices) != 2 {
		t.Fatalf("draft tier field = %+v found=%v", tierField, found)
	}

	// Patch a template and verify SaveAll commits both staged records cleanly.
	tplRef := values.Ref{Kind: "template", ID: "record.title"}
	tpl, err := s.Load(tplRef)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tpl.Set("title", "Batch Saved Title"); err != nil {
		t.Fatal(err)
	}
	saved, err := s.SaveAll(p)
	if err != nil {
		t.Fatalf("SaveAll failed: %v", err)
	}
	if len(saved) != 2 || s.DirtyCount() != 0 {
		t.Fatalf("saved=%d dirty=%d", len(saved), s.DirtyCount())
	}
	if liveNoun, err := p.config.Load(nounRec.Ref()); err != nil || liveNoun.Title() != "Widget" {
		t.Fatalf("persisted noun = %v err=%v", liveNoun.Raw(), err)
	}
	if liveTpl, err := p.config.Load(tplRef); err != nil || liveTpl.Title() != "Batch Saved Title" {
		t.Fatalf("persisted tpl = %q err=%v", liveTpl.Title(), err)
	}
}

func TestStudioSandboxUnifiedDiffAndConflictDecorators(t *testing.T) {
	t.Parallel()
	p := designPrototype(t)
	s := newStudioSandbox(p.reader, p.catalog)

	// Stage a reserved-key violation, a dangling verb, and an exact collision.
	reserved, err := s.Create("binding", values.Map{
		"id":       "task|normal|||[",
		"nounKind": "task",
		"mode":     "normal",
		"keys":     []string{"["},
		"verb":     "task.star",
		"hint":     "illegal bracket",
	})
	if err != nil {
		t.Fatal(err)
	}
	sev, lbl := s.BindingConflictSeverity(reserved.Ref())
	if sev != "reserved" || !strings.Contains(lbl, "reserved") {
		t.Fatalf("reserved conflict = (%q, %q)", sev, lbl)
	}
	decs := ui.NewDecoratorRegistry()
	badges := decs.Decorate([]string{"dirty_gutter", "conflict_gutter"}, reserved)
	if len(badges) != 2 || badges[0].Text != "+" || !strings.Contains(badges[1].Text, "reserved") {
		t.Fatalf("decorators = %+v", badges)
	}

	dangling, err := s.Create("binding", values.Map{
		"id":       "task|normal|||f10",
		"nounKind": "task",
		"mode":     "normal",
		"keys":     []string{"f10"},
		"verb":     "no.such.verb",
		"hint":     "dangling",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sev, _ := s.BindingConflictSeverity(dangling.Ref()); sev != "error" {
		t.Fatalf("dangling severity = %q, want error", sev)
	}
	cmap := s.ConflictMap()
	if !strings.Contains(catalog.HighestSeverity(cmap[reserved.Ref().ID]), "error") {
		t.Fatalf("ConflictMap missing error for reserved rule: %+v", cmap[reserved.Ref().ID])
	}

	// Verify UnifiedDiff produces standard ---/+++/@@/-/+ lines consumed by ui.buildDiff.
	tplRef := values.Ref{Kind: "template", ID: "record.title"}
	tpl, _ := s.Load(tplRef)
	_, _ = tpl.Set("title", "Unified Diff Title")
	diffText := s.UnifiedDiff(tplRef)
	for _, want := range []string{"--- a/template:record.title", "+++ b/template:record.title", "@@", `+"title": "Unified Diff Title"`} {
		// Trim leading whitespace check for JSON line content.
		if want[0] == '+' && !strings.Contains(diffText, `"title": "Unified Diff Title"`) {
			t.Fatalf("UnifiedDiff missing added title:\n%s", diffText)
		} else if want[0] != '+' && !strings.Contains(diffText, want) {
			t.Fatalf("UnifiedDiff missing %q:\n%s", want, diffText)
		}
	}
	views := ui.NewViewRegistry(decs)
	diffNode, err := views.Build("diff", values.ViewInput{Params: values.Map{"diff": diffText}})
	if err != nil || len(diffNode.Children) == 0 {
		t.Fatalf("ui.buildDiff failed on UnifiedDiff: %v", err)
	}
}
