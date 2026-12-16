package subsystems

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/values"
)

// dispatchFakePanes records spawns and mail notices without a live daemon.
type dispatchFakePanes struct {
	spawned  []PaneSpawnRequest
	notified []MailNoticeData
}

func (f *dispatchFakePanes) SpawnPane(_ context.Context, req PaneSpawnRequest) (PaneSpawnOutcome, error) {
	f.spawned = append(f.spawned, req)
	return PaneSpawnOutcome{Command: req.Harness, Prompt: req.Prompt, OnDoneRegistered: !req.OnDone.Empty()}, nil
}

func (f *dispatchFakePanes) SnapshotPane(context.Context, string, int) (PaneSnapshotData, error) {
	return PaneSnapshotData{Found: true}, nil
}

func (f *dispatchFakePanes) SendPane(_ context.Context, _ string, text string, _ bool) (int, error) {
	return len(text), nil
}

func (f *dispatchFakePanes) PaneStatus(context.Context, string) (PaneLiveInfo, error) {
	return PaneLiveInfo{Live: true}, nil
}

func (f *dispatchFakePanes) ClosePane(context.Context, string) error { return nil }

func (f *dispatchFakePanes) NotifyMail(_ context.Context, notice MailNoticeData) error {
	f.notified = append(f.notified, notice)
	return nil
}

func newDispatchTestPrototype(t *testing.T, ctrl PaneControl) (*Prototype, map[string]func(values.RunState, values.Args) values.RunState) {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "pipeline_dispatch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	var opts []PrototypeOption
	if ctrl != nil {
		opts = append(opts, WithPaneControl(ctrl))
	}
	proto := NewPrototype(store, nil, opts...)
	return proto, proto.globalSteps()
}

func dispatchCreate(t *testing.T, proto *Prototype, kind string, fields values.Map) values.Ref {
	t.Helper()
	rec, err := proto.records.Creator().Create(kind, fields)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Ref()
}

func agentStage(slug string, schema ...string) pipeline.StageSpec {
	return pipeline.StageSpec{Slug: slug, Title: slug, Executor: pipeline.ExecutorAgent, CheckSchema: schema}
}

