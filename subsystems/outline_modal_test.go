package subsystems_test

import (
	"fmt"
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestOutlineModalTitleAndParent(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	setOutlineEditPosition(t, proto, "modal")
	parent := mustCreate(t, proto.Records(), "task", values.Map{"title": "Parent [board]", "order": 1})
	item := mustCreate(t, proto.Records(), "task", values.Map{"title": "Second root", "order": 2})
	start := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "j")

	rename := listKeys(t, proto, start, "i")
	assertOutlineModal(t, proto, rename, "Rename outline item", "Root", item.Title(), "insert")
	rename = listKeys(t, proto, rename, "ctrl+u")
	rename = prototypeKey(t, proto, rename, "paste", "Renamed")
	rename = listKeys(t, proto, rename, "tab")
	assertOutlineModal(t, proto, rename, "Rename outline item", parent.Title(), "Renamed", "insert")
	assertOutlinePlacement(t, proto, item.Ref(), values.Ref{}, "2")
	rename = listKeys(t, proto, rename, "shift+tab")
	assertOutlineModal(t, proto, rename, "Rename outline item", "Root", "Renamed", "insert")
	rename = listKeys(t, proto, rename, "tab", "esc")
	assertRouteLayer(t, rename, start.ActiveRoute().Key(), 0)
	assertSelection(t, collectionRegion(t, rename).Nav(), "Renamed")
	assertOutlinePlacement(t, proto, item.Ref(), parent.Ref(), "1")

	draft := listKeys(t, proto, rename, "o")
	assertOutlineModal(t, proto, draft, "Create outline item", parent.Title(), "", "insert")
	draft = listKeys(t, proto, draft, "shift+tab")
	assertOutlineModal(t, proto, draft, "Create outline item", "Root", "", "insert")
	draft = prototypeKey(t, proto, draft, "paste", "New root")
	draft = listKeys(t, proto, draft, "enter")
	assertOutlineModal(t, proto, draft, "Create outline item", "Root", "", "insert")
	saved := listKeys(t, proto, draft, "enter")
	selected, _ := collectionRegion(t, saved).Selected()
	assertSelection(t, collectionRegion(t, saved).Nav(), "New root")
	assertOutlinePlacement(t, proto, selected.Ref(), values.Ref{}, "2")

	cancel := listKeys(t, proto, saved, "a", "shift+enter", "x", "alt+enter", "y")
	assertOutlineModal(t, proto, cancel, "Rename outline item", "Root", "New root\nx\ny", "insert")
	cancel = listKeys(t, proto, cancel, "ctrl+c")
	assertRouteLayer(t, cancel, saved.ActiveRoute().Key(), 0)
	assertSelection(t, collectionRegion(t, cancel).Nav(), "New root")
	if title := loadPrototypeRecord(t, proto, selected.Ref()).Title(); title != "New root" {
		t.Fatalf("cancel saved the draft as %q", title)
	}
}

func assertOutlineModal(t *testing.T, proto *subsystems.Prototype, screen values.Screen, heading, parent, title, mode string) {
	t.Helper()
	assertRouteLayer(t, screen, "outline_edit_modal", 1)
	region := collectionRegion(t, screen)
	input, ok := region.Input()
	if !ok || input.Mode() != mode || input.Value() != title {
		t.Fatalf("title editor mode %q, value %q, present %t", input.Mode(), input.Value(), ok)
	}
	assertPrototypeFrameText(t, proto, screen, []string{heading, "Parent: " + parent}, nil)
}

func TestOutlineTabsKeepFocusOnCollection(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	parent := mustCreate(t, proto.Records(), "task", values.Map{"title": "Parent", "order": 1})
	child := mustCreate(t, proto.Records(), "task", values.Map{"title": "Child", "order": 2})
	screen := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "j")
	focus := screen.Top().Page().FocusID()
	screen = listKeys(t, proto, screen, "tab")
	assertOutlinePlacement(t, proto, child.Ref(), parent.Ref(), "1")
	screen = listKeys(t, proto, screen, "shift+tab")
	assertOutlinePlacement(t, proto, child.Ref(), values.Ref{}, "2")
	if screen.Top().Page().FocusID() != focus {
		t.Fatal("hierarchy shortcuts changed the focused region")
	}
	assertSelection(t, collectionRegion(t, screen).Nav(), "Child")
}

func TestOutlineInsertRejectsAnAnchorThatChangedParents(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "outline.inlineEditPosition"}), "value", "modal")
	parent := mustCreate(t, proto.Records(), "task", values.Map{"title": "New parent", "order": 1})
	anchor := mustCreate(t, proto.Records(), "task", values.Map{"title": "Anchor", "order": 2})
	screen := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "j", "o")
	screen = prototypeKey(t, proto, screen, "paste", "Unsaved")
	mustSet(t, anchor, "parent", parent.Ref())
	before, err := store.LatestChangeSetNumber()
	if err != nil {
		t.Fatal(err)
	}
	screen = listKeys(t, proto, screen, "enter")
	after, err := store.LatestChangeSetNumber()
	if err != nil || after != before {
		t.Fatalf("stale placement changed revision from %d to %d: %v", before, after, err)
	}
	if !slices.ContainsFunc(screen.Notifications(), func(toast values.Toast) bool { return toast.Tone == "error" }) {
		t.Fatal("stale placement did not report an error")
	}
}

func TestOutlineTitleEditsPreserveSiblingOrderAndViewport(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	var refs []values.Ref
	for i := range 20 {
		fields := values.Map{"title": fmt.Sprintf("Item %02d", i)}
		if i < 10 {
			fields["order"] = 1
		}
		refs = append(refs, mustCreate(t, proto.Records(), "task", fields).Ref())
	}
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 72, Height: 10}}
	step := func(screen values.Screen, key, text string) values.Screen {
		t.Helper()
		next, _, _, err := proto.Step(screen, values.KeyEvent{Key: key, Text: text}, target)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	screen := openInlineOutline(t, proto, proto.TasksRoute())
	for _, key := range []string{"G", "k", "k", "z", "z"} {
		screen = step(screen, key, "")
	}
	start := collectionRegion(t, screen).Nav()
	if start.Window().Offset == 0 || start.Window().Cursor != 17 {
		t.Fatalf("fixture did not scroll to the expected row: %+v", start.Window())
	}
	screen = step(screen, "r", "")
	screen = step(screen, "paste", " renamed")
	mustSet(t, loadPrototypeRecord(t, proto, refs[1]), "title", "Changed externally")
	screen = step(screen, "enter", "")
	assertOutlineInput(t, screen, "")
	nav := collectionRegion(t, screen).Nav()
	if nav.Window() != start.Window() {
		t.Fatalf("rename changed viewport from %+v to %+v", start.Window(), nav.Window())
	}
	assertSelection(t, nav, "Item 17 renamed")
	screen = step(screen, "enter", "")
	assertOutlineBrowse(t, screen)

	screen = step(screen, "O", "")
	screen = step(screen, "paste", "Inserted")
	screen = step(screen, "esc", "")
	nav = collectionRegion(t, screen).Nav()
	selected, _ := nav.Selected()
	assertSelection(t, nav, "Inserted")
	want := slices.Insert(slices.Clone(refs), 17, selected.Ref())
	var got []values.Ref
	for _, item := range nav.VisibleItems().Items() {
		got = append(got, item.Ref())
	}
	if !slices.Equal(got, want) || nav.Window().Offset != start.Window().Offset {
		t.Fatalf("insert changed sibling order or viewport: want offset %d, got %+v", start.Window().Offset, nav.Window())
	}
}
