package ui

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type studioStatusGraph struct {
	*fakeGraph
	sandboxStatus map[values.Ref]string
	conflicts     map[values.Ref][2]string
}

func (g *studioStatusGraph) Load(ref values.Ref) (values.Record, error) {
	rec, err := g.fakeGraph.Load(ref)
	if err != nil {
		return values.Record{}, err
	}
	return rec.WithReader(g), nil
}

func (g *studioStatusGraph) SandboxStatus(ref values.Ref) string {
	return g.sandboxStatus[ref]
}

func (g *studioStatusGraph) BindingConflictSeverity(ref values.Ref) (string, string) {
	pair := g.conflicts[ref]
	return pair[0], pair[1]
}

func (g *studioStatusGraph) RecordBindingFacts(rec values.Record) values.Map {
	facts := values.Map{}
	if status := g.sandboxStatus[rec.Ref()]; status != "" {
		facts["sandboxStatus"] = status
	}
	if pair, ok := g.conflicts[rec.Ref()]; ok {
		if pair[0] != "" {
			facts["conflictSeverity"] = pair[0]
		}
		if pair[1] != "" {
			facts["conflictLabel"] = pair[1]
		}
	}
	return facts
}

func TestDirtyGutterDecorator(t *testing.T) {
	base := newFakeGraph()
	sg := &studioStatusGraph{
		fakeGraph: base,
		sandboxStatus: map[values.Ref]string{
			{Kind: "page", ID: "new"}:      "new",
			{Kind: "page", ID: "dirty"}:    "dirty",
			{Kind: "page", ID: "conflict"}: "conflict",
			{Kind: "page", ID: "warning"}:  "warning",
		},
	}
	for _, id := range []string{"new", "dirty", "conflict", "warning", "clean"} {
		base.add("page", id, values.Map{"title": "Page " + id})
	}
	d := NewDecoratorRegistry()

	cases := []struct {
		id       string
		wantText string
		wantTone string
		wantNone bool
	}{
		{id: "new", wantText: "+", wantTone: "success"},
		{id: "dirty", wantText: "●", wantTone: "warning"},
		{id: "conflict", wantText: "✕", wantTone: "error"},
		{id: "warning", wantText: "⚠", wantTone: "warning"},
		{id: "clean", wantNone: true},
	}
	for _, tc := range cases {
		rec, err := sg.Load(values.Ref{Kind: "page", ID: tc.id})
		if err != nil {
			t.Fatal(err)
		}
		if _, polluted := rec.Raw()["sandboxStatus"]; polluted {
			t.Fatalf("%s: sandbox status must never leak into rec.Raw()", tc.id)
		}
		badges := d.Decorate([]string{"dirty_gutter"}, rec)
		if tc.wantNone {
			if len(badges) != 0 {
				t.Errorf("%s: got badges %+v, want none", tc.id, badges)
			}
			continue
		}
		if len(badges) != 1 || badges[0].Text != tc.wantText || badges[0].Tone != tc.wantTone {
			t.Errorf("%s: got %+v, want [{Text:%q Tone:%q}]", tc.id, badges, tc.wantText, tc.wantTone)
		}
	}

	// Verify direct reader interface path takes precedence when Reader() is available.
	if got := resolveSandboxStatus(sg, values.Ref{Kind: "page", ID: "dirty"}, nil); got != "dirty" {
		t.Errorf("resolveSandboxStatus(reader) = %q, want dirty", got)
	}
}

func TestVerbKindDecorator(t *testing.T) {
	g := newFakeGraph()
	g.add("verb", "atomic-empty", values.Map{"title": "Archive"})
	g.add("verb", "atomic-zero-slice", values.Map{"title": "Star", "composedOf": []any{}})
	g.add("verb", "composed-any", values.Map{"title": "Triage", "composedOf": []any{
		values.Map{"step": "task.set"}, values.Map{"step": "task.star"}, values.Map{"step": "toast"},
	}})
	g.add("verb", "composed-strings", values.Map{"title": "Close", "composedOf": []string{"a", "b"}})

	d := NewDecoratorRegistry()
	cases := []struct {
		id       string
		wantText string
		wantTone string
	}{
		{id: "atomic-empty", wantText: "atomic", wantTone: "muted"},
		{id: "atomic-zero-slice", wantText: "atomic", wantTone: "muted"},
		{id: "composed-any", wantText: "composed (3)", wantTone: "accent"},
		{id: "composed-strings", wantText: "composed (2)", wantTone: "accent"},
	}
	for _, tc := range cases {
		rec := load(t, g, "verb", tc.id)
		badges := d.Decorate([]string{"verb_kind"}, rec)
		if len(badges) != 1 || badges[0].Text != tc.wantText || badges[0].Tone != tc.wantTone {
			t.Errorf("%s: got %+v, want [{Text:%q Tone:%q}]", tc.id, badges, tc.wantText, tc.wantTone)
		}
	}
}

