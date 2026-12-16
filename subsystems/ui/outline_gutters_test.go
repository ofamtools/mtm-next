package ui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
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
	// Wide 2-cell emoji (💬) is clamped to … by ochazuke 1-cell gutter contract.
	wide := outlineGutterCells([]values.ChoiceOption{{Label: "💬2", Tone: "accent"}}, 3)
	if wide[0].Glyph != "…" {
		t.Fatalf("wide emoji glyph = %q, want ellipsis clamp", wide[0].Glyph)
	}
}

func TestOutlineCompositeLeftCommentBubbleOneCellAndOptOut(t *testing.T) {
	graph := newFakeGraph()
	graph.schemas["task"] = values.Schema{
		Kind: "task", SummaryField: "title",
		Fields: []values.Field{{Name: "title", Kind: values.FieldText}},
	}
	graph.schemas["note"] = values.Schema{
		Kind: "note", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "archiveStatus", Kind: values.FieldText},
			{Name: "authorKind", Kind: values.FieldText},
			{Name: "readAt", Kind: values.FieldText},
		},
	}
	graph.add("task", "t-unread", values.Map{"title": "Unread task"})
	graph.add("task", "t-read", values.Map{"title": "Read task"})
	graph.add("note", "n1", values.Map{"title": "Agent note", "archiveStatus": "active", "authorKind": "agent", "readAt": ""})
	graph.add("note", "n2", values.Map{"title": "Owner note", "archiveStatus": "active", "authorKind": "owner", "readAt": ""})
	graph.add("note", "n3", values.Map{"title": "Read agent", "archiveStatus": "active", "authorKind": "agent", "readAt": "2026-12-16T00:00:00Z"})
	tUnread := values.Ref{Kind: "task", ID: "t-unread"}
	tRead := values.Ref{Kind: "task", ID: "t-read"}
	graph.edges[tUnread] = []values.Ref{{Kind: "note", ID: "n1"}, {Kind: "note", ID: "n2"}}
	graph.edges[tRead] = []values.Ref{{Kind: "note", ID: "n3"}}

	rows := []values.Record{load(t, graph, "task", "t-unread"), load(t, graph, "task", "t-read")}
	set := values.NewRecordSet(rows, graph)
	outline := values.NewOutline(set, "", "")
	registry := NewViewRegistry(nil)

	compositeCol := map[string]any{
		"width":   4,
		"present": "composite",
		"fromParams": map[string]any{
			"enabled": "commentBubbleEnabled",
			"side":    "commentBubbleSide",
		},
		"sources": []any{
			map[string]any{
				"path": []any{"note"},
				"where": []any{
					map[string]any{"field": "archiveStatus", "op": "eq", "value": "active"},
					map[string]any{"field": "authorKind", "op": "eq", "value": "agent"},
					map[string]any{"field": "readAt", "op": "empty"},
				},
				"whenAny": map[string]any{"label": "●", "tone": "warning"},
			},
			map[string]any{
				"path":        []any{"note"},
				"where":       []any{map[string]any{"field": "archiveStatus", "op": "eq", "value": "active"}},
				"countPrefix": "↩",
				"tone":        "accent",
			},
		},
	}

	// Default left side: unread dot (warning) + 1-cell ↩ + active count (accent).
	view, err := registry.buildOutlineTree(values.ViewInput{Params: values.Map{
		"rowGutters":           []any{compositeCol},
		"commentBubbleEnabled": true,
		"commentBubbleSide":    "left",
	}}, outline, set, 0)
	if err != nil {
		t.Fatal(err)
	}
	nodes := view.Props["nodes"].([]ochazukeui.TreeNode)
	var unreadLabel strings.Builder
	for _, cell := range nodes[0].Gutters {
		if cell.Glyph != "" {
			if w := ansi.StringWidth(cell.Glyph); w != 1 {
				t.Fatalf("gutter glyph %q display width = %d, want 1", cell.Glyph, w)
			}
			unreadLabel.WriteString(cell.Glyph)
		}
	}
	if unreadLabel.String() != "●↩2" {
		t.Fatalf("unread left gutter = %q, want ●↩2", unreadLabel.String())
	}
	if nodes[0].Gutters[0].Tone != "warning" || nodes[0].Gutters[1].Tone != "accent" {
		t.Fatalf("unread gutter tones = %+v", nodes[0].Gutters)
	}
	var readLabel strings.Builder
	for _, cell := range nodes[1].Gutters {
		readLabel.WriteString(cell.Glyph)
	}
	if readLabel.String() != "↩1" {
		t.Fatalf("read left gutter = %q, want ↩1", readLabel.String())
	}

	// Opt-out commentBubbleEnabled=false removes the column completely.
	offView, err := registry.buildOutlineTree(values.ViewInput{Params: values.Map{
		"rowGutters":           []any{compositeCol},
		"commentBubbleEnabled": false,
	}}, outline, set, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range offView.Props["nodes"].([]ochazukeui.TreeNode) {
		if len(node.Gutters) != 0 || len(node.Meta) != 0 {
			t.Fatalf("opt-out node %q still had gutters=%+v meta=%+v", node.Label, node.Gutters, node.Meta)
		}
	}

	// Side="right" moves the composite comment bubble to TreeNode.Meta.
	rightView, err := registry.buildOutlineTree(values.ViewInput{Params: values.Map{
		"rowGutters":           []any{compositeCol},
		"commentBubbleEnabled": true,
		"commentBubbleSide":    "right",
	}}, outline, set, 0)
	if err != nil {
		t.Fatal(err)
	}
	rightNodes := rightView.Props["nodes"].([]ochazukeui.TreeNode)
	if len(rightNodes[0].Gutters) != 0 {
		t.Fatalf("right-side comment bubble left cells in Gutters: %+v", rightNodes[0].Gutters)
	}
	wantMeta := []ochazukeui.TreeMeta{{Text: "●", Tone: "warning"}, {Text: "↩2", Tone: "accent"}}
	if !slices.Equal(rightNodes[0].Meta, wantMeta) {
		t.Fatalf("right-side Meta = %+v, want %+v", rightNodes[0].Meta, wantMeta)
	}
}

