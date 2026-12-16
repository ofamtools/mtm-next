package subsystems

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/messaging"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

// Pipeline dispatch settings (data rows live in settings.json; defaults here match them).
const (
	pipelineDispatchAutoSetting    = "pipeline.dispatch.auto"
	pipelineDispatchActionsSetting = "pipeline.dispatch.actions"

	pipelineReconcileVerb    = "pipeline.step.reconcile"
	pipelineAwaitingDispatch = "awaiting dispatch (no live daemon)"
	pipelineNeedsCheck       = "needs_check"
)

// pipelineDispatcher turns pipeline lifecycle hooks into live work: stage lanes and agent
// panes for agent stages, built-in actions for action stages, and the QA checklist for QA.
type pipelineDispatcher struct {
	p *Prototype

	mu       sync.Mutex
	qaOpened map[values.Ref]bool
}

// registerPipelineDispatch wires the dispatcher hooks and built-in actions onto p.pipeline.
func (p *Prototype) registerPipelineDispatch() {
	if p.pipeline == nil {
		return
	}
	d := &pipelineDispatcher{p: p, qaOpened: map[values.Ref]bool{}}
	p.dispatcher = d
	p.pipeline.RegisterHook(pipeline.HookStepStarted, d.onStepStarted)
	p.pipeline.RegisterHook(pipeline.HookBeforeQA, d.onBeforeQA)
	p.pipeline.RegisterHook(pipeline.HookAfterStep, d.onAfterStep)
	p.pipeline.RegisterHook(pipeline.HookAfterRun, d.onAfterRun)
	p.pipeline.RegisterAction("pipeline.check", d.actionCheck)
	p.pipeline.RegisterAction("affected-tests", d.actionAffectedTests)
	p.pipeline.RegisterAction("conflicts", d.actionConflicts)
}

// registerPipelineDispatchSteps installs the dispatch and run-control verbs.
func (p *Prototype) registerPipelineDispatchSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["pipeline.step.dispatch"] = p.stepPipelineStepDispatch
	steps[pipelineReconcileVerb] = p.stepPipelineStepReconcile
	steps["pipeline.run.pause"] = p.stepPipelineRunPause
	steps["pipeline.run.resume"] = p.stepPipelineRunResume
	steps["pipeline.run.cancel"] = p.stepPipelineRunCancel
}

// --- hooks -------------------------------------------------------------------

func (d *pipelineDispatcher) recordTaskFeedback(run pipeline.Run, agentStatus string, paneRef values.Ref, noteBody string) {
	fields := values.Map{}
	if agentStatus != "" {
		fields["agentStatus"] = agentStatus
	}
	if !paneRef.IsZero() {
		fields["agentDispatchedPane"] = paneRef
		fields["agentDispatchedAt"] = time.Now().UTC().Format(data.TimeFormat)
	}
	for _, task := range run.TaskRefs() {
		if len(fields) > 0 {
			if _, err := d.p.records.Writer().Patch(task, fields); err != nil {
				log.Printf("pipeline %s task feedback for %s: %v", run.Ref(), task, err)
			}
		}
		d.p.appendAutoAgentNote(task, paneRef, noteBody, "")
	}
}

// onStepStarted dispatches the newly started step. Dispatch problems are recorded on the
// step summary, never returned: a run must always start and advance.
func (d *pipelineDispatcher) onStepStarted(ev pipeline.LifecycleEvent) error {
	if _, err := d.dispatch(ev.RunRef, ev.StepRef); err != nil {
		d.noteStep(ev.StepRef, "dispatch failed: "+err.Error())
		log.Printf("pipeline dispatch %s: %v", ev.StepRef, err)
	}
	return nil
}

