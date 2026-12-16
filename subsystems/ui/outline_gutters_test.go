package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestOutlineGutterPreparationReusedAcrossCursorMoves(t *testing.T) {
	graph := &projectionGraph{fakeGraph: newFakeGraph(), rev: 1}
	graph.schemas["task"] = values.Schema{
		Kind: "task", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "parent", Kind: values.FieldRef, RefKind: "task"},
		},
	}
	graph.schemas["note"] = values.Schema{
		Kind: "note", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "authorKind", Kind: values.FieldText},
			{Name: "readAt", Kind: values.FieldText},
		},
	}
	graph.add("task", "t1", values.Map{"title": "First"})
	graph.add("task", "t2", values.Map{"title": "Second"})
	graph.add("note", "n1", values.Map{"title": "Reply", "authorKind": "agent", "readAt": ""})
	t1 := values.Ref{Kind: "task", ID: "t1"}
	n1 := values.Ref{Kind: "note", ID: "n1"}
	graph.edges[t1] = []values.Ref{n1}

	settings := mapSettings{"outline.richHeader": false}
	views := NewViewRegistry(nil)
	loader := NewConfigLoader(graph, settings, views, EmbeddedPages())
	projector := NewProjector(views, settings)

	page, err := loader.Open(values.Route{View: "outline"})
	if err != nil {
		t.Fatal(err)
	}
	screen := loader.Mount(page)
	projector.Project(screen)
	initialRelated := graph.related
	if initialRelated == 0 {
		t.Fatal("expected initial outline gutter projection to read related records")
	}

	region, _ := screen.Top().Page().FocusedRegion()
	screen = applyProjectionCapability(t, screen, region, "list.down", nil)
	projector.Project(screen)
	if graph.related != initialRelated {
		t.Fatalf("cursor movement recomputed outline gutters: related=%d -> %d", initialRelated, graph.related)
	}

	// Advancing the graph revision invalidates prepared gutters so fresh data appears.
	graph.rev++
	projector.Project(screen)
	if graph.related == initialRelated {
		t.Fatal("expected graph revision bump to recompute outline gutters")
	}
}

// A column reads options from view params (fromParams), and its cells keep
// each run's tone and end in an ellipsis when the runs overflow the width.
func TestOutlineGutterParamsAndRuns(t *testing.T) {
	in := values.ViewInput{Params: values.Map{
		"dotsMax":    3,
		"rowGutters": []any{map[string]any{"width": 4, "present": "dots", "fromParams": map[string]any{"max": "dotsMax"}}},
	}}
	encoded, err := outlineGutterConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	var columns []values.OutlineGutterColumn
	if err := json.Unmarshal(encoded, &columns); err != nil || len(columns) != 1 || columns[0].Max != 3 {
		t.Fatalf("columns=%+v err=%v", columns, err)
	}
	cells := outlineGutterCells([]values.ChoiceOption{{Label: "✓✓", Tone: "done"}, {Label: " ▶▶", Tone: "run"}}, 4)
	var got []string
	for _, cell := range cells {
		got = append(got, cell.Glyph+"/"+cell.Tone)
	}
	if want := "✓/done ✓/done  /run …/run"; strings.Join(got, " ") != want {
		t.Fatalf("cells %q, want %q", strings.Join(got, " "), want)
	}
}
