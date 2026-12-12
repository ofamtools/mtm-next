package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func samplePrimitiveTask() values.Record {
	schema := values.Schema{
		Kind: "task",
		Fields: []values.Field{
			{Name: "title", Label: "Title", Kind: values.FieldText},
			{Name: "priority", Label: "Priority", Kind: values.FieldChoice},
			{Name: "workStatus", Label: "Status", Kind: values.FieldChoice},
		},
	}
	return values.NewRecord(
		values.Ref{Kind: "task", ID: "t1"},
		schema,
		values.Map{
			"title":      "Ship Line Primitives",
			"priority":   "P1",
			"workStatus": "in_progress",
		},
		nil,
		nil,
	)
}

func TestAtomicPrimitivesRenderAndInterpolate(t *testing.T) {
	t.Parallel()
	reg := NewViewRegistry(nil)
	rec := samplePrimitiveTask()

	// 1. text primitive with {{field}} interpolation and bold styling.
	txt, err := reg.Build("text", values.ViewInput{
		Record: &rec,
		Params: values.Map{"text": "Task: {{title}}", "tone": "accent", "bold": true},
	})
	if err != nil {
		t.Fatalf("build text: %v", err)
	}
	if txt.Kind != ochazukeui.KindText || txt.Tone != "accent" || txt.Props["text"] != "Task: Ship Line Primitives" || txt.Props["bold"] != true {
		t.Fatalf("unexpected text node: %+v", txt)
	}

	// 2. badge primitive with {{priority}} interpolation.
	badge, err := reg.Build("badge", values.ViewInput{
		Record: &rec,
		Params: values.Map{"text": "{{priority}}", "tone": "warning"},
	})
	if err != nil {
		t.Fatalf("build badge: %v", err)
	}
	if badge.Kind != ochazukeui.KindText || badge.Tone != "warning" || len(badge.Badges) != 1 || badge.Badges[0].Text != "P1" {
		t.Fatalf("unexpected badge node: %+v", badge)
	}
	runs, ok := badge.Props["runs"].([]ochazukeui.InlineRun)
	if !ok || len(runs) != 1 || runs[0].Kind != "badge" || strings.TrimSpace(runs[0].Label) != "P1" {
		t.Fatalf("unexpected badge runs: %+v", badge.Props["runs"])
	}

	// 3. field primitive with label + formatted record field value.
	fld, err := reg.Build("field", values.ViewInput{
		Record: &rec,
		Params: values.Map{"label": "Status", "field": "workStatus", "tone": "info"},
	})
	if err != nil {
		t.Fatalf("build field: %v", err)
	}
	if fld.Props["text"] != "Status: in_progress" || fld.Tone != "info" {
		t.Fatalf("unexpected field node: %+v", fld)
	}

	// 4. divider primitive (bare and labeled).
	div, err := reg.Build("divider", values.ViewInput{Params: values.Map{"width": 12}})
	if err != nil {
		t.Fatalf("build divider: %v", err)
	}
	if got, _ := div.Props["text"].(string); !strings.Contains(got, "───") || len([]rune(got)) != 12 {
		t.Fatalf("unexpected bare divider: %q", got)
	}
	labeledDiv, err := reg.Build("divider", values.ViewInput{
		Record: &rec,
		Params: values.Map{"label": "{{priority}} Details"},
	})
	if err != nil {
		t.Fatalf("build labeled divider: %v", err)
	}
	if got, _ := labeledDiv.Props["text"].(string); got != "─── P1 Details ───" {
		t.Fatalf("unexpected labeled divider: %q", got)
	}
}

func TestContentStackRendersLinesRowsAndInterpolation(t *testing.T) {
	t.Parallel()
	reg := NewViewRegistry(nil)
	rec := samplePrimitiveTask()

	items := []values.ContentItem{
		{Kind: values.ContentKindText, Text: "Overview", Tone: "accent", Bold: true},
		{Kind: values.ContentKindRow, Children: []values.ContentItem{
			{Kind: values.ContentKindBadge, Text: "{{priority}}", Tone: "accent"},
			{Kind: values.ContentKindText, Text: "{{title}}", Bold: true},
		}},
		{Kind: values.ContentKindField, Label: "Status", Field: "workStatus"},
		{Kind: values.ContentKindDivider, Label: "Notes"},
	}

	stack, err := reg.Build(values.ViewKeyContentStack, values.ViewInput{
		Record: &rec,
		Params: values.Map{"items": values.ContentItemsToAny(items)},
	})
	if err != nil {
		t.Fatalf("build content-stack: %v", err)
	}
	if stack.Kind != ochazukeui.KindVStack || len(stack.Children) != 4 {
		t.Fatalf("unexpected stack: kind=%q children=%d", stack.Kind, len(stack.Children))
	}
	if stack.Children[0].Props["text"] != "Overview" || stack.Children[0].Props["bold"] != true {
		t.Fatalf("line 0 = %+v", stack.Children[0])
	}
	row := stack.Children[1]
	if row.Kind != ochazukeui.KindHStack || len(row.Children) != 2 {
		t.Fatalf("line 1 expected KindHStack with 2 children, got %+v", row)
	}
	if strings.TrimSpace(row.Children[0].Props["text"].(string)) != "P1" {
		t.Fatalf("row badge child = %+v", row.Children[0])
	}
	if row.Children[1].Props["text"] != "Ship Line Primitives" {
		t.Fatalf("row title child = %+v", row.Children[1])
	}
	if stack.Children[2].Props["text"] != "Status: in_progress" {
		t.Fatalf("line 2 field = %+v", stack.Children[2])
	}
	if stack.Children[3].Props["text"] != "─── Notes ───" {
		t.Fatalf("line 3 divider = %+v", stack.Children[3])
	}

	// Without a bound record, template placeholders remain readable instead of empty.
	noRecStack, err := reg.Build(values.ViewKeyContentStack, values.ViewInput{
		Params: values.Map{"items": values.ContentItemsToAny(items)},
	})
	if err != nil {
		t.Fatalf("build content-stack without record: %v", err)
	}
	if got := noRecStack.Children[1].Children[1].Props["text"]; got != "{{title}}" {
		t.Fatalf("without record, expected {{title}} placeholder, got %v", got)
	}
	if got := noRecStack.Children[2].Props["text"]; got != "Status: {{workStatus}}" {
		t.Fatalf("without record, expected Status: {{workStatus}}, got %v", got)
	}
}
