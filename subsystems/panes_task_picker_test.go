package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestPanePickRootTaskAndClear(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	root := mustCreate(t, p.Records(), "task", values.Map{"title": "Root task"})
	child := mustCreate(t, p.Records(), "task", values.Map{"title": "Child task", "parent": root.Ref()})
	mustCreate(t, p.Records(), "task", values.Map{"title": "Grandchild task", "parent": child.Ref()})
	archived := mustCreate(t, p.Records(), "task", values.Map{"title": "Archived root"})
	if _, err := archived.Archive(); err != nil {
		t.Fatal(err)
	}
	pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Loose pane", "runStatus": "running"})
	h := mountPanes(t, p)
	h.selectRow(pane.Title())
	h.wantGroup("No project", pane.Title())

	h.key("A")
	wantPicker(t, h.screen, "modal.picker", "Assign root task · Loose pane")
	if got := portalRefs(collectionRegion(t, h.screen).Nav().Items().Items()); !slices.Equal(got, []values.Ref{root.Ref()}) {
		t.Fatalf("picker rows = %v, want only %s", got, root.Ref())
	}
	assertPickerKeyIsolation(t, p, h.screen)
	h.key("enter")
	assertViewLayer(t, h.screen, "panes", 0)
	saved := reload(t, p, pane)
	if got, ok := saved.Field("task").AsRef(); !ok || got != root.Ref() {
		t.Fatalf("pane.task = %v, want %s", got, root.Ref())
	}
	if got := portalRefs(saved.Related("task").Items()); !slices.Equal(got, []values.Ref{root.Ref()}) {
		t.Fatalf("pane task graph targets = %v, want %s", got, root.Ref())
	}
	h.wantGroup(root.Title(), root.Title(), pane.Title())
	wantToast(t, h.screen, "Assigned Loose pane to root task Root task")

	h.selectRow(pane.Title())
	h.key("A")
	wantPicker(t, h.screen, "modal.picker", "Assign root task · Loose pane")
	rows := collectionRegion(t, h.screen).Nav().Items().Items()
	if len(rows) != 2 || rows[0].Ref() != root.Ref() || rows[1].Title() != "Clear root task" {
		t.Fatalf("picker rows = %v, want root followed by the clear option", portalRefs(rows))
	}
	h.key("G")
	h.key("enter")
	assertViewLayer(t, h.screen, "panes", 0)
	saved = reload(t, p, pane)
	if got, ok := saved.Field("task").AsRef(); ok {
		t.Fatalf("pane.task = %v after clearing", got)
	}
	if got := saved.Related("task"); !got.Empty() {
		t.Fatalf("pane kept %d task graph targets after clearing", got.Len())
	}
	h.wantGroup("No project", pane.Title())
	wantToast(t, h.screen, "Cleared root task on Loose pane")
	if h.screen.StoreRev() != p.Records().Reader().Rev() {
		t.Fatalf("screen revision = %d, store = %d", h.screen.StoreRev(), p.Records().Reader().Rev())
	}
}

func TestPanePickRootTaskTarget(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Task"})
	pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Explicit pane", "runStatus": "running"})
	screen := taskIndexScreen(t, p)
	picked := relationCommand(t, p, screen, "pane.pickTask", values.Args{"pane": pane.Ref()})
	wantPicker(t, picked, "modal.picker", "Assign root task · Explicit pane")
	wantSelected(t, picked, task.Ref())

	for _, args := range []values.Args{nil, {"pane": task.Ref()}} {
		execution := p.Actions().Execute(p.Actions().Evaluate(values.CommandEvent{
			Command: values.Command{Verb: "pane.pickTask", Args: args},
		}, screen))
		if execution.Err() == nil || execution.Screen().Top().Z() != 0 {
			t.Fatalf("non-pane target %v produced screen Z=%d, err=%v", args, execution.Screen().Top().Z(), execution.Err())
		}
	}
}

func TestPanePickRootTaskCreateFromFilter(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	project := mustCreate(t, p.Records(), "project", values.Map{"title": "Alpha Project"})
	existing := mustCreate(t, p.Records(), "task", values.Map{"title": "Auth overhaul", "project": project.Ref()})
	pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Auth pane", "project": project.Ref(), "runStatus": "running"})

	h := mountPanes(t, p)
	h.selectRow(pane.Title())
	h.key("A")
	wantPicker(t, h.screen, "modal.picker", "Assign root task · Auth pane")

	// Empty filter: no synthetic create option.
	if rows := collectionRegion(t, h.screen).Nav().VisibleItems().Items(); len(rows) != 1 || rows[0].Ref() != existing.Ref() {
		t.Fatalf("initial picker rows = %v, want only %s", portalRefs(rows), existing.Ref())
	}

	// Filter matching existing task still appends "+ Create root task".
	h.key("/")
	for _, r := range "Auth" {
		h.key(string(r))
	}
	rows := collectionRegion(t, h.screen).Nav().VisibleItems().Items()
	if len(rows) != 2 || rows[0].Ref() != existing.Ref() || rows[1].Title() != `+ Create root task "Auth"` {
		t.Fatalf("matching filter rows = %v (%q), want existing + create option", portalRefs(rows), rowTitles(rows))
	}

	// Continuing to a non-matching title leaves the create option selectable.
	for _, r := range " SSO" {
		h.key(string(r))
	}
	rows = collectionRegion(t, h.screen).Nav().VisibleItems().Items()
	if len(rows) != 1 || rows[0].Title() != `+ Create root task "Auth SSO"` {
		t.Fatalf("non-matching filter rows = %v, want only create option", rowTitles(rows))
	}

	// Commit filter and accept the create option -> creates root task and assigns pane.
	h.key("enter")
	h.key("enter")
	assertViewLayer(t, h.screen, "panes", 0)
	saved := reload(t, p, pane)
	taskRef, ok := saved.Field("task").AsRef()
	if !ok || taskRef.IsZero() || taskRef == existing.Ref() {
		t.Fatalf("pane.task = %v, want newly created root task", taskRef)
	}
	created, err := p.Records().Load(taskRef)
	if err != nil {
		t.Fatalf("get created task %s: %v", taskRef, err)
	}
	if created.Title() != "Auth SSO" {
		t.Fatalf("created task title = %q, want %q", created.Title(), "Auth SSO")
	}
	if parent, hasParent := created.Field("parent").AsRef(); hasParent && !parent.IsZero() {
		t.Fatalf("created task parent = %s, want root task (no parent)", parent)
	}
	if proj, ok := created.Field("project").AsRef(); !ok || proj != project.Ref() {
		t.Fatalf("created task project = %v, want %s", proj, project.Ref())
	}
	wantToast(t, h.screen, "Created root task Auth SSO and assigned Auth pane")
}

func rowTitles(rows []values.Record) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Title()
	}
	return out
}
