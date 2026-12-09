package ui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type panicGraphReader struct{ t *testing.T }

func (p panicGraphReader) Load(ref values.Ref) (values.Record, error) {
	p.t.Fatalf("unexpected store I/O in renderer: Load(%s)", ref)
	return values.Record{}, nil
}
func (p panicGraphReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	p.t.Fatalf("unexpected store I/O in renderer: Query(%+v)", spec)
	return values.RecordSet{}, nil
}
func (p panicGraphReader) Related(from values.Ref, kind string) ([]values.Record, error) {
	p.t.Fatalf("unexpected store I/O in renderer: Related(%s, %s)", from, kind)
	return nil, nil
}
func (p panicGraphReader) Schema(kind string) (values.Schema, bool) {
	p.t.Fatalf("unexpected store I/O in renderer: Schema(%s)", kind)
	return values.Schema{}, false
}
func (p panicGraphReader) Rev() int64 { return 0 }

func sampleRichRelationGraph() values.RelationGraph {
	return values.RelationGraph{
		Origin:      values.Ref{Kind: "turn", ID: "turn-1"},
		OriginTitle: "Fix layout lag",
		MaxDepth:    3,
		Nodes: []values.RelationGraphNode{
			{
				PathKey:    "root",
				Hop:        0,
				TargetKind: "turn",
				Ref:        values.Ref{Kind: "turn", ID: "turn-1"},
				Title:      "Fix layout lag",
				Icon:       "▸",
				Kind:       values.RelationEdgeOrigin,
				Targets:    []values.Ref{{Kind: "turn", ID: "turn-1"}},
				Children: []values.RelationGraphNode{
					{
						PathKey:    "root/pane",
						Hop:        1,
						EdgeName:   "pane",
						Direction:  "out",
						TargetKind: "pane",
						Ref:        values.Ref{Kind: "pane", ID: "pane-1"},
						Title:      "Worker Pane",
						Icon:       "▣",
						Kind:       values.RelationEdgeHasOne,
						Targets:    []values.Ref{{Kind: "pane", ID: "pane-1"}},
						Children: []values.RelationGraphNode{
							{
								PathKey:    "root/pane/lane",
								Hop:        2,
								EdgeName:   "lane",
								Direction:  "out",
								TargetKind: "lane",
								Ref:        values.Ref{Kind: "lane", ID: "lane-2"},
								Title:      "Mermaid Graph Lane",
								Icon:       "⎇",
								Status:     "Running",
								StatusTone: "success",
								Kind:       values.RelationEdgePinned,
								Targets: []values.Ref{
									{Kind: "lane", ID: "lane-1"},
									{Kind: "lane", ID: "lane-2"},
								},
								Children: []values.RelationGraphNode{
									{
										PathKey:    "root/pane/lane/origin",
										Hop:        3,
										EdgeName:   "origin",
										Direction:  "in",
										TargetKind: "turn",
										Ref:        values.Ref{Kind: "turn", ID: "turn-1"},
										Title:      "Fix layout lag",
										Kind:       values.RelationEdgeCycle,
										Targets:    []values.Ref{{Kind: "turn", ID: "turn-1"}},
									},
								},
							},
							{
								PathKey:    "root/pane/lanes",
								Hop:        2,
								EdgeName:   "lanes",
								Direction:  "in",
								TargetKind: "lane",
								Title:      "Lanes",
								Kind:       values.RelationEdgeHasMany,
								Targets: []values.Ref{
									{Kind: "lane", ID: "lane-1"},
									{Kind: "lane", ID: "lane-2"},
									{Kind: "lane", ID: "lane-3"},
								},
							},
						},
					},
					{
						PathKey:    "root/doc",
						Hop:        1,
						EdgeName:   "doc",
						Direction:  "out",
						TargetKind: "document",
						Ref:        values.Ref{Kind: "document", ID: "doc-7"},
						Title:      "Rich UI Design Spec",
						Icon:       "▤",
						Kind:       values.RelationEdgeHasOne,
						Targets:    []values.Ref{{Kind: "document", ID: "doc-7"}},
					},
				},
			},
		},
	}
}

func collectRowLines(node ochazukeui.ViewNode) []string {
	var lines []string
	for _, ch := range node.Children {
		if text, ok := ch.Props["text"].(string); ok {
			lines = append(lines, text)
		}
	}
	return lines
}

