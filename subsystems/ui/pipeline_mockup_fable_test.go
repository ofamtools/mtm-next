package ui

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func fableTestRecord(id, title string, extra values.Map) values.Record {
	raw := values.Map{"title": title}
	for k, v := range extra {
		raw[k] = v
	}
	return values.NewRecord(
		values.Ref{Kind: "pipeline.item", ID: id},
		values.Schema{Kind: "pipeline.item", SummaryField: "title"},
		raw,
		nil,
		nil,
	)
}

func fableTestInput(screen string, cursorIdx int, focused bool, recs ...values.Record) values.ViewInput {
	set := values.NewRecordSet(recs, nil)
	nav := values.NewNav("Pipeline", set)
	if cursorIdx > 0 {
		nav, _ = nav.ApplyMotion(values.Motion{Direction: values.DirDown, Unit: values.UnitItem, Count: cursorIdx})
	}
	return values.ViewInput{
		Nav: &nav,
		Params: values.Map{
			"id":      "fable_test",
			"screen":  screen,
			"focused": focused,
			"width":   96,
		},
	}
}

func fableCollectNodes(root ochazukeui.ViewNode) []ochazukeui.ViewNode {
	out := []ochazukeui.ViewNode{root}
	for _, ch := range root.Children {
		out = append(out, fableCollectNodes(ch)...)
	}
	return out
}

