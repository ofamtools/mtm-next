package subsystems

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/values"
)

func newPipelineTestPrototype(t *testing.T) (*Prototype, map[string]func(values.RunState, values.Args) values.RunState) {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "pipeline_steps.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := NewPrototype(store, nil)
	return proto, proto.globalSteps()
}

func runPipelineStep(
	t *testing.T,
	steps map[string]func(values.RunState, values.Args) values.RunState,
	verb string,
	args values.Args,
) values.Map {
	t.Helper()
	fn, ok := steps[verb]
	if !ok {
		t.Fatalf("pipeline step %q not registered", verb)
	}
	rs := fn(values.RunState{}, args)
	if rs.Err() != nil {
		t.Fatalf("%s failed: %v", verb, rs.Err())
	}
	raw, ok := rs.Value("$prev")
	if !ok {
		t.Fatalf("%s returned no $prev value", verb)
	}
	out, ok := raw.(values.Map)
	if !ok {
		t.Fatalf("%s returned %T, want values.Map", verb, raw)
	}
	return out
}

func makePassingCheckJSON(t *testing.T, required []string, newTasks ...pipeline.NewTaskSpec) string {
	t.Helper()
	items := make(map[string]pipeline.CheckItem, len(required))
	for _, name := range required {
		items[name] = pipeline.CheckItem{
			Status:          "complete",
			SummaryOrReason: "verified " + name,
		}
	}
	payload := pipeline.StepCheck{
		Items:         items,
		OverallStatus: "complete",
		Summary:       "all checks verified",
	}
	if len(newTasks) > 0 {
		payload.NewWork = &pipeline.NewWorkSpec{Tasks: newTasks}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPipelinePresetsSeedIdempotent(t *testing.T) {
	t.Parallel()
	proto, steps := newPipelineTestPrototype(t)

	first := runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})
	createdFirst, _ := first["created"].(int)
	skippedFirst, _ := first["skipped"].(int)
	if createdFirst == 0 {
		t.Fatalf("first seed created = 0, want > 0 (%+v)", first)
	}
	if skippedFirst != 0 {
		t.Fatalf("first seed skipped = %d, want 0", skippedFirst)
	}

	// Verify each pipeline catalog kind received records.
	for _, kind := range []string{pipeline.KindContextPreset, pipeline.KindStage, pipeline.KindPipeline, pipeline.KindConfig} {
		set, err := proto.Records().Query(values.QuerySpec{Kind: kind})
		if err != nil {
			t.Fatalf("query %s: %v", kind, err)
		}
		if set.Len() == 0 {
			t.Errorf("expected seeded records for %s, got 0", kind)
		}
	}

	second := runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})
	createdSecond, _ := second["created"].(int)
	skippedSecond, _ := second["skipped"].(int)
	if createdSecond != 0 {
		t.Fatalf("second seed created = %d, want 0 (idempotent)", createdSecond)
	}
	if skippedSecond != createdFirst {
		t.Fatalf("second seed skipped = %d, want %d", skippedSecond, createdFirst)
	}
}

