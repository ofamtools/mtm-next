package pipeline

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestResolveStageFourLevelCascade(t *testing.T) {
	base := StageSpec{
		Ref:              values.Ref{Kind: KindStage, ID: "st-impl"},
		Slug:             "implement",
		Title:            "Implement",
		Executor:         ExecutorAgent,
		BasePrompt:       "Base instructions.",
		DefaultAgent:     "claude-fable",
		RecommendedModel: "claude-sonnet",
		DefaultContexts:  []string{"repo-conventions"},
		CheckSchema:      []string{"tests_green"},
		LoopBackTo:       "implement",
		LockArtifacts:    []string{"*_test.go"},
		TimeoutSec:       600,
	}

	pipeOv := StageOverride{
		AppendPrompt:   "Pipeline rule: keep diff minimal.",
		ContextPresets: []string{"repo-conventions", "tdd-contract"},
		TimeoutSec:     900,
	}
	cfgOv := StageOverride{
		AgentProfile: "claude-opus",
		Model:        "claude-opus-4",
	}
	runOv := StageOverride{
		Model:        "codex-sol",
		AppendPrompt: "Run note: focus on gate.go.",
		Enabled:      Bool(false),
	}

	resolved := ResolveStage(base, pipeOv, cfgOv, runOv)

	if resolved.StageRef() != base.Ref || resolved.Slug() != "implement" {
		t.Fatalf("unexpected identity: ref=%s slug=%s", resolved.StageRef(), resolved.Slug())
	}
	if resolved.AgentProfile() != "claude-opus" {
		t.Fatalf("expected config agent override, got %q", resolved.AgentProfile())
	}
	if resolved.Model() != "codex-sol" {
		t.Fatalf("expected run model override to win, got %q", resolved.Model())
	}
	if resolved.TimeoutSec() != 900 {
		t.Fatalf("expected pipeline timeout 900, got %d", resolved.TimeoutSec())
	}
	if resolved.Enabled() {
		t.Fatal("expected run override Enabled=false to win")
	}
	wantPrompt := "Base instructions.\n\nPipeline rule: keep diff minimal.\n\nRun note: focus on gate.go."
	if resolved.BasePrompt() != wantPrompt {
		t.Fatalf("unexpected prompt:\ngot:  %q\nwant: %q", resolved.BasePrompt(), wantPrompt)
	}
	if !slices.Equal(resolved.ContextPresets(), []string{"repo-conventions", "tdd-contract"}) {
		t.Fatalf("unexpected contexts: %v", resolved.ContextPresets())
	}

	// Ensure defensive copies prevent mutating ResolvedStage internals.
	ctxs := resolved.ContextPresets()
	ctxs[0] = "tampered"
	if resolved.ContextPresets()[0] != "repo-conventions" {
		t.Fatal("ContextPresets returned non-defensive slice")
	}
	if len(base.DefaultContexts) != 1 || base.DefaultContexts[0] != "repo-conventions" {
		t.Fatal("base StageSpec was mutated")
	}
}

func TestResolvePlanWildcardAndAdditiveConfigContexts(t *testing.T) {
	stages := []StageSpec{
		{Slug: "implement", Title: "Implement", DefaultContexts: []string{"tdd-contract"}},
		{Slug: "pre-merge-qa", Title: "QA", Executor: ExecutorHumanQA},
	}
	cfgDefaults := StageOverride{
		AgentProfile:   "claude-fable",
		Model:          "sonnet",
		ContextPresets: []string{"repo-conventions"},
	}
	runOverrides := map[string]StageOverride{
		"*":         {TimeoutSec: 450},
		"implement": {Model: "opus"},
	}

	plan := ResolvePlan(stages, nil, cfgDefaults, nil, runOverrides)
	if len(plan) != 2 {
		t.Fatalf("expected 2 stages, got %d", len(plan))
	}
	if plan[0].Model() != "opus" || plan[0].TimeoutSec() != 450 {
		t.Fatalf("unexpected stage 0: model=%s timeout=%d", plan[0].Model(), plan[0].TimeoutSec())
	}
	if !slices.Equal(plan[0].ContextPresets(), []string{"repo-conventions", "tdd-contract"}) {
		t.Fatalf("expected additive config + stage contexts, got %v", plan[0].ContextPresets())
	}
	// Config agent/model defaults apply to agent stages only (K7).
	if !plan[1].IsQA() || plan[1].Model() != "" || plan[1].AgentProfile() != "" || plan[1].TimeoutSec() != 450 {
		t.Fatalf("unexpected stage 1: isQA=%v model=%s timeout=%d", plan[1].IsQA(), plan[1].Model(), plan[1].TimeoutSec())
	}
}
