package pipeline

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func playgroundSampleStages() []StageSpec {
	return []StageSpec{
		{
			Slug:             "triage",
			Title:            "Triage & Scope",
			Executor:         ExecutorAgent,
			BasePrompt:       "Inspect logs and scope the root cause.",
			DefaultAgent:     "oncall-triage",
			RecommendedModel: "claude-sonnet",
			DefaultContexts:  []string{"runbooks"},
			CheckSchema:      []string{"root_cause_found"},
		},
		{
			Slug:            "implement",
			Title:           "Implement Fix",
			Executor:        ExecutorAgent,
			BasePrompt:      "Apply minimal fix with tests.",
			DefaultContexts: []string{"repo-conventions"},
			CheckSchema:     []string{"fix_applied"},
		},
		{
			Slug:        "verify",
			Title:       "Verify Gate",
			Executor:    ExecutorDeterministic,
			Command:     "go test ./...",
			CheckSchema: []string{"tests_ok"},
			LoopBackTo:  "implement",
		},
		{
			Slug:            "pre-merge-qa",
			Title:           "Pre-Merge QA",
			Executor:        ExecutorHumanQA,
			BasePrompt:      "Walk through 1-by-1 checklist.",
			DefaultContexts: []string{"qa-walkthrough"},
			CheckSchema:     []string{"qa_passed"},
			LoopBackTo:      "implement",
		},
		{
			Slug:        "merge",
			Title:       "Merge",
			Executor:    ExecutorAction,
			Action:      "pipeline.merge_release",
			CheckSchema: []string{"merged"},
		},
	}
}

func makePassCheck(items ...string) StepCheck {
	m := make(map[string]CheckItem, len(items))
	for _, name := range items {
		m[name] = CheckItem{Status: "pass", SummaryOrReason: name + " verified"}
	}
	return StepCheck{OverallStatus: "pass", Items: m}
}

func makeFailCheck(item, reason string) StepCheck {
	return StepCheck{
		OverallStatus: "fail",
		Items: map[string]CheckItem{
			item: {Status: "fail", SummaryOrReason: reason},
		},
	}
}

func TestPreviewPlaygroundCascadeAndMarkdown(t *testing.T) {
	t.Parallel()
	activePeer := RunFromRecord(values.NewRecord(
		values.Ref{Kind: KindRun, ID: "peer-1"},
		values.Schema{Kind: KindRun},
		values.Map{
			"title":        "Peer Run",
			"runStatus":    RunStatusRunning,
			"touchedFiles": []string{"subsystems/pipeline/engine.go"},
			"ownedGlobs":   []string{"subsystems/pipeline/**"},
		},
		nil,
		nil,
	), nil, nil)

	report := PreviewPlayground(PlaygroundSpec{
		Title:           "Incident Hotfix Playpen",
		Stages:          playgroundSampleStages(),
		DefaultAgent:    "claude-fable",
		DefaultModel:    "claude-sonnet",
		DefaultContexts: []string{"service-architecture"},
		PipelineOverrides: map[string]StageOverride{
			"implement": {AppendPrompt: "Keep rollback simple."},
		},
		ConfigOverrides: map[string]StageOverride{
			"implement": {Model: "claude-opus"},
		},
		RunOverrides: map[string]StageOverride{
			"implement": {AgentProfile: "codex-sol", ContextPresets: []string{"incident-logs", "service-architecture"}},
		},
		RequireQA:    false,
		SampleInput:  "PagerDuty #4821: 500 spike on /checkout",
		TouchedFiles: []string{"./subsystems/pipeline/engine.go"},
		ActiveRuns:   []Run{activePeer},
	})

	if report.Title() != "Incident Hotfix Playpen" {
		t.Fatalf("Title() = %q", report.Title())
	}
	if report.TotalStages() != 5 || report.SkippedStages() != 1 {
		t.Fatalf("stages = %d skipped = %d, want 5 and 1", report.TotalStages(), report.SkippedStages())
	}

	stages := report.Stages()
	impl := stages[1]
	if impl.AgentProfile() != "codex-sol" || impl.Model() != "claude-opus" {
		t.Fatalf("implement resolved agent=%q model=%q, want codex-sol / claude-opus", impl.AgentProfile(), impl.Model())
	}
	if !slices.Equal(impl.ContextPresets(), []string{"incident-logs", "service-architecture"}) {
		t.Fatalf("implement contexts = %v", impl.ContextPresets())
	}
	if !strings.Contains(impl.PromptPreview(), "Keep rollback simple.") || !strings.Contains(impl.PromptPreview(), "PagerDuty #4821") {
		t.Fatalf("unexpected PromptPreview:\n%s", impl.PromptPreview())
	}

	qa := stages[3]
	if !qa.Skipped() || qa.SkipReason() != "requireQA=false" {
		t.Fatalf("QA stage skipped=%t reason=%q, want true / requireQA=false", qa.Skipped(), qa.SkipReason())
	}

	if !report.Conflicts().HasFileConflicts() {
		t.Fatalf("expected file conflict with peer-1")
	}
	foundConflictWarn := false
	for _, w := range report.Warnings() {
		if strings.Contains(w, "file conflict") && strings.Contains(w, "peer-1") {
			foundConflictWarn = true
		}
	}
	if !foundConflictWarn {
		t.Fatalf("expected conflict warning, got %v", report.Warnings())
	}

	md := report.Markdown()
	for _, want := range []string{"# Pipeline Playground: Incident Hotfix Playpen", "`implement`", "codex-sol / claude-opus", "skipped (requireQA=false)", "## Warnings"} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown missing %q:\n%s", want, md)
		}
	}

	// Mutating returned slices must not mutate report state.
	stages[0] = PlaygroundStagePreview{}
	if report.Stages()[0].Slug() != "triage" {
		t.Fatalf("Stages() did not return a defensive copy")
	}
}

