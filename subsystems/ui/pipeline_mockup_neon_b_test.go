package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func testNeonBRecord(id string, raw values.Map) values.Record {
	return values.NewRecord(values.Ref{Kind: "pipeline.item", ID: id}, values.Schema{Kind: "pipeline.item"}, raw, nil, nil)
}

func testNeonBInput(screen string, cursorPos int, recs ...values.Record) values.ViewInput {
	nav := values.NewNav(screen, values.NewRecordSet(recs, nil))
	if cursorPos > 0 {
		nav, _ = nav.ApplyMotion(values.Motion{Direction: values.DirDown, Unit: values.UnitItem, Count: cursorPos})
	}
	return values.ViewInput{
		Nav: &nav,
		Params: values.Map{
			"id":      "workspace",
			"screen":  screen,
			"focused": true,
			"width":   110,
		},
	}
}

func findNeonBNode(root ochazukeui.ViewNode, match func(ochazukeui.ViewNode) bool) (ochazukeui.ViewNode, bool) {
	if match(root) {
		return root, true
	}
	for _, child := range root.Children {
		if found, ok := findNeonBNode(child, match); ok {
			return found, true
		}
	}
	return ochazukeui.ViewNode{}, false
}

func collectNeonBText(root ochazukeui.ViewNode) string {
	var b strings.Builder
	var walk func(ochazukeui.ViewNode)
	walk = func(n ochazukeui.ViewNode) {
		if n.Title != "" {
			b.WriteString(n.Title)
			b.WriteByte('\n')
		}
		if text, ok := n.Props["text"].(string); ok && text != "" {
			b.WriteString(text)
			b.WriteByte('\n')
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	return b.String()
}

func TestPipelineMockupNeonBFlowCanvasAndLiveInspector(t *testing.T) {
	recs := []values.Record{
		testNeonBRecord("act-launch", values.Map{
			"title":    "+ Launch Run",
			"itemKind": "action",
			"action":   values.Command{Verb: "pipeline.launch"},
		}),
		testNeonBRecord("run-1", values.Map{
			"title":    "Auth Token Rotation",
			"itemKind": "run",
			"section":  "Active Runs",
			"subtitle": "branch feat/token-rotation",
			"meta":     "12.4k tok · $0.14",
			"detail":   "Implementing refresh rotation tests",
			"stepper":  "Spec -> Red-TDD -> ● Impl -> ✦ Gate -> QA",
			"badge":    "Running",
			"action":   values.Command{Verb: "pipeline.inspect_run"},
		}),
		testNeonBRecord("kit-1", values.Map{
			"title":          "Ship Release Runbook",
			"itemKind":       "kit",
			"section":        "Runbooks",
			"stepper":        "✓ Spec -> ● Impl -> QA",
			"secondaryBadge": "✦ Overridden",
			"action":         values.Command{Verb: "pipeline.edit_kit"},
		}),
		testNeonBRecord("conf-1", values.Map{
			"title":    "cmd/app.go overlap",
			"itemKind": "conflict",
			"section":  "Branch Overlaps",
			"meta":     "2 active runs",
		}),
	}

	root, err := buildPipelineMockupNeonB(testNeonBInput("runs", 1, recs...))
	if err != nil {
		t.Fatalf("buildPipelineMockupNeonB failed: %v", err)
	}
	allText := collectNeonBText(root)
	for _, want := range []string{
		"✦ RUNBOOKS STUDIO · Live & Completed Runs",
		"● 1 Runs",
		"✈ 0 QA",
		"⚠ 1 Conflicts",
		"[ Spec ] ──▶ [ Red-TDD ] ──▶ [ ● Impl ] ──▶ [ ✦ Gate ] ──▶ [ QA ]",
		"INSPECTOR · Auth Token Rotation",
		"branch feat/token-rotation",
		"12.4k tok · $0.14",
		"Implementing refresh rotation tests",
		"Enter → pipeline.inspect_run",
	} {
		if !strings.Contains(allText, want) {
			t.Errorf("missing %q in rendered output:\n%s", want, allText)
		}
	}

	if got := root.Props["focusTarget"]; got != "workspace/item/1" {
		t.Errorf("focusTarget at cursor 1 = %v, want workspace/item/1", got)
	}

	runCard, ok := findNeonBNode(root, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/item/1" })
	if !ok {
		t.Fatalf("expected run flow-canvas card workspace/item/1")
	}
	if runCard.Facts["flowCanvas"] != true || runCard.Facts["overridden"] != true {
		t.Errorf("unexpected run card facts: %#v", runCard.Facts)
	}
	hasAmberOverride := false
	for _, b := range runCard.Badges {
		if strings.Contains(b.Text, "Overridden") && b.Tone == "warning" {
			hasAmberOverride = true
		}
	}
	if !hasAmberOverride {
		t.Errorf("expected amber ✦ Overridden badge on run card, got %#v", runCard.Badges)
	}

	flowLine, ok := findNeonBNode(root, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/item/1/flow" })
	if !ok {
		t.Fatalf("expected flow line node workspace/item/1/flow")
	}
	runs, _ := flowLine.Props["runs"].([]ochazukeui.InlineRun)
	foundActiveAccent, foundOverrideAmber := false, false
	for _, r := range runs {
		if r.Label == "[ ● Impl ]" && r.Tone == "accent" {
			foundActiveAccent = true
		}
		if r.Label == "[ ✦ Gate ]" && r.Tone == "warning" {
			foundOverrideAmber = true
		}
	}
	if !foundActiveAccent || !foundOverrideAmber {
		t.Errorf("expected accent active stage and warning override stage, got %#v", runs)
	}

	// Moving cursor to kit item updates both focusTarget and live Inspector card.
	rootAtKit, err := buildPipelineMockupNeonB(testNeonBInput("runs", 2, recs...))
	if err != nil {
		t.Fatalf("buildPipelineMockupNeonB at cursor 2 failed: %v", err)
	}
	if got := rootAtKit.Props["focusTarget"]; got != "workspace/item/2" {
		t.Errorf("focusTarget at cursor 2 = %v, want workspace/item/2", got)
	}
	inspector, ok := findNeonBNode(rootAtKit, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/inspector" })
	if !ok {
		t.Fatalf("expected live inspector card")
	}
	if inspector.Title != "INSPECTOR · Ship Release Runbook" {
		t.Errorf("inspector title = %q, want INSPECTOR · Ship Release Runbook", inspector.Title)
	}
	if !strings.Contains(collectNeonBText(inspector), "Enter → pipeline.edit_kit") {
		t.Errorf("expected kit verb hint in inspector, got:\n%s", collectNeonBText(inspector))
	}
}

func TestPipelineMockupNeonBQAMergeGateAndStepper(t *testing.T) {
	qaLocked := []values.Record{
		testNeonBRecord("qa-1", values.Map{
			"title":    "Verify auth cookie expiry",
			"itemKind": "qa_step",
			"section":  "Flight Checklist",
			"hasCheck": true,
			"checked":  true,
			"badge":    "Passed",
			"action":   values.Command{Verb: "pipeline.qa_toggle"},
		}),
		testNeonBRecord("qa-2", values.Map{
			"title":    "Verify duplicate keybind warning",
			"itemKind": "qa_step",
			"section":  "Flight Checklist",
			"hasCheck": true,
			"checked":  false,
			"badge":    "Pending",
			"action":   values.Command{Verb: "pipeline.qa_toggle"},
		}),
	}

	lockedRoot, err := buildPipelineMockupNeonB(testNeonBInput("qa", 1, qaLocked...))
	if err != nil {
		t.Fatalf("buildPipelineMockupNeonB locked qa failed: %v", err)
	}
	gate, ok := findNeonBNode(lockedRoot, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/merge-gate" })
	if !ok {
		t.Fatalf("expected merge gate banner")
	}
	if gate.Facts["unlocked"] != false || !strings.Contains(collectNeonBText(gate), "🔒 Locked") {
		t.Errorf("expected locked Merge & Release Gate, got facts=%#v text=%q", gate.Facts, collectNeonBText(gate))
	}

	stepper, ok := findNeonBNode(lockedRoot, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/qa-stepper" })
	if !ok {
		t.Fatalf("expected QA stepper pill bar")
	}
	if stepper.Facts["currentStep"] != 2 || stepper.Facts["totalSteps"] != 2 {
		t.Errorf("unexpected QA stepper facts: %#v", stepper.Facts)
	}
	if !strings.Contains(collectNeonBText(stepper), "Step 2 of 2: Verify duplicate keybind warning") {
		t.Errorf("expected focused Step 2 of 2 pill, got %q", collectNeonBText(stepper))
	}
	if got := lockedRoot.Props["focusTarget"]; got != "workspace/item/1" {
		t.Errorf("focusTarget on QA step 2 = %v, want workspace/item/1", got)
	}

	// Marking all QA steps passed unlocks the Merge & Release Gate.
	qaUnlocked := []values.Record{
		qaLocked[0],
		testNeonBRecord("qa-2", values.Map{
			"title":    "Verify duplicate keybind warning",
			"itemKind": "qa_step",
			"section":  "Flight Checklist",
			"hasCheck": true,
			"checked":  true,
			"badge":    "Passed",
		}),
	}
	unlockedRoot, err := buildPipelineMockupNeonB(testNeonBInput("qa", 0, qaUnlocked...))
	if err != nil {
		t.Fatalf("buildPipelineMockupNeonB unlocked qa failed: %v", err)
	}
	unlockedGate, ok := findNeonBNode(unlockedRoot, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/merge-gate" })
	if !ok {
		t.Fatalf("expected unlocked merge gate banner")
	}
	if unlockedGate.Facts["unlocked"] != true || !strings.Contains(collectNeonBText(unlockedGate), "🚀 Unlocked") {
		t.Errorf("expected unlocked Merge & Release Gate, got facts=%#v text=%q", unlockedGate.Facts, collectNeonBText(unlockedGate))
	}
}

func TestPipelineMockupNeonBIdeasWizard(t *testing.T) {
	recs := []values.Record{
		testNeonBRecord("idea-1", values.Map{
			"title":    "Add live branch overlap detector",
			"itemKind": "idea",
			"section":  "Rough Ideas",
			"hasCheck": true,
			"checked":  true,
			"action":   values.Command{Verb: "pipeline.idea_toggle"},
		}),
		testNeonBRecord("task-1", values.Map{
			"title":    "Kick off overlap scanner run",
			"itemKind": "task",
			"section":  "Approved Tasks",
			"action":   values.Command{Verb: "pipeline.kick_off"},
		}),
	}

	rootStep1, err := buildPipelineMockupNeonB(testNeonBInput("ideas", 0, recs...))
	if err != nil {
		t.Fatalf("buildPipelineMockupNeonB ideas step 1 failed: %v", err)
	}
	wizard, ok := findNeonBNode(rootStep1, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/ideas-wizard" })
	if !ok {
		t.Fatalf("expected 3-step Ideas wizard header")
	}
	wizText := collectNeonBText(wizard)
	for _, want := range []string{"① Select Ideas", "② Review Refined Diff", "③ Kick Off Runs"} {
		if !strings.Contains(wizText, want) {
			t.Errorf("wizard missing %q in %q", want, wizText)
		}
	}
	if wizard.Facts["activeStep"] != 1 {
		t.Errorf("wizard activeStep on idea = %v, want 1", wizard.Facts["activeStep"])
	}
	ideaNode, ok := findNeonBNode(rootStep1, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/item/0" })
	if !ok || ideaNode.Facts["primitive"] != "check" || ideaNode.Facts["checked"] != true {
		t.Errorf("expected checked idea check-square node, got ok=%v facts=%#v", ok, ideaNode.Facts)
	}

	rootStep3, err := buildPipelineMockupNeonB(testNeonBInput("ideas", 1, recs...))
	if err != nil {
		t.Fatalf("buildPipelineMockupNeonB ideas step 3 failed: %v", err)
	}
	wizard3, _ := findNeonBNode(rootStep3, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/ideas-wizard" })
	if wizard3.Facts["activeStep"] != 3 {
		t.Errorf("wizard activeStep on task = %v, want 3", wizard3.Facts["activeStep"])
	}
	if got := rootStep3.Props["focusTarget"]; got != "workspace/item/1" {
		t.Errorf("focusTarget on task = %v, want workspace/item/1", got)
	}
}

func TestPipelineMockupNeonBStudioAccordionsAndCursorTracking(t *testing.T) {
	recs := []values.Record{
		testNeonBRecord("kpi-1", values.Map{
			"title":    "Workers",
			"itemKind": "kpi",
			"badge":    "3/4",
		}),
		testNeonBRecord("act-1", values.Map{
			"title":    "+ Add Provider",
			"itemKind": "action",
			"action":   values.Command{Verb: "pipeline.add_provider"},
		}),
		testNeonBRecord("set-1", values.Map{
			"title":    "Require 2-Key Confirm for External Contexts",
			"itemKind": "setting",
			"section":  "Security Gates",
			"hasCheck": true,
			"checked":  true,
			"action":   values.Command{Verb: "setting.toggle"},
		}),
		testNeonBRecord("prov-1", values.Map{
			"title":    "Anthropic Claude Opus 5.5",
			"itemKind": "provider",
			"section":  "Harnesses",
			"badge":    "Ready",
			"action":   values.Command{Verb: "provider.open"},
		}),
		testNeonBRecord("step-1", values.Map{
			"title":    "Simulate Gate Transition",
			"itemKind": "playground_step",
			"section":  "Playground",
			"stepper":  "✓ Plan -> ● Simulate -> ✦ Override",
			"action":   values.Command{Verb: "playground.run"},
		}),
	}

	expectedFocus := []string{
		"workspace/kpis/item/0",
		"workspace/actions/item/1",
		"workspace/item/2",
		"workspace/item/3",
		"workspace/item/4",
	}
	for idx, wantID := range expectedFocus {
		root, err := buildPipelineMockupNeonB(testNeonBInput("providers", idx, recs...))
		if err != nil {
			t.Fatalf("cursor %d build failed: %v", idx, err)
		}
		if got := root.Props["focusTarget"]; got != wantID {
			t.Errorf("cursor %d focusTarget = %v, want %s", idx, got, wantID)
		}
		if _, ok := findNeonBNode(root, func(n ochazukeui.ViewNode) bool { return n.ID == wantID }); !ok {
			t.Errorf("cursor %d focusTarget node %s missing from tree", idx, wantID)
		}
		if idx == 2 {
			checkNode, _ := findNeonBNode(root, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/item/2" })
			if checkNode.Facts["primitive"] != "check" {
				t.Errorf("expected toggle primitive=check, got %#v", checkNode.Facts)
			}
			linkNode, _ := findNeonBNode(root, func(n ochazukeui.ViewNode) bool { return n.ID == "workspace/item/3" })
			if linkNode.Facts["primitive"] != "link" {
				t.Errorf("expected provider link primitive=link, got %#v", linkNode.Facts)
			}
			allText := collectNeonBText(root)
			if !strings.Contains(allText, "▾ SECURITY GATES (1)") || !strings.Contains(allText, "▾ HARNESSES (1)") {
				t.Errorf("expected studio accordion section headers, got:\n%s", allText)
			}
		}
	}
}
