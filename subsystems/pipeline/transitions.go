package pipeline

import (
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