func openDispatchRun(t *testing.T, proto *Prototype, ref values.Ref) pipeline.Run {
	t.Helper()
	run, err := proto.pipeline.OpenRun(ref)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func currentDispatchStep(t *testing.T, run pipeline.Run) pipeline.Step {
	t.Helper()
	step, ok := run.CurrentStep()
	if !ok {
		t.Fatalf("run %s has no current step", run.Ref())
	}
	return step
}

func TestStartDispatchesAgentStage(t *testing.T) {
	fake := &dispatchFakePanes{}
	proto, steps := newDispatchTestPrototype(t, fake)
	task := dispatchCreate(t, proto, data.KindTask, values.Map{"title": "Build feature"})
	root := dispatchCreate(t, proto, data.KindLane, values.Map{"title": "Root", "laneStatus": "running"})

	started, err := proto.pipeline.StartRun(pipeline.RunSpec{
		Title:    "Feature run",
		TaskRefs: []values.Ref{task},
		LaneRef:  root,
		Stages:   []pipeline.StageSpec{agentStage("impl", "tests"), agentStage("review")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.spawned) != 1 {
		t.Fatalf("spawned %d panes, want 1", len(fake.spawned))
	}
	req := fake.spawned[0]
	if !strings.Contains(req.Prompt, pipeline.SubmitCheckVerb) || req.TaskID != task.ID {
		t.Fatalf("spawn request missing submit_check or task: task=%q", req.TaskID)
	}
	if req.OnDone == nil || !slices.Contains(req.OnDone.Command, pipelineReconcileVerb) {
		t.Fatalf("onDone = %+v, want %s command", req.OnDone, pipelineReconcileVerb)
	}

	step := currentDispatchStep(t, openDispatchRun(t, proto, started.Ref()))
	pane, lane := step.PaneRef(), step.LaneRef()
	if pane.Kind != data.KindPane || pane.ID != req.PaneID || lane.Kind != data.KindLane {
		t.Fatalf("step pane=%v lane=%v, want spawned pane %s and a stage lane", pane, lane, req.PaneID)
	}
	laneRec, err := proto.reader.Load(lane)
	if err != nil {
		t.Fatal(err)
	}
	if parent, _ := laneRec.Field("parentLane").AsRef(); parent != root {
		t.Fatalf("stage lane parent = %v, want root %v", parent, root)
	}
	if got, _ := laneRec.Field("task").AsRef(); got != task {
		t.Fatalf("stage lane task = %v, want %v", got, task)
	}
	claims, err := proto.records.RelatedEdges(pane, data.RelClaim, data.DirectionIncoming)
	if err != nil {
		t.Fatal(err)
	}
	if rels, _ := claims["relations"].([]data.Relation); len(rels) != 1 || rels[0].From.ID != lane.ID {
		t.Fatalf("pane claims = %+v, want stage lane %s", rels, lane.ID)
	}

	runPipelineStep(t, steps, "pipeline.submit_check", values.Args{
		"run":       started.Ref(),
		"checkJSON": makePassingCheckJSON(t, []string{"tests"}),
	})
	if len(fake.spawned) != 2 {
		t.Fatalf("after submit_check spawned %d panes, want 2", len(fake.spawned))
	}
	next := currentDispatchStep(t, openDispatchRun(t, proto, started.Ref()))
	if next.StageSlug() != "review" || next.PaneRef().ID != fake.spawned[1].PaneID {
		t.Fatalf("next step = %s pane %v, want review on the second pane", next.StageSlug(), next.PaneRef())
	}
	if done, _ := proto.reader.Load(lane); done.Field("laneStatus").DisplayText() != "done" {
		t.Fatalf("first stage lane status = %q, want done", done.Field("laneStatus").DisplayText())
	}
}

func TestStartWithoutDaemonAwaitsDispatch(t *testing.T) {
	proto, _ := newDispatchTestPrototype(t, nil)
	started, err := proto.pipeline.StartRun(pipeline.RunSpec{
		Title:  "Headless run",
		Stages: []pipeline.StageSpec{agentStage("impl")},
	})
	if err != nil {
		t.Fatalf("start must not fail without a daemon: %v", err)
	}
	step := currentDispatchStep(t, openDispatchRun(t, proto, started.Ref()))
	if step.Summary() != pipelineAwaitingDispatch || !step.PaneRef().IsZero() {
		t.Fatalf("step summary=%q pane=%v, want %q and no pane", step.Summary(), step.PaneRef(), pipelineAwaitingDispatch)
	}
}

func TestActionStageAutoAdvances(t *testing.T) {
	fake := &dispatchFakePanes{}
	proto, _ := newDispatchTestPrototype(t, fake)
	started, err := proto.pipeline.StartRun(pipeline.RunSpec{
		Title: "Gated run",
		Stages: []pipeline.StageSpec{
			{Slug: "gate", Title: "Gate", Executor: pipeline.ExecutorAction, Action: "conflicts", CheckSchema: []string{"conflicts"}},
			agentStage("impl"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	run := openDispatchRun(t, proto, started.Ref())
	if run.CurrentStageIndex() != 1 {
		t.Fatalf("current stage index = %d, want 1 after the action stage", run.CurrentStageIndex())
	}
	gate := run.Steps()[0]
	if gate.StageSlug() != "gate" || !gate.IsPassed() {
		t.Fatalf("gate step = %s %s, want passed", gate.StageSlug(), gate.Status())
	}
	if len(fake.spawned) != 1 {
		t.Fatalf("spawned %d panes, want the impl agent", len(fake.spawned))
	}
}

func TestReconcileWithoutCheck(t *testing.T) {
	fake := &dispatchFakePanes{}
	proto, steps := newDispatchTestPrototype(t, fake)
	started, err := proto.pipeline.StartRun(pipeline.RunSpec{
		Title:  "Reconciled run",
		Stages: []pipeline.StageSpec{agentStage("impl")},
	})
	if err != nil {
		t.Fatal(err)
	}
	kickoff := values.Ref{Kind: data.KindPane, ID: "kick"}
	if _, err := proto.records.Writer().Patch(started.Ref(), values.Map{"kickoffPane": kickoff}); err != nil {
		t.Fatal(err)
	}
	step := currentDispatchStep(t, openDispatchRun(t, proto, started.Ref()))

	out := runPipelineStep(t, steps, pipelineReconcileVerb, values.Args{"step": step.Ref().String()})
	if out["needsCheck"] != true || out["mailed"] != true {
		t.Fatalf("reconcile = %+v, want needsCheck and mailed", out)
	}
	marked := currentDispatchStep(t, openDispatchRun(t, proto, started.Ref()))
	if !strings.HasPrefix(marked.Summary(), pipelineNeedsCheck) || marked.CheckOverall() != pipelineNeedsCheck {
		t.Fatalf("step summary=%q overall=%q, want %s", marked.Summary(), marked.CheckOverall(), pipelineNeedsCheck)
	}
	inbox, err := proto.messaging.Inbox(kickoff.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if inbox.Len() != 1 || len(fake.notified) != 1 {
		t.Fatalf("kickoff inbox=%d notified=%d, want 1 each", inbox.Len(), len(fake.notified))
	}

	runPipelineStep(t, steps, "pipeline.submit_check", values.Args{"run": started.Ref(), "checkJSON": makePassingCheckJSON(t, nil)})
	again := runPipelineStep(t, steps, pipelineReconcileVerb, values.Args{"step": step.Ref().String()})
	if again["reconciled"] != false {
		t.Fatalf("reconcile after submit_check = %+v, want no-op", again)
	}
}