func TestPreviewPlaygroundWarnings(t *testing.T) {
	t.Parallel()
	report := PreviewPlayground(PlaygroundSpec{
		Stages: []StageSpec{
			{Slug: "agent-broken", Executor: ExecutorAgent, LoopBackTo: "missing-stage"},
			{Slug: "det-broken", Executor: ExecutorDeterministic},
			{Slug: "act-broken", Executor: ExecutorAction},
			{Slug: "weird-exec", Executor: "mystery"},
			{Slug: "disabled-target", Executor: ExecutorAgent, Enabled: Bool(false)},
			{Slug: "points-disabled", Executor: ExecutorAgent, DefaultAgent: "a", BasePrompt: "p", LoopBackTo: "disabled-target"},
		},
	})

	joined := strings.Join(report.Warnings(), "\n")
	for _, want := range []string{
		`loopBackTo "missing-stage" does not match`,
		`stage "agent-broken" (agent) has no agent profile`,
		`stage "agent-broken" (agent) has an empty prompt`,
		`stage "det-broken" (deterministic) has neither command nor action`,
		`stage "act-broken" (action) has neither command nor action`,
		`stage "weird-exec" has unknown executor "mystery"`,
		`loopBackTo "disabled-target" targets a disabled stage`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing warning %q in:\n%s", want, joined)
		}
	}
}

func TestSimulatePlaygroundLoopBackAndQAAutoSkip(t *testing.T) {
	t.Parallel()
	spec := PlaygroundSpec{
		Title:        "Fast Fix Loop",
		Stages:       playgroundSampleStages(),
		DefaultAgent: "claude-fable",
		RequireQA:    false,
	}

	// triage pass -> implement pass -> verify fail (loop back to implement) ->
	// implement pass -> verify pass -> pre-merge-qa auto-skipped -> merge pass -> done.
	sim := SimulatePlayground(spec, []StepCheck{
		makePassCheck("root_cause_found"),
		makePassCheck("fix_applied"),
		makeFailCheck("tests_ok", "1 failing unit test"),
		makePassCheck("fix_applied"),
		makePassCheck("tests_ok"),
		makePassCheck("merged"),
	})

	if sim.FinalStatus() != RunStatusDone {
		t.Fatalf("FinalStatus = %q, want %q\n%s", sim.FinalStatus(), RunStatusDone, sim.Markdown())
	}
	if sim.BreakerTripped() {
		t.Fatalf("unexpected breaker trip: %s", sim.BreakerReason())
	}
	if sim.StepCount() != 7 {
		t.Fatalf("StepCount = %d, want 7\n%s", sim.StepCount(), sim.Markdown())
	}
	steps := sim.Steps()
	if steps[2].StageSlug() != "verify" || steps[2].Outcome() != StepStatusFailed || steps[2].NextStage() != "implement" {
		t.Fatalf("step 3 = %+v, want verify failed -> implement", steps[2])
	}
	if steps[3].StageSlug() != "implement" || steps[3].Attempt() != 2 {
		t.Fatalf("step 4 = %+v, want implement attempt 2", steps[3])
	}
	if steps[5].StageSlug() != "pre-merge-qa" || steps[5].Outcome() != StepStatusSkipped || steps[5].Summary() != "requireQA=false" {
		t.Fatalf("step 6 = %+v, want pre-merge-qa skipped", steps[5])
	}
	if !strings.Contains(sim.Markdown(), "# Simulation: Fast Fix Loop") {
		t.Fatalf("unexpected simulation markdown:\n%s", sim.Markdown())
	}
}