func TestPipelineStartCheckSubmitAdvanceAndQA(t *testing.T) {
	t.Parallel()
	proto, steps := newPipelineTestPrototype(t)

	runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})

	taskRec, err := proto.Records().Create(data.KindTask, values.Map{"title": "Implement pipeline runtime"})
	if err != nil {
		t.Fatal(err)
	}

	started := runPipelineStep(t, steps, "pipeline.start", values.Args{
		"config":      "generic-repo",
		"tasks":       []values.Ref{taskRec.Ref()},
		"requireQA":   true,
		"branch":      "work/pipeline-runtime",
		"contractSHA": "abc123",
		"lockedFiles": []string{"subsystems/pipeline_contract_test.go"},
		"ownedGlobs":  []string{"subsystems/pipeline_*.go"},
		"trialBin":    "/tmp/mtm-trial",
	})
	runRef, ok := started["run"].(values.Ref)
	if !ok || runRef.IsZero() {
		t.Fatalf("pipeline.start returned invalid run ref: %+v", started)
	}
	if started["currentStage"] != "spec-design" {
		t.Fatalf("initial stage = %v, want spec-design", started["currentStage"])
	}

	// Contract lock violation: touching a locked Step 1 test file must fail pipeline.check.
	badCheck := runPipelineStep(t, steps, "pipeline.check", values.Args{
		"run":          runRef,
		"touchedFiles": []string{"subsystems/pipeline_contract_test.go", "subsystems/pipeline_steps.go"},
	})
	if passed, _ := badCheck["passed"].(bool); passed {
		t.Fatalf("expected contract lock violation to fail pipeline.check: %+v", badCheck)
	}
	lv, _ := badCheck["lockViolation"].(values.Map)
	if hasV, _ := lv["hasViolations"].(bool); !hasV {
		t.Fatalf("expected lockViolation.hasViolations=true: %+v", lv)
	}

	// Clean check: touching only owned implementation file passes.
	cleanCheck := runPipelineStep(t, steps, "pipeline.check", values.Args{
		"run":          runRef,
		"touchedFiles": []string{"subsystems/pipeline_steps.go"},
	})
	if passed, _ := cleanCheck["passed"].(bool); !passed {
		t.Fatalf("expected clean pipeline.check to pass: %+v", cleanCheck)
	}

	// Advance through spec-design -> hill-climb-impl -> affected-tests-gate -> awaiting_qa (qa-checklist-walk).
	for _, wantNext := range []string{"hill-climb-impl", "affected-tests-gate", "qa-checklist-walk"} {
		curRun, err := proto.Pipeline().OpenRun(runRef)
		if err != nil {
			t.Fatal(err)
		}
		stage, ok := curRun.CurrentStage()
		if !ok {
			t.Fatalf("missing current stage on run %s", runRef)
		}
		var newTasks []pipeline.NewTaskSpec
		if stage.Slug() == "spec-design" {
			newTasks = append(newTasks, pipeline.NewTaskSpec{Title: "Follow-up polish task", Priority: "low"})
		}
		sub := runPipelineStep(t, steps, "pipeline.submit_check", values.Args{
			"run":           runRef,
			"checkJSON":     makePassingCheckJSON(t, stage.CheckSchema(), newTasks...),
			"createNewWork": len(newTasks) > 0,
		})
		if sub["currentStage"] != wantNext {
			t.Fatalf("after %s, currentStage = %v, want %s", stage.Slug(), sub["currentStage"], wantNext)
		}
		if len(newTasks) > 0 {
			created, _ := sub["createdTasks"].([]values.Ref)
			if len(created) != 1 {
				t.Fatalf("expected 1 follow-up task created, got %v", created)
			}
		}
	}

	qaRun, err := proto.Pipeline().OpenRun(runRef)
	if err != nil {
		t.Fatal(err)
	}
	if !qaRun.IsAwaitingQA() {
		t.Fatalf("run status = %q, want %q", qaRun.Status(), pipeline.RunStatusAwaitingQA)
	}

	// Open real living 1-by-1 QA checklist.
	qaOpened := runPipelineStep(t, steps, "pipeline.qa.open", values.Args{
		"run": runRef,
		"items": []pipeline.QAItemSpec{
			{
				Title:          "Launch pipelines workspace",
				HowToGetThere:  "Run /tmp/mtm-trial and open Pipelines",
				WhatToTest:     "Verify runs list and steps list render",
				ExpectedResult: "Run appears with status Awaiting QA",
			},
			{
				Title:          "Escape returns cleanly",
				HowToGetThere:  "Press Esc from detail view",
				WhatToTest:     "Focus returns to runs list",
				ExpectedResult: "No trapped focus or error",
			},
		},
	})
	clRef, ok := qaOpened["checklist"].(values.Ref)
	if !ok || clRef.IsZero() {
		t.Fatalf("pipeline.qa.open returned invalid checklist ref: %+v", qaOpened)
	}
	if count, _ := qaOpened["itemCount"].(int); count != 2 {
		t.Fatalf("qa checklist itemCount = %d, want 2", count)
	}

	// Complete QA with only 1 of 2 items checked -> must loop back to hill-climb-impl with punch list.
	cl, err := proto.Checklists().Open(clRef)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Items()[0].Check(); err != nil {
		t.Fatal(err)
	}
	qaFailed := runPipelineStep(t, steps, "pipeline.qa.complete", values.Args{"run": runRef})
	if passed, _ := qaFailed["passed"].(bool); passed {
		t.Fatalf("expected QA complete with unchecked item to fail: %+v", qaFailed)
	}
	if qaFailed["loopedBackTo"] != "hill-climb-impl" {
		t.Fatalf("loopedBackTo = %v, want hill-climb-impl", qaFailed["loopedBackTo"])
	}
	punch, ok := qaFailed["punchList"].(pipeline.PunchList)
	if !ok || !punch.HasFailures() || punch.FailedCount != 1 {
		t.Fatalf("unexpected punchList: %+v", qaFailed["punchList"])
	}

	// Fix and advance back to awaiting_qa.
	for _, wantNext := range []string{"affected-tests-gate", "qa-checklist-walk"} {
		curRun, err := proto.Pipeline().OpenRun(runRef)
		if err != nil {
			t.Fatal(err)
		}
		stage, _ := curRun.CurrentStage()
		sub := runPipelineStep(t, steps, "pipeline.submit_check", values.Args{
			"run":       runRef,
			"checkJSON": makePassingCheckJSON(t, stage.CheckSchema()),
		})
		if sub["currentStage"] != wantNext {
			t.Fatalf("after retry %s, currentStage = %v, want %s", stage.Slug(), sub["currentStage"], wantNext)
		}
	}

	// Check remaining QA item and complete QA -> unlocks merge!
	cl, err = proto.Checklists().Open(clRef)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range cl.Items() {
		if !item.IsChecked() {
			if _, err := item.Check(); err != nil {
				t.Fatal(err)
			}
		}
	}
	qaPassed := runPipelineStep(t, steps, "pipeline.qa.complete", values.Args{"run": runRef})
	if passed, _ := qaPassed["passed"].(bool); !passed {
		t.Fatalf("expected QA complete to pass when all items checked: %+v", qaPassed)
	}
	if unlocked, _ := qaPassed["unlockedMerge"].(bool); !unlocked {
		t.Fatalf("expected unlockedMerge=true: %+v", qaPassed)
	}
	if qaPassed["currentStage"] != "conflict-safe-merge" {
		t.Fatalf("after QA pass, currentStage = %v, want conflict-safe-merge", qaPassed["currentStage"])
	}

	// Also verify pipeline.ideas.refine bridges cleanly into staged refinement without a live daemon.
	ideaRec, err := proto.Records().Create("concept", values.Map{"title": "Rough multi-dir preset idea", "conceptStatus": "idea"})
	if err != nil {
		t.Fatal(err)
	}
	refined := runPipelineStep(t, steps, "pipeline.ideas.refine", values.Args{
		"ideas":  []values.Ref{ideaRec.Ref()},
		"config": "idea-refiner-default",
		"prompt": "Split into independent UI and backend tasks.",
	})
	if cnt, _ := refined["ideaCount"].(int); cnt != 1 {
		t.Fatalf("pipeline.ideas.refine ideaCount = %d, want 1 (%+v)", cnt, refined)
	}
}

