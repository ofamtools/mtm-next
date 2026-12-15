package pipeline

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestBuildQAChecklistPlanFormatting(t *testing.T) {
	run := RunFromRecord(values.NewRecord(
		values.Ref{Kind: KindRun, ID: "run-42"},
		values.Schema{Kind: KindRun},
		values.Map{
			"title":    "Pipeline Engine",
			"branch":   "work/pipeline-engine",
			"trialBin": "./bin/mtm-trial",
		},
		nil,
		nil,
	), nil, nil)

	plan := BuildQAChecklistPlan(run, "", []QAItemSpec{
		{
			Title:          "Start run from Tasks",
			HowToGetThere:  "Open Tasks view and press Enter on a task.",
			WhatToTest:     "Invoke pipeline.start with requireQA enabled.",
			ExpectedResult: "Run appears in Pipelines outline with status running.",
			FramePaths:     []string{"/tmp/frame-01.png"},
			Assignee:       "owner",
		},
		{
			Title:          "Inspect conflict badge",
			HowToGetThere:  "Open Pipelines workspace.",
			WhatToTest:     "Touch same file in two branches.",
			ExpectedResult: "Conflict badge displays count 1.",
		},
	})

	if plan.RunRef != run.Ref() || plan.OwnerKind != KindRun {
		t.Fatalf("unexpected plan owner: ref=%s kind=%s", plan.RunRef, plan.OwnerKind)
	}
	if plan.TrialLaunchCmd != "./bin/mtm-trial" {
		t.Fatalf("expected fallback to run.TrialBin(), got %q", plan.TrialLaunchCmd)
	}
	if !strings.Contains(plan.Description, "./bin/mtm-trial") || !strings.Contains(plan.Description, "work/pipeline-engine") {
		t.Fatalf("unexpected plan description: %s", plan.Description)
	}
	if len(plan.Items) != 2 {
		t.Fatalf("expected 2 QA items, got %d", len(plan.Items))
	}
	first := plan.Items[0]
	if first.Index != 1 || first.Title != "1. Start run from Tasks" || first.Checked {
		t.Fatalf("unexpected first item: %+v", first)
	}
	for _, want := range []string{"**How to get there:**", "**What to test:**", "**Expected result:**", "**Frames:**", "/tmp/frame-01.png"} {
		if !strings.Contains(first.Notes, want) {
			t.Errorf("first item notes missing %q:\n%s", want, first.Notes)
		}
	}
	if strings.Contains(plan.Items[1].Notes, "**Frames:**") {
		t.Errorf("second item without frames should omit Frames section:\n%s", plan.Items[1].Notes)
	}
}

func TestCompilePunchList(t *testing.T) {
	allPass := CompilePunchList([]QAOutcome{
		{Title: "Check 1", Passed: true},
		{Title: "Check 2", Passed: true},
	})
	if allPass.HasFailures() || allPass.PassedCount != 2 || allPass.TargetStage != "" {
		t.Fatalf("expected clean punch list, got %+v", allPass)
	}

	mixed := CompilePunchList([]QAOutcome{
		{Title: "Check 1", Passed: true},
		{
			Title:        "Conflict badge",
			Passed:       false,
			ActualResult: "Showed 0 instead of 1",
			Notes:        "Refresh after SyncTouchedFiles",
			FramePaths:   []string{"/tmp/fail-01.png"},
		},
	})
	if !mixed.HasFailures() || mixed.FailedCount != 1 || mixed.PassedCount != 1 {
		t.Fatalf("unexpected mixed punch list counts: %+v", mixed)
	}
	if mixed.TargetStage != "implement" {
		t.Fatalf("expected targetStage=implement, got %q", mixed.TargetStage)
	}
	for _, want := range []string{"# QA Punch List (1 failed)", "## 1. Conflict badge", "Showed 0 instead of 1", "Refresh after SyncTouchedFiles", "/tmp/fail-01.png"} {
		if !strings.Contains(mixed.Markdown, want) {
			t.Errorf("punch list markdown missing %q:\n%s", want, mixed.Markdown)
		}
	}
}