func TestSimulatePlaygroundPausesAtQAWhenRequired(t *testing.T) {
	t.Parallel()
	spec := PlaygroundSpec{
		Title:        "QA Gated Run",
		Stages:       playgroundSampleStages(),
		DefaultAgent: "claude-fable",
		RequireQA:    true,
	}

	sim := SimulatePlayground(spec, []StepCheck{
		makePassCheck("root_cause_found"),
		makePassCheck("fix_applied"),
		makePassCheck("tests_ok"),
	})

	if sim.FinalStatus() != RunStatusAwaitingQA {
		t.Fatalf("FinalStatus = %q, want %q", sim.FinalStatus(), RunStatusAwaitingQA)
	}
	last := sim.Steps()[sim.StepCount()-1]
	if last.StageSlug() != "pre-merge-qa" || last.Outcome() != RunStatusAwaitingQA {
		t.Fatalf("last step = %+v, want pre-merge-qa awaiting_qa", last)
	}
}

func TestSimulatePlaygroundRepeatLoopBreaker(t *testing.T) {
	t.Parallel()
	spec := PlaygroundSpec{
		Title:        "Infinite Bounce Guard",
		Stages:       playgroundSampleStages(),
		DefaultAgent: "claude-fable",
		RequireQA:    false,
	}

	// DefaultRepeatStopCount == 3: verify fails 3 times looping back to implement -> breaker trips on 3rd.
	sim := SimulatePlayground(spec, []StepCheck{
		makePassCheck("root_cause_found"),
		makePassCheck("fix_applied"),
		makeFailCheck("tests_ok", "flaky #1"),
		makePassCheck("fix_applied"),
		makeFailCheck("tests_ok", "flaky #2"),
		makePassCheck("fix_applied"),
		makeFailCheck("tests_ok", "flaky #3"),
		makePassCheck("fix_applied"),
	})

	if !sim.BreakerTripped() {
		t.Fatalf("expected safety breaker to trip:\n%s", sim.Markdown())
	}
	if sim.FinalStatus() != RunStatusPaused {
		t.Fatalf("FinalStatus = %q, want %q", sim.FinalStatus(), RunStatusPaused)
	}
	if !strings.Contains(sim.BreakerReason(), "verify->implement") || !strings.Contains(sim.BreakerReason(), "(3)") {
		t.Fatalf("unexpected BreakerReason = %q", sim.BreakerReason())
	}
	last := sim.Steps()[sim.StepCount()-1]
	if last.Outcome() != "breaker_tripped" {
		t.Fatalf("last outcome = %q, want breaker_tripped", last.Outcome())
	}
}

func TestSimulatePlaygroundTerminalFailureWithoutLoopBack(t *testing.T) {
	t.Parallel()
	spec := PlaygroundSpec{
		Title: "No Loop Back",
		Stages: []StageSpec{
			{Slug: "plan", Executor: ExecutorAgent, DefaultAgent: "a", BasePrompt: "p", CheckSchema: []string{"plan_ok"}},
			{Slug: "ship", Executor: ExecutorAction, Action: "pipeline.merge_release"},
		},
	}

	sim := SimulatePlayground(spec, []StepCheck{
		makeFailCheck("plan_ok", "scope blocked"),
	})
	if sim.FinalStatus() != RunStatusFailed || sim.BreakerTripped() {
		t.Fatalf("FinalStatus=%q breaker=%t, want failed / false", sim.FinalStatus(), sim.BreakerTripped())
	}
}

func TestPlaygroundSealedTypesHaveZeroExportedFields(t *testing.T) {
	t.Parallel()
	for _, typ := range []reflect.Type{
		reflect.TypeFor[PlaygroundStagePreview](),
		reflect.TypeFor[PlaygroundReport](),
		reflect.TypeFor[SimulationTraceStep](),
		reflect.TypeFor[SimulationReport](),
	} {
		for i := range typ.NumField() {
			if typ.Field(i).IsExported() {
				t.Errorf("%s.%s must be unexported", typ.Name(), typ.Field(i).Name)
			}
		}
	}
}

func TestSimulatePlaygroundInvalidStepCheckAndEmptyStages(t *testing.T) {
	t.Parallel()
	empty := SimulatePlayground(PlaygroundSpec{Title: "Empty"}, nil)
	if empty.FinalStatus() != RunStatusFailed || len(empty.Warnings()) == 0 {
		t.Fatalf("empty sim status=%q warnings=%v", empty.FinalStatus(), empty.Warnings())
	}

	spec := PlaygroundSpec{
		Title: "Schema Guard",
		Stages: []StageSpec{
			{Slug: "implement", Executor: ExecutorAgent, DefaultAgent: "a", BasePrompt: "p", CheckSchema: []string{"tests_green"}, LoopBackTo: "implement"},
		},
	}
	sim := SimulatePlayground(spec, []StepCheck{
		{OverallStatus: "pass", Items: map[string]CheckItem{}}, // missing required tests_green
		makePassCheck("tests_green"),
	})
	if sim.FinalStatus() != RunStatusDone || len(sim.Warnings()) != 1 {
		t.Fatalf("status=%q warnings=%v", sim.FinalStatus(), sim.Warnings())
	}
	if !strings.Contains(sim.Warnings()[0], "missing required check items") {
		t.Fatalf("unexpected warning: %v", sim.Warnings())
	}
}
