package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func edgeKey(t *testing.T, p *subsystems.Prototype, screen values.Screen, key string, want int) values.Screen {
	t.Helper()
	verb := "list.down"
	if key == "k" {
		verb = "list.up"
	}
	ev := p.Actions().Evaluate(values.KeyEvent{Key: key, Text: key}, screen)
	if cmd, ok := ev.Command(); !ok || cmd.Verb != verb {
		t.Fatalf("%s resolved to %q, want %s (%+v)", key, cmd.Verb, verb, ev.Trace())
	}
	next := listKeys(t, p, screen, key)
	assertRouteLayer(t, next, screen.ActiveRoute().Key(), screen.Top().Z())
	region := collectionRegion(t, next)
	window := region.Nav().Window()
	if _, hasInput := region.Input(); hasInput || window.Cursor != want {
		t.Fatalf("%s: cursor=%d want=%d, filter input open=%v", key, window.Cursor, want, hasInput)
	}
	facts := values.AxisFromWindow(window).Facts()
	if facts["atTop"] != (want == 0) || facts["atBottom"] != (want == window.Total-1) {
		t.Fatalf("%s: edge facts disagree with %+v: %v", key, window, facts)
	}
	if want == 0 && window.Offset != 0 {
		t.Fatalf("%s: offset at the first row = %d, want 0", key, window.Offset)
	}
	return next
}

func checkListEdgeWrap(t *testing.T, p *subsystems.Prototype, screen values.Screen) {
	t.Helper()
	screen = relationCommand(t, p, screen, "list.bottom", nil)
	last := collectionRegion(t, screen).Nav().Window().Total - 1
	if last < 1 {
		t.Fatalf("need at least two rows, got %d", last+1)
	}
	screen = edgeKey(t, p, screen, "j", last)
	screen = edgeKey(t, p, screen, "j", 0)
	screen = edgeKey(t, p, screen, "k", 0)
	edgeKey(t, p, screen, "k", last)
}

func TestListEdgeWrapIndex(t *testing.T) {
	_, p := openPrototypeStore(t)
	seedPrototypeGraph(t, p)
	index := taskIndexScreen(t, p)
	checkListEdgeWrap(t, p, index)

	screen := listKeys(t, p, index, "G")
	screen = edgeKey(t, p, screen, "j", 2)
	screen = edgeKey(t, p, screen, "k", 1)
	screen = edgeKey(t, p, screen, "j", 2)
	edgeKey(t, p, screen, "j", 2)

	setSetting(t, p, "list.wrapAtEdge", false)
	index = taskIndexScreen(t, p)
	screen = listKeys(t, p, index, "G")
	for range 3 {
		screen = edgeKey(t, p, screen, "j", 2)
	}
	screen = listKeys(t, p, screen, "g", "g")
	for range 3 {
		screen = edgeKey(t, p, screen, "k", 0)
	}
}

func TestListEdgeWrapPickers(t *testing.T) {
	_, p := openPrototypeStore(t)
	_, _, pane := seedPrototypeGraph(t, p)
	doc := mustCreate(t, p.Records(), "document", values.Map{
		"title": "Hint source", "body": "https://example.com/one\nhttps://example.com/two",
	})
	ref := doc.Ref()
	page, err := p.UI().Open(values.Route{View: "document", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	panes := mountPanes(t, p)
	panes.selectRow(pane.Title())
	index := taskIndexScreen(t, p)
	for _, tc := range []struct {
		name, view string
		origin     values.Screen
		keys       []string
		z          int
	}{
		{"Relate", "noun_picker", index, []string{"R"}, 1},
		{"Hints", "hints_picker", p.UI().Mount(page), []string{"g", "h"}, 1},
		{"Assign task", "modal.picker", panes.screen, []string{"A"}, 1},
		{"Open page", "page_picker", index, []string{"g", "p"}, 1},
		{"Theme", "theme_picker", index, []string{"g", "C"}, 0},
		{"Command palette", "palette", index, []string{":"}, 1},
		{"Help", "help", index, []string{"?"}, 1},
		{"Act actions", "act_picker", index, []string{";"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modal := listKeys(t, p, tc.origin, tc.keys...)
			assertViewLayer(t, modal, tc.view, tc.z)
			checkListEdgeWrap(t, p, modal)
		})
	}

	t.Run("Opted-out picker", func(t *testing.T) {
		setSetting(t, p, "list.wrapAtEdge", false)
		modal := listKeys(t, p, taskIndexScreen(t, p), "g", "p")
		assertViewLayer(t, modal, "page_picker", 1)
		modal = relationCommand(t, p, modal, "list.bottom", nil)
		last := collectionRegion(t, modal).Nav().Window().Total - 1
		modal = edgeKey(t, p, modal, "j", last)
		modal = edgeKey(t, p, modal, "j", last)
		modal = relationCommand(t, p, modal, "list.top", nil)
		modal = edgeKey(t, p, modal, "k", 0)
		edgeKey(t, p, modal, "k", 0)
	})
}

func TestListEdgeWrapContextAndMultiSelect(t *testing.T) {
	_, p := openPrototypeStore(t)
	seedPrototypeGraph(t, p)
	index := taskIndexScreen(t, p)

	context := listKeys(t, p, index, ";").FocusRegion("context")
	assertViewLayer(t, context, "act_picker", 1)
	checkListEdgeWrap(t, p, context)

	multi := relationCommand(t, p, index, "route.push", values.Args{
		"view": "multi_picker",
		"items": []values.Map{
			{"title": "Alpha", "selected": false},
			{"title": "Beta", "selected": true},
		},
	})
	multi = listKeys(t, p, multi, "esc")
	assertViewLayer(t, multi, "multi_picker", 1)
	if mode := collectionRegion(t, multi).LocalMode(); mode != "multi-select-browse" {
		t.Fatalf("multi-select browse mode = %q", mode)
	}
	checkListEdgeWrap(t, p, multi)
}
