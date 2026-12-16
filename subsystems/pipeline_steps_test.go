package subsystems

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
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

func runPipelineStepWithState(
	t *testing.T,
	steps map[string]func(values.RunState, values.Args) values.RunState,
	rs values.RunState,
	verb string,
	args values.Args,
) (values.RunState, values.Map) {
	t.Helper()
	fn, ok := steps[verb]
	if !ok {
		t.Fatalf("pipeline step %q not registered", verb)
	}
	next := fn(rs, args)
	if next.Err() != nil {
		t.Fatalf("%s failed: %v", verb, next.Err())
	}
	raw, ok := next.Value("$prev")
	if !ok {
		t.Fatalf("%s returned no $prev value", verb)
	}
	out, ok := raw.(values.Map)
	if !ok {
		t.Fatalf("%s returned %T, want values.Map", verb, raw)
	}
	return next, out
}

func runPipelineStep(
	t *testing.T,
	steps map[string]func(values.RunState, values.Args) values.RunState,
	verb string,
	args values.Args,
) values.Map {
	t.Helper()
	_, out := runPipelineStepWithState(t, steps, values.RunState{}, verb, args)
	return out
}

func assertToast(t *testing.T, rs values.RunState, wantTone, wantSubstr string) {
	t.Helper()
	toasts := rs.Screen().Notifications()
	if len(toasts) == 0 {
		t.Fatalf("expected non-empty toast containing %q, got none", wantSubstr)
	}
	last := toasts[len(toasts)-1]
	if wantTone != "" && last.Tone != wantTone {
		t.Errorf("toast tone = %q, want %q (message=%q)", last.Tone, wantTone, last.Message)
	}
	if wantSubstr != "" && !strings.Contains(last.Message, wantSubstr) {
		t.Errorf("toast message = %q, want substring %q", last.Message, wantSubstr)
	}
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
	for _, wantNext := range []string{"hill-climb-impl", "qa-checklist-walk"} {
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
	for _, wantNext := range []string{"qa-checklist-walk"} {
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

	wantRegions := []string{"types", "catalog", "detail"}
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

func TestPipelinePresetsSeedFieldsToastsAndOGDefaultQA(t *testing.T) {
	t.Parallel()
	proto, steps := newPipelineTestPrototype(t)

	firstRS, first := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.presets.seed", values.Args{})
	assertToast(t, firstRS, "success", "Seeded")
	if created, _ := first["created"].(int); created == 0 {
		t.Fatalf("first seed created = 0")
	}

	// Verify every seeded context.preset populates directories, subscribeTags, officialOnly, items, autoTag.
	ctxSet, err := proto.Records().Query(values.QuerySpec{Kind: pipeline.KindContextPreset})
	if err != nil {
		t.Fatal(err)
	}
	if ctxSet.Len() == 0 {
		t.Fatal("expected seeded context.preset records")
	}
	for _, rec := range ctxSet.Items() {
		slug := rec.Field("slug").DisplayText()
		raw := values.Args(rec.Raw())
		for _, listField := range []string{"directories", "subscribeTags", "items", "paths", "contexts"} {
			if vals := stringListArg(raw, listField); len(vals) == 0 {
				t.Errorf("context.preset %q has empty %s", slug, listField)
			}
		}
		if rec.Field("autoTag").DisplayText() == "" {
			t.Errorf("context.preset %q has empty autoTag", slug)
		}
		if _, ok := rec.Field("officialOnly").AsBool(); !ok {
			t.Errorf("context.preset %q missing officialOnly bool", slug)
		}
	}

	// Verify seeded model presets populate family, provider, harnesses, contextLimit, notes.
	for _, slug := range []string{"quick-low", "balanced-medium", "deep-high", "neon-architect", "fable-builder", "opus-reviewer"} {
		rec, err := proto.Records().Load(values.Ref{Kind: "model", ID: slug})
		if err != nil {
			t.Fatalf("load seeded model %q: %v", slug, err)
		}
		if rec.Field("family").DisplayText() == "" {
			t.Errorf("model %q missing family", slug)
		}
		if rec.Field("provider").DisplayText() == "" {
			t.Errorf("model %q missing provider", slug)
		}
		if rec.Field("harnesses").DisplayText() == "" {
			t.Errorf("model %q missing harnesses", slug)
		}
		if ctxLimit := strings.TrimSpace(rec.Field("contextLimit").DisplayText()); ctxLimit == "" || ctxLimit == "0" {
			t.Errorf("model %q contextLimit = %q, want non-zero", slug, ctxLimit)
		}
		if rec.Field("notes").DisplayText() == "" {
			t.Errorf("model %q missing notes", slug)
		}
	}

	// Verify og-pipeline-default has defaultRequireQA == true.
	ogCfg, err := proto.Records().Load(values.Ref{Kind: pipeline.KindConfig, ID: "og-pipeline-default"})
	if err != nil {
		t.Fatalf("load og-pipeline-default: %v", err)
	}
	if reqQA, ok := ogCfg.Field("defaultRequireQA").AsBool(); !ok || !reqQA {
		t.Fatalf("og-pipeline-default defaultRequireQA = (%v, %v), want (true, true)", reqQA, ok)
	}

	// Second idempotent seed emits "already seeded" toast.
	secondRS, _ := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.presets.seed", values.Args{})
	assertToast(t, secondRS, "success", "already seeded")
}

func TestPipelineStartArglessAndToasts(t *testing.T) {
	t.Parallel()
	proto, steps := newPipelineTestPrototype(t)

	// 1. Argless pipeline.start when no configs exist emits friendly warning toast (no error).
	emptyRS := steps["pipeline.start"](values.RunState{}, values.Args{})
	if emptyRS.Err() != nil {
		t.Fatalf("argless pipeline.start with no configs failed: %v", emptyRS.Err())
	}
	assertToast(t, emptyRS, "warning", "No pipeline configs found")

	// Seed defaults, then test argless pipeline.start interactively (opens picker) and headlessly (starts cleanly).
	runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})

	page, err := proto.UI().Open(values.Route{View: "pipelines"})
	if err != nil {
		t.Fatalf("UI().Open(pipelines): %v", err)
	}
	screen := values.NewScreen(page, "default", values.Size{Width: 120, Height: 40})
	pickerRS := steps["pipeline.start"](values.RunState{}.WithScreen(screen), values.Args{})
	if pickerRS.Err() != nil {
		t.Fatalf("interactive argless pipeline.start failed: %v", pickerRS.Err())
	}
	if len(pickerRS.Screen().Layers()) != 2 {
		t.Fatalf("expected modal.picker layer pushed (layers=%d, want 2)", len(pickerRS.Screen().Layers()))
	}
	if topView := pickerRS.Screen().Top().Page().Route().View; topView != "modal.picker" {
		t.Fatalf("top overlay view = %q, want modal.picker", topView)
	}

	// Headless argless pipeline.start starts cleanly and emits success toast.
	headlessRS, started := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.start", values.Args{})
	assertToast(t, headlessRS, "success", "Started pipeline run:")
	runRef, ok := started["run"].(values.Ref)
	if !ok || runRef.IsZero() {
		t.Fatalf("headless argless pipeline.start returned invalid run ref: %+v", started)
	}

	// pipeline.conflicts emits non-empty toast.
	conflictsRS, _ := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.conflicts", values.Args{})
	assertToast(t, conflictsRS, "info", "safe to merge")

	// pipeline.qa.open emits toast AND invokes route.open on active screen (unless noNavigate: true).
	qaScreenRS, qaOut := runPipelineStepWithState(t, steps, values.RunState{}.WithScreen(screen), "pipeline.qa.open", values.Args{
		"run": runRef,
	})
	assertToast(t, qaScreenRS, "success", "Opened QA checklist")
	_, navCmd, hasNav := qaScreenRS.TakeInvocation()
	if !hasNav || navCmd.Verb != "route.open" {
		t.Fatalf("pipeline.qa.open on active screen invocation = (%v, %+v), want route.open", hasNav, navCmd)
	}
	if clRef, _ := qaOut["checklist"].(values.Ref); navCmd.Args["ref"] != clRef {
		t.Errorf("route.open ref = %v, want %v", navCmd.Args["ref"], clRef)
	}

	noNavRS, _ := runPipelineStepWithState(t, steps, values.RunState{}.WithScreen(screen), "pipeline.qa.open", values.Args{
		"run":        runRef,
		"noNavigate": true,
	})
	if _, _, has := noNavRS.TakeInvocation(); has {
		t.Fatalf("pipeline.qa.open with noNavigate=true must not invoke route.open")
	}

	// pipeline.qa.complete emits warning toast on unchecked items and success toast when all pass.
	// Use a second run for the pass check because failing stage 0 without loopBackTo marks the first run failed.
	failRS, _ := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.qa.complete", values.Args{"run": runRef})
	assertToast(t, failRS, "warning", "QA punch list")

	_, passStarted := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.start", values.Args{
		"config":    "generic-repo",
		"requireQA": true,
	})
	passRunRef, _ := passStarted["run"].(values.Ref)
	_, passQAOut := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.qa.open", values.Args{
		"run": passRunRef,
	})
	passCLRef, _ := passQAOut["checklist"].(values.Ref)
	cl, err := proto.Checklists().Open(passCLRef)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range cl.Items() {
		if _, err := item.Check(); err != nil {
			t.Fatal(err)
		}
	}
	passRS, _ := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.qa.complete", values.Args{"run": passRunRef})
	assertToast(t, passRS, "success", "QA passed — run ready to merge")
}

