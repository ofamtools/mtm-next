package pipeline

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"ofam.dev/mtm-next/subsystems/events"
	"ofam.dev/mtm-next/subsystems/values"
)

func (e *engine) recordStepOutcome(step Step, check StepCheck) (Step, error) {
	checkJSON, err := check.encodeJSON()
	if err != nil {
		return Step{}, err
	}
	newWorkJSON, err := check.encodeNewWorkJSON()
	if err != nil {
		return Step{}, err
	}
	stepStatus := StepStatusFailed
	if check.Passed() {
		stepStatus = StepStatusPassed
	}
	saved, err := e.writer.Patch(step.Ref(), values.Map{
		"stepStatus":   stepStatus,
		"checkOverall": normalizeCheckStatus(check.OverallStatus),
		"checkJSON":    checkJSON,
		"newWorkJSON":  newWorkJSON,
		"summary":      check.summaryText(),
		"finishedAt":   time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return Step{}, err
	}
	return newStep(saved.Record()), nil
}

func (e *engine) handleFailedStep(
	run Run,
	stage ResolvedStage,
	failedStep Step,
	steps []Step,
	emit func(events.Event),
	hook func(LifecycleEvent),
) (int, string, []Step, error) {
	ref := run.Ref()
	emit(events.Event{
		Topic:   TopicStepFailed,
		Subject: ref,
		Payload: values.Map{"step": failedStep.Ref(), "stage": stage.Slug(), "attempt": failedStep.Attempt()},
	})
	hook(LifecycleEvent{
		Name:      HookOnFail,
		RunRef:    ref,
		StepRef:   failedStep.Ref(),
		StageSlug: stage.Slug(),
		Status:    StepStatusFailed,
		Payload:   values.Map{"summary": failedStep.Summary(), "loopBackTo": stage.LoopBackTo()},
	})

	targetIdx := findStageIndex(run.Stages(), stage.LoopBackTo())
	if targetIdx < 0 {
		emit(events.Event{
			Topic:   TopicRunFailed,
			Subject: ref,
			Payload: values.Map{"stage": stage.Slug(), "summary": failedStep.Summary()},
		})
		return run.CurrentStageIndex(), RunStatusFailed, nil, nil
	}

	targetStage := run.Stages()[targetIdx]
	nextStatus := RunStatusRunning
	if targetStage.IsQA() && run.RequireQA() {
		nextStatus = RunStatusAwaitingQA
	}
	seeded, err := e.createStep(ref, targetStage, nextAttempt(steps, targetStage.Slug()), len(steps)+1, StepStatusRunning, "")
	if err != nil {
		return targetIdx, nextStatus, nil, err
	}
	emit(events.Event{
		Topic:   TopicStepStarted,
		Subject: ref,
		Payload: values.Map{"step": seeded.Ref(), "stage": targetStage.Slug(), "attempt": seeded.Attempt()},
	})
	hook(stepStartedEvent(ref, targetStage, seeded))
	return targetIdx, nextStatus, []Step{seeded}, nil
}

func (e *engine) enterFromIndex(
	runRef values.Ref,
	stages []ResolvedStage,
	startIdx int,
	requireQA bool,
	existing []Step,
	emit func(events.Event),
	hook func(LifecycleEvent),
) (int, string, []Step, error) {
	var created []Step
	seqBase := len(existing)
	allSteps := slices.Clone(existing)

	for idx := startIdx; idx < len(stages); idx++ {
		stage := stages[idx]
		if !stage.Enabled() {
			continue
		}
		if stage.IsQA() && !requireQA {
			seqBase++
			skipped, err := e.createStep(runRef, stage, nextAttempt(allSteps, stage.Slug()), seqBase, StepStatusSkipped, "skipped (requireQA=false)")
			if err != nil {
				return idx, RunStatusRunning, created, err
			}
			created = append(created, skipped)
			allSteps = append(allSteps, skipped)
			emit(events.Event{
				Topic:   TopicStepSkipped,
				Subject: runRef,
				Payload: values.Map{"step": skipped.Ref(), "stage": stage.Slug(), "reason": "requireQA=false"},
			})
			continue
		}

		seqBase++
		seeded, err := e.createStep(runRef, stage, nextAttempt(allSteps, stage.Slug()), seqBase, StepStatusRunning, "")
		if err != nil {
			return idx, RunStatusRunning, created, err
		}
		created = append(created, seeded)
		emit(events.Event{
			Topic:   TopicStepStarted,
			Subject: runRef,
			Payload: values.Map{"step": seeded.Ref(), "stage": stage.Slug(), "attempt": seeded.Attempt()},
		})
		hook(stepStartedEvent(runRef, stage, seeded))

		nextStatus := RunStatusRunning
		if stage.IsQA() {
			nextStatus = RunStatusAwaitingQA
			emit(events.Event{
				Topic:   TopicRunAwaitingQA,
				Subject: runRef,
				Payload: values.Map{"step": seeded.Ref(), "stage": stage.Slug()},
			})
			hook(LifecycleEvent{
				Name: HookBeforeQA, RunRef: runRef, StepRef: seeded.Ref(), StageSlug: stage.Slug(), Status: RunStatusAwaitingQA,
			})
		}
		if isMergeStage(stage) {
			hook(LifecycleEvent{
				Name: HookBeforeMerge, RunRef: runRef, StepRef: seeded.Ref(), StageSlug: stage.Slug(), Status: nextStatus,
			})
		}
		return idx, nextStatus, created, nil
	}

	emit(events.Event{Topic: TopicRunCompleted, Subject: runRef, Payload: values.Map{"stageCount": len(stages)}})
	hook(LifecycleEvent{Name: HookAfterRun, RunRef: runRef, Status: RunStatusDone})
	return len(stages), RunStatusDone, created, nil
}

func (e *engine) createStep(runRef values.Ref, stage ResolvedStage, attempt, seq int, status, summary string) (Step, error) {
	rec, err := e.creator.Create(KindStep, buildStepFields(runRef, stage, attempt, seq, status, summary))
	if err != nil {
		return Step{}, err
	}
	return newStep(rec), nil
}

func stepStartedEvent(runRef values.Ref, stage ResolvedStage, step Step) LifecycleEvent {
	return LifecycleEvent{
		Name:      HookStepStarted,
		RunRef:    runRef,
		StepRef:   step.Ref(),
		StageSlug: stage.Slug(),
		Status:    step.Status(),
		Payload:   values.Map{"executor": stage.Executor(), "attempt": step.Attempt()},
	}
}

func (e *engine) pause(ref values.Ref) (Run, error) {
	return e.setRunStatus(ref, TopicRunPaused, func(run Run) (string, error) {
		if run.IsFinished() {
			return "", fmt.Errorf("pipeline: run %s is already %s", ref, run.Status())
		}
		return RunStatusPaused, nil
	})
}

func (e *engine) resume(ref values.Ref) (Run, error) {
	return e.setRunStatus(ref, TopicRunResumed, func(run Run) (string, error) {
		if !run.IsPaused() {
			return "", fmt.Errorf("pipeline: run %s is %s, not %s", ref, run.Status(), RunStatusPaused)
		}
		return run.ActiveStatus(), nil
	})
}

func (e *engine) cancel(ref values.Ref) (Run, error) {
	return e.setRunStatus(ref, TopicRunCancelled, func(run Run) (string, error) {
		if run.IsFinished() {
			return "", fmt.Errorf("pipeline: run %s is already %s", ref, run.Status())
		}
		return RunStatusCancelled, nil
	})
}

// setRunStatus moves a run to the status chosen by next, closing running steps on cancel.
func (e *engine) setRunStatus(ref values.Ref, topic string, next func(Run) (string, error)) (result Run, retErr error) {
	emit, _, finish := e.beginMutation()
	defer func() {
		if hookErr := finish(); hookErr != nil && retErr == nil {
			retErr = hookErr
		}
	}()

	run, err := e.loadRunLocked(ref)
	if err != nil {
		return Run{}, err
	}
	status, err := next(run)
	if err != nil {
		return Run{}, err
	}
	steps := run.Steps()
	if status == RunStatusCancelled {
		for i, step := range steps {
			if !step.IsRunning() {
				continue
			}
			saved, err := e.writer.Patch(step.Ref(), values.Map{
				"stepStatus": StepStatusCancelled,
				"finishedAt": time.Now().UTC().Format(time.RFC3339),
			})
			if err != nil {
				return Run{}, err
			}
			steps[i] = newStep(saved.Record())
		}
	}
	saved, err := e.writer.Patch(ref, values.Map{"runStatus": status})
	if err != nil {
		return Run{}, err
	}
	emit(events.Event{Topic: topic, Subject: ref, Payload: values.Map{"from": run.Status(), "to": status}})
	return newRun(saved.Record(), run.Stages(), steps), nil
}

// attachStep patches fields (such as pane and lane) onto a step and relates every ref value as an edge.
func (e *engine) attachStep(stepRef values.Ref, fields values.Map) (result Step, retErr error) {
	if stepRef.Kind != KindStep || stepRef.ID == "" {
		return Step{}, fmt.Errorf("pipeline: expected %s reference, got %q", KindStep, stepRef)
	}
	emit, _, finish := e.beginMutation()
	defer func() {
		if hookErr := finish(); hookErr != nil && retErr == nil {
			retErr = hookErr
		}
	}()

	saved, err := e.writer.Patch(stepRef, fields)
	if err != nil {
		return Step{}, err
	}
	keys := slices.Sorted(maps.Keys(fields))
	for _, name := range keys {
		if to, ok := fields[name].(values.Ref); ok && !to.IsZero() {
			if _, err := e.writer.Relate(name, stepRef, to); err != nil {
				return Step{}, err
			}
		}
	}
	step := newStep(saved.Record())
	emit(events.Event{Topic: TopicStepAttached, Subject: step.RunRef(), Payload: values.Map{"step": stepRef, "fields": keys}})
	return step, nil
}