// onBeforeQA opens the QA checklist for QA stages whose executor is not human_qa
// (human_qa stages are handled by onStepStarted).
func (d *pipelineDispatcher) onBeforeQA(ev pipeline.LifecycleEvent) error {
	if !d.p.settings.Bool(pipelineDispatchAutoSetting, true) {
		return nil
	}
	run, err := d.p.pipeline.OpenRun(ev.RunRef)
	if err != nil {
		return nil
	}
	if err := d.dispatchQA(run, ev.StepRef); err != nil {
		d.noteStep(ev.StepRef, "QA dispatch failed: "+err.Error())
	}
	return nil
}

// onAfterStep records the stage outcome and closes the lane of a passed step.
func (d *pipelineDispatcher) onAfterStep(ev pipeline.LifecycleEvent) error {
	if ev.Status != pipeline.StepStatusPassed && ev.Status != pipeline.StepStatusFailed {
		return nil
	}
	run, err := d.p.pipeline.OpenRun(ev.RunRef)
	if err != nil {
		return nil
	}
	step, _, _ := runStepStage(run, ev.StepRef)
	d.recordTaskFeedback(run, "", values.Ref{},
		fmt.Sprintf("Stage %s %s", cmp.Or(step.Title(), ev.StageSlug), ev.Status))
	if ev.Status == pipeline.StepStatusPassed {
		if lane := step.LaneRef(); !lane.IsZero() {
			d.setLaneStatus(lane, "done", "stage passed")
		}
	} else if run.IsFailed() {
		// The pipeline emits after_run only on success.
		d.recordRunFeedback(run)
	}
	return nil
}

func (d *pipelineDispatcher) recordRunFeedback(run pipeline.Run) {
	status := data.AgentStatusNeedsYou
	label := run.Status()
	switch {
	case run.IsDone():
		status = data.AgentStatusDone
		label = "finished"
	case run.IsFailed():
		label = "failed"
	case run.IsPaused():
		label = "paused"
	case run.IsCancelled():
		status = data.AgentStatusNone
		label = "cancelled"
	}
	d.recordTaskFeedback(run, status, values.Ref{},
		fmt.Sprintf("Pipeline %s: %s (%d steps)", label, run.Title(), len(run.Steps())))
}

// onAfterRun moves the run's lanes on and reports to the kickoff pane.
func (d *pipelineDispatcher) onAfterRun(ev pipeline.LifecycleEvent) error {
	run, err := d.p.pipeline.OpenRun(ev.RunRef)
	if err != nil {
		return nil
	}
	d.recordRunFeedback(run)
	for _, step := range run.Steps() {
		if lane := step.LaneRef(); !lane.IsZero() {
			d.setLaneStatus(lane, "done", "")
		}
	}
	summary := fmt.Sprintf("pipeline run %s finished: %d steps", run.Title(), len(run.Steps()))
	if root := run.LaneRef(); !root.IsZero() {
		d.setLaneStatus(root, "review", summary)
	}
	d.mailKickoff(run, "report", "Pipeline run done: "+run.Title(), runReportBody(run))
	return nil
}

// --- dispatch ----------------------------------------------------------------

// dispatch hands one step to its executor and reports what it did.
func (d *pipelineDispatcher) dispatch(runRef, stepRef values.Ref) (values.Map, error) {
	run, err := d.p.pipeline.OpenRun(runRef)
	if err != nil {
		return nil, err
	}
	if !run.IsLive() || run.IsPaused() {
		return values.Map{"dispatched": false, "reason": "run is " + run.Status()}, nil
	}
	step, stage, err := runStepStage(run, stepRef)
	if err != nil {
		return nil, err
	}
	if !step.IsRunning() {
		return values.Map{"dispatched": false, "reason": "step is " + step.Status()}, nil
	}
	plan := pipeline.BuildStepDispatchPlan(run, stage, step)
	switch {
	case stage.IsQA() || plan.Executor() == pipeline.ExecutorHumanQA:
		if !d.p.settings.Bool(pipelineDispatchAutoSetting, true) {
			return values.Map{"dispatched": false, "reason": pipelineDispatchAutoSetting + " is off"}, nil
		}
		if err := d.dispatchQA(run, step.Ref()); err != nil {
			return nil, err
		}
		return values.Map{"dispatched": true, "executor": plan.Executor(), "step": step.Ref()}, nil
	case plan.Executor() == pipeline.ExecutorAction || plan.Executor() == pipeline.ExecutorDeterministic:
		if !d.p.settings.Bool(pipelineDispatchActionsSetting, true) {
			return values.Map{"dispatched": false, "reason": pipelineDispatchActionsSetting + " is off"}, nil
		}
		return d.dispatchAction(run, stage, step)
	default:
		if !d.p.settings.Bool(pipelineDispatchAutoSetting, true) {
			return values.Map{"dispatched": false, "reason": pipelineDispatchAutoSetting + " is off"}, nil
		}
		return d.dispatchAgent(run, step, plan)
	}
}