func collectAllRuns(node ochazukeui.ViewNode) []ochazukeui.InlineRun {
	var all []ochazukeui.InlineRun
	for _, ch := range node.Children {
		if runs, ok := ch.Props["runs"].([]ochazukeui.InlineRun); ok {
			all = append(all, runs...)
		}
	}
	return all
}

func TestBuildRelationGraphRendersSpineArrowsPillsAndCycle(t *testing.T) {
	graph := sampleRichRelationGraph()
	node, err := BuildRelationGraph(values.ViewInput{
		Params: values.Map{
			"relationGraph": graph,
			"focusedPath":   "root/pane/lanes",
			"width":         108,
		},
	})
	if err != nil {
		t.Fatalf("BuildRelationGraph failed: %v", err)
	}
	if node.Kind != ochazukeui.KindVStack {
		t.Fatalf("Kind = %q, want %q", node.Kind, ochazukeui.KindVStack)
	}
	if empty, _ := node.Facts["empty"].(bool); empty {
		t.Fatalf("expected non-empty graph")
	}

	lines := collectRowLines(node)
	joined := strings.Join(lines, "\n")

	for _, want := range []string{
		"╭", "╮", "╰", "╯",
		"H0", "H1", "P2",
		"Fix layout lag",
		"Worker Pane",
		"Mermaid Graph Lane",
		"▶",
		"lanes (3) · pick 1",
		"↩ Turn: Fix layout lag",
		"Rich UI Design Spec",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("rendered graph missing %q:\n%s", want, joined)
		}
	}
	if !strings.Contains(joined, "├") && !strings.Contains(joined, "└") {
		t.Errorf("expected vertical branch trunk connectors (├/└):\n%s", joined)
	}

	// Verify focus highlighting uses semantic "focus" token on focused pill.
	runs := collectAllRuns(node)
	foundFocus := false
	foundWarning := false
	foundAccent := false
	for _, r := range runs {
		if r.Tone == "focus" && strings.Contains(r.Text, "lanes (3)") {
			foundFocus = true
		}
		if r.Tone == "accent" {
			foundAccent = true
		}
		if strings.Contains(r.Text, "\x1b[") {
			t.Fatalf("found raw ANSI escape in InlineRun: %q", r.Text)
		}
	}
	if !foundFocus {
		t.Errorf("expected focused has-many pill to use semantic 'focus' tone")
	}
	if !foundAccent {
		t.Errorf("expected active path to use semantic 'accent' tone")
	}

	// Focusing root instead should color unfocused has-many pill with "warning".
	rootFocused, err := BuildRelationGraph(values.ViewInput{
		Params: values.Map{
			"relationGraph": graph,
			"focusedPath":   "root",
			"width":         100,
		},
	})
	if err != nil {
		t.Fatalf("BuildRelationGraph (root focus) failed: %v", err)
	}
	for _, r := range collectAllRuns(rootFocused) {
		if r.Tone == "warning" && strings.Contains(r.Text, "lanes (3)") {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Errorf("expected unfocused has-many pill to use semantic 'warning' tone")
	}

	// Ensure zero hardcoded hex color literals or raw ANSI escapes in serialized ViewNode.
	rawJSON := jsonOf(t, node)
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{6}|#[0-9a-fA-F]{3}|\\u001b\[|\\x1b\[`)
	if match := hexRe.FindString(rawJSON); match != "" {
		t.Fatalf("ViewNode JSON contains forbidden hex or escape literal %q", match)
	}

	// Render through real ochazuke theme renderer to verify valid tokens & rendering.
	frame, _ := ochazukeui.Render(node, ochazukeui.DefaultDarkTheme(), node.ID, 100, 16)
	stripANSI := regexp.MustCompile(`\x1b\[[0-9;:]*m`)
	plainFrame := stripANSI.ReplaceAllString(frame.ANSI, "")
	if !strings.Contains(plainFrame, "Fix layout lag") || !strings.Contains(plainFrame, "lanes (3)") {
		t.Fatalf("ochazuke rendered frame missing expected graph text:\n%s", plainFrame)
	}
}