func TestConflictGutterDecorator(t *testing.T) {
	base := newFakeGraph()
	sg := &studioStatusGraph{
		fakeGraph: base,
		conflicts: map[values.Ref][2]string{
			{Kind: "binding", ID: "b-collision"}: {"collision", "✕ collision"},
			{Kind: "binding", ID: "b-shadow"}:    {"shadow", "⚠ shadow"},
			{Kind: "binding", ID: "b-reserved"}:  {"reserved", "⛔ reserved"},
			{Kind: "binding", ID: "b-unbound"}:   {"unbound", "⊘ unbound"},
			{Kind: "binding", ID: "b-default"}:   {"collision", ""},
		},
	}
	for _, id := range []string{"b-collision", "b-shadow", "b-reserved", "b-unbound", "b-default", "b-clean"} {
		base.add("binding", id, values.Map{"key": "x", "command": "task.done"})
	}
	d := NewDecoratorRegistry()

	cases := []struct {
		id       string
		wantText string
		wantTone string
		wantNone bool
	}{
		{id: "b-collision", wantText: "✕ collision", wantTone: "error"},
		{id: "b-shadow", wantText: "⚠ shadow", wantTone: "warning"},
		{id: "b-reserved", wantText: "⛔ reserved", wantTone: "error"},
		{id: "b-unbound", wantText: "⊘ unbound", wantTone: "muted"},
		{id: "b-default", wantText: "✕ collision", wantTone: "error"},
		{id: "b-clean", wantNone: true},
	}
	for _, tc := range cases {
		rec, err := sg.Load(values.Ref{Kind: "binding", ID: tc.id})
		if err != nil {
			t.Fatal(err)
		}
		badges := d.Decorate([]string{"conflict_gutter"}, rec)
		if tc.wantNone {
			if len(badges) != 0 {
				t.Errorf("%s: got badges %+v, want none", tc.id, badges)
			}
			continue
		}
		if len(badges) != 1 || badges[0].Text != tc.wantText || badges[0].Tone != tc.wantTone {
			t.Errorf("%s: got %+v, want [{Text:%q Tone:%q}]", tc.id, badges, tc.wantText, tc.wantTone)
		}
	}

	// Verify direct reader interface path when Reader() is available.
	sev, lbl := resolveBindingConflict(sg, values.Ref{Kind: "binding", ID: "b-reserved"}, nil)
	if sev != "reserved" || lbl != "⛔ reserved" {
		t.Errorf("resolveBindingConflict(reader) = (%q, %q), want (reserved, ⛔ reserved)", sev, lbl)
	}
}