// dispatchAgent creates the stage lane, spawns the agent pane through the shared spawn core,
// and attaches both to the step.
func (d *pipelineDispatcher) dispatchAgent(run pipeline.Run, step pipeline.Step, plan pipeline.StepDispatchPlan) (values.Map, error) {
	lane, err := d.stageLane(run, step, plan)
	if err != nil {
		return nil, err
	}
	out := values.Map{"dispatched": false, "executor": plan.Executor(), "step": step.Ref(), "lane": lane}
	if d.p.paneCtrl == nil {
		if _, err := d.p.pipeline.AttachStep(step.Ref(), values.Map{"lane": lane, "summary": pipelineAwaitingDispatch}); err != nil {
			return nil, err
		}
		out["reason"] = pipelineAwaitingDispatch
		return out, nil
	}

	args := values.Args{
		"title":  "agent: " + plan.LaneTitle(),
		"lane":   lane.ID,
		"prompt": plan.Prompt(),
		"onDone": map[string]any{"command": reconcileCommand(step.Ref())},
	}
	if cwd := plan.Cwd(); cwd != "" {
		args["cwd"] = cwd
	}
	if tasks := run.TaskRefs(); len(tasks) > 0 {
		args["task"] = tasks[0].ID
	}
	if project := run.ProjectRef(); !project.IsZero() {
		args["project"] = project.ID
	}
	if kickoff := runKickoffPane(run); !kickoff.IsZero() {
		args["parentPane"] = kickoff.ID
	}
	if model := plan.Model(); model != "" {
		args["model"] = model
	}
	if profile := plan.AgentProfile(); profile != "" {
		if ref, ok := d.agentProfileRef(profile); ok {
			args["agentProfile"] = ref
		} else {
			args["harness"] = profile
		}
	}
	if harness := plan.Harness(); harness != "" {
		args["harness"] = harness
	}
	spawned, err := d.p.spawnPane(values.RunState{}, args)
	if err != nil {
		if pane := spawnedPaneRef(spawned); !pane.IsZero() {
			_, _ = d.p.pipeline.AttachStep(step.Ref(), values.Map{"pane": pane, "lane": lane})
		}
		return nil, err
	}
	pane := spawnedPaneRef(spawned)
	if !pane.IsZero() {
		d.recordTaskFeedback(run, data.AgentStatusWorking, pane,
			fmt.Sprintf("Started stage %s (pane %.6s)", cmp.Or(step.Title(), step.StageSlug()), pane.ID))
	}
	if _, err := d.p.pipeline.AttachStep(step.Ref(), values.Map{"pane": pane, "lane": lane}); err != nil {
		return nil, err
	}
	out["dispatched"] = true
	out["pane"] = pane
	return out, nil
}

// stageLane creates the lane that tracks one step, under the run's root lane.
func (d *pipelineDispatcher) stageLane(run pipeline.Run, step pipeline.Step, plan pipeline.StepDispatchPlan) (values.Ref, error) {
	if existing := step.LaneRef(); !existing.IsZero() {
		return existing, nil
	}
	fields := values.Map{
		"title":      plan.LaneTitle(),
		"laneStatus": "running",
		"summary":    fmt.Sprintf("pipeline %s · step %s", run.Ref(), step.Ref()),
	}
	if root := run.LaneRef(); !root.IsZero() {
		fields["parentLane"] = root
	}
	if tasks := run.TaskRefs(); len(tasks) > 0 {
		fields["task"] = tasks[0]
	}
	if project := run.ProjectRef(); !project.IsZero() {
		fields["project"] = project
	}
	rec, err := d.p.records.Creator().Create(data.KindLane, fields)
	if err != nil {
		return values.Ref{}, err
	}
	return rec.Ref(), nil
}

