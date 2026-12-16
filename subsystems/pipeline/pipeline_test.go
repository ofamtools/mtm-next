package pipeline

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"ofam.dev/mtm-next/subsystems/events"
	"ofam.dev/mtm-next/subsystems/values"
)

type memStore struct {
	mu      sync.Mutex
	seq     int
	rev     int64
	records map[values.Ref]values.Record
	edges   [][3]string
}

func newMemStore() *memStore {
	return &memStore{records: map[values.Ref]values.Record{}}
}

func (s *memStore) seed(kind, id string, fields values.Map) values.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	ref := values.Ref{Kind: kind, ID: id}
	raw := maps.Clone(fields)
	if raw == nil {
		raw = values.Map{}
	}
	rec := values.NewRecord(ref, values.Schema{Kind: kind}, raw, s, s)
	s.records[ref] = rec
	s.rev++
	return rec
}

func (s *memStore) Create(kind string, fields values.Map) (values.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	ref := values.Ref{Kind: kind, ID: fmt.Sprintf("%s-%d", strings.ReplaceAll(kind, ".", "_"), s.seq)}
	raw := maps.Clone(fields)
	if raw == nil {
		raw = values.Map{}
	}
	rec := values.NewRecord(ref, values.Schema{Kind: kind}, raw, s, s)
	s.records[ref] = rec
	s.rev++
	return rec, nil
}

func (s *memStore) Load(ref values.Ref) (values.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[ref]
	if !ok {
		return values.Record{}, fmt.Errorf("record %s not found", ref)
	}
	return rec, nil
}

func (s *memStore) Query(spec values.QuerySpec) (values.RecordSet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var items []values.Record
	for _, rec := range s.records {
		if spec.Kind != "" && rec.Kind() != spec.Kind {
			continue
		}
		if !spec.IncludeArchived && rec.Field("archiveStatus").DisplayText() == "archived" {
			continue
		}
		items = append(items, rec)
	}
	slices.SortFunc(items, func(a, b values.Record) int {
		return strings.Compare(a.Ref().String(), b.Ref().String())
	})
	set := values.NewRecordSet(items, s)
	for field, want := range spec.Where {
		set = set.Where(field, want)
	}
	return set, nil
}

func (s *memStore) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []values.Record
	for _, edge := range s.edges {
		if edge[1] == from.String() {
			if ref, ok := values.ParseRef(edge[2]); ok && (targetKind == "" || ref.Kind == targetKind) {
				if rec, exists := s.records[ref]; exists {
					out = append(out, rec)
				}
			}
		}
	}
	return out, nil
}

func (s *memStore) Schema(kind string) (values.Schema, bool) {
	return values.Schema{Kind: kind}, true
}

func (s *memStore) Rev() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rev
}

func (s *memStore) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[ref]
	if !ok {
		return values.SaveResult{}, fmt.Errorf("record %s not found", ref)
	}
	raw := rec.Raw()
	changed := make([]string, 0, len(fields))
	for k, v := range fields {
		raw[k] = v
		changed = append(changed, k)
	}
	updated := values.NewRecord(ref, rec.Schema(), raw, s, s)
	s.records[ref] = updated
	s.rev++
	return values.NewSaveResult(updated, s.rev, changed), nil
}

func (s *memStore) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.edges = append(s.edges, [3]string{kind, from.String(), to.String()})
	rec := s.records[from]
	s.rev++
	return values.NewSaveResult(rec, s.rev, nil), nil
}

func (s *memStore) Unrelate(kind string, from, to values.Ref) (values.SaveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.records[from]
	return values.NewSaveResult(rec, s.rev, nil), nil
}

func (s *memStore) Archive(ref values.Ref) (values.SaveResult, error) {
	return s.Patch(ref, values.Map{"archiveStatus": "archived"})
}

func (s *memStore) Restore(ref values.Ref) (values.SaveResult, error) {
	return s.Patch(ref, values.Map{"archiveStatus": "active"})
}

