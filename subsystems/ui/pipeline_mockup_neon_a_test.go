package ui

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func makeNeonARecord(id string, fields values.Map, cmd *values.Command) values.Record {
	raw := maps.Clone(fields)
	if raw == nil {
		raw = values.Map{}
	}
	if cmd != nil {
		raw["action"] = *cmd
	}
	return values.NewRecord(values.Ref{Kind: "pipeline.item", ID: id}, values.Schema{}, raw, nil, nil)
}

func makeNeonAInput(screen, title, subtitle string, cursorIdx int, recs ...values.Record) values.ViewInput {
	nav := values.NewNav(title, values.NewRecordSet(recs, nil))
	if cursorIdx > 0 {
		nav, _ = nav.ApplyMotion(values.Motion{Direction: values.DirDown, Unit: values.UnitItem, Count: cursorIdx})
	}
	return values.ViewInput{
		Nav: &nav,
		Params: values.Map{
			"id":       "neon-a-test",
			"screen":   screen,
			"title":    title,
			"subtitle": subtitle,
			"focused":  true,
			"width":    110,
		},
	}
}

func walkNeonANodes(node ochazukeui.ViewNode, fn func(ochazukeui.ViewNode)) {
	fn(node)
	for _, child := range node.Children {
		walkNeonANodes(child, fn)
	}
}

func collectNeonAText(root ochazukeui.ViewNode) string {
	var b strings.Builder
	walkNeonANodes(root, func(n ochazukeui.ViewNode) {
		if t, ok := n.Props["text"].(string); ok && t != "" {
			b.WriteString(t)
			b.WriteByte('\n')
		}
	})
	return b.String()
}

func hasNeonAFocusStyle(node ochazukeui.ViewNode) bool {
	found := false
	walkNeonANodes(node, func(n ochazukeui.ViewNode) {
		if runs, ok := n.Props["runs"].([]ochazukeui.InlineRun); ok {
			for _, r := range runs {
				if r.Bg == "focus.bg" && r.Tone == "focus.fg" {
					found = true
				}
			}
		}
	})
	return found
}