func TestStartPickerKeepsKitQA(t *testing.T) {
	t.Parallel()
	proto, steps := newPipelineTestPrototype(t)
	runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})
	page, err := proto.UI().Open(values.Route{View: "pipelines"})
	if err != nil {
		t.Fatal(err)
	}
	screen := values.NewScreen(page, "default", values.Size{Width: 120, Height: 40})
	kit := mustLoadPipelineRecord(t, proto, values.Ref{Kind: pipeline.KindConfig, ID: "quick-qa-low-reasoning"})
	if qa, ok := kit.Field("defaultRequireQA").AsBool(); !ok || qa {
		t.Fatalf("quick-qa-low-reasoning defaultRequireQA = (%v, %v), want (false, true)", qa, ok)
	}

	picker := steps["pipeline.start"](values.RunState{}.WithScreen(screen), values.Args{})
	if picker.Err() != nil {
		t.Fatal(picker.Err())
	}
	apply := func(state values.RunState, capabilities []values.Capability, name string, args values.Args) values.RunState {
		t.Helper()
		for _, cap := range capabilities {
			if cap.Name == name {
				next := cap.Apply(state, args)
				if next.Err() != nil {
					t.Fatal(next.Err())
				}
				return next
			}
		}
		t.Fatalf("missing capability %s", name)
		return state
	}
	picker = apply(picker, picker.Screen().Top().Page().Capabilities(), "page.selectRecord", values.Args{"ref": kit.Ref()})
	_, region := picker.Screen().Top().Page().FocusedLeaf()
	_, cmd, ok := apply(picker, region.Capabilities(), "list.accept", nil).TakeInvocation()
	if !ok || cmd.Verb != "pipeline.start" {
		t.Fatalf("picker invocation = (%v, %+v), want pipeline.start", ok, cmd)
	}
	started := runPipelineStep(t, steps, cmd.Verb, cmd.Args)
	if started["requireQA"] != false {
		t.Fatalf("requireQA = %v, want the kit's false", started["requireQA"])
	}
}

