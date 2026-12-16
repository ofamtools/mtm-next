package pipeline

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"ofam.dev/mtm-next/subsystems/events"
	"ofam.dev/mtm-next/subsystems/values"
)

type engine struct {
	mu      sync.RWMutex
	reader  values.GraphReader
	writer  values.RecordWriter
	creator values.RecordCreator
	bus     *events.Events
	hooks   *HookRegistry
	actions *ActionCatalog
}

func newEngine(reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator, bus *events.Events) *engine {
	return &engine{
		reader:  reader,
		writer:  writer,
		creator: creator,
		bus:     bus,
		hooks:   NewHookRegistry(),
		actions: NewActionCatalog(),
	}
}

func (e *engine) registerHook(event string, fn HookFunc) { e.hooks.Register(event, fn) }

func (e *engine) registerAction(name string, fn ActionFunc) { e.actions.Register(name, fn) }

func (e *engine) executeAction(name string, run Run, stage ResolvedStage, args values.Args) (ActionResult, error) {
	return e.actions.Execute(name, run, stage, args)
}

func (e *engine) beginMutation() (func(events.Event), func(LifecycleEvent), func() error) {
	e.mu.Lock()
	var pendingEvents []events.Event
	var pendingHooks []LifecycleEvent
	emit := func(ev events.Event) {
		if ev.At.IsZero() {
			ev.At = time.Now()
		}
		pendingEvents = append(pendingEvents, ev)
	}
	hook := func(ev LifecycleEvent) {
		if ev.At.IsZero() {
			ev.At = time.Now()
		}
		pendingHooks = append(pendingHooks, ev)
	}
	finish := func() error {
		e.mu.Unlock()
		if e.bus != nil {
			for _, ev := range pendingEvents {
				e.bus.Emit(ev)
			}
		}
		var errs []error
		for _, ev := range pendingHooks {
			if err := e.hooks.Fire(ev); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}
	return emit, hook, finish
}

func (e *engine) startRun(spec RunSpec) (result Run, retErr error) {
	if e.creator == nil || e.reader == nil {
		return Run{}, errors.New("pipeline: reader and creator are required")
	}

	stages, pipelineRef, requireQA, err := resolveRunInputs(e.reader, spec)
	if err != nil {
		return Run{}, err
	}
	if len(stages) == 0 {
		return Run{}, errors.New("pipeline: no stages resolved for run")
	}

	if err := e.hooks.Fire(LifecycleEvent{
		Name:   HookBeforeRun,
		Status: RunStatusRunning,
		Payload: values.Map{
			"title":      spec.Title,
			"requireQA":  requireQA,
			"stageCount": len(stages),
		},
	}); err != nil {
		return Run{}, err
	}

	emit, hook, finish := e.beginMutation()
	defer func() {
		if hookErr := finish(); hookErr != nil && retErr == nil {
			retErr = hookErr
		}
	}()

	runFields, title, err := buildRunFields(spec, pipelineRef, requireQA, stages)
	if err != nil {
		return Run{}, err
	}
	rec, err := e.creator.Create(KindRun, runFields)
	if err != nil {
		return Run{}, err
	}
	runRef := rec.Ref()
	e.relateRunLinks(runRef, pipelineRef, spec)

	emit(events.Event{
		Topic:   TopicRunStarted,
		Subject: runRef,
		Payload: values.Map{"title": title, "requireQA": requireQA, "stageCount": len(stages)},
	})

	nextIdx, nextStatus, steps, err := e.enterFromIndex(runRef, stages, 0, requireQA, nil, emit, hook)
	if err != nil {
		return Run{}, err
	}
	if nextIdx != 0 || nextStatus != RunStatusRunning {
		saved, err := e.writer.Patch(runRef, values.Map{
			"currentStageIndex": nextIdx,
			"runStatus":         nextStatus,
		})
		if err != nil {
			return Run{}, err
		}
		rec = saved.Record()
	}
	return newRun(rec, stages, steps), nil
}

func (e *engine) openRun(ref values.Ref) (Run, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.loadRunLocked(ref)
}

func (e *engine) loadRunLocked(ref values.Ref) (Run, error) {
	if ref.Kind != KindRun || ref.ID == "" {
		return Run{}, fmt.Errorf("pipeline: expected %s reference, got %q", KindRun, ref)
	}
	rec, err := e.reader.Load(ref)
	if err != nil {
		return Run{}, err
	}
	return e.hydrateRunLocked(rec)
}

func (e *engine) hydrateRunLocked(rec values.Record) (Run, error) {
	set, err := e.reader.Query(values.QuerySpec{Kind: KindStep, Where: values.Map{"run": rec.Ref()}})
	if err != nil {
		return Run{}, err
	}
	stepRecs := set.Items()
	steps := make([]Step, 0, len(stepRecs))
	for _, sr := range stepRecs {
		steps = append(steps, newStep(sr))
	}
	slices.SortFunc(steps, compareSteps)

	stages := decodeResolvedStages(stringField(rec, "resolvedStagesJSON"))
	if len(stages) == 0 {
		resolved, _, _, err := resolveRunInputs(e.reader, RunSpec{
			PipelineRef: refField(rec, "pipeline"),
			ConfigRef:   refField(rec, "config"),
		})
		if err == nil {
			stages = resolved
		}
	}
	return newRun(rec, stages, steps), nil
}

func (e *engine) advance(ref values.Ref, check StepCheck) (result Run, retErr error) {
	emit, hook, finish := e.beginMutation()
	defer func() {
		if hookErr := finish(); hookErr != nil && retErr == nil {
			retErr = hookErr
		}
	}()

	run, err := e.loadRunLocked(ref)
	if err != nil {
		return Run{}, err
	}
	if run.IsFinished() || run.IsPaused() {
		return Run{}, fmt.Errorf("pipeline: run %s is %s", ref, run.Status())
	}
	stage, ok := run.CurrentStage()
	if !ok {
		return Run{}, fmt.Errorf("pipeline: run %s has no active stage at index %d", ref, run.CurrentStageIndex())
	}
	step, ok := run.CurrentStep()
	if !ok {
		return Run{}, fmt.Errorf("pipeline: run %s has no active step for stage %q", ref, stage.Slug())
	}
	if err := check.Validate(stage.CheckSchema()); err != nil {
		return Run{}, err
	}

	updatedStep, err := e.recordStepOutcome(step, check)
	if err != nil {
		return Run{}, err
	}
	steps := replaceStep(run.Steps(), updatedStep)
	hook(LifecycleEvent{
		Name:      HookAfterStep,
		RunRef:    ref,
		StepRef:   updatedStep.Ref(),
		StageSlug: stage.Slug(),
		Status:    updatedStep.Status(),
		Payload:   values.Map{"overall": updatedStep.CheckOverall(), "attempt": updatedStep.Attempt()},
	})

	var nextIdx int
	var nextStatus string
	var seeded []Step
	if !check.Passed() {
		nextIdx, nextStatus, seeded, err = e.handleFailedStep(run, stage, updatedStep, steps, emit, hook)
	} else {
		emit(events.Event{
			Topic:   TopicStepCompleted,
			Subject: ref,
			Payload: values.Map{"step": updatedStep.Ref(), "stage": stage.Slug(), "attempt": updatedStep.Attempt()},
		})
		nextIdx, nextStatus, seeded, err = e.enterFromIndex(ref, run.Stages(), run.CurrentStageIndex()+1, run.RequireQA(), steps, emit, hook)
	}
	if err != nil {
		return Run{}, err
	}
	steps = append(steps, seeded...)

	savedRun, err := e.writer.Patch(ref, values.Map{
		"currentStageIndex": nextIdx,
		"runStatus":         nextStatus,
	})
	if err != nil {
		return Run{}, err
	}
	return newRun(savedRun.Record(), run.Stages(), steps), nil
}

func (e *engine) syncTouchedFiles(ref values.Ref, files []string) (Run, error) {
	emit, _, finish := e.beginMutation()
	defer finish()

	if _, err := e.loadRunLocked(ref); err != nil {
		return Run{}, err
	}
	norm := normalizePathList(files)
	if _, err := e.writer.Patch(ref, values.Map{"touchedFiles": norm}); err != nil {
		return Run{}, err
	}
	runs, err := e.liveRunsLocked()
	if err != nil {
		return Run{}, err
	}
	report := CheckConflicts(runs)

	var target Run
	for _, r := range runs {
		peers := report.FileConflictPeers(r.Ref())
		if r.Ref() == ref || r.ConflictCount() != len(peers) || !slices.Equal(r.ConflictsWith(), peers) {
			saved, err := e.writer.Patch(r.Ref(), values.Map{
				"conflictCount": len(peers),
				"conflictsWith": refsToStrings(peers),
			})
			if err != nil {
				return Run{}, err
			}
			r = newRun(saved.Record(), r.Stages(), r.Steps())
		}
		if r.Ref() == ref {
			target = r
		}
	}
	if target.Ref().IsZero() {
		loaded, err := e.loadRunLocked(ref)
		if err != nil {
			return Run{}, err
		}
		target = loaded
	}

	emit(events.Event{
		Topic:   TopicConflictsSynced,
		Subject: ref,
		Payload: values.Map{
			"touchedCount":  len(norm),
			"conflictCount": target.ConflictCount(),
			"conflictsWith": refsToStrings(target.ConflictsWith()),
		},
	})
	return target, nil
}

func (e *engine) activeRuns() ([]Run, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.activeRunsLocked()
}

func (e *engine) liveRuns() ([]Run, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.liveRunsLocked()
}

func (e *engine) liveRunsLocked() ([]Run, error) {
	runs, err := e.activeRunsLocked()
	if err != nil {
		return nil, err
	}
	out := make([]Run, 0, len(runs))
	for _, run := range runs {
		if run.IsLive() {
			out = append(out, run)
		}
	}
	return out, nil
}

func (e *engine) activeRunsLocked() ([]Run, error) {
	set, err := e.reader.Query(values.QuerySpec{Kind: KindRun})
	if err != nil {
		return nil, err
	}
	out := make([]Run, 0, set.Len())
	for _, rec := range set.Items() {
		if stringField(rec, "archiveStatus") == "archived" {
			continue
		}
		run, err := e.hydrateRunLocked(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, nil
}

func (e *engine) relateRunLinks(runRef, pipelineRef values.Ref, spec RunSpec) {
	if e.writer == nil {
		return
	}
	relate := func(kind string, to values.Ref) {
		if !to.IsZero() {
			_, _ = e.writer.Relate(kind, runRef, to)
		}
	}
	relate("pipeline", pipelineRef)
	relate("config", spec.ConfigRef)
	relate("lane", spec.LaneRef)
	relate("project", spec.ProjectRef)
	for _, taskRef := range spec.TaskRefs {
		relate("task", taskRef)
	}
}