func fableAllText(root ochazukeui.ViewNode) string {
	var b strings.Builder
	for _, n := range fableCollectNodes(root) {
		if t, ok := n.Props["text"].(string); ok && t != "" {
			b.WriteString(t)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func TestPipelineMockupFableRunsNumberedStepsAndCards(t *testing.T) {
	in := fableTestInput("runs", 0, true,
		fableTestRecord("r1", "Launch modal directory presets", values.Map{
			"itemKind":       "run",
			"section":        "Active Runs",
			"badge":          "Running",
			"badgeTone":      "accent",
			"secondaryBadge": "Safe to Merge",
			"stepper":        "✓ Spec · ✓ Plan · ● Impl · ○ QA",
			"meta":           "feat/launch-modal-presets · 12m",
			"subtitle":       "Profile: Full Feature — Fable Build, Neon Review",
			"checked":        true,
			"action":         values.Command{Verb: "pipeline.open_run", Args: values.Args{"id": "r1"}},
		}),
		fableTestRecord("r2", "QA punch list from failed items", values.Map{
			"itemKind":  "run",
			"section":   "Active Runs",
			"badge":     "Waiting for QA",
			"badgeTone": "warning",
			"stepper":   "✓ Spec · ✓ Impl · ✓ Review · ● QA",
		}),
		fableTestRecord("cf1", "r1 × r2 overlap on modal.go", values.Map{
			"itemKind":  "conflict",
			"section":   "Conflict Matrix",
			"badge":     "1 file",
			"badgeTone": "error",
			"subtitle":  "subsystems/viewtree/modal.go",
		}),
		fableTestRecord("q1", "Arch Reviewer: omit empty preset label?", values.Map{
			"itemKind":  "question",
			"section":   "Questions",
			"badge":     "Needs answer",
			"badgeTone": "warning",
			"detail":    "Choices: Omit empty preset | Show (none)",
		}),
	)

	root, err := buildPipelineMockupFable(in)
	if err != nil {
		t.Fatalf("buildPipelineMockupFable failed: %v", err)
	}
	if root.Kind != ochazukeui.KindScroll {
		t.Fatalf("expected KindScroll root, got %s", root.Kind)
	}
	if root.Props["mockupView"] != "mockup_fable" {
		t.Fatalf("expected mockupView=mockup_fable, got %v", root.Props["mockupView"])
	}

	text := fableAllText(root)
	for _, want := range []string{
		"PROFILES",
		"Live & Completed Runs",
		"← Back",
		"Ask Agent",
		"+ Launch New Run",
		"1. Active & Completed Runs",
		"2. Branch File-Touch Conflict Matrix",
		"3. Agent Questions & Walkthrough",
		"[████▓░░░] 2/4",
		"☑ Require QA",
		"Open QA Checklist →",
		"r1 × r2 overlap on modal.go",
		"Arch Reviewer: omit empty preset label?",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("expected runs output to contain %q\nfull text:\n%s", want, text)
		}
	}
	if count := strings.Count(text, "feat/launch-modal-presets · 12m"); count != 1 {
		t.Errorf("expected run meta once without duplication, got %d", count)
	}
	for idx := 0; idx < 4; idx++ {
		if _, ok := findNode(root, fmt.Sprintf("fable_test/item/%d", idx)); !ok {
			t.Errorf("missing rendered node for navIndex %d", idx)
		}
	}
}

func TestPipelineMockupFableQAChecklistFlowAndCheckSquares(t *testing.T) {
	in := fableTestInput("qa", 1, true,
		fableTestRecord("trial1", "Launch Trial Build", values.Map{
			"itemKind": "button",
			"section":  "Trial Build",
			"subtitle": "go build -o /tmp/mtm-trial ./cmd/mtm",
			"action":   values.Command{Verb: "pipeline.trial_build"},
		}),
		fableTestRecord("qa1", "Failing an item asks for a note", values.Map{
			"itemKind":  "check",
			"section":   "Checklist",
			"hasCheck":  true,
			"checked":   true,
			"badge":     "Passed",
			"badgeTone": "success",
			"subtitle":  "How: Runs → Open QA Checklist → Fail without note",
			"detail":    "Expected: blocks save until note is entered",
			"action":    values.Command{Verb: "pipeline.toggle_qa_item", Args: values.Args{"id": "qa1"}},
		}),
		fableTestRecord("qa2", "Punch list preserves checklist order", values.Map{
			"itemKind":  "check",
			"section":   "Checklist",
			"hasCheck":  true,
			"checked":   false,
			"badge":     "Failed",
			"badgeTone": "error",
			"subtitle":  "Expected: failures stay in checklist order",
		}),
		fableTestRecord("merge1", "Approve & Merge", values.Map{
			"itemKind":  "button",
			"section":   "Merge Decision",
			"badgeTone": "success",
			"action":    values.Command{Verb: "pipeline.approve_merge"},
		}),
	)

	root, err := buildPipelineMockupFable(in)
	if err != nil {
		t.Fatalf("buildPipelineMockupFable(qa) failed: %v", err)
	}
	text := fableAllText(root)
	for _, want := range []string{
		"1. Launch Trial Build",
		"2. Checklist Items",
		"3. Punch List & Merge Decision",
		"☑ Failing an item asks for a note",
		"☐ Punch list preserves checklist order",
		"↳ How: Runs → Open QA Checklist → Fail without note",
		"Approve & Merge",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("expected qa output to contain %q\nfull text:\n%s", want, text)
		}
	}

	checkNode, ok := findNode(root, "fable_test/item/1")
	if !ok {
		t.Fatal("expected check node fable_test/item/1")
	}
	if checkNode.Facts["primitive"] != "check" || checkNode.Facts["checked"] != true || checkNode.Facts["focused"] != true {
		t.Errorf("unexpected check node facts: %#v", checkNode.Facts)
	}
	if root.Props["focusTarget"] != "fable_test/item/1" {
		t.Errorf("expected focusTarget fable_test/item/1, got %v", root.Props["focusTarget"])
	}
}

func TestPipelineMockupFableIdeasAndDesignFlows(t *testing.T) {
	ideasRoot, err := buildPipelineMockupFable(fableTestInput("ideas", 0, true,
		fableTestRecord("i1", "Show overlapping files on run cards", values.Map{"itemKind": "idea", "hasCheck": true, "checked": true, "meta": "2h ago"}),
		fableTestRecord("act1", "Refine Selected Ideas (1)", values.Map{"itemKind": "button", "section": "Refiner"}),
		fableTestRecord("t1", "Compile live punch list from failed QA items", values.Map{"itemKind": "task", "badge": "Ready", "badgeTone": "info"}),
	))
	if err != nil {
		t.Fatalf("buildPipelineMockupFable(ideas) failed: %v", err)
	}
	ideasText := fableAllText(ideasRoot)
	for _, want := range []string{"1. Unrefined Ideas", "2. Refiner Actions", "3. Tasks Backlog", "☑ Show overlapping files on run cards", "Refine Selected Ideas (1)", "Compile live punch list from failed QA items"} {
		if !strings.Contains(ideasText, want) {
			t.Errorf("expected ideas output to contain %q", want)
		}
	}

	designRoot, err := buildPipelineMockupFable(fableTestInput("kits", 1, true,
		fableTestRecord("pf1", "Full Feature — Fable Build, Neon Review", values.Map{"itemKind": "profile", "badge": "Default", "badgeTone": "accent"}),
		fableTestRecord("ph1", "Implement · thinking: xhigh", values.Map{"itemKind": "override", "badge": "overridden", "badgeTone": "warning", "stepper": "Spec → Plan → Impl → Review → QA"}),
		fableTestRecord("sim1", "Simulate Check Pass → Advance", values.Map{"itemKind": "button", "section": "Simulation"}),
	))
	if err != nil {
		t.Fatalf("buildPipelineMockupFable(kits) failed: %v", err)
	}
	designText := fableAllText(designRoot)
	for _, want := range []string{
		"1. Profile Defaults",
		"2. Phase Flow & Overrides",
		"3. Transition Simulation",
		"Open Composer →",
		"Try in Playground →",
		"Spec → Plan → Impl → Review → QA",
	} {
		if !strings.Contains(designText, want) {
			t.Errorf("expected kits output to contain %q\nfull text:\n%s", want, designText)
		}
	}
}

func TestPipelineMockupFableSummaryListAndCursorFocusTracking(t *testing.T) {
	recs := []values.Record{
		fableTestRecord("top1", "← Back", values.Map{"itemKind": "topbar", "action": values.Command{Verb: "nav.back"}}),
		fableTestRecord("p1", "Claude Code", values.Map{"itemKind": "provider", "section": "CLI Harnesses", "badge": "Signed in", "badgeTone": "success", "checked": true}),
		fableTestRecord("p2", "Gemini CLI", values.Map{"itemKind": "provider", "section": "CLI Harnesses", "badge": "Token expired", "badgeTone": "warning"}),
		fableTestRecord("s1", "Require QA on new runs", values.Map{"itemKind": "setting", "section": "Defaults", "hasCheck": true, "checked": true}),
	}

	for cursorIdx := range recs {
		root, err := buildPipelineMockupFable(fableTestInput("providers", cursorIdx, true, recs...))
		if err != nil {
			t.Fatalf("cursor=%d: buildPipelineMockupFable failed: %v", cursorIdx, err)
		}
		wantID := fmt.Sprintf("fable_test/item/%d", cursorIdx)
		if got, _ := root.Props["focusTarget"].(string); got != wantID {
			t.Fatalf("cursor=%d: expected focusTarget %q, got %q", cursorIdx, wantID, got)
		}
		focusedCount := 0
		for _, n := range fableCollectNodes(root) {
			if _, hasNav := n.Facts["navIndex"]; !hasNav {
				continue
			}
			isFocused, _ := n.Facts["focused"].(bool)
			if n.ID == wantID {
				if !isFocused {
					t.Errorf("cursor=%d: expected node %s to have focused=true", cursorIdx, wantID)
				}
				focusedCount++
			} else if isFocused {
				t.Errorf("cursor=%d: unexpected focused node %s", cursorIdx, n.ID)
			}
		}
		if focusedCount != 1 {
			t.Errorf("cursor=%d: expected exactly 1 focused nav node, got %d", cursorIdx, focusedCount)
		}
		if cursorIdx == 0 {
			text := fableAllText(root)
			for _, want := range []string{"3 total", "2 enabled", "1 attention", "1. CLI Harnesses", "2. Defaults"} {
				if !strings.Contains(text, want) {
					t.Errorf("expected summary list to contain %q\nfull text:\n%s", want, text)
				}
			}
		}
	}

	unfocused, err := buildPipelineMockupFable(fableTestInput("providers", 1, false, recs...))
	if err != nil {
		t.Fatalf("unfocused build failed: %v", err)
	}
	if target, ok := unfocused.Props["focusTarget"]; ok && target != "" {
		t.Errorf("expected empty focusTarget when unfocused, got %v", target)
	}
}
