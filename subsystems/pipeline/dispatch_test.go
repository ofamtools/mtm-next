package pipeline

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestDispatchPlanPrompt(t *testing.T) {
	store := newMemStore()
	_, cfgRef := seedSamplePipelineRecords(store)
	p := New(store, store, store, nil)
	run, err := p.StartRun(RunSpec{
		Title:        "Ship it",
		ConfigRef:    cfgRef,
		RepoPath:     "/repo",
		WorktreePath: "/repo/.worktrees/ship",
		TaskRefs:     []values.Ref{{Kind: "task", ID: "t1"}},
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	stage, _ := run.CurrentStage()
	step, _ := run.CurrentStep()

	plan := BuildStepDispatchPlan(run, stage, step)
	prompt := plan.Prompt()
	for _, want := range []string{
		run.Ref().String(),
		step.Ref().String(),
		"task:t1",
		"`tests_green`",
		plan.SubmitCheckCall(),
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
	call := plan.SubmitCheckCall()
	if !strings.HasPrefix(call, "mtm mcp call pipeline.submit_check '") || !strings.Contains(call, `\"tests_green\"`) {
		t.Fatalf("unexpected submit call: %s", call)
	}
	if plan.Cwd() != "/repo/.worktrees/ship" || plan.AgentProfile() != "claude-opus" || plan.Model() != "claude-opus-4" {
		t.Fatalf("plan cwd=%q agent=%q model=%q", plan.Cwd(), plan.AgentProfile(), plan.Model())
	}
	if plan.LaneTitle() != "Ship it · Implement" {
		t.Fatalf("lane title = %q", plan.LaneTitle())
	}
}
