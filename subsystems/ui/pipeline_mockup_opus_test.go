package ui

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func opusTestRecord(id string, raw values.Map) values.Record {
	return values.NewRecord(
		values.Ref{Kind: "pipeline.item", ID: id},
		values.Schema{Kind: "pipeline.item", SummaryField: "title"},
		raw, nil, nil,
	)
}

func opusTestInput(screen string, width, cursorPos int, focused bool, recs []values.Record) values.ViewInput {
	nav := values.NewNav("Workspace", values.NewRecordSet(recs, nil))
	for range cursorPos {
		nav, _ = nav.ApplyMotion(values.Motion{Direction: values.DirDown, Unit: values.UnitItem})
	}
	return values.ViewInput{
		Nav: &nav,
		Params: values.Map{
			"screen":  screen,
			"width":   width,
			"focused": focused,
		},
	}
}

func opusWalkNodes(n ochazukeui.ViewNode, fn func(ochazukeui.ViewNode)) {
	fn(n)
	for _, ch := range n.Children {
		opusWalkNodes(ch, fn)
	}
}

func opusFindByID(root ochazukeui.ViewNode, target string) (ochazukeui.ViewNode, bool) {
	var found ochazukeui.ViewNode
	ok := false
	opusWalkNodes(root, func(n ochazukeui.ViewNode) {
		if !ok && n.ID == target {
			found, ok = n, true
		}
	})
	return found, ok
}

func opusCollectText(root ochazukeui.ViewNode) string {
	var b strings.Builder
	opusWalkNodes(root, func(n ochazukeui.ViewNode) {
		if n.Title != "" {
			b.WriteString(n.Title)
			b.WriteByte('\n')
		}
		if t, ok := n.Props["text"].(string); ok && t != "" {
			b.WriteString(t)
			b.WriteByte('\n')
		}
	})
	return b.String()
}

func TestPipelineMockupOpusIdeasThreeColumnBoard(t *testing.T) {
	recs := []values.Record{
		opusTestRecord("i1", values.Map{"title": "Add binding matrix toast", "itemKind": "idea", "section": "Rough Ideas", "hasCheck": true, "checked": true, "badge": "#ux"}),
		opusTestRecord("i2", values.Map{"title": "Split oversized auth spec", "itemKind": "idea", "section": "Rough Ideas", "hasCheck": true, "checked": false, "badge": "#auth"}),
		opusTestRecord("r1", values.Map{"title": "Refine Selected Ideas", "itemKind": "action", "section": "Refiner", "badgeTone": "accent", "action": values.Command{Verb: "pipeline.refine"}}),
		opusTestRecord("t1", values.Map{"title": "Polish binding-matrix UX", "itemKind": "task", "section": "Active Tasks", "badge": "Ready", "badgeTone": "success", "action": values.Command{Verb: "pipeline.launch"}}),
	}

	wide, err := buildPipelineMockupOpus(opusTestInput("ideas", 110, 0, true, recs))
	if err != nil {
		t.Fatalf("buildPipelineMockupOpus wide error: %v", err)
	}
	board, ok := opusFindByID(wide, "mockup-opus/ideas/board")
	if !ok {
		t.Fatalf("missing ideas board container")
	}
	if board.Kind != ochazukeui.KindHStack || len(board.Children) != 3 {
		t.Fatalf("wide ideas board = (%s, %d cols), want KindHStack with 3 columns", board.Kind, len(board.Children))
	}
	wantCols := []string{"1 · Rough Ideas", "2 · Refiner Actions", "3 · Active Tasks"}
	for i, want := range wantCols {
		if !strings.Contains(board.Children[i].Title, want) {
			t.Errorf("col %d title = %q, want substring %q", i, board.Children[i].Title, want)
		}
	}
	var checkCount int
	opusWalkNodes(board.Children[0], func(n ochazukeui.ViewNode) {
		if n.Facts["primitive"] == "check" {
			checkCount++
		}
	})
	if checkCount != 2 {
		t.Fatalf("ideas column check-squares = %d, want 2", checkCount)
	}
	text := opusCollectText(wide)
	for _, want := range []string{"BLUEPRINTS", "💬 Ask Agent", "☑", "☐", "Refine Selected Ideas", "Polish binding-matrix UX"} {
		if !strings.Contains(text, want) {
			t.Errorf("wide ideas output missing %q", want)
		}
	}
	focusID, _ := wide.Props["focusTarget"].(string)
	if _, solved := ochazukeui.Render(wide, ochazukeui.DefaultDarkTheme(), focusID, 110, 32); len(solved.Rects) == 0 {
		t.Fatalf("expected non-empty layout rects when rendering wide ideas board")
	}

	narrow, err := buildPipelineMockupOpus(opusTestInput("ideas", 60, 0, true, recs))
	if err != nil {
		t.Fatalf("buildPipelineMockupOpus narrow error: %v", err)
	}
	narrowBoard, ok := opusFindByID(narrow, "mockup-opus/ideas/board")
	if !ok || narrowBoard.Kind != ochazukeui.KindVStack || len(narrowBoard.Children) != 3 {
		t.Fatalf("narrow ideas board = (%v, %s, %d), want KindVStack with 3 stacked columns", ok, narrowBoard.Kind, len(narrowBoard.Children))
	}
}