func TestStartExplicitStages(t *testing.T) {
	t.Parallel()
	_, steps := newPipelineTestPrototype(t)
	runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})

	started := runPipelineStep(t, steps, "pipeline.start", values.Args{
		"title": "Explicit stages",
		"stages": []any{
			"spec-design",
			values.Map{"slug": "custom-review", "title": "Custom review", "executor": "agent"},
		},
	})
	if slugs, _ := started["stageSlugs"].([]string); !slices.Equal(slugs, []string{"spec-design", "custom-review"}) {
		t.Fatalf("stageSlugs = %v, want [spec-design custom-review]", started["stageSlugs"])
	}
}

// TestStartIncludesSubtasks starts on a parent task from a pane and checks
// the subtree plus every link the kickoff writes.
func TestStartIncludesSubtasks(t *testing.T) {
	t.Parallel()
	proto, steps := newPipelineTestPrototype(t)
	runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})
	create := func(kind string, fields values.Map) values.Ref {
		t.Helper()
		rec, err := proto.Records().Create(kind, fields)
		if err != nil {
			t.Fatal(err)
		}
		return rec.Ref()
	}
	project := create(data.KindTask, values.Map{"title": "Project"})
	parent := create(data.KindTask, values.Map{"title": "Parent", "project": project})
	child := create(data.KindTask, values.Map{"title": "Open child", "parent": parent})
	done := create(data.KindTask, values.Map{"title": "Done child", "parent": parent, "workStatus": "done"})
	grandchild := create(data.KindTask, values.Map{"title": "Open grandchild", "parent": done})
	pane := create(data.KindPane, values.Map{"title": "Kickoff"})

	rs := values.NewRunState(values.Screen{}, values.Map{values.CallContextKey: values.CallContext{PaneID: pane.ID}})
	_, started := runPipelineStepWithState(t, steps, rs, "pipeline.start", values.Args{
		"config": "generic-repo", "tasks": []values.Ref{parent},
	})
	run, err := proto.Pipeline().OpenRun(started["run"].(values.Ref))
	if err != nil {
		t.Fatal(err)
	}
	if want := []values.Ref{parent, child, grandchild}; !slices.Equal(run.TaskRefs(), want) {
		t.Fatalf("tasks = %v, want %v", run.TaskRefs(), want)
	}
	if got, _ := run.Record().Field("kickoffPane").AsRef(); got != pane {
		t.Errorf("kickoffPane = %v, want %v", got, pane)
	}
	lane := mustLoadPipelineRecord(t, proto, run.LaneRef())
	task, _ := lane.Field("task").AsRef()
	laneProject, _ := lane.Field("project").AsRef()
	if lane.Title() != run.Title() || task != parent || laneProject != project {
		t.Errorf("lane = %q task %v project %v, want %q %v %v", lane.Title(), task, laneProject, run.Title(), parent, project)
	}
	assertEdge := func(from values.Ref, relation string, to values.Ref) {
		t.Helper()
		related, err := proto.Records().Reader().Related(from, relation)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(related, func(rec values.Record) bool { return rec.Ref() == to }) {
			t.Errorf("%s has no %q edge to %s", from, relation, to)
		}
	}
	assertEdge(lane.Ref(), data.RelClaim, pane)
	assertEdge(run.Ref(), "task", child)

	for key, value := range map[string]bool{"pipeline.lane.autoCreate": false, "pipeline.start.includeSubtasks": false} {
		setting, err := proto.Config().Load(values.Ref{Kind: "setting", ID: key})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := setting.Set("value", value); err != nil {
			t.Fatal(err)
		}
	}
	plain := runPipelineStep(t, steps, "pipeline.start", values.Args{"config": "generic-repo", "tasks": []values.Ref{parent}})
	run, err = proto.Pipeline().OpenRun(plain["run"].(values.Ref))
	if err != nil {
		t.Fatal(err)
	}
	if !run.LaneRef().IsZero() || !slices.Equal(run.TaskRefs(), []values.Ref{parent}) {
		t.Errorf("opted-out run has lane %v tasks %v, want none and only the parent", run.LaneRef(), run.TaskRefs())
	}
}

