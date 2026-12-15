package pipeline

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestEvaluateResourcesAutoPurgeAndBlock(t *testing.T) {
	policy := ResourcePolicy{
		MaxParallelRuns:    3,
		WarnFreeDiskGB:     30,
		MinFreeDiskGB:      15,
		MaxCPUPercent:      85,
		MaxActiveWorktrees: 8,
		AutoPurgeWhenIdle:  true,
		PurgePaths:         []string{"~/.cache/go-build", "/tmp/mtm-next-qa-*"},
		RemediationConfig:  "resource-remediator",
	}

	// Healthy host -> allow.
	ok := EvaluateResources(policy, ResourceSnapshot{FreeDiskGB: 50, CPUPercent: 25, ActiveRuns: 1, ActiveWorktrees: 2, ActiveWorkers: 1})
	if ok.Action() != ResourceAllow || !ok.Allowed() {
		t.Fatalf("healthy: got %q allowed=%v", ok.Action(), ok.Allowed())
	}

	// Below warn threshold -> warn but allow.
	warn := EvaluateResources(policy, ResourceSnapshot{FreeDiskGB: 22, CPUPercent: 30, ActiveRuns: 1, ActiveWorktrees: 2})
	if warn.Action() != ResourceWarn || !warn.Allowed() || len(warn.Warnings()) != 1 {
		t.Fatalf("warn: got %q warnings=%v", warn.Action(), warn.Warnings())
	}

	// Low disk AND all workers idle -> auto_purge configured paths.
	purge := EvaluateResources(policy, ResourceSnapshot{FreeDiskGB: 9, CPUPercent: 10, ActiveWorkers: 0, ActiveWorktrees: 3})
	if purge.Action() != ResourceAutoPurge || len(purge.PurgePaths()) != 2 {
		t.Fatalf("auto_purge: got %q paths=%v", purge.Action(), purge.PurgePaths())
	}

	// Low disk while workers active OR CPU pegged -> block_and_remediate.
	block := EvaluateResources(policy, ResourceSnapshot{FreeDiskGB: 9, CPUPercent: 94, ActiveWorkers: 2, ActiveWorktrees: 10})
	if block.Action() != ResourceBlockAndRemediate || block.Allowed() {
		t.Fatalf("block: got %q allowed=%v", block.Action(), block.Allowed())
	}
	if block.RemediationConfig() != "resource-remediator" || !strings.Contains(block.RemediationPrompt(), "CPU") {
		t.Fatalf("unexpected remediation: cfg=%q prompt=%q", block.RemediationConfig(), block.RemediationPrompt())
	}
}

func TestBuildAgentHandoffIncludesAmbientSubject(t *testing.T) {
	h := BuildAgentHandoff(AgentHandoffSpec{
		PageID:       "pipelines",
		FocusedRef:   values.Ref{Kind: KindRun, ID: "run-42"},
		RelatedRefs:  []values.Ref{{Kind: "task", ID: "t-1"}, {Kind: "checklist", ID: "chk-9"}},
		AgentProfile: "arch-reviewer",
		ShareableFields: map[string]string{
			"branch":    "feat/foo",
			"runStatus": "awaiting_qa",
		},
		Prompt: "Walk me through the lock check failure.",
	})
	rendered := h.RenderedPrompt()
	for _, want := range []string{"pipelines", "pipeline.run:run-42", "task:t-1", "checklist:chk-9", "feat/foo", "Walk me through"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("handoff missing %q:\n%s", want, rendered)
		}
	}
}

func TestConcernTriggeredWalkthroughOnlyWhenConcernsExist(t *testing.T) {
	clean := ReviewVerdict{Verdict: "APPROVE", Summary: "Clean diff."}
	if ShouldCreateWalkthrough(clean) {
		t.Fatalf("clean diff should not create walkthrough artifact")
	}

	risky := ReviewVerdict{
		Verdict: "REQUEST CHANGES",
		Summary: "Potential lock ordering issue under concurrent sync.",
		Concerns: []ReviewConcern{{
			Severity:     "high",
			Where:        "subsystems/pipeline/engine.go:88",
			Title:        "Lock held across hook callback",
			WhyItMatters: "A hook calling OpenRun would deadlock.",
			Walkthrough:  "engine.advance acquires mu before invoking hooks.Fire.",
			Alternative:  "Copy hooks slice and release mu before firing.",
		}},
	}
	if !ShouldCreateWalkthrough(risky) {
		t.Fatalf("expected walkthrough for risky verdict")
	}
	run := RunFromRecord(values.NewRecord(values.Ref{Kind: KindRun, ID: "r-1"}, values.Schema{}, values.Map{
		"title":  "Feature X",
		"branch": "feat/x",
	}, nil, nil), nil, nil)
	report := FormatWalkthroughReport(run, risky)
	for _, want := range []string{"Feature X", "pipeline.run:r-1", "Lock held across hook callback", "Alternative:"} {
		if !strings.Contains(report, want) {
			t.Fatalf("walkthrough report missing %q:\n%s", want, report)
		}
	}
}