func TestBuildPipelineMockupNeonA_RunsOpsWorkbench(t *testing.T) {
	recs := []values.Record{
		makeNeonARecord("act-launch", values.Map{"screen": "runs", "itemKind": "action", "title": "+ Launch New Run", "badgeTone": "accent"}, &values.Command{Verb: "pipeline.launch"}),
		makeNeonARecord("act-pg", values.Map{"screen": "runs", "itemKind": "action", "title": "Dry-Run in Playground", "badgeTone": "info"}, &values.Command{Verb: "pipeline.playground"}),
		makeNeonARecord("kpi-1", values.Map{"screen": "runs", "itemKind": "kpi", "title": "Active Runs", "badge": "3", "subtitle": "of 4 max"}, nil),
		makeNeonARecord("kpi-2", values.Map{"screen": "runs", "itemKind": "kpi", "title": "Blocking Questions", "badge": "1", "badgeTone": "warning"}, nil),
		makeNeonARecord("kpi-3", values.Map{"screen": "runs", "itemKind": "kpi", "title": "Awaiting QA", "badge": "1", "badgeTone": "info"}, nil),
		makeNeonARecord("kpi-4", values.Map{"screen": "runs", "itemKind": "kpi", "title": "Conflict-Free", "badge": "2/3", "badgeTone": "success"}, nil),
		makeNeonARecord("q-1", values.Map{"screen": "runs", "itemKind": "question", "title": "Preserve legacy CLI alias?", "badge": "Blocking Run", "subtitle": "Run #42 · Impl"}, &values.Command{Verb: "question.answer"}),
		makeNeonARecord("run-1", values.Map{
			"screen": "runs", "itemKind": "run", "section": "Active Runs",
			"title": "Auth token refresh", "badge": "Running", "badgeTone": "accent",
			"secondaryBadge": "Require QA",
			"stepper":        "✓ Spec → ✓ Red-TDD → ● Impl → ○ Gate → ○ QA",
			"subtitle":       "branch: feat/auth-refresh", "meta": "4 files touched",
		}, &values.Command{Verb: "run.inspect", Args: values.Args{"id": "run-1"}}),
		makeNeonARecord("conf-safe", values.Map{"screen": "runs", "itemKind": "conflict", "title": "feat/auth-refresh", "subtitle": "4 files", "badge": "Safe to Merge", "badgeTone": "success"}, &values.Command{Verb: "run.merge"}),
		makeNeonARecord("conf-hit", values.Map{"screen": "runs", "itemKind": "conflict", "title": "feat/ui-nav", "subtitle": "subsystems/ui/page.go", "badge": "2 Overlaps", "badgeTone": "error"}, &values.Command{Verb: "run.conflicts"}),
	}

	root, err := buildPipelineMockupNeonA(makeNeonAInput("runs", "Live & Completed Runs", "", 7, recs...))
	if err != nil {
		t.Fatalf("buildPipelineMockupNeonA error: %v", err)
	}
	text := collectNeonAText(root)
	for _, want := range []string{
		"PLAYBOOKS · Live & Completed Runs",
		"View: Neon A (g V to switch)",
		"+ Launch New Run",
		"Dry-Run in Playground",
		"Active Runs",
		"Preserve legacy CLI alias?",
		"Auth token refresh",
		"Require QA",
		"✓ Spec → ✓ Red-TDD → ● Impl → ○ Gate → ○ QA",
		"branch: feat/auth-refresh",
		"Safe to Merge",
		"2 Overlaps",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("expected rendered text to contain %q\ngot:\n%s", want, text)
		}
	}

	kpiStrip := root.ByID("neon-a-test/kpi-strip/0")
	if kpiStrip == nil || kpiStrip.Kind != ochazukeui.KindHStack || len(kpiStrip.Children) != 4 {
		t.Fatalf("expected 4-card KPI HStack strip, got %+v", kpiStrip)
	}
	for i, card := range kpiStrip.Children {
		if card.Kind != ochazukeui.KindCard || !card.Border || !card.Focusable {
			t.Errorf("kpi[%d] expected bordered focusable KindCard, got kind=%s border=%v focusable=%v", i, card.Kind, card.Border, card.Focusable)
		}
	}

	qCard := root.ByID("neon-a-test/item/6")
	if qCard == nil || qCard.Kind != ochazukeui.KindCard || qCard.Tone != "warning" {
		t.Fatalf("expected warning question card, got %+v", qCard)
	}

	runCard := root.ByID("neon-a-test/item/7")
	if runCard == nil || runCard.Kind != ochazukeui.KindCard || !runCard.Border {
		t.Fatalf("expected bordered run KindCard, got %+v", runCard)
	}
	if root.Props["focusTarget"] != "neon-a-test/item/7" {
		t.Errorf("focusTarget = %v, want neon-a-test/item/7", root.Props["focusTarget"])
	}
	if !hasNeonAFocusStyle(*runCard) {
		t.Errorf("expected focused run card to apply focus.bg/focus.fg highlight")
	}
	if len(runCard.Actions) != 1 || runCard.Actions[0].Command != "run.inspect" {
		t.Errorf("expected run card RouteAction run.inspect, got %+v", runCard.Actions)
	}

	safeRow := root.ByID("neon-a-test/item/8")
	overlapRow := root.ByID("neon-a-test/item/9")
	if safeRow == nil || safeRow.Facts["safe"] != true {
		t.Errorf("expected safe conflict row with safe=true, got %+v", safeRow)
	}
	if overlapRow == nil || overlapRow.Facts["safe"] != false {
		t.Errorf("expected overlap conflict row with safe=false, got %+v", overlapRow)
	}
}

