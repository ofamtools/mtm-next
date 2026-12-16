package pipeline

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestStepStartedHookFires(t *testing.T) {
	store := newMemStore()
	_, cfgRef := seedSamplePipelineRecords(store)
	p := New(store, store, store, nil)
	paneRef := values.Ref{Kind: "pane", ID: "pane-1"}

	var started []string
	p.RegisterHook(HookStepStarted, func(ev LifecycleEvent) error {
		started = append(started, ev.StageSlug)
		_, err := p.AttachStep(ev.StepRef, values.Map{"pane": paneRef})
		return err
	})

	run, err := p.StartRun(RunSpec{Title: "Hooked", ConfigRef: cfgRef})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	run, err = p.Advance(run.Ref(), StepCheck{OverallStatus: "pass", Items: map[string]CheckItem{"tests_green": {Status: "pass", SummaryOrReason: "ok"}}})
	if err != nil {
		t.Fatalf("advance implement: %v", err)
	}
	run, err = p.Advance(run.Ref(), StepCheck{OverallStatus: "fail", Items: map[string]CheckItem{"vet": {Status: "fail", SummaryOrReason: "bad"}}})
	if err != nil {
		t.Fatalf("advance gate fail: %v", err)
	}

	if want := []string{"implement", "gate", "implement"}; !slices.Equal(started, want) {
		t.Fatalf("step_started fired for %v, want %v (enter + loop-back)", started, want)
	}
	step, _ := run.CurrentStep()
	reloaded, err := p.OpenRun(run.Ref())
	if err != nil {
		t.Fatalf("OpenRun: %v", err)
	}
	for _, s := range reloaded.Steps() {
		if s.Ref() == step.Ref() && s.PaneRef() != paneRef {
			t.Fatalf("AttachStep did not write pane: %v", s.PaneRef())
		}
	}
	if !slices.Contains(store.edges, [3]string{"pane", step.Ref().String(), paneRef.String()}) {
		t.Fatalf("AttachStep did not relate step to pane: %v", store.edges)
	}
}

func TestLiveRunsExcludesFinished(t *testing.T) {
	store := newMemStore()
	_, cfgRef := seedSamplePipelineRecords(store)
	p := New(store, store, store, nil)
	touched := []string{"shared.go"}

	start := func(title string) Run {
		run, err := p.StartRun(RunSpec{Title: title, ConfigRef: cfgRef, TouchedFiles: touched})
		if err != nil {
			t.Fatalf("StartRun %s: %v", title, err)
		}
		return run
	}
	live := start("live")
	paused := start("paused")
	cancelled := start("cancelled")
	store.seed(KindRun, "done", values.Map{"title": "done", "runStatus": RunStatusDone, "touchedFiles": touched})
	store.seed(KindRun, "failed", values.Map{"title": "failed", "runStatus": RunStatusFailed, "touchedFiles": touched})

	if _, err := p.Pause(paused.Ref()); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if _, err := p.Advance(paused.Ref(), StepCheck{OverallStatus: "pass"}); err == nil {
		t.Fatal("paused run must not advance")
	}
	gone, err := p.Cancel(cancelled.Ref())
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if step, _ := gone.CurrentStep(); !gone.IsCancelled() || step.Status() != StepStatusCancelled {
		t.Fatalf("cancel: run=%s step=%s", gone.Status(), step.Status())
	}

	runs, err := p.LiveRuns()
	if err != nil {
		t.Fatalf("LiveRuns: %v", err)
	}
	var got []values.Ref
	for _, r := range runs {
		got = append(got, r.Ref())
	}
	want := []values.Ref{live.Ref(), paused.Ref()}
	slices.SortFunc(got, func(a, b values.Ref) int { return compareRefStrings(a, b) })
	slices.SortFunc(want, func(a, b values.Ref) int { return compareRefStrings(a, b) })
	if !slices.Equal(got, want) {
		t.Fatalf("LiveRuns = %v, want %v", got, want)
	}

	synced, err := p.SyncTouchedFiles(live.Ref(), touched)
	if err != nil {
		t.Fatalf("SyncTouchedFiles: %v", err)
	}
	if !slices.Equal(synced.ConflictsWith(), []values.Ref{paused.Ref()}) {
		t.Fatalf("conflicts must only include live peers, got %v", synced.ConflictsWith())
	}

	resumed, err := p.Resume(paused.Ref())
	if err != nil || !resumed.IsRunning() {
		t.Fatalf("Resume: status=%s err=%v", resumed.Status(), err)
	}
}

func TestConfigDefaultRequireQA(t *testing.T) {
	store := newMemStore()
	pipeRef, _ := seedSamplePipelineRecords(store)
	store.Patch(pipeRef, values.Map{"defaultRequireQA": false})
	p := New(store, store, store, nil)

	cases := []struct {
		id     string
		fields values.Map
		want   bool
	}{
		{"seed-shape", values.Map{"defaultRequireQA": true}, true},
		{"default-wins", values.Map{"defaultRequireQA": false, "requireQA": true}, false},
		{"legacy-fallback", values.Map{"requireQA": true}, true},
	}
	for _, tc := range cases {
		fields := values.Map{"title": tc.id, "pipeline": pipeRef}
		for k, v := range tc.fields {
			fields[k] = v
		}
		cfg := store.seed(KindConfig, tc.id, fields)
		run, err := p.StartRun(RunSpec{Title: tc.id, ConfigRef: cfg.Ref()})
		if err != nil {
			t.Fatalf("%s: StartRun: %v", tc.id, err)
		}
		if run.RequireQA() != tc.want {
			t.Errorf("%s: requireQA = %v, want %v", tc.id, run.RequireQA(), tc.want)
		}
	}
}

func compareRefStrings(a, b values.Ref) int {
	switch {
	case a.String() < b.String():
		return -1
	case a.String() > b.String():
		return 1
	}
	return 0
}