func TestPipelineConflictsMatrixAcrossRuns(t *testing.T) {
	t.Parallel()
	_, steps := newPipelineTestPrototype(t)

	runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})

	start := func(title, branch string, touched []string) values.Ref {
		res := runPipelineStep(t, steps, "pipeline.start", values.Args{
			"pipeline":     "quick-fix-3step",
			"title":        title,
			"branch":       branch,
			"touchedFiles": touched,
		})
		ref, _ := res["run"].(values.Ref)
		runPipelineStep(t, steps, "pipeline.check", values.Args{
			"run":          ref,
			"touchedFiles": touched,
		})
		return ref
	}

	runA := start("Run A", "feat/a", []string{"subsystems/shared.go", "subsystems/a.go"})
	runB := start("Run B", "feat/b", []string{"subsystems/shared.go", "subsystems/b.go"})
	runC := start("Run C", "feat/c", []string{"subsystems/isolated.go"})

	matrix := runPipelineStep(t, steps, "pipeline.conflicts", values.Args{})
	if has, _ := matrix["hasFileConflicts"].(bool); !has {
		t.Fatalf("expected hasFileConflicts=true: %+v", matrix)
	}

	safe, _ := matrix["safeToMerge"].([]values.Ref)
	if !slices.Contains(safe, runC) {
		t.Errorf("expected disjoint run %s in safeToMerge=%v", runC, safe)
	}
	if slices.Contains(safe, runA) || slices.Contains(safe, runB) {
		t.Errorf("conflicting runs %s/%s must not be in safeToMerge=%v", runA, runB, safe)
	}

	conflicts, _ := matrix["conflicts"].([]values.Map)
	if len(conflicts) != 1 {
		t.Fatalf("expected 1 conflict pair, got %d (%+v)", len(conflicts), conflicts)
	}
	files, _ := conflicts[0]["overlappingFiles"].([]string)
	if !slices.Equal(files, []string{"subsystems/shared.go"}) {
		t.Errorf("overlappingFiles = %v, want [subsystems/shared.go]", files)
	}
}

func TestContextPresetsPageLoads(t *testing.T) {
	t.Parallel()
	proto, _ := newPipelineTestPrototype(t)

	pageCfg, ok, err := proto.Config().Pages().PageConfig("context_presets")
	if err != nil {
		t.Fatalf("PageConfig(context_presets): %v", err)
	}
	if !ok {
		t.Fatalf("PageConfig(context_presets) not found")
	}
	if pageCfg.ID != "context_presets" || pageCfg.Title != "Context Presets" {
		t.Errorf("page identity = (%q, %q), want (context_presets, Context Presets)", pageCfg.ID, pageCfg.Title)
	}
	if pageCfg.LayoutSetting != "context_presets.layout" {
		t.Errorf("layoutSetting = %q, want context_presets.layout", pageCfg.LayoutSetting)
	}

	wantRegions := []string{"presets", "browse_context", "browse_docs", "browse_prs", "browse_worktrees", "detail"}
	gotRegions := make([]string, 0, len(pageCfg.Regions))
	for _, r := range pageCfg.Regions {
		gotRegions = append(gotRegions, r.ID)
	}
	if !slices.Equal(gotRegions, wantRegions) {
		t.Errorf("regions = %v, want %v", gotRegions, wantRegions)
	}

	opened, err := proto.UI().Open(values.Route{View: "context_presets"})
	if err != nil {
		t.Fatalf("UI().Open(context_presets): %v", err)
	}
	if len(opened.Regions()) != len(wantRegions) {
		t.Errorf("opened regions = %d, want %d", len(opened.Regions()), len(wantRegions))
	}
}