// TestRefineDocProjectField checks the staged document and, with a live
// daemon, the proposal and pane the same refinement produces.
func TestRefineDocProjectField(t *testing.T) {
	t.Parallel()
	proto, steps := newPipelineTestPrototype(t)
	runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})
	create := func(kind string, fields values.Map) values.Ref {
		t.Helper()
		rec, err := proto.Records().Create(kind, fields)
		if err != nil {
			t.Fatal(err)
		}
		return rec.Ref()
	}
	project := create(data.KindTask, values.Map{"title": "Project"})
	idea := create(data.KindTask, values.Map{"title": "Rough idea"})
	pane := create(data.KindPane, values.Map{"title": "Caller"})
	args := values.Args{"ideas": []values.Ref{idea}, "project": project, "config": "generic-repo"}
	rs := values.NewRunState(values.Screen{}, values.Map{values.CallContextKey: values.CallContext{PaneID: pane.ID}})

	_, staged := runPipelineStepWithState(t, steps, rs, "pipeline.ideas.refine", args)
	doc := mustLoadPipelineRecord(t, proto, staged["document"].(values.Ref))
	if got, _ := doc.Field("project").AsRef(); got != project || !doc.Field("task").IsZero() {
		t.Errorf("document project = %v task = %v, want %v and unset", got, doc.Field("task").DisplayText(), project)
	}
	if body := doc.Field("summary").DisplayText(); !strings.Contains(body, "- Rough idea\n") || strings.Contains(body, idea.String()) {
		t.Errorf("staging summary should list titles without refs:\n%s", body)
	}

	ctrl := &stubPhase2PaneCtrl{}
	proto.paneCtrl = ctrl
	_, sent := runPipelineStepWithState(t, steps, rs, "pipeline.ideas.refine", args)
	proposal := mustLoadPipelineRecord(t, proto, sent["ref"].(values.Ref))
	if got, _ := proposal.Field("pipelineConfig").AsRef(); got.ID != "generic-repo" {
		t.Errorf("pipelineConfig = %v, want generic-repo", got)
	}
	if len(ctrl.spawned) != 1 {
		t.Fatalf("spawned %d panes, want 1", len(ctrl.spawned))
	}
	refiner := mustLoadPipelineRecord(t, proto, values.Ref{Kind: data.KindPane, ID: ctrl.spawned[0].PaneID})
	for field, want := range map[string]values.Ref{"task": idea, "project": project, "parentPane": pane} {
		if got, _ := refiner.Field(field).AsRef(); got != want {
			t.Errorf("refiner pane %s = %v, want %v", field, got, want)
		}
	}
}