func TestPipelineMockupOpusRunsStructuredPanels(t *testing.T) {
	recs := []values.Record{
		opusTestRecord("a1", values.Map{"title": "+ Launch New Run", "itemKind": "action", "badgeTone": "accent", "action": values.Command{Verb: "pipeline.launch"}}),
		opusTestRecord("run1", values.Map{
			"title": "Harden OAuth refresh", "itemKind": "run", "section": "Live Runs",
			"meta": "feat/oauth-refresh", "badge": "running", "badgeTone": "accent",
			"secondaryBadge": "Blueprint: TDD", "hasCheck": true, "checked": true,
			"stepper": "Spec ✓ → Red-TDD ✓ → Impl ● → Gate · → QA",
			"detail":  "2 tasks attached · elapsed 4m12s",
		}),
		opusTestRecord("c1", values.Map{"title": "subsystems/auth/token.go", "itemKind": "conflict", "section": "Conflicts", "badge": "overlap", "badgeTone": "danger"}),
		opusTestRecord("q1", values.Map{"title": "Rotate refresh token on retry?", "itemKind": "question", "section": "Agent Questions", "badge": "waiting", "badgeTone": "warning"}),
	}

	root, err := buildPipelineMockupOpus(opusTestInput("runs", 104, 1, true, recs))
	if err != nil {
		t.Fatalf("buildPipelineMockupOpus runs error: %v", err)
	}
	text := opusCollectText(root)
	for _, want := range []string{
		"BLUEPRINTS", "Live", "Completed", "+ Launch New Run", "💬 Ask Agent",
		"Branch / Meta", "feat/oauth-refresh", "Status / QA", "☑ QA Required",
		"Progress Stepper", "Spec ✓ → Red-TDD ✓ → Impl ● → Gate · → QA",
		"Branch File-Touch Conflicts", "subsystems/auth/token.go",
		"Agent Questions & Walkthrough", "Rotate refresh token on retry?",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("runs output missing %q", want)
		}
	}
	grid, ok := opusFindByID(root, "mockup-opus/runs/item/1/grid")
	if !ok || grid.Kind != ochazukeui.KindHStack || len(grid.Children) != 3 {
		t.Fatalf("run metadata grid = (%v, %s, %d), want 3-part KindHStack", ok, grid.Kind, len(grid.Children))
	}
	sub, ok := opusFindByID(root, "mockup-opus/runs/sub")
	if !ok || sub.Kind != ochazukeui.KindHStack || len(sub.Children) != 2 {
		t.Fatalf("runs sub-section = (%v, %s, %d), want paired 2-column KindHStack", ok, sub.Kind, len(sub.Children))
	}
}

func TestPipelineMockupOpusCascadeFourLevels(t *testing.T) {
	recs := []values.Record{
		opusTestRecord("ov1", values.Map{"title": "Model", "itemKind": "override", "section": "Cascade Matrix", "meta": "gpt-5 | inherit | claude-opus-5-5 | claude-sonnet-4"}),
		opusTestRecord("ov2", values.Map{"title": "Reasoning", "itemKind": "cascade", "section": "Cascade Matrix", "meta": "low → medium → high → —"}),
		opusTestRecord("kit1", values.Map{"title": "Full TDD Blueprint", "itemKind": "kit", "section": "Launch Kits", "badge": "default", "action": values.Command{Verb: "kit.open"}}),
	}

	for _, screen := range []string{"kits", "playground"} {
		root, err := buildPipelineMockupOpus(opusTestInput(screen, 110, 0, true, recs))
		if err != nil {
			t.Fatalf("%s build error: %v", screen, err)
		}
		text := opusCollectText(root)
		for _, header := range []string{"Phase Default", "Pipeline", "Blueprint", "Run Override ✓", "claude-sonnet-4 ✓", "high ✓", "Full TDD Blueprint"} {
			if !strings.Contains(text, header) {
				t.Errorf("%s output missing %q", screen, header)
			}
		}
		row0, ok := opusFindByID(root, "mockup-opus/cascade/item/0")
		if !ok || row0.Facts["cascadeWinner"] != 3 {
			t.Errorf("%s row 0 cascadeWinner = %v, want 3 (Run Override)", screen, row0.Facts["cascadeWinner"])
		}
		row1, ok := opusFindByID(root, "mockup-opus/cascade/item/1")
		if !ok || row1.Facts["cascadeWinner"] != 2 {
			t.Errorf("%s row 1 cascadeWinner = %v, want 2 (Blueprint)", screen, row1.Facts["cascadeWinner"])
		}
	}
}