// dispatchAction runs the stage's built-in action and submits its StepCheck.
func (d *pipelineDispatcher) dispatchAction(run pipeline.Run, stage pipeline.ResolvedStage, step pipeline.Step) (values.Map, error) {
	name := cmp.Or(strings.TrimSpace(stage.Action()), strings.TrimSpace(stage.Command()), stage.Slug())
	out := values.Map{"executor": stage.Executor(), "step": step.Ref(), "action": name}
	res, err := d.p.pipeline.ExecuteAction(name, run, stage, values.Args{})
	if err != nil {
		d.noteStep(step.Ref(), fmt.Sprintf("awaiting manual check (action %q: %v)", name, err))
		out["dispatched"] = false
		out["reason"] = err.Error()
		return out, nil
	}
	check := actionStepCheck(stage.CheckSchema(), res)
	advanced, err := d.p.pipeline.Advance(run.Ref(), check)
	if err != nil {
		return nil, err
	}
	out["dispatched"] = true
	out["ok"] = res.OK
	out["summary"] = res.Summary
	out["runStatus"] = advanced.Status()
	return out, nil
}

// dispatchQA opens the QA checklist once per step without navigating and tells the kickoff pane.
// A run that loops back into QA reuses its checklist, so items already passed stay checked.
func (d *pipelineDispatcher) dispatchQA(run pipeline.Run, stepRef values.Ref) error {
	d.mu.Lock()
	if d.qaOpened[stepRef] {
		d.mu.Unlock()
		return nil
	}
	d.qaOpened[stepRef] = true
	d.mu.Unlock()

	step, _, _ := runStepStage(run, stepRef)
	d.recordTaskFeedback(run, data.AgentStatusNeedsYou, values.Ref{},
		fmt.Sprintf("Stage %s awaiting QA review", cmp.Or(step.Title(), step.StageSlug())))
	rs := d.p.stepPipelineQAOpen(values.RunState{}, values.Args{"run": run.Ref(), "noNavigate": true})
	if rs.Err() != nil {
		return rs.Err()
	}
	d.mailKickoff(run, "request", "Pipeline QA ready: "+run.Title(),
		fmt.Sprintf("Run `%s` is waiting on QA. Work through its checklist, then call `pipeline.qa.complete`.", run.Ref()))
	return nil
}

// --- actions -----------------------------------------------------------------

func (d *pipelineDispatcher) actionCheck(run pipeline.Run, _ pipeline.ResolvedStage, args values.Args) (pipeline.ActionResult, error) {
	callArgs := values.Args{"run": run.Ref()}
	if base, ok := args["baseBranch"]; ok {
		callArgs["baseBranch"] = base
	}
	rs := d.p.stepPipelineCheck(values.RunState{}, callArgs)
	if rs.Err() != nil {
		return pipeline.ActionResult{}, rs.Err()
	}
	raw, _ := rs.Value("$prev")
	res, _ := raw.(values.Map)
	passed, _ := res["passed"].(bool)
	summary, _ := res["summary"].(string)
	return pipeline.ActionResult{OK: passed, Summary: summary, Data: res}, nil
}

