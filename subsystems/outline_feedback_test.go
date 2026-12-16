package subsystems

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestOutlineFeedbackQueue(t *testing.T) {
	p, steps := newDispatchTestPrototype(t, nil)
	queued := dispatchCreate(t, p, data.KindTask, values.Map{"title": "New task"})
	working := dispatchCreate(t, p, data.KindTask, values.Map{"title": "Active task", "agentStatus": data.AgentStatusWorking})
	runPipelineStep(t, steps, "queue.enqueue", values.Args{"items": []values.Ref{queued, working}})

	for task, want := range map[values.Ref]string{queued: data.AgentStatusQueued, working: data.AgentStatusWorking} {
		assertOutlineAgentState(t, p, task, want, values.Ref{})
		rec, err := p.reader.Load(task)
		if err != nil || rec.Raw()["forAgent"] != true {
			t.Fatalf("%s forAgent = %v, err = %v", task, rec.Raw()["forAgent"], err)
		}
	}
}

func TestOutlineFeedbackPipelineLifecycle(t *testing.T) {
	p, steps := newDispatchTestPrototype(t, &dispatchFakePanes{})
	task := dispatchCreate(t, p, data.KindTask, values.Map{"title": "Feature"})
	other := dispatchCreate(t, p, data.KindTask, values.Map{"title": "Companion task"})
	tasks := []values.Ref{task, other}
	runPipelineStep(t, steps, "queue.enqueue", values.Args{"items": tasks})
	assertOutlineAgentState(t, p, task, data.AgentStatusQueued, values.Ref{})

	requireQA := true
	run, err := p.pipeline.StartRun(pipeline.RunSpec{
		Title: "Feature pipeline", TaskRefs: tasks, RequireQA: &requireQA,
		Stages: []pipeline.StageSpec{
			{Slug: "impl", Title: "Implement", Executor: pipeline.ExecutorAgent},
			{Slug: "qa", Title: "Human QA", Executor: pipeline.ExecutorHumanQA},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	pane := currentDispatchStep(t, openDispatchRun(t, p, run.Ref())).PaneRef()
	if pane.IsZero() {
		t.Fatal("agent stage did not spawn a pane")
	}
	startBody := fmt.Sprintf("Started stage Implement (pane %.6s)", pane.ID)
	for _, ref := range tasks {
		assertOutlineAgentState(t, p, ref, data.AgentStatusWorking, pane)
		assertOutlineNotes(t, p, ref, map[string]values.Ref{startBody: pane})
	}

	pass := pipeline.StepCheck{OverallStatus: "pass"}
	if _, err := p.pipeline.Advance(run.Ref(), pass); err != nil {
		t.Fatal(err)
	}
	bodies := map[string]values.Ref{startBody: pane, "Stage Implement passed": {}, "Stage Human QA awaiting QA review": {}}
	for _, ref := range tasks {
		assertOutlineAgentState(t, p, ref, data.AgentStatusNeedsYou, pane)
		assertOutlineNotes(t, p, ref, bodies)
	}

	if _, err := p.pipeline.Advance(run.Ref(), pass); err != nil {
		t.Fatal(err)
	}
	bodies["Stage Human QA passed"] = values.Ref{}
	bodies["Pipeline finished: Feature pipeline (2 steps)"] = values.Ref{}
	for _, ref := range tasks {
		assertOutlineAgentState(t, p, ref, data.AgentStatusDone, pane)
		assertOutlineNotes(t, p, ref, bodies)
	}
}

func TestOutlineFeedbackPipelineInterrupted(t *testing.T) {
	for _, outcome := range []string{"failed", "paused", "resumed", "cancelled", "reconciled", "notes disabled"} {
		t.Run(outcome, func(t *testing.T) {
			p, steps := newDispatchTestPrototype(t, &dispatchFakePanes{})
			setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: taskAutoAgentNotesSetting})
			if err != nil {
				t.Fatalf("default setting %s missing from settings.json: %v", taskAutoAgentNotesSetting, err)
			}
			if on, ok := setting.Field("value").AsBool(); !ok || !on {
				t.Fatalf("default %s = (%v, %v), want (true, true)", taskAutoAgentNotesSetting, on, ok)
			}
			if outcome == "notes disabled" {
				uxGateSetSetting(t, p, taskAutoAgentNotesSetting, false)
			}

			task := dispatchCreate(t, p, data.KindTask, values.Map{"title": "Feature"})
			run, err := p.pipeline.StartRun(pipeline.RunSpec{
				Title: "Feature pipeline", TaskRefs: []values.Ref{task}, Stages: []pipeline.StageSpec{{Slug: "impl", Title: "Implement", Executor: pipeline.ExecutorAgent}},
			})
			if err != nil {
				t.Fatal(err)
			}
			step := currentDispatchStep(t, openDispatchRun(t, p, run.Ref()))
			pane := step.PaneRef()
			assertOutlineAgentState(t, p, task, data.AgentStatusWorking, pane)
			bodies := map[string]values.Ref{
				fmt.Sprintf("Started stage Implement (pane %.6s)", pane.ID): pane,
			}
			status := data.AgentStatusNeedsYou
			switch outcome {
			case "failed":
				if _, err := p.pipeline.Advance(run.Ref(), pipeline.StepCheck{OverallStatus: "fail"}); err != nil {
					t.Fatal(err)
				}
				bodies["Stage Implement failed"] = values.Ref{}
				bodies["Pipeline failed: Feature pipeline (1 steps)"] = values.Ref{}
			case "paused":
				runPipelineStep(t, steps, "pipeline.run.pause", values.Args{"run": run.Ref()})
				bodies["Pipeline paused: Feature pipeline (1 steps)"] = values.Ref{}
			case "resumed":
				runPipelineStep(t, steps, "pipeline.run.pause", values.Args{"run": run.Ref()})
				runPipelineStep(t, steps, "pipeline.run.resume", values.Args{"run": run.Ref()})
				bodies["Pipeline paused: Feature pipeline (1 steps)"] = values.Ref{}
				bodies["Pipeline resumed: Feature pipeline"] = values.Ref{}
				status = data.AgentStatusWorking
			case "cancelled":
				runPipelineStep(t, steps, "pipeline.run.cancel", values.Args{"run": run.Ref()})
				bodies["Pipeline cancelled: Feature pipeline (1 steps)"] = values.Ref{}
				status = data.AgentStatusNone
			case "reconciled":
				runPipelineStep(t, steps, pipelineReconcileVerb, values.Args{"step": step.Ref().String()})
				bodies["Stage Implement needs check"] = values.Ref{}
			case "notes disabled":
				if _, err := p.pipeline.Advance(run.Ref(), pipeline.StepCheck{OverallStatus: "pass"}); err != nil {
					t.Fatal(err)
				}
				bodies = nil
				status = data.AgentStatusDone
			}
			assertOutlineAgentState(t, p, task, status, pane)
			assertOutlineNotes(t, p, task, bodies)
		})
	}
}

func TestOutlineFeedbackDispatchAndOpenThread(t *testing.T) {
	p, steps := newDispatchTestPrototype(t, &dispatchFakePanes{})
	task := dispatchCreate(t, p, data.KindTask, values.Map{"title": "Feature"})
	out := runPipelineStep(t, steps, "task.sendToAgent", values.Args{"task": task, "newPane": true})
	pane, _ := out["pane"].(values.Ref)
	if pane.IsZero() {
		t.Fatal("task dispatch did not return a pane")
	}
	assertOutlineNotes(t, p, task, map[string]values.Ref{"Dispatched to " + p.threadPaneTitle(pane): pane})

	ui := newTaskThreadUI(t, p, values.Route{View: "work"})
	ui.keys(t, "z", "t")
	ui.requireRoute(t, "classic_task_threads", task)
	notes, err := p.store.TaskNotes(task.ID)
	if err != nil || len(notes) != 1 {
		t.Fatalf("task notes = %v, err = %v", notes, err)
	}
	stamp := notes[0].Text("readAt")
	if _, err := time.Parse(time.RFC3339, stamp); err != nil || !strings.HasSuffix(stamp, "Z") {
		t.Fatalf("readAt = %q, want RFC3339 UTC", stamp)
	}

	// Opt-out: turning off tasks.autoAgentNotes keeps owner prompt notes while suppressing automatic agent pickup notes.
	uxGateSetSetting(t, p, taskAutoAgentNotesSetting, false)
	quiet := dispatchCreate(t, p, data.KindTask, values.Map{"title": "Quiet feature"})
	out = runPipelineStep(t, steps, "task.sendToAgent", values.Args{"task": quiet, "newPane": true, "prompt": "check logs"})
	quietPane, _ := out["pane"].(values.Ref)
	assertOutlineAgentState(t, p, quiet, data.AgentStatusWorking, quietPane)
	quietNotes, err := p.store.TaskNotes(quiet.ID)
	if err != nil || len(quietNotes) != 1 || quietNotes[0].Text("authorKind") != "owner" || quietNotes[0].Text("body") != "check logs" {
		t.Fatalf("opt-out dispatch notes = %+v, err = %v", quietNotes, err)
	}
}

func assertOutlineAgentState(t *testing.T, p *Prototype, task values.Ref, status string, pane values.Ref) {
	t.Helper()
	rec, err := p.reader.Load(task)
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.Field("agentStatus").DisplayText(); got != status {
		t.Fatalf("%s agentStatus = %q, want %q", task, got, status)
	}
	if got, _ := rec.Field("agentDispatchedPane").AsRef(); got != pane {
		t.Fatalf("%s agentDispatchedPane = %v, want %v", task, got, pane)
	}
}

func assertOutlineNotes(t *testing.T, p *Prototype, task values.Ref, bodies map[string]values.Ref) {
	t.Helper()
	notes, err := p.store.TaskNotes(task.ID)
	if err != nil || len(notes) != len(bodies) {
		t.Fatalf("%s notes = %v, want %v, err = %v", task, notes, bodies, err)
	}
	about, err := p.records.RelatedEdges(task, data.RelAbout, data.DirectionIncoming)
	if err != nil {
		t.Fatal(err)
	}
	edges, _ := about["relations"].([]data.Relation)
	linked := make(map[string]bool)
	for _, edge := range edges {
		linked[edge.From.ID] = true
	}
	seen := make(map[string]bool)
	for _, note := range notes {
		body := note.Text("body")
		pane, ok := bodies[body]
		notePane, _ := note.RefField("pane")
		if !ok || seen[body] || !linked[note.ID] || note.Text("authorKind") != "agent" || note.Text("readAt") != "" ||
			note.Text("title") != shortThreadSummary(body) || values.Ref(notePane) != pane {
			t.Fatalf("%s unexpected feedback note: %+v", task, note.Fields)
		}
		seen[body] = true
	}
}