func seedSamplePipelineRecords(store *memStore) (values.Ref, values.Ref) {
	s1 := store.seed(KindStage, "stage-impl", values.Map{
		"title":            "Implement",
		"slug":             "implement",
		"executor":         ExecutorAgent,
		"defaultAgent":     "claude-fable",
		"recommendedModel": "claude-sonnet",
		"checkSchema":      []string{"tests_green"},
	})
	s2 := store.seed(KindStage, "stage-gate", values.Map{
		"title":       "Gate",
		"slug":        "gate",
		"executor":    ExecutorDeterministic,
		"action":      "pipeline.affected_gate",
		"checkSchema": []string{"vet"},
		"loopBackTo":  "implement",
	})
	s3 := store.seed(KindStage, "stage-qa", values.Map{
		"title":       "Pre-Merge QA",
		"slug":        "pre-merge-qa",
		"executor":    ExecutorHumanQA,
		"checkSchema": []string{"qa_passed"},
		"loopBackTo":  "implement",
	})
	s4 := store.seed(KindStage, "stage-merge", values.Map{
		"title":       "Merge",
		"slug":        "merge-release",
		"executor":    ExecutorAction,
		"action":      "pipeline.merge_release",
		"checkSchema": []string{"merged"},
	})
	pipe := store.seed(KindPipeline, "pipe-tdd", values.Map{
		"title":            "TDD Pipe",
		"slug":             "tdd-pipe",
		"stages":           []string{s1.Ref().String(), s2.Ref().String(), s3.Ref().String(), s4.Ref().String()},
		"defaultRequireQA": true,
	})
	cfg := store.seed(KindConfig, "cfg-tdd", values.Map{
		"title":        "TDD Config",
		"slug":         "tdd-cfg",
		"pipeline":     pipe.Ref(),
		"defaultAgent": "claude-opus",
		"defaultModel": "claude-opus-4",
		"requireQA":    true,
	})
	return pipe.Ref(), cfg.Ref()
}