func (d *pipelineDispatcher) actionConflicts(run pipeline.Run, _ pipeline.ResolvedStage, _ values.Args) (pipeline.ActionResult, error) {
	runs, err := d.p.pipeline.LiveRuns()
	if err != nil {
		return pipeline.ActionResult{}, err
	}
	report := pipeline.CheckConflicts(runs)
	peers := report.FileConflictPeers(run.Ref())
	if len(peers) == 0 {
		return pipeline.ActionResult{OK: true, Summary: fmt.Sprintf("no file conflicts across %d live runs", len(runs))}, nil
	}
	return pipeline.ActionResult{
		OK:      false,
		Summary: fmt.Sprintf("file conflicts with %d live run(s): %s", len(peers), joinRefs(peers)),
		Data:    values.Map{"conflicts": formatConflicts(report.ConflictsFor(run.Ref()))},
	}, nil
}

func (d *pipelineDispatcher) actionAffectedTests(run pipeline.Run, _ pipeline.ResolvedStage, _ values.Args) (pipeline.ActionResult, error) {
	dir := cmp.Or(strings.TrimSpace(run.WorktreePath()), strings.TrimSpace(run.RepoPath()))
	if dir == "" || d.p.shell == nil {
		return pipeline.ActionResult{OK: true, Summary: "no repository path on the run; nothing to test"}, nil
	}
	changed := d.p.detectRunTouchedFiles(run, run.BaseBranch())
	pkgs, err := d.listPackages(dir)
	if err != nil {
		return pipeline.ActionResult{}, err
	}
	plan := pipeline.SelectAffected(pkgs, changed, pipeline.ContractLock{ContractSHA: run.ContractSHA(), LockedFiles: run.LockedFiles()})
	if plan.IsEmpty() {
		return pipeline.ActionResult{OK: true, Summary: "no affected packages"}, nil
	}
	var failed []string
	for _, pkg := range plan.SelectedPackages {
		argv := []string{"go", "test", pkg}
		if expr := plan.TargetedRun[pkg]; expr != "" {
			argv = append(argv, "-run", expr)
		}
		res := d.p.shell.Run(context.Background(), shellio.Request{Argv: argv, Dir: dir, Timeout: 10 * time.Minute})
		if !res.OK() {
			failed = append(failed, pkg)
		}
	}
	data := values.Map{"selectedPackages": plan.SelectedPackages, "failedPackages": failed}
	if len(failed) > 0 {
		return pipeline.ActionResult{OK: false, Summary: "failing packages: " + strings.Join(failed, ", "), Data: data}, nil
	}
	return pipeline.ActionResult{OK: true, Summary: fmt.Sprintf("%d affected package(s) pass", len(plan.SelectedPackages)), Data: data}, nil
}

// listPackages reads `go list -json ./...` into PackageInfo values with repo-relative dirs.
func (d *pipelineDispatcher) listPackages(dir string) ([]pipeline.PackageInfo, error) {
	res := d.p.shell.Run(context.Background(), shellio.Request{Argv: []string{"go", "list", "-json", "./..."}, Dir: dir, Timeout: 2 * time.Minute})
	if !res.OK() {
		return nil, fmt.Errorf("go list: %s", strings.TrimSpace(res.Stderr))
	}
	type goPackage struct {
		ImportPath      string
		Dir             string
		Module          *struct{ Path string }
		Imports         []string
		TestImports     []string
		XTestImports    []string
		EmbedFiles      []string
		TestEmbedFiles  []string
		XTestEmbedFiles []string
	}
	dec := json.NewDecoder(strings.NewReader(res.Stdout))
	var out []pipeline.PackageInfo
	for dec.More() {
		var gp goPackage
		if err := dec.Decode(&gp); err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(dir, gp.Dir)
		if err != nil {
			rel = gp.Dir
		}
		info := pipeline.PackageInfo{
			ImportPath: gp.ImportPath, Dir: filepath.ToSlash(rel),
			Imports: gp.Imports, TestImports: gp.TestImports, XTestImports: gp.XTestImports,
			EmbedFiles: gp.EmbedFiles, TestEmbedFiles: gp.TestEmbedFiles, XTestEmbedFiles: gp.XTestEmbedFiles,
		}
		if gp.Module != nil {
			info.ModulePath = gp.Module.Path
		}
		out = append(out, info)
	}
	return out, nil
}

// --- verbs -------------------------------------------------------------------

