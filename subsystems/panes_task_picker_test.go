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
