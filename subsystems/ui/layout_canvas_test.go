package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestLayoutCanvasAdapterFocusGhostPreviewAndBorderless(t *testing.T) {
	views := NewViewRegistry(nil)
	canvas := values.DefaultLayoutCanvas(
		values.Ref{Kind: "page", ID: "tasks"},
		values.Ref{Kind: "page", ID: "tasks.draft"},
	).AssignView("table", "", "", "tasks").
		CycleSplit().AdjustSplitPreview(-5) // vertical 45% | 55% preview

	// Pass pure values.Map to prove zero Go-struct smuggling.
	node, err := views.Build("layout-canvas", values.ViewInput{
		Params: values.Map{
			"id":     "studio-canvas",
			"canvas": canvas.ToMap(),
			"width":  100,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if node.Facts["view"] != "layout-canvas" || node.Facts["splitPreview"] != true {
		t.Fatalf("unexpected canvas facts: %+v", node.Facts)
	}
	focusID, _ := node.Props["focusTarget"].(string)
	if focusID == "" {
		t.Fatal("layout-canvas did not emit focusTarget")
	}
	focused, ok := findNode(node, focusID)
	if !ok {
		t.Fatalf("focusTarget %q not found in tree", focusID)
	}
	if !focused.Focusable || focused.Tone != "focus" || focused.Props["borderToken"] != "focus.border" {
		t.Fatalf("focused canvas region lacks exclusive focus highlight: %+v", focused)
	}
	renderedJSON := jsonOf(t, node)
	if !strings.Contains(renderedJSON, "45% │ 55%") {
		t.Fatalf("ghost split preview overlay missing 45%% │ 55%%:\n%s", renderedJSON)
	}

	// Apply split, toggle focused leaf borderless, verify zero border chrome + focus indicator only on active leaf.
	applied := canvas.ApplySplit().ToggleBorder()
	node2, err := views.Build("layout-canvas", values.ViewInput{
		Params: values.Map{"id": "studio-canvas", "canvas": applied, "width": 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	focusID2, _ := node2.Props["focusTarget"].(string)
	borderlessActive, ok := findNode(node2, focusID2)
	if !ok {
		t.Fatalf("missing focused borderless node %q", focusID2)
	}
	if borderlessActive.Kind != ochazukeui.KindVStack || borderlessActive.Border {
		t.Fatalf("borderless leaf should project as bare KindVStack with Border=false, got kind=%s border=%v",
			borderlessActive.Kind, borderlessActive.Border)
	}
	if borderlessActive.Facts["borderless"] != true {
		t.Fatalf("expected borderless fact=true, got %+v", borderlessActive.Facts)
	}
	if !strings.Contains(jsonOf(t, borderlessActive), "focusIndicator") {
		t.Fatal("focused borderless leaf should keep subtle focus indicator in canvas mode")
	}

	// Move focus to sibling so the borderless region is unfocused: verify zero focus indicator on unfocused borderless region.
	moved := applied.NextLeaf()
	node3, err := views.Build("layout-canvas", values.ViewInput{
		Params: values.Map{"id": "studio-canvas", "canvas": moved, "width": 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	unfocusedBorderless, ok := findNode(node3, focusID2)
	if !ok {
		t.Fatalf("missing unfocused borderless node %q", focusID2)
	}
	if unfocusedBorderless.Border || strings.Contains(jsonOf(t, unfocusedBorderless), "focusIndicator") {
		t.Fatalf("unfocused borderless leaf should have zero border chrome and no focus indicator: %+v", unfocusedBorderless)
	}
}

func TestResponsiveMinWidthColumnRolloverCanvasAndComposition(t *testing.T) {
	// 3 weighted columns [30%, 40%, 30%] with minWidth 30.
	root := values.LayoutNode{
		ID:        "cols",
		Direction: values.LayoutDirVertical,
		Pct:       100,
		Children: []values.LayoutNode{
			{ID: "c1", Title: "Col 1", Pct: 30, MinWidth: 30, Border: values.LayoutBorderRounded},
			{ID: "c2", Title: "Col 2", Pct: 40, MinWidth: 30, Border: values.LayoutBorderRounded},
			{ID: "c3", Title: "Col 3", Pct: 30, MinWidth: 30, Border: values.LayoutBorderRounded},
		},
	}
	canvas := values.NewLayoutCanvas(root, values.Ref{}, values.Ref{})
	views := NewViewRegistry(nil)

	// At 100 cols (30+30+30 + 2 gaps = 92 <= 100): stays 1 HStack row with [30, 40, 30] flex weights.
	wide, err := views.Build("layout-canvas", values.ViewInput{
		Params: values.Map{"id": "resp", "canvas": canvas, "width": 100, "gap": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	wideCols := wide.Children[0]
	if wideCols.Kind != ochazukeui.KindHStack || len(wideCols.Children) != 3 {
		t.Fatalf("at 100 cols expected single KindHStack with 3 children, got kind=%s len=%d", wideCols.Kind, len(wideCols.Children))
	}
	if wideCols.Children[0].Box.Flex != 30 || wideCols.Children[1].Box.Flex != 40 || wideCols.Children[2].Box.Flex != 30 {
		t.Fatalf("at 100 cols flexes = [%d %d %d], want [30 40 30]",
			wideCols.Children[0].Box.Flex, wideCols.Children[1].Box.Flex, wideCols.Children[2].Box.Flex)
	}

	// At 70 cols (30+1+30 = 61 <= 70, +1+30 = 92 > 70): rolls col 3 onto row 2!
	narrow, err := views.Build("layout-canvas", values.ViewInput{
		Params: values.Map{"id": "resp", "canvas": canvas, "width": 70, "gap": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	narrowCols := narrow.Children[0]
	if narrowCols.Kind != ochazukeui.KindVStack || len(narrowCols.Children) != 2 {
		t.Fatalf("at 70 cols expected KindVStack with 2 rows, got kind=%s len=%d", narrowCols.Kind, len(narrowCols.Children))
	}
	row0, row1 := narrowCols.Children[0], narrowCols.Children[1]
	if row0.Kind != ochazukeui.KindHStack || len(row0.Children) != 2 || row0.Children[0].Box.Flex != 30 || row0.Children[1].Box.Flex != 40 {
		t.Fatalf("row 0 unexpected: kind=%s len=%d", row0.Kind, len(row0.Children))
	}
	if row1.Kind != ochazukeui.KindHStack || len(row1.Children) != 1 || row1.Children[0].Box.Flex != 30 {
		t.Fatalf("row 1 unexpected: kind=%s len=%d", row1.Kind, len(row1.Children))
	}

	// Equal weights + shared minWidth -> native ochazuke KindGrid!
	eqGrid := PackResponsiveColumns(
		[]ochazukeui.ViewNode{textNode("a", "A", ""), textNode("b", "B", ""), textNode("c", "C", "")},
		[]int{33, 33, 33}, []int{24, 24, 24}, 60, 1,
	)
	if eqGrid.Kind != ochazukeui.KindGrid || eqGrid.MinColW != 24 || eqGrid.Gap != 1 {
		t.Fatalf("equal columns expected KindGrid{MinColW:24, Gap:1}, got %+v", eqGrid)
	}

	// Same responsive rollover & border support in composition.go!
	g := newFakeGraph()
	g.add("template", "responsive-3col", values.Map{
		"root": values.Map{
			"split": []any{
				values.Map{"pct": 30, "minWidth": 30, "border": "rounded", "title": "A", "leaf": "Alpha {{title}}"},
				values.Map{"pct": 40, "minWidth": 30, "border": "normal", "title": "B", "leaf": "Beta"},
				values.Map{"pct": 30, "minWidth": 30, "border": "none", "leaf": "Gamma"},
			},
		},
	})
	rc := values.RegionConfig{TemplateRef: "responsive-3col"}
	if err := (&PageAssembler{reader: g, loader: NewLoader(g, nil, views)}).composeRegion(&rc); err != nil {
		t.Fatal(err)
	}
	task := load(t, g, "task", "t1")

	compWide, err := views.Build("composition", values.ViewInput{
		Record: &task,
		Params: mergeMaps(rc.ViewParams, values.Map{"width": 100}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if compWide.Kind != ochazukeui.KindHStack || len(compWide.Children) != 3 {
		t.Fatalf("composition wide expected KindHStack(3), got kind=%s len=%d", compWide.Kind, len(compWide.Children))
	}
	if !compWide.Children[0].Border || compWide.Children[0].Props["borderStyle"] != "rounded" {
		t.Fatalf("child 0 border not rounded: %+v", compWide.Children[0])
	}
	if !compWide.Children[1].Border || compWide.Children[1].Props["borderStyle"] != "normal" {
		t.Fatalf("child 1 border not normal: %+v", compWide.Children[1])
	}
	if compWide.Children[2].Border {
		t.Fatalf("child 2 border=none should have Border=false")
	}

	compNarrow, err := views.Build("composition", values.ViewInput{
		Record: &task,
		Params: mergeMaps(rc.ViewParams, values.Map{"width": 70}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if compNarrow.Kind != ochazukeui.KindVStack || len(compNarrow.Children) != 2 {
		t.Fatalf("composition narrow expected rolled KindVStack(2 rows), got kind=%s len=%d", compNarrow.Kind, len(compNarrow.Children))
	}
	if len(compNarrow.Children[0].Children) != 2 || len(compNarrow.Children[1].Children) != 1 {
		t.Fatalf("composition narrow row split = [%d, %d], want [2, 1]",
			len(compNarrow.Children[0].Children), len(compNarrow.Children[1].Children))
	}
}

func TestPolymorphicRecordCardAndChipOverloadsWithOptOut(t *testing.T) {
	g := newFakeGraph()
	g.add("note", "n1", values.Map{"title": "Meeting notes"})
	g.add("template", "record.card.default", values.Map{"root": values.Map{"leaf": "{{title}}"}})
	g.add("template", "record.chip.default", values.Map{"root": values.Map{"leaf": "{{title}}"}})
	g.add("template", "task.card.custom", values.Map{
		"root": values.Map{
			"stack": []any{
				values.Map{"leaf": "CUSTOM TASK CARD: {{title}}", "tone": "accent"},
				values.Map{"leaf": "STATE={{status}}", "tone": "info"},
			},
		},
	})
	g.add("template", "task.chip.custom", values.Map{
		"root": values.Map{"leaf": "★ {{title}} ({{status}})", "tone": "success"},
	})
	// Stock defaults: no kind-specific variants -> stock renderer runs.
	g.add("view", "record.card", values.Map{"templateRef": "record.card.default", "variants": []any{}})
	g.add("view", "record.chip", values.Map{"templateRef": "record.chip.default", "variants": []any{}})

	task := load(t, g, "task", "t1")
	note := load(t, g, "note", "n1")
	if _, ok := ResolveSurfaceTemplate(g, "record.card", task); ok {
		t.Fatal("stock default record.card should not trigger custom template")
	}
	if _, ok := ResolveSurfaceView(g, "record.chip", task); ok {
		t.Fatal("stock default record.chip should not trigger custom view")
	}

	// Register kind-specific forKind:"task" variants on record.card and record.chip.
	g.add("view", "record.card", values.Map{
		"templateRef": "record.card.default",
		"variants": []any{
			values.Map{"forKind": "task", "templateRef": "task.card.custom"},
		},
	})
	g.add("view", "record.chip", values.Map{
		"templateRef": "record.chip.default",
		"variants": []any{
			values.Map{"forKind": "task", "templateRef": "task.chip.custom"},
		},
	})

	sv, ok := ResolveSurfaceView(g, "record.card", task)
	if !ok || sv.TemplateRef != "task.card.custom" || sv.ForKind != "task" {
		t.Fatalf("ResolveSurfaceView(task) = %+v, ok=%v", sv, ok)
	}
	if _, ok := ResolveSurfaceView(g, "record.card", note); ok {
		t.Fatal("note should not match forKind:task variant")
	}
	if comp, ok := ResolveSurfaceTemplate(g, "record.card", task); !ok || comp == nil {
		t.Fatal("ResolveSurfaceTemplate(task) failed")
	}

	views := NewViewRegistry(nil)
	mixed := values.NewRecordSet([]values.Record{task, note}, g)
	nav := values.NewNav("Mixed", mixed)

	// buildCards implicitly uses task.card.custom for task, stock for note (ZERO caller changes!).
	cardsNode, err := views.Build("cards", values.ViewInput{Nav: &nav, Params: values.Map{"focused": true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(cardsNode.Children) != 2 {
		t.Fatalf("expected 2 cards, got %d", len(cardsNode.Children))
	}
	taskCard, noteCard := cardsNode.Children[0], cardsNode.Children[1]
	if taskCard.Kind != ochazukeui.KindCard || taskCard.Facts["customTemplate"] != "task.card.custom" {
		t.Fatalf("task card did not use custom template: %+v", taskCard)
	}
	if !strings.Contains(jsonOf(t, taskCard), "CUSTOM TASK CARD: Write ui") || !strings.Contains(jsonOf(t, taskCard), "STATE=open") {
		t.Fatalf("task card missing custom template output:\n%s", jsonOf(t, taskCard))
	}
	if noteCard.Facts["customTemplate"] != nil {
		t.Fatalf("note card unexpectedly used custom template: %+v", noteCard.Facts)
	}

	// buildChips implicitly uses task.chip.custom for task, stock for note.
	chipsNode, err := views.Build("chips", values.ViewInput{Set: &mixed})
	if err != nil {
		t.Fatal(err)
	}
	if len(chipsNode.Children) != 2 {
		t.Fatalf("expected 2 chips, got %d", len(chipsNode.Children))
	}
	taskChip, noteChip := chipsNode.Children[0], chipsNode.Children[1]
	if taskChip.Facts["customTemplate"] != "task.chip.custom" || taskChip.Props["text"] != "★ Write ui (open)" {
		t.Fatalf("task chip did not use custom template: %+v", taskChip)
	}
	if noteChip.Facts["customTemplate"] != nil || noteChip.Props["text"] != "Meeting notes" {
		t.Fatalf("note chip should stay stock: %+v", noteChip)
	}

	// Opt-out via setting:ui.customTemplates = false falls back to stock rendering!
	g.add("setting", "ui.customTemplates", values.Map{"key": "ui.customTemplates", "value": false})
	if _, ok := ResolveSurfaceTemplate(g, "record.card", task); ok {
		t.Fatal("ui.customTemplates=false should disable ResolveSurfaceTemplate")
	}
	stockCards, err := views.Build("cards", values.ViewInput{Nav: &nav})
	if err != nil {
		t.Fatal(err)
	}
	if stockCards.Children[0].Facts["customTemplate"] != nil || strings.Contains(jsonOf(t, stockCards.Children[0]), "CUSTOM TASK CARD") {
		t.Fatalf("ui.customTemplates=false did not fall back to stock card: %+v", stockCards.Children[0])
	}
	stockChips, err := views.Build("chips", values.ViewInput{Set: &mixed})
	if err != nil {
		t.Fatal(err)
	}
	if stockChips.Children[0].Facts["customTemplate"] != nil || stockChips.Children[0].Props["text"] != "Write ui" {
		t.Fatalf("ui.customTemplates=false did not fall back to stock chip: %+v", stockChips.Children[0])
	}

	// Re-enable setting, verify explicit param opt-out customTemplates=false also works.
	g.add("setting", "ui.customTemplates", values.Map{"key": "ui.customTemplates", "value": true})
	paramOptOut, err := views.Build("cards", values.ViewInput{
		Nav:    &nav,
		Params: values.Map{"customTemplates": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	if paramOptOut.Children[0].Facts["customTemplate"] != nil {
		t.Fatalf("param customTemplates=false did not fall back to stock card")
	}
}

func mergeMaps(a, b values.Map) values.Map {
	out := values.CopyJSONMap(a)
	if out == nil {
		out = values.Map{}
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}