func (p *Prototype) stepPipelineStepDispatch(rs values.RunState, args values.Args) values.RunState {
	runRef, stepRef, err := p.resolvePipelineStep(rs, args)
	if err != nil {
		return rs.Fail(fmt.Errorf("pipeline.step.dispatch: %w", err))
	}
	if p.dispatcher == nil {
		return rs.Fail(errors.New("pipeline.step.dispatch: dispatcher not registered"))
	}
	p.dispatcher.forgetQA(stepRef)
	out, err := p.dispatcher.dispatch(runRef, stepRef)
	if err != nil {
		return rs.Fail(err)
	}
	out["run"] = runRef
	return rs.WithValue(args.String("as", ""), out)
}

// stepPipelineStepReconcile runs when an agent pane finishes: a step the agent already
// checked is left alone; a running step is marked needs_check and the kickoff pane is mailed.
func (p *Prototype) stepPipelineStepReconcile(rs values.RunState, args values.Args) values.RunState {
	runRef, stepRef, err := p.resolvePipelineStep(rs, args)
	if err != nil {
		return rs.Fail(fmt.Errorf("%s: %w", pipelineReconcileVerb, err))
	}
	run, err := p.pipeline.OpenRun(runRef)
	if err != nil {
		return rs.Fail(err)
	}
	step, _, err := runStepStage(run, stepRef)
	if err != nil {
		return rs.Fail(err)
	}
	out := values.Map{"run": runRef, "step": stepRef, "stepStatus": step.Status()}
	if !step.IsRunning() {
		out["reconciled"] = false
		out["reason"] = "step already " + step.Status()
		return rs.WithValue(args.String("as", ""), out)
	}
	summary := pipelineNeedsCheck + ": agent finished without calling " + pipeline.SubmitCheckVerb
	if _, err := p.pipeline.AttachStep(stepRef, values.Map{"summary": summary, "checkOverall": pipelineNeedsCheck}); err != nil {
		return rs.Fail(err)
	}
	if lane := step.LaneRef(); !lane.IsZero() {
		p.dispatcher.setLaneStatus(lane, "review", summary)
	}
	if p.dispatcher != nil {
		p.dispatcher.recordTaskFeedback(run, data.AgentStatusNeedsYou, values.Ref{},
			fmt.Sprintf("Stage %s needs check", cmp.Or(step.Title(), step.StageSlug())))
	}
	mailed := p.dispatcher.mailKickoff(run, "blocked", "Pipeline step needs a check: "+run.Title(),
		fmt.Sprintf("The agent on step `%s` (run `%s`) finished without submitting a StepCheck. Review its pane and call `%s`.",
			stepRef, runRef, pipeline.SubmitCheckVerb))
	out["reconciled"] = true
	out["needsCheck"] = true
	out["mailed"] = mailed
	return rs.WithValue(args.String("as", ""), out)
}

func (p *Prototype) stepPipelineRunPause(rs values.RunState, args values.Args) values.RunState {
	return p.pipelineRunControl(rs, args, "pause", p.pipeline.Pause)
}

func (p *Prototype) stepPipelineRunResume(rs values.RunState, args values.Args) values.RunState {
	next := p.pipelineRunControl(rs, args, "resume", p.pipeline.Resume)
	if next.Err() != nil || p.dispatcher == nil {
		return next
	}
	// A step left awaiting dispatch (no pane yet) is dispatched on resume;
	// an already-dispatched step restores its working/QA feedback on tasks.
	if runRef, ok := p.resolvePipelineRunRef(rs, args); ok {
		if run, err := p.pipeline.OpenRun(runRef); err == nil {
			if step, ok := run.CurrentStep(); ok && step.IsRunning() {
				if step.PaneRef().IsZero() {
					_, _ = p.dispatcher.dispatch(runRef, step.Ref())
				} else {
					status := data.AgentStatusWorking
					if run.IsAwaitingQA() {
						status = data.AgentStatusNeedsYou
					}
					p.dispatcher.recordTaskFeedback(run, status, values.Ref{},
						fmt.Sprintf("Pipeline resumed: %s", run.Title()))
				}
			}
		}
	}
	return next
}