func TestBuildRelationGraphNarrowWidthTruncation(t *testing.T) {
	graph := sampleRichRelationGraph()
	for _, width := range []int{44, 30} {
		node, err := BuildRelationGraph(values.ViewInput{
			Params: values.Map{
				"relationGraph": graph,
				"focusedPath":   "root/pane/lane",
				"width":         width,
			},
		})
		if err != nil {
			t.Fatalf("width %d: %v", width, err)
		}
		lines := collectRowLines(node)
		if len(lines) == 0 {
			t.Fatalf("width %d: expected rendered rows", width)
		}
		for i, line := range lines {
			if gotW := displayWidth(line); gotW > width {
				t.Errorf("width %d: row %d displayWidth=%d exceeds %d: %q", width, i, gotW, width, line)
			}
		}
	}
}

func TestBuildRelationGraphEmptyState(t *testing.T) {
	rec := values.NewRecord(
		values.Ref{Kind: "note", ID: "n1"},
		values.Schema{Kind: "note", Title: "Note"},
		values.Map{"title": "Lonely Note"},
		nil, nil,
	)
	node, err := BuildRelationGraph(values.ViewInput{Record: &rec})
	if err != nil {
		t.Fatalf("BuildRelationGraph empty failed: %v", err)
	}
	if empty, _ := node.Facts["empty"].(bool); !empty {
		t.Fatalf("expected Facts[empty]=true, got %+v", node.Facts)
	}
	lines := collectRowLines(node)
	if len(lines) != 1 || lines[0] != "No linked records yet" {
		t.Fatalf("empty lines = %v, want [\"No linked records yet\"]", lines)
	}
	if node.Children[0].Tone != "muted" {
		t.Fatalf("empty line tone = %q, want muted", node.Children[0].Tone)
	}
}

func TestBuildRelationGraphZeroStoreIO(t *testing.T) {
	spy := panicGraphReader{t: t}
	schema := values.Schema{
		Kind: "lane", Title: "Lane",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "task", Kind: values.FieldRef, RefKind: "task"},
		},
	}
	rec := values.NewRecord(
		values.Ref{Kind: "lane", ID: "l1"},
		schema,
		values.Map{"title": "Pure Lane", "task": values.Ref{Kind: "task", ID: "t1"}},
		spy, nil,
	)

	// 1. Fallback path (no precomputed relationGraph): must detach reader and perform zero store I/O.
	node, err := BuildRelationGraph(values.ViewInput{Record: &rec, Params: values.Map{"width": 80}})
	if err != nil {
		t.Fatalf("fallback BuildRelationGraph failed: %v", err)
	}
	joined := strings.Join(collectRowLines(node), "\n")
	if !strings.Contains(joined, "Pure Lane") || !strings.Contains(joined, "task") {
		t.Fatalf("expected offline FieldRef graph, got:\n%s", joined)
	}

	// 2. Precomputed path: also performs zero store I/O.
	precomputed := sampleRichRelationGraph()
	node2, err := BuildRelationGraph(values.ViewInput{
		Record: &rec,
		Params: values.Map{"relationGraph": &precomputed, "width": 90},
	})
	if err != nil {
		t.Fatalf("precomputed BuildRelationGraph failed: %v", err)
	}
	if fmt.Sprint(node2.Facts["origin"]) != "turn:turn-1" {
		t.Fatalf("expected precomputed origin turn:turn-1, got %v", node2.Facts["origin"])
	}
}

func TestRelationGraphPageTemplateParses(t *testing.T) {
	cfg, found, err := EmbeddedPages().PageConfig("relation_graph")
	if err != nil {
		t.Fatalf("PageConfig(relation_graph) error: %v", err)
	}
	if !found {
		t.Fatalf("expected embedded relation_graph.json page")
	}
	if cfg.ID != "relation_graph" || len(cfg.Regions) != 2 {
		t.Fatalf("unexpected page config: %+v", cfg)
	}
	if cfg.Regions[0].ViewKey != "relation-graph" || cfg.Regions[0].Source.From != values.SourceRecord {
		t.Fatalf("unexpected region config: %+v", cfg.Regions[0])
	}
	if cfg.Regions[1].ViewKey != "show" || cfg.Regions[1].Follows != "graph" {
		t.Fatalf("unexpected detail follower region config: %+v", cfg.Regions[1])
	}
}