func TestBuildPipelineMockupNeonA_FocusWalksEveryItem(t *testing.T) {
	recs := []values.Record{
		makeNeonARecord("a0", values.Map{"screen": "runs", "itemKind": "action", "title": "New Run"}, &values.Command{Verb: "v.a0"}),
		makeNeonARecord("k1", values.Map{"screen": "runs", "itemKind": "kpi", "title": "Active", "badge": "2"}, &values.Command{Verb: "v.k1"}),
		makeNeonARecord("q2", values.Map{"screen": "runs", "itemKind": "question", "title": "Use SQLite WAL?"}, &values.Command{Verb: "v.q2"}),
		makeNeonARecord("r3", values.Map{"screen": "runs", "itemKind": "run", "section": "Runs", "title": "Run Alpha", "stepper": "✓ Spec → ● Impl"}, &values.Command{Verb: "v.r3"}),
		makeNeonARecord("t4", values.Map{"screen": "runs", "itemKind": "toggle", "section": "Options", "title": "Require QA", "checked": true, "hasCheck": true}, &values.Command{Verb: "v.t4"}),
		makeNeonARecord("c5", values.Map{"screen": "runs", "itemKind": "conflict", "title": "feat/alpha", "badge": "Safe to Merge", "badgeTone": "success"}, &values.Command{Verb: "v.c5"}),
	}
	wantVerbs := []string{"v.a0", "v.k1", "v.q2", "v.r3", "v.t4", "v.c5"}

	for idx, wantVerb := range wantVerbs {
		root, err := buildPipelineMockupNeonA(makeNeonAInput("runs", "Runs", "", idx, recs...))
		if err != nil {
			t.Fatalf("cursor=%d error: %v", idx, err)
		}
		wantID := fmt.Sprintf("neon-a-test/item/%d", idx)
		if got := root.Props["focusTarget"]; got != wantID {
			t.Fatalf("cursor=%d focusTarget = %v, want %s", idx, got, wantID)
		}
		target := root.ByID(wantID)
		if target == nil {
			t.Fatalf("cursor=%d missing focus target node %s", idx, wantID)
		}
		if !target.Focusable {
			t.Errorf("cursor=%d node %s is not Focusable", idx, wantID)
		}
		if target.Facts["focused"] != true {
			t.Errorf("cursor=%d node %s Facts[focused] = %v, want true", idx, wantID, target.Facts["focused"])
		}
		if len(target.Actions) == 0 || target.Actions[0].Command != wantVerb {
			t.Errorf("cursor=%d node %s Actions = %+v, want %s", idx, wantID, target.Actions, wantVerb)
		}
		if !hasNeonAFocusStyle(*target) {
			t.Errorf("cursor=%d node %s missing focus.bg/focus.fg styling", idx, wantID)
		}
	}
}

func TestBuildPipelineMockupNeonA_QACheckSquaresAndPunchList(t *testing.T) {
	recs := []values.Record{
		makeNeonARecord("qa-pass", values.Map{"screen": "qa", "itemKind": "qa_item", "section": "Checklist", "title": "Trial server boots", "checked": true, "hasCheck": true, "badge": "Pass", "badgeTone": "success"}, &values.Command{Verb: "qa.toggle"}),
		makeNeonARecord("qa-fail", values.Map{"screen": "qa", "itemKind": "qa_item", "section": "Checklist", "title": "Modal traps focus", "checked": false, "hasCheck": true, "badge": "Fail", "badgeTone": "error", "detail": "Esc leaves focus behind"}, &values.Command{Verb: "qa.toggle"}),
		makeNeonARecord("set-1", values.Map{"screen": "qa", "itemKind": "setting", "section": "Gates", "title": "Block merge on punch list", "checked": true, "hasCheck": true}, &values.Command{Verb: "setting.toggle"}),
	}
	root, err := buildPipelineMockupNeonA(makeNeonAInput("qa", "Pre-Merge QA", "", 1, recs...))
	if err != nil {
		t.Fatalf("buildPipelineMockupNeonA error: %v", err)
	}
	for _, idx := range []int{0, 1, 2} {
		n := root.ByID(fmt.Sprintf("neon-a-test/item/%d", idx))
		if n == nil || n.Facts["primitive"] != "check" {
			t.Errorf("item %d expected check primitive, got %+v", idx, n)
		}
	}
	text := collectNeonAText(root)
	if !strings.Contains(text, "☑ Trial server boots") || !strings.Contains(text, "☐ Modal traps focus") {
		t.Errorf("expected check-squares ☑ and ☐ in QA view:\n%s", text)
	}
	punch := root.ByID("neon-a-test/punch_list")
	if punch == nil || punch.Kind != ochazukeui.KindCard || punch.Tone != "error" {
		t.Fatalf("expected red error Punch List card for unchecked/failed QA item, got %+v", punch)
	}
	if !strings.Contains(collectNeonAText(*punch), "Modal traps focus") {
		t.Errorf("expected Punch List card to include failed QA item, got:\n%s", collectNeonAText(*punch))
	}

	// All checked & passing: no Punch List card.
	cleanRecs := []values.Record{
		makeNeonARecord("qa-ok", values.Map{"screen": "qa", "itemKind": "qa_item", "section": "Checklist", "title": "All green", "checked": true, "hasCheck": true, "badge": "Pass", "badgeTone": "success"}, nil),
	}
	cleanRoot, err := buildPipelineMockupNeonA(makeNeonAInput("qa", "Pre-Merge QA", "", 0, cleanRecs...))
	if err != nil {
		t.Fatalf("clean QA build error: %v", err)
	}
	if cleanRoot.ByID("neon-a-test/punch_list") != nil {
		t.Errorf("did not expect Punch List card when all QA items are checked and passing")
	}
}