func TestStartRunAndFullAdvanceWithQAAndLoopBack(t *testing.T) {
	store := newMemStore()
	bus := events.New()
	pipeRef, cfgRef := seedSamplePipelineRecords(store)
	taskRef := values.Ref{Kind: "task", ID: "t1"}
	laneRef := values.Ref{Kind: "lane", ID: "l1"}
	projRef := values.Ref{Kind: "project", ID: "p1"}

	p := New(store, store, store, bus)

	var hookOrder []string
	for _, name := range []string{HookBeforeRun, HookAfterStep, HookOnFail, HookBeforeQA, HookBeforeMerge, HookAfterRun} {
		hName := name
		p.RegisterHook(hName, func(ev LifecycleEvent) error {
			hookOrder = append(hookOrder, hName+":"+ev.StageSlug)
			return nil
		})
	}

	run, err := p.StartRun(RunSpec{
		Title:        "Build Pipeline Engine",
		ConfigRef:    cfgRef,
		TaskRefs:     []values.Ref{taskRef},
		LaneRef:      laneRef,
		ProjectRef:   projRef,
		RepoPath:     "/repo",
		BaseBranch:   "main",
		Branch:       "work/pipeline-engine",
		WorktreePath: "/repo/.worktrees/pipeline-engine",
		OwnedGlobs:   []string{"subsystems/pipeline/**"},
	})
	if err != nil {
		t.Fatalf("StartRun failed: %v", err)
	}
	if !run.IsRunning() || !run.RequireQA() {
		t.Fatalf("expected running run with requireQA=true, got status=%q requireQA=%v", run.Status(), run.RequireQA())
	}
	if run.PipelineRef() != pipeRef || run.ConfigRef() != cfgRef {
		t.Fatalf("unexpected refs: pipeline=%s config=%s", run.PipelineRef(), run.ConfigRef())
	}
	if len(run.TaskRefs()) != 1 || run.TaskRefs()[0] != taskRef {
		t.Fatalf("unexpected task refs: %v", run.TaskRefs())
	}
	if run.StageCount() != 4 || run.CurrentStageIndex() != 0 {
		t.Fatalf("unexpected stage state: count=%d idx=%d", run.StageCount(), run.CurrentStageIndex())
	}
	firstStep, ok := run.CurrentStep()
	if !ok || firstStep.StageSlug() != "implement" || firstStep.Model() != "claude-opus-4" || firstStep.Attempt() != 1 {
		t.Fatalf("unexpected first step: ok=%v slug=%q model=%q attempt=%d", ok, firstStep.StageSlug(), firstStep.Model(), firstStep.Attempt())
	}

	// Missing required check item must be rejected.
	if _, err := p.Advance(run.Ref(), StepCheck{OverallStatus: "pass"}); err == nil {
		t.Fatal("expected error when required check item is missing")
	}

	// Pass stage 0 (implement) -> enters stage 1 (gate).
	run, err = p.Advance(run.Ref(), StepCheck{
		OverallStatus: "pass",
		Items:         map[string]CheckItem{"tests_green": {Status: "pass", SummaryOrReason: "all green"}},
		NewWork:       &NewWorkSpec{Tasks: []NewTaskSpec{{Title: "Follow-up docs"}}},
	})
	if err != nil {
		t.Fatalf("advance implement failed: %v", err)
	}
	if run.CurrentStageIndex() != 1 || !run.IsRunning() {
		t.Fatalf("expected stage 1 running, got idx=%d status=%s", run.CurrentStageIndex(), run.Status())
	}
	if gateStep, _ := run.CurrentStep(); gateStep.AgentProfile() != "" || gateStep.Model() != "" {
		t.Fatalf("config agent defaults must not reach non-agent stage, got agent=%q model=%q", gateStep.AgentProfile(), gateStep.Model())
	}
	if !strings.Contains(run.Steps()[0].NewWorkJSON(), "Follow-up docs") {
		t.Fatalf("expected newWorkJSON persisted on step 0, got %q", run.Steps()[0].NewWorkJSON())
	}

	// Fail stage 1 (gate) -> loops back to implement with attempt=2.
	run, err = p.Advance(run.Ref(), StepCheck{
		OverallStatus: "fail",
		Items:         map[string]CheckItem{"vet": {Status: "fail", SummaryOrReason: "unused var"}},
	})
	if err != nil {
		t.Fatalf("advance gate fail: %v", err)
	}
	if run.CurrentStageIndex() != 0 || !run.IsRunning() {
		t.Fatalf("expected loopback to stage 0 running, got idx=%d status=%s", run.CurrentStageIndex(), run.Status())
	}
	retryStep, ok := run.CurrentStep()
	if !ok || retryStep.StageSlug() != "implement" || retryStep.Attempt() != 2 {
		t.Fatalf("expected implement attempt 2, got ok=%v slug=%q attempt=%d", ok, retryStep.StageSlug(), retryStep.Attempt())
	}

	// Pass implement attempt 2 -> gate attempt 2 -> enters pre-merge-qa (awaiting_qa).
	run, err = p.Advance(run.Ref(), StepCheck{
		OverallStatus: "pass",
		Items:         map[string]CheckItem{"tests_green": {Status: "pass", SummaryOrReason: "fixed"}},
	})
	if err != nil {
		t.Fatalf("advance implement retry failed: %v", err)
	}
	run, err = p.Advance(run.Ref(), StepCheck{
		OverallStatus: "pass",
		Items:         map[string]CheckItem{"vet": {Status: "pass", SummaryOrReason: "vet clean"}},
	})
	if err != nil {
		t.Fatalf("advance gate retry failed: %v", err)
	}
	if !run.IsAwaitingQA() || run.CurrentStageIndex() != 2 {
		t.Fatalf("expected awaiting_qa at stage 2, got status=%s idx=%d", run.Status(), run.CurrentStageIndex())
	}
	if run.CanMerge() {
		t.Fatal("run awaiting QA must not report CanMerge=true")
	}

	// Pass QA -> enters merge-release -> pass merge-release -> done!
	run, err = p.Advance(run.Ref(), StepCheck{
		OverallStatus: "pass",
		Items:         map[string]CheckItem{"qa_passed": {Status: "pass", SummaryOrReason: "all 1-by-1 checks ticked"}},
	})
	if err != nil {
		t.Fatalf("advance qa failed: %v", err)
	}
	if !run.IsRunning() || run.CurrentStageIndex() != 3 {
		t.Fatalf("expected running at merge stage 3, got status=%s idx=%d", run.Status(), run.CurrentStageIndex())
	}
	run, err = p.Advance(run.Ref(), StepCheck{
		OverallStatus: "pass",
		Items:         map[string]CheckItem{"merged": {Status: "pass", SummaryOrReason: "merged cleanly"}},
	})
	if err != nil {
		t.Fatalf("advance merge failed: %v", err)
	}
	if !run.IsDone() || !run.CanMerge() {
		t.Fatalf("expected done & CanMerge=true, got status=%s canMerge=%v", run.Status(), run.CanMerge())
	}

	// Re-opening from store matches final snapshot.
	reopened, err := p.OpenRun(run.Ref())
	if err != nil {
		t.Fatalf("OpenRun failed: %v", err)
	}
	if !reopened.IsDone() || len(reopened.Steps()) != len(run.Steps()) {
		t.Fatalf("reopened mismatch: status=%s steps=%d want=%d", reopened.Status(), len(reopened.Steps()), len(run.Steps()))
	}

	// Advancing a done run fails.
	if _, err := p.Advance(run.Ref(), StepCheck{OverallStatus: "pass"}); err == nil {
		t.Fatal("expected error advancing completed run")
	}

	// Verify key lifecycle hooks fired.
	for _, want := range []string{"before_run:", "on_fail:gate", "before_qa:pre-merge-qa", "before_merge:merge-release", "after_run:"} {
		if !slices.Contains(hookOrder, want) {
			t.Errorf("missing expected hook %q in %v", want, hookOrder)
		}
	}
	if len(bus.History()) == 0 {
		t.Fatal("expected events emitted on bus")
	}
}