func (p *Prototype) stepPipelineRunCancel(rs values.RunState, args values.Args) values.RunState {
	runRef, ok := p.resolvePipelineRunRef(rs, args)
	if ok {
		if run, err := p.pipeline.OpenRun(runRef); err == nil && p.dispatcher != nil {
			for _, step := range run.Steps() {
				if lane := step.LaneRef(); step.IsRunning() && !lane.IsZero() {
					p.dispatcher.setLaneStatus(lane, "cancelled", "pipeline run cancelled")
				}
			}
		}
	}
	return p.pipelineRunControl(rs, args, "cancel", p.pipeline.Cancel)
}

func (p *Prototype) pipelineRunControl(rs values.RunState, args values.Args, verb string, apply func(values.Ref) (pipeline.Run, error)) values.RunState {
	runRef, ok := p.resolvePipelineRunRef(rs, args)
	if !ok || runRef.IsZero() {
		return rs.Fail(fmt.Errorf("pipeline.run.%s: run ref is required", verb))
	}
	run, err := apply(runRef)
	if err != nil {
		return rs.Fail(err)
	}
	if (run.IsPaused() || run.IsCancelled()) && p.dispatcher != nil {
		p.dispatcher.recordRunFeedback(run)
	}
	return p.pipelineNotify(rs.WithValue(args.String("as", ""), runSummaryMap(run)), "info",
		fmt.Sprintf("Pipeline run %s: %s", run.Title(), run.Status()))
}

// resolvePipelineStep finds (run, step) from a step arg, or the run's current step.
func (p *Prototype) resolvePipelineStep(rs values.RunState, args values.Args) (values.Ref, values.Ref, error) {
	stepRef, _ := args.Ref("step")
	if stepRef.IsZero() {
		if raw := strings.TrimSpace(args.String("step", "")); raw != "" {
			if parsed, ok := values.ParseRef(raw); ok {
				stepRef = parsed
			} else {
				stepRef = values.Ref{Kind: pipeline.KindStep, ID: raw}
			}
		}
	}
	if !stepRef.IsZero() {
		runRef, ok := p.coercePipelineRunRef(stepRef)
		if !ok {
			return values.Ref{}, values.Ref{}, fmt.Errorf("step %s has no run", stepRef)
		}
		return runRef, stepRef, nil
	}
	runRef, ok := p.resolvePipelineRunRef(rs, args)
	if !ok || runRef.IsZero() {
		return values.Ref{}, values.Ref{}, errors.New("run or step ref is required")
	}
	run, err := p.pipeline.OpenRun(runRef)
	if err != nil {
		return values.Ref{}, values.Ref{}, err
	}
	step, ok := run.CurrentStep()
	if !ok {
		return values.Ref{}, values.Ref{}, fmt.Errorf("run %s has no current step", runRef)
	}
	return runRef, step.Ref(), nil
}

// --- helpers -----------------------------------------------------------------

func (d *pipelineDispatcher) forgetQA(stepRef values.Ref) {
	d.mu.Lock()
	delete(d.qaOpened, stepRef)
	d.mu.Unlock()
}

func (d *pipelineDispatcher) noteStep(stepRef values.Ref, summary string) {
	if stepRef.IsZero() {
		return
	}
	_, _ = d.p.pipeline.AttachStep(stepRef, values.Map{"summary": summary})
}

func (d *pipelineDispatcher) setLaneStatus(lane values.Ref, status, summary string) {
	fields := values.Map{"laneStatus": status}
	if summary != "" {
		fields["summary"] = summary
	}
	if _, err := d.p.records.Writer().Patch(lane, fields); err != nil {
		log.Printf("pipeline lane %s -> %s: %v", lane, status, err)
	}
}

