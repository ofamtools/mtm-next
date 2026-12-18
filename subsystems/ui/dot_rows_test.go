package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	native "ofam.dev/ochazuke/ui"
)

func TestSegmentedControlHighlightsTheActiveSegment(t *testing.T) {
	control, ok := values.DecodeSegmentedControl(values.Map{"segments": values.Map{
		"param": "kind", "default": "turn",
		"items": []any{values.Map{"value": "turn", "label": "Turns"}, values.Map{"value": "task", "label": "Tasks"}},
		"more":  values.Map{"label": "More ▾", "command": "overview.pickKind"},
	}})
	if !ok {
		t.Fatal("segments did not decode")
	}
	node := projectSegmentedControl("segments", control, values.Route{Params: values.Map{"kind": "task"}})
	if text := node.Props["text"]; text != "[ Turns │ ● Tasks ]  More ▾" {
		t.Fatalf("segments read %q", text)
	}
	runs := node.Props["runs"].([]native.InlineRun)
	if runs[3].Bg != "accent" || runs[3].Command != values.SegmentSetVerb || runs[3].Args["value"] != "task" {
		t.Fatalf("active segment run %+v, want an accented link that sets kind=task", runs[3])
	}
	if cycled := control.Cycle(values.Route{Params: values.Map{"kind": "task"}}, 1); cycled.Args["value"] != "turn" {
		t.Fatalf("cycling past the last segment set %v, want it to wrap to turn", cycled.Args["value"])
	}
}

func TestDotRowsPaintFromPreparedRowsOnly(t *testing.T) {
	piped := values.NewRecord(values.Ref{Kind: "task", ID: "a"}, values.Schema{}, values.Map{"title": "Piped"}, nil, nil)
	plain := values.NewRecord(values.Ref{Kind: "task", ID: "b"}, values.Schema{}, values.Map{"title": "Plain"}, nil, nil)
	nav := values.NewNav("tasks", values.NewRecordSet([]values.Record{piped, plain}, nil))
	lane := values.Ref{Kind: "lane", ID: "l"}
	prepared := preparedDotRows{rows: map[values.Ref]dotRowView{
		piped.Ref(): {dots: values.DotRow{
			Phases:  []values.Dot{{Glyph: "✓", Phase: true}, {Glyph: "○", Phase: true}},
			Related: []values.Dot{{Ref: lane, Glyph: "▶", Tone: "state.working"}},
		}, meta: "Retry pane"},
		plain.Ref(): {},
	}}
	params := values.Map{"width": 40, paramDotRows: prepared, paramDotFocusRow: piped.Ref().String(), paramDotFocusAt: 3}
	node, err := buildDotRows(values.ViewInput{Nav: &nav, Params: params})
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, child := range node.Children {
		lines = append(lines, child.Props["text"].(string))
	}
	if len(lines) != 3 || strings.TrimSpace(lines[0]) != "✓○" || !strings.HasSuffix(lines[1], "  ▶") || !strings.Contains(lines[2], "Plain") {
		t.Fatalf("rows painted %q, want a phase line only above the piped row", lines)
	}
	runs := node.Children[1].Props["runs"].([]native.InlineRun)
	if last := runs[len(runs)-1]; last.Bg != "accent" || last.Args["index"] != 3 || last.Ref == nil || last.Ref.ID != "l" {
		t.Fatalf("focused dot run %+v, want the accented lane dot at index 3", last)
	}
}

func TestDotRowsKeepTheStripInsideTheRowForLongTitlesAndMeta(t *testing.T) {
	long := strings.Repeat("prompt title ", 10)[:120]
	rec := values.NewRecord(values.Ref{Kind: "turn", ID: "a"}, values.Schema{}, values.Map{"title": long}, nil, nil)
	nav := values.NewNav("turns", values.NewRecordSet([]values.Record{rec}, nil))
	dots := []values.Dot{{Glyph: "▶"}, {Glyph: "◆"}, {Glyph: "✎"}}
	for _, tc := range []struct{ title, meta string }{{long, long}, {"Short", long}, {long, ""}, {long, "2m"}} {
		for _, width := range []int{20, 40, 80, 120} {
			row := dotRowPaint{ref: rec.Ref(), title: tc.title, width: width, selected: true,
				view: dotRowView{dots: values.DotRow{Related: dots}, meta: tc.meta}}
			plain := row.mainLine("row").Props["text"].(string)
			if displayWidth(plain) != width || !strings.HasSuffix(plain, "  ▶◆✎") {
				t.Fatalf("width %d, title %d cells, meta %d cells: line is %d cells %q, want the three dots at the right edge",
					width, len(tc.title), len(tc.meta), displayWidth(plain), plain)
			}
			if tc.title == "Short" && !strings.Contains(plain, "Short  pro") {
				t.Fatalf("width %d: a short title lost its place or its meta: %q", width, plain)
			}
		}
	}
	// The built view obeys the same budget from its width param.
	prepared := preparedDotRows{rows: map[values.Ref]dotRowView{rec.Ref(): {dots: values.DotRow{Related: dots}, meta: long}}}
	for _, width := range []int{40, 80} {
		node, err := buildDotRows(values.ViewInput{Nav: &nav, Params: values.Map{"width": width, paramDotRows: prepared}})
		if err != nil {
			t.Fatal(err)
		}
		plain := node.Children[0].Props["text"].(string)
		if displayWidth(plain) > width || !strings.HasSuffix(plain, "  ▶◆✎") || !strings.Contains(plain, "  prompt") {
			t.Fatalf("width %d: built row %q (%d cells) clips its dots or drops its meta", width, plain, displayWidth(plain))
		}
	}
}