func TestAutoSkipQAWhenRequireQAFalse(t *testing.T) {
	store := newMemStore()
	bus := events.New()
	_, cfgRef := seedSamplePipelineRecords(store)
	p := New(store, store, store, bus)

	run, err := p.StartRun(RunSpec{
		Title:     "Quick Hotfix",
		ConfigRef: cfgRef,
		RequireQA: Bool(false),
	})
	if err != nil {
		t.Fatalf("StartRun failed: %v", err)
	}
	if run.RequireQA() {
		t.Fatal("expected run.RequireQA()=false overriding config")
	}
	// Pass implement -> gate -> QA should be auto-skipped -> land directly on merge-release (index 3).
	run, err = p.Advance(run.Ref(), StepCheck{
		OverallStatus: "pass",
		Items:         map[string]CheckItem{"tests_green": {Status: "pass", SummaryOrReason: "ok"}},
	})
	if err != nil {
		t.Fatalf("advance 0: %v", err)
	}
	run, err = p.Advance(run.Ref(), StepCheck{
		OverallStatus: "pass",
		Items:         map[string]CheckItem{"vet": {Status: "pass", SummaryOrReason: "ok"}},
	})
	if err != nil {
		t.Fatalf("advance 1: %v", err)
	}
	if run.CurrentStageIndex() != 3 || !run.IsRunning() {
		t.Fatalf("expected QA skipped to stage 3 running, got idx=%d status=%s", run.CurrentStageIndex(), run.Status())
	}
	foundSkipped := false
	for _, s := range run.Steps() {
		if s.StageSlug() == "pre-merge-qa" && s.IsSkipped() {
			foundSkipped = true
		}
	}
	if !foundSkipped {
		t.Fatal("expected a skipped pipeline.step record for pre-merge-qa")
	}
}