func TestPipelineMockupOpusQAMasterDetailAndPunchList(t *testing.T) {
	recs := []values.Record{
		opusTestRecord("qa1", values.Map{"title": "Verify 2-pane resize", "itemKind": "qa", "hasCheck": true, "checked": true, "badge": "pass", "subtitle": "Drag split border", "detail": "Right pane reflows cleanly"}),
		opusTestRecord("qa2", values.Map{"title": "Check modal focus trap", "itemKind": "qa", "hasCheck": true, "checked": false, "badge": "fail", "badgeTone": "danger", "subtitle": "Press Esc in overlay", "detail": "Focus returns to trigger"}),
		opusTestRecord("p1", values.Map{"title": "Fix Esc return focus", "itemKind": "punch", "section": "Punch List", "badge": "high", "badgeTone": "danger"}),
	}

	root, err := buildPipelineMockupOpus(opusTestInput("qa", 104, 1, true, recs))
	if err != nil {
		t.Fatalf("qa build error: %v", err)
	}
	split, ok := opusFindByID(root, "mockup-opus/qa/split")
	if !ok || split.Kind != ochazukeui.KindHStack || len(split.Children) != 2 {
		t.Fatalf("qa split = (%v, %s, %d), want 2-column KindHStack", ok, split.Kind, len(split.Children))
	}
	detailText := opusCollectText(split.Children[1])
	for _, want := range []string{"Check modal focus trap", "Press Esc in overlay", "Focus returns to trigger"} {
		if !strings.Contains(detailText, want) {
			t.Errorf("qa focused detail preview missing %q; got:\n%s", want, detailText)
		}
	}
	text := opusCollectText(root)
	for _, want := range []string{"One at a time", "Show all", "Punch List Summary", "Fix Esc return focus"} {
		if !strings.Contains(text, want) {
			t.Errorf("qa output missing %q", want)
		}
	}
}

func TestPipelineMockupOpusCursorFocusTracking(t *testing.T) {
	recs := []values.Record{
		opusTestRecord("a0", values.Map{"title": "+ Add Provider", "itemKind": "action", "action": values.Command{Verb: "provider.create"}}),
		opusTestRecord("m1", values.Map{"title": "Online", "itemKind": "metric", "badge": "3/3", "action": values.Command{Verb: "provider.health"}}),
		opusTestRecord("p2", values.Map{"title": "Anthropic Claude", "itemKind": "provider", "section": "Providers", "hasCheck": true, "checked": true, "badge": "ready", "action": values.Command{Verb: "provider.toggle"}}),
		opusTestRecord("p3", values.Map{"title": "OpenAI Codex", "itemKind": "link", "section": "Providers", "action": values.Command{Verb: "provider.open"}}),
		opusTestRecord("s4", values.Map{"title": "Max Parallel Runs", "itemKind": "setting", "section": "Resource Gates", "meta": "4 parallel", "action": values.Command{Verb: "setting.edit"}}),
	}

	seen := map[string]int{}
	for idx := range recs {
		root, err := buildPipelineMockupOpus(opusTestInput("providers", 104, idx, true, recs))
		if err != nil {
			t.Fatalf("cursor %d build error: %v", idx, err)
		}
		target, _ := root.Props["focusTarget"].(string)
		if target == "" {
			t.Fatalf("cursor %d produced empty focusTarget", idx)
		}
		if prev, dup := seen[target]; dup {
			t.Fatalf("cursor %d reused focusTarget %q from cursor %d", idx, target, prev)
		}
		seen[target] = idx
		node, ok := opusFindByID(root, target)
		if !ok {
			t.Fatalf("cursor %d focusTarget %q not found in ViewNode tree", idx, target)
		}
		if !node.Focusable || node.Facts["focused"] != true {
			t.Errorf("cursor %d focused node %q: Focusable=%v Facts[focused]=%v", idx, target, node.Focusable, node.Facts["focused"])
		}
		if !strings.HasSuffix(target, fmt.Sprintf("/item/%d", idx)) {
			t.Errorf("cursor %d focusTarget = %q, want suffix /item/%d", idx, target, idx)
		}
	}

	unfocused, err := buildPipelineMockupOpus(opusTestInput("providers", 104, 2, false, recs))
	if err != nil {
		t.Fatalf("unfocused build error: %v", err)
	}
	if target, _ := unfocused.Props["focusTarget"].(string); target != "" {
		t.Fatalf("unfocused view focusTarget = %q, want empty", target)
	}
}