// mailKickoff sends a mailbox message to the run's kickoff pane; it reports whether one was sent.
func (d *pipelineDispatcher) mailKickoff(run pipeline.Run, kind, subject, body string) bool {
	kickoff := runKickoffPane(run)
	if kickoff.IsZero() || d.p.messaging == nil {
		return false
	}
	rec, err := d.p.messaging.SendSpec(messaging.MessageSpec{
		ToPane:  kickoff.ID,
		Kind:    kind,
		Subject: subject,
		Body:    body,
		Thread:  run.Ref().String(),
		Lane:    run.LaneRef(),
	})
	if err != nil {
		log.Printf("pipeline mail %s: %v", run.Ref(), err)
		return false
	}
	d.p.notifyMail(rec)
	return true
}

func (d *pipelineDispatcher) agentProfileRef(profile string) (values.Ref, bool) {
	ref, ok := values.ParseRef(profile)
	if !ok {
		ref = values.Ref{Kind: data.KindAgentProfile, ID: profile}
	}
	if ref.Kind != data.KindAgentProfile {
		return values.Ref{}, false
	}
	if _, err := d.p.reader.Load(ref); err != nil {
		return values.Ref{}, false
	}
	return ref, true
}

// runStepStage finds stepRef on run and the resolved stage it executes.
func runStepStage(run pipeline.Run, stepRef values.Ref) (pipeline.Step, pipeline.ResolvedStage, error) {
	for _, step := range run.Steps() {
		if step.Ref() != stepRef {
			continue
		}
		for _, stage := range run.Stages() {
			if stage.Slug() == step.StageSlug() {
				return step, stage, nil
			}
		}
		return step, pipeline.ResolvedStage{}, fmt.Errorf("step %s: stage %q not on run", stepRef, step.StageSlug())
	}
	return pipeline.Step{}, pipeline.ResolvedStage{}, fmt.Errorf("step %s is not on run %s", stepRef, run.Ref())
}

func runKickoffPane(run pipeline.Run) values.Ref {
	field := run.Record().Field("kickoffPane")
	if ref, ok := field.AsRef(); ok && !ref.IsZero() {
		return ref
	}
	if id := strings.TrimPrefix(strings.TrimSpace(field.DisplayText()), data.KindPane+":"); id != "" {
		return values.Ref{Kind: data.KindPane, ID: id}
	}
	return values.Ref{}
}

func spawnedPaneRef(out values.Map) values.Ref {
	rec, _ := out["pane"].(values.Map)
	ref, _ := rec["ref"].(values.Ref)
	return ref
}

// reconcileCommand is the onDone argv that reconciles stepRef when its agent pane finishes.
func reconcileCommand(stepRef values.Ref) []string {
	payload, _ := json.Marshal(map[string]string{"step": stepRef.String()})
	return []string{"mtm", "mcp", "call", pipelineReconcileVerb, string(payload)}
}

// actionStepCheck turns an action result into the StepCheck the stage's schema requires.
func actionStepCheck(schema []string, res pipeline.ActionResult) pipeline.StepCheck {
	status := "pass"
	if !res.OK {
		status = "fail"
	}
	summary := cmp.Or(strings.TrimSpace(res.Summary), res.Action+": "+status)
	items := make(map[string]pipeline.CheckItem, len(schema))
	for _, name := range schema {
		items[name] = pipeline.CheckItem{Status: status, SummaryOrReason: summary}
	}
	return pipeline.StepCheck{Items: items, OverallStatus: status, Summary: summary}
}

func runReportBody(run pipeline.Run) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Run `%s` (%s) is %s.\n\n", run.Ref(), run.Title(), run.Status())
	for _, step := range run.Steps() {
		fmt.Fprintf(&b, "- %s · %s", step.StageSlug(), step.Status())
		if s := strings.TrimSpace(step.Summary()); s != "" {
			fmt.Fprintf(&b, ": %s", s)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func joinRefs(refs []values.Ref) string {
	parts := make([]string, 0, len(refs))
	for _, r := range refs {
		parts = append(parts, r.String())
	}
	return strings.Join(parts, ", ")
}