func TestBindingHintGridResponsiveColumnsAndBounds(t *testing.T) {
	hints := []values.Hint{
		{Key: "j", Label: "down"},
		{Key: "down", Label: "down"},
		{Key: "j", Label: "down"}, // duplicate key ignored
		{Key: "k", Label: "up"},
		{Key: "e", Label: "edit"},
		{Key: "s", Label: "save"},
		{Key: "u", Label: "undo"},
		{Key: "p", Label: "pin"},
	}

	// Unbounded width leaves Cols=0 for ochazuke's viewport layout and groups j/down in dispatch order.
	dynamic := bindingHintGrid("hints", hints)
	if dynamic.Kind != ochazukeui.KindGrid {
		t.Fatalf("kind = %q, want grid", dynamic.Kind)
	}
	if dynamic.Cols != 0 || dynamic.MinColW < 12 {
		t.Fatalf("dynamic grid cols=%d minColW=%d, want cols=0 minColW>=12", dynamic.Cols, dynamic.MinColW)
	}
	if len(dynamic.Children) != 6 {
		t.Fatalf("grouped children = %d, want 6", len(dynamic.Children))
	}
	firstRuns := dynamic.Children[0].Props["runs"].([]ochazukeui.InlineRun)
	if firstRuns[0].Kind != "badge" || firstRuns[0].Label != " j/down " {
		t.Errorf("first badge = %+v, want j/down badge", firstRuns[0])
	}

	// Responsive column calculation scales 1 -> 2 -> 3 -> 4 (clamped at 4).
	minColW := dynamic.MinColW
	colCases := []struct {
		width    int
		wantCols int
	}{
		{width: minColW, wantCols: 1},
		{width: minColW * 2, wantCols: 2},
		{width: minColW * 3, wantCols: 3},
		{width: minColW * 4, wantCols: 4},
		{width: minColW * 10, wantCols: 4},
	}
	for _, tc := range colCases {
		grid := bindingHintGridForWidth("hints", hints, tc.width, 4)
		if grid.Cols != tc.wantCols {
			t.Errorf("width %d (minColW=%d): cols = %d, want %d", tc.width, minColW, grid.Cols, tc.wantCols)
		}
		jsonOf(t, grid)
	}

	// Never render an 18-row wall: 24 hints bounded to maxRows=3 in 4 cols => 12 cells (11 + overflow).
	many := make([]values.Hint, 24)
	for i := range many {
		many[i] = values.Hint{Key: fmt.Sprintf("k%d", i), Label: fmt.Sprintf("action %d", i)}
	}
	bounded := bindingHintGridForWidth("many", many, 120, 3)
	if bounded.Cols != 4 || len(bounded.Children) != 12 {
		t.Fatalf("bounded cols=%d children=%d, want cols=4 children=12", bounded.Cols, len(bounded.Children))
	}
	if bounded.Box.FixedH != 3 {
		t.Errorf("bounded FixedH = %d, want 3", bounded.Box.FixedH)
	}
	last := bounded.Children[len(bounded.Children)-1]
	if !strings.Contains(last.Props["text"].(string), "+13 more") {
		t.Errorf("overflow cell = %q, want +13 more", last.Props["text"])
	}
	if bounded.Facts["overflow"] != 13 {
		t.Errorf("facts.overflow = %v, want 13", bounded.Facts["overflow"])
	}

	// Pure-data map decoding via ViewParams.
	decoded := decodeBindingHints([]map[string]any{
		{"key": "e", "label": "edit"},
		{"key": "s", "label": "save"},
		{"key": "", "label": ""},
	})
	if len(decoded) != 2 || decoded[0].Key != "e" || decoded[1].Label != "save" {
		t.Fatalf("decodeBindingHints = %+v", decoded)
	}
}