func TestPipelineStartResolvesBareSlugPipelineAndFocusedConfig(t *testing.T) {
	t.Parallel()
	proto, steps := newPipelineTestPrototype(t)
	runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})

	proj, err := proto.Records().Create("project", values.Map{
		"title":      "Demo Repo",
		"defaultDir": "/tmp/demo-repo",
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := proto.Records().Create(pipeline.KindConfig, values.Map{
		"title":            "Custom Bare Slug Config",
		"slug":             "custom-bare-slug",
		"pipeline":         "og-pipeline-3-7step",
		"defaultModel":     "neon-architect",
		"project":          proj.Ref().ID,
		"defaultRequireQA": true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Direct pipeline.start with a config storing a bare pipeline slug & bare project ID.
	rs, started := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.start", values.Args{
		"config": cfg.Ref(),
	})
	assertToast(t, rs, "success", "Started pipeline run:")
	runRef, _ := started["run"].(values.Ref)
	runRec := mustLoadPipelineRecord(t, proto, runRef)
	if got, _ := runRec.Field("pipeline").AsRef(); got.ID != "og-pipeline-3-7step" {
		t.Fatalf("run pipeline = %v, want pipeline:og-pipeline-3-7step", got)
	}
	if got, _ := runRec.Field("project").AsRef(); got != proj.Ref() {
		t.Fatalf("run project = %v, want %v", got, proj.Ref())
	}
	if got := runRec.Field("repoPath").DisplayText(); got != "/tmp/demo-repo" {
		t.Fatalf("run repoPath = %q, want /tmp/demo-repo", got)
	}

	// 2. Starting argless while focused on a pipeline.config record uses that config directly.
	indexPage, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": pipeline.KindConfig}})
	if err != nil {
		t.Fatalf("open pipeline.config index: %v", err)
	}
	screen := values.NewScreen(indexPage, "default", values.Size{Width: 120, Height: 40})
	focusedRS, focusedOut := runPipelineStepWithState(t, steps, values.RunState{}.WithScreen(screen), "pipeline.start", values.Args{})
	assertToast(t, focusedRS, "success", "Started pipeline run:")
	if r, ok := focusedOut["run"].(values.Ref); !ok || r.IsZero() {
		t.Fatalf("argless pipeline.start on focused pipeline.config did not start run: %+v", focusedOut)
	}
}

func mustLoadPipelineRecord(t *testing.T, proto *Prototype, ref values.Ref) values.Record {
	t.Helper()
	rec, err := proto.Records().Load(ref)
	if err != nil {
		t.Fatalf("load %s: %v", ref, err)
	}
	return rec
}