func TestFailureWithoutLoopBackMarksRunFailedAndBeforeRunGuardAborts(t *testing.T) {
	store := newMemStore()
	p := New(store, store, store, events.New())

	// Fallback to inline Stages without loopBackTo.
	run, err := p.StartRun(RunSpec{
		Title: "Inline Run",
		Stages: []StageSpec{
			{Slug: "build", Title: "Build", Executor: ExecutorDeterministic, CheckSchema: []string{"compiled"}},
		},
	})
	if err != nil {
		t.Fatalf("StartRun inline failed: %v", err)
	}
	run, err = p.Advance(run.Ref(), StepCheck{
		OverallStatus: "fail",
		Items:         map[string]CheckItem{"compiled": {Status: "fail", SummaryOrReason: "syntax error"}},
	})
	if err != nil {
		t.Fatalf("Advance fail: %v", err)
	}
	if !run.IsFailed() {
		t.Fatalf("expected run failed, got %q", run.Status())
	}

	// Register a blocking before_run hook.
	p.RegisterHook(HookBeforeRun, func(LifecycleEvent) error {
		return errors.New("quota exhausted")
	})
	if _, err := p.StartRun(RunSpec{
		Title:  "Blocked",
		Stages: []StageSpec{{Slug: "one", Title: "One"}},
	}); err == nil || !strings.Contains(err.Error(), "quota exhausted") {
		t.Fatalf("expected before_run guard error, got %v", err)
	}
}