func TestStudioPreviewRibbonBodyAndHintsOptOut(t *testing.T) {
	g, views, _, _ := setup(t)
	rec := load(t, g, "task", "t1")

	t.Run("status ribbon + live previewNode + opt-in hints", func(t *testing.T) {
		live := ochazukeui.ViewNode{ID: "sample/page", Kind: ochazukeui.KindVStack, Title: "Tasks"}
		node, err := views.Build("studio-preview", values.ViewInput{
			Record: &rec,
			Params: values.Map{
				"id":          "preview",
				"dirtyCount":  2,
				"frame":       -3,
				"pinned":      true,
				"pinnedTitle": "Tasks Page",
				"subject":     "Write ui",
				"notice":      "1 conflict",
				"noticeTone":  "error",
				"width":       90,
				"previewNode": live,
				"hints": []map[string]any{
					{"key": "s", "label": "save"},
					{"key": "u", "label": "undo"},
					{"key": "p", "label": "pin"},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if node.Kind != ochazukeui.KindVStack || len(node.Children) != 3 {
			t.Fatalf("kind=%q children=%d, want vstack with 3 zones", node.Kind, len(node.Children))
		}
		ribbon := node.Children[0]
		if ribbon.ID != "preview/ribbon" || ribbon.Box.FixedH != 1 {
			t.Fatalf("ribbon = %+v, want 1-line status ribbon", ribbon)
		}
		ribbonText := ribbon.Props["text"].(string)
		for _, want := range []string{"2 staged", "Frame -3", "Pinned: Tasks Page", "Sample: Write ui", "1 conflict"} {
			if !strings.Contains(ribbonText, want) {
				t.Errorf("ribbon %q missing %q", ribbonText, want)
			}
		}
		body := node.Children[1]
		if body.ID != "sample/page" || body.Box.Flex != 1 {
			t.Errorf("body id=%q flex=%d, want sample/page flex=1", body.ID, body.Box.Flex)
		}
		footer := node.Children[2]
		if footer.ID != "preview/hints" || footer.Kind != ochazukeui.KindGrid || len(footer.Children) != 3 {
			t.Errorf("footer = %+v, want KindGrid with 3 hints", footer)
		}
		if node.Facts["showHints"] != true || node.Facts["bodyKind"] != "preview" {
			t.Errorf("facts = %+v", node.Facts)
		}
		jsonOf(t, node)
	})

	t.Run("showHints false hides footer and renders structured sections", func(t *testing.T) {
		node, err := views.Build("studio-preview", values.ViewInput{
			Params: values.Map{
				"id":        "verb-preview",
				"frame":     0,
				"showHints": false,
				"hints":     []values.Hint{{Key: "r", Label: "dry-run"}},
				"sections": []map[string]any{
					{
						"title":  "Verb Pipeline",
						"badges": []map[string]any{{"text": "composed (2)", "tone": "accent"}},
						"rows": []map[string]any{
							{"badge": "1", "tone": "accent", "label": "task.set", "detail": "status=done"},
							{"badge": "2", "tone": "accent", "label": "task.star", "detail": "starred"},
						},
					},
					{
						"title": "Dry-Run Trace",
						"tone":  "info",
						"rows": []map[string]any{
							{"badge": "✓", "tone": "success", "label": "patch task:t1", "meta": "0 errors"},
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(node.Children) != 2 {
			t.Fatalf("children = %d, want 2 (ribbon + body, hints hidden)", len(node.Children))
		}
		if !strings.Contains(node.Children[0].Props["text"].(string), "Live") {
			t.Errorf("ribbon = %q, want Live badge", node.Children[0].Props["text"])
		}
		body := node.Children[1]
		if body.Kind != ochazukeui.KindScroll || len(body.Children) != 2 {
			t.Fatalf("body kind=%q children=%d, want scroll with 2 cards", body.Kind, len(body.Children))
		}
		if body.Children[0].Kind != ochazukeui.KindCard || body.Children[0].Title != "Verb Pipeline" {
			t.Errorf("first section = %+v", body.Children[0])
		}
		if node.Facts["showHints"] != false || node.Facts["bodyKind"] != "sections" || node.Facts["sectionCount"] != 2 {
			t.Errorf("facts = %+v", node.Facts)
		}
		jsonOf(t, node)
	})

	t.Run("empty placeholder and showRibbon false", func(t *testing.T) {
		node, err := views.Build("studio-preview", values.ViewInput{
			Params: values.Map{
				"id":         "empty-preview",
				"showRibbon": false,
				"emptyText":  "Pick a binding to probe.",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(node.Children) != 1 {
			t.Fatalf("children = %d, want 1", len(node.Children))
		}
		empty, ok := findNode(node, "empty-preview/empty")
		if !ok || empty.Props["text"] != "Pick a binding to probe." || empty.Tone != "muted" {
			t.Errorf("empty node = %+v (found=%v)", empty, ok)
		}
		if node.Facts["empty"] != true || node.Facts["showRibbon"] != false {
			t.Errorf("facts = %+v", node.Facts)
		}
		jsonOf(t, node)
	})
}

func TestBuildTableFlattensMultilineCells(t *testing.T) {
	t.Parallel()
	reg := NewViewRegistry(nil)
	schema := values.Schema{Kind: "command", Fields: []values.Field{{Name: "notes", Kind: values.FieldText}, {Name: "status", Kind: values.FieldText}}}
	rec := values.NewRecord(values.Ref{Kind: "command", ID: "c1"}, schema, values.Map{
		"notes":  "#!/bin/zsh\n# line two\n\techo hi",
		"status": "pending",
	}, nil, nil)
	nav := values.NewNav("command", values.NewRecordSet([]values.Record{rec}, nil))
	node, err := reg.Build("table", values.ViewInput{Nav: &nav, Params: values.Map{"columns": []any{"notes", "status"}}})
	if err != nil {
		t.Fatalf("build table: %v", err)
	}
	rows, _ := node.Props["rows"].([]ochazukeui.TableRowSpec)
	if len(rows) != 1 || len(rows[0].Cells) != 2 {
		t.Fatalf("rows = %#v", rows)
	}
	got, _ := rows[0].Cells[0].(string)
	if strings.ContainsAny(got, "\r\n\t") || got != "#!/bin/zsh # line two echo hi" {
		t.Fatalf("multiline cell not flattened: %q", got)
	}
}