func TestOutlineRowMetaAndUnreadForwarding(t *testing.T) {
	graph := newFakeGraph()
	graph.schemas["task"] = values.Schema{Kind: "task", SummaryField: "title", Fields: []values.Field{{Name: "title", Kind: values.FieldText}}}
	graph.schemas["lane"] = values.Schema{Kind: "lane", SummaryField: "title", Fields: []values.Field{
		{Name: "title", Kind: values.FieldText},
		{Name: "laneStatus", Kind: values.FieldText},
		{Name: "headCommit", Kind: values.FieldText},
	}}
	graph.schemas["note"] = values.Schema{Kind: "note", SummaryField: "title", Fields: []values.Field{
		{Name: "title", Kind: values.FieldText},
		{Name: "body", Kind: values.FieldText},
		{Name: "authorKind", Kind: values.FieldText},
		{Name: "archiveStatus", Kind: values.FieldText},
		{Name: "readAt", Kind: values.FieldText},
		{Name: "createdAt", Kind: values.FieldTime},
	}}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	graph.add("task", "t1", values.Map{"title": "Build DB explorer"})
	graph.add("lane", "l1", values.Map{"title": "P1 design", "laneStatus": "done", "headCommit": "6ad175ff99aa"})
	graph.add("note", "n1", values.Map{
		"body": "Design done", "authorKind": "agent", "archiveStatus": "active",
		"readAt": "", "createdAt": now.Add(-8 * time.Minute).Format(time.RFC3339Nano),
	})
	t1 := values.Ref{Kind: "task", ID: "t1"}
	graph.edges[t1] = []values.Ref{{Kind: "lane", ID: "l1"}, {Kind: "note", ID: "n1"}}

	taskRec := load(t, graph, "task", "t1")
	cfg := values.OutlineConfig{
		OpenDrawers: true,
		Drawers: []values.OutlineDrawer{{
			Kind: "task",
			Sources: []values.OutlineDrawerSource{
				{
					Section: "Lanes",
					OutlineRow: values.OutlineRow{
						Badge: "[LANE]",
						Tone:  "info",
						Meta: []values.OutlineRowMeta{
							{Field: "laneStatus", Tone: "muted", ToneMap: map[string]string{"done": "state.done.dim"}},
							{Fields: []string{"headCommit", "id"}, Prefix: "■ ", Format: "short", MaxWidth: 6, Tone: "muted"},
						},
					},
					Source: values.SourceConfig{From: values.SourceRelated, Kind: "lane"},
				},
				{
					Section: "Notes",
					OutlineRow: values.OutlineRow{
						Badge:       "[NOTE]",
						Tone:        "accent",
						Fields:      []string{"body", "title"},
						PrefixField: "authorKind",
						PrefixMap:   map[string]string{"agent": "[agent]"},
						UnreadWhere: []values.PropertyPredicate{
							{Field: "archiveStatus", Op: "eq", Value: "active"},
							{Field: "authorKind", Op: "eq", Value: "agent"},
							{Field: "readAt", Op: "empty"},
						},
						Meta: []values.OutlineRowMeta{
							{Field: "createdAt", Format: "relative", Tone: "muted"},
						},
					},
					Source: values.SourceConfig{From: values.SourceRelated, Kind: "note"},
				},
			},
		}},
	}
	nav := values.NewNav("Tasks", values.NewRecordSet([]values.Record{taskRec}, graph)).WithOutline(cfg)
	outline, _ := nav.Outline()
	registry := NewViewRegistry(nil)
	view, err := registry.buildOutlineTree(values.ViewInput{
		Params: values.Map{"now": now, "timeRelative": true},
	}, outline, outline.Visible(), 0)
	if err != nil {
		t.Fatal(err)
	}
	nodes := view.Props["nodes"].([]ochazukeui.TreeNode)
	if len(nodes) != 1 || len(nodes[0].Children) != 2 {
		t.Fatalf("expected task with 2 sections, got %+v", nodes)
	}
	lanesSection := nodes[0].Children[0]
	notesSection := nodes[0].Children[1]
	if lanesSection.Label != "Lanes" || notesSection.Label != "Notes" {
		t.Fatalf("sections = %q, %q", lanesSection.Label, notesSection.Label)
	}
	laneNode := lanesSection.Children[0]
	wantLaneMeta := []ochazukeui.TreeMeta{
		{Text: "done", Tone: "state.done.dim"},
		{Text: "■ 6ad175", Tone: "muted"},
	}
	if !slices.Equal(laneNode.Meta, wantLaneMeta) {
		t.Fatalf("lane Meta = %+v, want %+v", laneNode.Meta, wantLaneMeta)
	}
	noteNode := notesSection.Children[0]
	if noteNode.Label != "[agent] Design done" || !noteNode.Unread {
		t.Fatalf("note label=%q unread=%v, want [agent] Design done / unread=true", noteNode.Label, noteNode.Unread)
	}
	wantNoteMeta := []ochazukeui.TreeMeta{{Text: "8m ago", Tone: "muted"}}
	if !slices.Equal(noteNode.Meta, wantNoteMeta) {
		t.Fatalf("note Meta = %+v, want %+v", noteNode.Meta, wantNoteMeta)
	}
}