func TestBuildPipelineMockupNeonA_KitsPlaybooksAndPlayground(t *testing.T) {
	kitRecs := []values.Record{
		makeNeonARecord("pb-1", values.Map{
			"screen": "kits", "itemKind": "kit", "section": "Launch Kits",
			"title": "Strict TDD Delivery", "badge": "2 overrides", "badgeTone": "warning",
			"stepper": "● Impl: Opus 5.5 → ● QA: Human", "subtitle": "Pipeline: OG 3.0",
		}, &values.Command{Verb: "kit.open"}),
	}
	kitRoot, err := buildPipelineMockupNeonA(makeNeonAInput("kits", "Launch Kits (Pipeline Configs)", "", 0, kitRecs...))
	if err != nil {
		t.Fatalf("kits build error: %v", err)
	}
	kitText := collectNeonAText(kitRoot)
	for _, want := range []string{"PLAYBOOKS · Playbooks", "Per-Phase Overrides:", "Strict TDD Delivery"} {
		if !strings.Contains(kitText, want) {
			t.Errorf("kits view missing %q:\n%s", want, kitText)
		}
	}

	pgRecs := []values.Record{
		makeNeonARecord("st-1", values.Map{"screen": "playground", "itemKind": "phase", "title": "1. Spec", "badge": "Agent", "subtitle": "Neon"}, &values.Command{Verb: "pg.step"}),
		makeNeonARecord("st-2", values.Map{"screen": "playground", "itemKind": "phase", "title": "2. Impl", "badge": "Override", "badgeTone": "warning", "subtitle": "Opus 5.5"}, &values.Command{Verb: "pg.step"}),
		makeNeonARecord("cas-1", values.Map{"screen": "playground", "itemKind": "cascade", "section": "4-Level Resolved Cascade", "title": "Level 4 · Playbook Override", "badge": "Override", "badgeTone": "warning", "detail": "Model = Opus 5.5"}, &values.Command{Verb: "pg.cascade"}),
		makeNeonARecord("lint-1", values.Map{"screen": "playground", "itemKind": "warning", "title": "Loop-back target missing", "badgeTone": "error"}, &values.Command{Verb: "pg.fix"}),
	}
	pgRoot, err := buildPipelineMockupNeonA(makeNeonAInput("playground", "Interactive Playground", "", 1, pgRecs...))
	if err != nil {
		t.Fatalf("playground build error: %v", err)
	}
	stepper := pgRoot.ByID("neon-a-test/pg/steps/0")
	if stepper == nil || stepper.Kind != ochazukeui.KindHStack || len(stepper.Children) != 2 {
		t.Fatalf("expected horizontal clickable phase stepper HStack(2), got %+v", stepper)
	}
	cascade := pgRoot.ByID("neon-a-test/item/2")
	if cascade == nil || cascade.Kind != ochazukeui.KindCard || cascade.Tone != "warning" {
		t.Errorf("expected warning cascade card, got %+v", cascade)
	}
	lint := pgRoot.ByID("neon-a-test/item/3")
	if lint == nil || lint.Kind != ochazukeui.KindCard || lint.Tone != "error" {
		t.Errorf("expected error lint card, got %+v", lint)
	}
}

func TestBuildPipelineMockupNeonA_AllScreensRender(t *testing.T) {
	screens := []string{
		"runs", "qa", "ideas", "queues", "kits", "pipelines",
		"phases", "agents", "contexts", "providers", "playground", "settings",
	}
	for _, screen := range screens {
		rec := makeNeonARecord(screen+"-0", values.Map{
			"screen": screen, "itemKind": "row", "section": "Items",
			"title": "Sample " + screen, "badge": "Ready",
		}, &values.Command{Verb: "item.open"})

		for _, withItems := range []bool{false, true} {
			var recs []values.Record
			if withItems {
				recs = []values.Record{rec}
			}
			root, err := buildPipelineMockupNeonA(makeNeonAInput(screen, "", "", 0, recs...))
			if err != nil {
				t.Fatalf("screen=%s withItems=%v error: %v", screen, withItems, err)
			}
			if root.Kind != ochazukeui.KindScroll {
				t.Errorf("screen=%s kind=%s, want scroll", screen, root.Kind)
			}
			if root.Props["mockupView"] != "mockup_neon_a" || root.Props["screen"] != screen {
				t.Errorf("screen=%s props=%v, want mockup_neon_a/%s", screen, root.Props, screen)
			}
		}
	}
}