func TestSyncTouchedFilesAndActiveRunsConflictTracking(t *testing.T) {
	store := newMemStore()
	p := New(store, store, store, events.New())
	stages := []StageSpec{{Slug: "impl", Title: "Impl", CheckSchema: []string{"ok"}}}

	runA, err := p.StartRun(RunSpec{Title: "Run A", Branch: "work/a", Stages: stages})
	if err != nil {
		t.Fatal(err)
	}
	runB, err := p.StartRun(RunSpec{Title: "Run B", Branch: "work/b", Stages: stages})
	if err != nil {
		t.Fatal(err)
	}

	runA, err = p.SyncTouchedFiles(runA.Ref(), []string{"subsystems/pipeline/engine.go", "deps_test.go"})
	if err != nil {
		t.Fatal(err)
	}
	if runA.ConflictCount() != 0 {
		t.Fatalf("expected 0 conflicts for Run A initially, got %d", runA.ConflictCount())
	}

	runB, err = p.SyncTouchedFiles(runB.Ref(), []string{"./deps_test.go", "subsystems/pipeline/qa.go"})
	if err != nil {
		t.Fatal(err)
	}
	if runB.ConflictCount() != 1 || !slices.Contains(runB.ConflictsWith(), runA.Ref()) {
		t.Fatalf("expected Run B to collide with Run A, got count=%d peers=%v", runB.ConflictCount(), runB.ConflictsWith())
	}

	reloadedA, err := p.OpenRun(runA.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if reloadedA.ConflictCount() != 1 || !slices.Contains(reloadedA.ConflictsWith(), runB.Ref()) {
		t.Fatalf("expected Run A conflict count synced to 1, got count=%d peers=%v", reloadedA.ConflictCount(), reloadedA.ConflictsWith())
	}

	// Resolving Run B's overlap clears both runs' conflicts.
	runB, err = p.SyncTouchedFiles(runB.Ref(), []string{"subsystems/pipeline/qa.go"})
	if err != nil {
		t.Fatal(err)
	}
	if runB.ConflictCount() != 0 {
		t.Fatalf("expected 0 conflicts after cleanup, got %d", runB.ConflictCount())
	}
	active, err := p.ActiveRuns()
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 2 {
		t.Fatalf("expected 2 active runs, got %d", len(active))
	}
}

func TestStepCheckParsingValidationAndActionsAndDefaults(t *testing.T) {
	raw := []byte(`{
		"overall_status": "PASS",
		"items": {
			"tests": {"status": "passed", "summary_or_reason": "24 passed"},
			"vet": {"status": "pass", "summary_or_reason": "clean"}
		},
		"new_work": {"features": ["conflict-ui"], "tasks": [{"title": "Add badge"}]}
	}`)
	parsed, err := ParseStepCheck(raw)
	if err != nil {
		t.Fatalf("ParseStepCheck failed: %v", err)
	}
	if err := parsed.Validate([]string{"tests", "vet"}); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if !parsed.Passed() || !parsed.HasNewWork() {
		t.Fatalf("expected Passed=true and HasNewWork=true")
	}

	// Deceptive overall_status=pass with a failed item must fail validation.
	bad := StepCheck{
		OverallStatus: "pass",
		Items:         map[string]CheckItem{"tests": {Status: "fail", SummaryOrReason: "broken"}},
	}
	if err := bad.Validate([]string{"tests"}); err == nil {
		t.Fatal("expected validation failure when overall_status=pass but an item failed")
	}
	if bad.Passed() {
		t.Fatal("expected Passed()=false when any item failed")
	}

	// Action registration & execution.
	p := New(newMemStore(), nil, nil, nil)
	p.RegisterAction("pipeline.custom", func(run Run, stage ResolvedStage, args values.Args) (ActionResult, error) {
		return ActionResult{OK: true, Summary: "ran " + stage.Slug() + ":" + args.String("mode", "")}, nil
	})
	res, err := p.ExecuteAction("pipeline.custom", Run{}, ResolveStage(StageSpec{Slug: "verify"}), values.Args{"mode": "fast"})
	if err != nil || !res.OK || res.Summary != "ran verify:fast" {
		t.Fatalf("unexpected action result: %+v err=%v", res, err)
	}

	// Starter DefaultPresets integrity check.
	catalog := DefaultPresets()
	stageBySlug := map[string]bool{}
	for _, s := range catalog.Stages {
		stageBySlug[s.Slug] = true
	}
	wantPipelines := map[string]bool{
		"ofam-go-tdd-7step":     false,
		"generic-feature-5step": false,
		"quick-fix-3step":       false,
		"idea-refiner":          false,
	}
	for _, pipe := range catalog.Pipelines {
		if _, ok := wantPipelines[pipe.Slug]; ok {
			wantPipelines[pipe.Slug] = true
		}
		for _, slug := range pipe.StageSlugs {
			if !stageBySlug[slug] {
				t.Errorf("default pipeline %q references unknown stage %q", pipe.Slug, slug)
			}
		}
	}
	for slug, found := range wantPipelines {
		if !found {
			t.Errorf("missing starter pipeline preset %q", slug)
		}
	}

	// Named registry round-trip.
	Register("test-inst", p)
	defer Remove("test-inst")
	if got, ok := Get("test-inst"); !ok || got != p {
		t.Fatal("expected registered instance from Get")
	}
}

func TestSealedTypesHaveZeroExportedFields(t *testing.T) {
	sealed := []any{
		Run{},
		Step{},
		ResolvedStage{},
		ConflictReport{},
		Pipeline{},
		engine{},
		HookRegistry{},
		ActionCatalog{},
		StepDispatchPlan{},
	}
	for _, sample := range sealed {
		rt := reflect.TypeOf(sample)
		for i := 0; i < rt.NumField(); i++ {
			if rt.Field(i).IsExported() {
				t.Errorf("sealed type %s exposes exported field %s", rt.Name(), rt.Field(i).Name)
			}
		}
	}
}
