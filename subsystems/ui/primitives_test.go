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

func TestLaneCardStatusColorAndSublaneSwatchStrip(t *testing.T) {
	t.Parallel()
	statuses := []string{"planned", "running", "review", "merged", "done", "parked", "cancelled"}
	wantTones := map[string]string{
		"planned":   "muted",
		"running":   "info",
		"review":    "warning",
		"merged":    "magenta",
		"done":      "success",
		"parked":    "accent",
		"cancelled": "error",
	}

	g := newFakeGraph()
	g.add("lane", "lane-root", values.Map{
		"id":         "lane-root",
		"title":      "Auth Refactor",
		"laneStatus": "running",
	})
	parent := load(t, g, "lane", "lane-root")
	for _, st := range statuses {
		g.add("lane", "sub-"+st, values.Map{
			"id":         "sub-" + st,
			"title":      "Sub " + st,
			"laneStatus": st,
			"parentLane": parent.Ref(),
		})
	}
	g.add("view", "record.card", values.Map{
		"id":          "record.card",
		"templateRef": "record.card.default",
		"variants":    []any{values.Map{"forKind": "lane", "templateRef": "lane.card"}},
	})
	g.add("template", "lane.card", values.Map{
		"id": "lane.card",
		"root": values.Map{
			"ownTitle":    true,
			"colorBy":     "status",
			"statusField": "laneStatus",
			"toneMap":     values.Map{"planned": "muted", "running": "info", "review": "warning", "merged": "magenta", "done": "success", "parked": "accent", "cancelled": "error"},
			"stack": []any{
				values.Map{"leaf": "{{title}}", "tone": "title"},
				values.Map{"leaf": values.Map{
					"viewKey":      "swatch-strip",
					"childKind":    "lane",
					"parentField":  "parentLane",
					"statusField":  "laneStatus",
					"swatch":       "  ",
					"gap":          " ",
					"toneMap":      values.Map{"planned": "muted", "running": "info", "review": "warning", "merged": "magenta", "done": "success", "parked": "accent", "cancelled": "error"},
					"fallbackTone": "muted",
				}},
			},
		},
	})

	views := NewViewRegistry(nil)
	nav := values.NewNav("lane", values.NewRecordSet([]values.Record{parent}, g))
	cardsNode, err := views.Build("cards", values.ViewInput{
		Nav:    &nav,
		Params: values.Map{"width": 60},
	})
	if err != nil {
		t.Fatalf("build cards: %v", err)
	}
	if len(cardsNode.Children) != 1 {
		t.Fatalf("expected 1 card, got %d", len(cardsNode.Children))
	}
	card := cardsNode.Children[0]
	if card.Title != "" {
		t.Fatalf("ownTitle card should not duplicate card.Title header, got %q", card.Title)
	}
	if got := card.Props["cardAccent"]; got != "info" {
		t.Fatalf("cardAccent = %v, want %q (running status)", got, "info")
	}
	if len(card.Children) != 1 || len(card.Children[0].Children) != 2 {
		t.Fatalf("expected 2-line lane card body, got %+v", card.Children)
	}
	line1 := card.Children[0].Children[0]
	if got := line1.Props["text"]; got != "Auth Refactor" {
		t.Fatalf("line 1 text = %v, want %q", got, "Auth Refactor")
	}
	line2 := card.Children[0].Children[1]
	runs, ok := line2.Props["runs"].([]ochazukeui.InlineRun)
	if !ok {
		t.Fatalf("line 2 missing InlineRuns: %#v", line2.Props["runs"])
	}
	if len(runs) != 13 {
		t.Fatalf("swatch strip run count = %d, want 13 (7 swatches + 6 gaps): %+v", len(runs), runs)
	}
	seenBg := map[string]bool{}
	for i, run := range runs {
		if i%2 == 0 {
			if run.Text != "  " {
				t.Fatalf("swatch[%d].Text = %q, want 2 spaces", i/2, run.Text)
			}
			if run.Bg == "" {
				t.Fatalf("swatch[%d].Bg is empty/transparent; every status must have a solid color", i/2)
			}
			seenBg[run.Bg] = true
		} else if run.Text != " " || run.Bg != "" {
			t.Fatalf("gap[%d] = %+v, want plain single space", i/2, run)
		}
	}
	for st, tone := range wantTones {
		if !seenBg[tone] {
			t.Errorf("missing distinct solid swatch bg %q for status %q (seen=%v)", tone, st, seenBg)
		}
	}
}
