package subsystems

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/webproto"
)

// --- PipelinesPort adapter ---------------------------------------------------

type pipelinesPortAdapter struct {
	pipeline *pipeline.Pipeline
	records  *records.Records
	actions  *actions.Actions
}

func (a *pipelinesPortAdapter) ListPipelines(_ context.Context) ([]webproto.PipelineSnapshot, error) {
	if !a.records.HasSchema(pipeline.KindPipeline) {
		return []webproto.PipelineSnapshot{}, nil
	}
	set, err := a.records.Query(values.QuerySpec{Kind: pipeline.KindPipeline})
	if err != nil {
		return nil, mapWebprotoError(err)
	}
	phaseIndex := a.loadPhaseIndex()
	out := make([]webproto.PipelineSnapshot, 0, len(set.Items()))
	for _, rec := range set.Items() {
		if rec.Field("archiveStatus").DisplayText() == "archived" {
			continue
		}
		out = append(out, a.pipelineSnapshot(rec, phaseIndex))
	}
	return out, nil
}

func (a *pipelinesPortAdapter) UpdatePipeline(_ context.Context, id string, patch webproto.PipelinePatch) (webproto.PipelineSnapshot, error) {
	pipeRef := values.Ref{Kind: pipeline.KindPipeline, ID: strings.TrimSpace(id)}
	rec, err := a.records.Load(pipeRef)
	if err != nil {
		return webproto.PipelineSnapshot{}, mapWebprotoError(err)
	}
	fields := values.Map{}
	if patch.Title != nil {
		fields["title"] = *patch.Title
	}
	if patch.Description != nil {
		fields["description"] = *patch.Description
	}
	if patch.Stages != nil {
		phaseIndex := a.loadPhaseIndex()
		stageRefs := make([]string, 0, len(*patch.Stages))
		for _, st := range *patch.Stages {
			refStr, upsertErr := a.upsertPhase(st, phaseIndex)
			if upsertErr != nil {
				return webproto.PipelineSnapshot{}, mapWebprotoError(upsertErr)
			}
			stageRefs = append(stageRefs, refStr)
		}
		fields["stages"] = stageRefs
	}
	if len(fields) > 0 {
		saved, patchErr := a.records.Writer().Patch(pipeRef, fields)
		if patchErr != nil {
			return webproto.PipelineSnapshot{}, mapWebprotoError(patchErr)
		}
		rec = saved.Record()
	}
	return a.pipelineSnapshot(rec, a.loadPhaseIndex()), nil
}

func (a *pipelinesPortAdapter) AddStage(_ context.Context, pipelineID string, input webproto.StageCreateInput) (webproto.PipelineSnapshot, error) {
	pipeRef := values.Ref{Kind: pipeline.KindPipeline, ID: strings.TrimSpace(pipelineID)}
	rec, err := a.records.Load(pipeRef)
	if err != nil {
		return webproto.PipelineSnapshot{}, mapWebprotoError(err)
	}
	slug := slugifyName(input.Name)
	stageFields := values.Map{
		"title":      input.Name,
		"slug":       slug,
		"executor":   pipeline.ExecutorAgent,
		"basePrompt": input.Prompt,
	}
	if h := strings.TrimSpace(input.Harness); h != "" {
		stageFields["defaultAgent"] = h
	}
	if m := strings.TrimSpace(input.Model); m != "" {
		stageFields["recommendedModel"] = m
	}
	if cp := strings.TrimSpace(input.ContextPreset); cp != "" {
		stageFields["defaultContexts"] = []string{cp}
	}
	if g := strings.TrimSpace(input.Gate); g != "" {
		stageFields["checkSchema"] = []string{g}
	}
	created, err := a.records.Creator().Create(pipeline.KindStage, stageFields)
	if err != nil {
		return webproto.PipelineSnapshot{}, mapWebprotoError(err)
	}
	stages := append(recordStringListField(rec, "stages"), created.Ref().String())
	saved, err := a.records.Writer().Patch(pipeRef, values.Map{"stages": stages})
	if err != nil {
		return webproto.PipelineSnapshot{}, mapWebprotoError(err)
	}
	return a.pipelineSnapshot(saved.Record(), a.loadPhaseIndex()), nil
}

func (a *pipelinesPortAdapter) StartRun(_ context.Context, pipelineID string, input webproto.RunStartInput) (webproto.PipelineRunSnapshot, error) {
	pipeRef := values.Ref{Kind: pipeline.KindPipeline, ID: strings.TrimSpace(pipelineID)}
	if _, err := a.records.Load(pipeRef); err != nil {
		return webproto.PipelineRunSnapshot{}, mapWebprotoError(err)
	}
	args := values.Args{"pipeline": pipeRef}
	for k, v := range input.Params {
		args[k] = v
	}
	eval := a.actions.Evaluate(values.CommandEvent{
		Command: values.Command{Verb: "pipeline.start", Args: args},
	}, values.Screen{})
	runRes := a.actions.Execute(eval)
	if err := runRes.State().Err(); err != nil {
		return webproto.PipelineRunSnapshot{}, mapWebprotoError(err)
	}
	prev, _ := runRes.State().Value("$prev")
	var runRef values.Ref
	if m, ok := prev.(values.Map); ok {
		if ref, ok := m["run"].(values.Ref); ok {
			runRef = ref
		} else if ref, ok := m["ref"].(values.Ref); ok {
			runRef = ref
		} else if id, ok := m["id"].(string); ok && id != "" {
			runRef = values.Ref{Kind: pipeline.KindRun, ID: id}
		}
	}
	if runRef.IsZero() {
		return webproto.PipelineRunSnapshot{}, errors.New("pipeline.start returned no run reference")
	}
	loaded, err := a.pipeline.OpenRun(runRef)
	if err != nil {
		return webproto.PipelineRunSnapshot{}, mapWebprotoError(err)
	}
	snap := a.pipelineRunSnapshot(loaded)
	snap.Trigger = input.Trigger
	return snap, nil
}

func (a *pipelinesPortAdapter) ListRuns(_ context.Context) ([]webproto.PipelineRunSnapshot, error) {
	runs, err := a.pipeline.ActiveRuns()
	if err != nil {
		return nil, mapWebprotoError(err)
	}
	out := make([]webproto.PipelineRunSnapshot, 0, len(runs))
	for _, r := range runs {
		out = append(out, a.pipelineRunSnapshot(r))
	}
	return out, nil
}

func (a *pipelinesPortAdapter) GetRun(_ context.Context, runID string) (webproto.PipelineRunSnapshot, error) {
	run, err := a.pipeline.OpenRun(values.Ref{Kind: pipeline.KindRun, ID: strings.TrimSpace(runID)})
	if err != nil {
		return webproto.PipelineRunSnapshot{}, mapWebprotoError(err)
	}
	return a.pipelineRunSnapshot(run), nil
}

func (a *pipelinesPortAdapter) loadPhaseIndex() map[string]values.Record {
	idx := map[string]values.Record{}
	if !a.records.HasSchema(pipeline.KindStage) {
		return idx
	}
	set, err := a.records.Query(values.QuerySpec{Kind: pipeline.KindStage})
	if err != nil {
		return idx
	}
	for _, rec := range set.Items() {
		idx[rec.Ref().ID] = rec
		idx[rec.Ref().String()] = rec
		if slug := strings.TrimSpace(rec.Field("slug").DisplayText()); slug != "" {
			idx[slug] = rec
		}
	}
	return idx
}

func (a *pipelinesPortAdapter) upsertPhase(st webproto.PipelineStageSnapshot, phaseIndex map[string]values.Record) (string, error) {
	fields := values.Map{
		"title":      st.Name,
		"basePrompt": st.Prompt,
	}
	if h := strings.TrimSpace(st.Harness); h != "" {
		fields["defaultAgent"] = h
	}
	if m := strings.TrimSpace(st.Model); m != "" {
		fields["recommendedModel"] = m
	}
	if cp := strings.TrimSpace(st.ContextPreset); cp != "" {
		fields["defaultContexts"] = []string{cp}
	}
	if g := strings.TrimSpace(st.Gate); g != "" {
		fields["checkSchema"] = []string{g}
	}
	if existing, ok := phaseIndex[strings.TrimSpace(st.ID)]; ok {
		if _, err := a.records.Writer().Patch(existing.Ref(), fields); err != nil {
			return "", err
		}
		return existing.Ref().String(), nil
	}
	fields["slug"] = cmp.Or(strings.TrimSpace(st.ID), slugifyName(st.Name))
	fields["executor"] = pipeline.ExecutorAgent
	created, err := a.records.Creator().Create(pipeline.KindStage, fields)
	if err != nil {
		return "", err
	}
	return created.Ref().String(), nil
}

func (a *pipelinesPortAdapter) pipelineSnapshot(rec values.Record, phaseIndex map[string]values.Record) webproto.PipelineSnapshot {
	stageRefs := recordStringListField(rec, "stages")
	stages := make([]webproto.PipelineStageSnapshot, 0, len(stageRefs))
	for i, token := range stageRefs {
		if phase, ok := phaseIndex[token]; ok {
			contexts := recordStringListField(phase, "defaultContexts")
			checks := recordStringListField(phase, "checkSchema")
			gate := cmp.Or(strings.Join(checks, ", "), strings.TrimSpace(phase.Field("loopBackTo").DisplayText()), strings.TrimSpace(phase.Field("action").DisplayText()))
			stages = append(stages, webproto.PipelineStageSnapshot{
				ID:            phase.Ref().ID,
				Name:          cmp.Or(phase.Field("title").DisplayText(), phase.Field("slug").DisplayText(), token),
				Harness:       strings.TrimSpace(phase.Field("defaultAgent").DisplayText()),
				Model:         strings.TrimSpace(phase.Field("recommendedModel").DisplayText()),
				ContextPreset: strings.Join(contexts, ", "),
				Prompt:        phase.Field("basePrompt").DisplayText(),
				Gate:          gate,
				Order:         i + 1,
			})
			continue
		}
		stages = append(stages, webproto.PipelineStageSnapshot{
			ID:    token,
			Name:  token,
			Order: i + 1,
		})
	}
	return webproto.PipelineSnapshot{
		ID:          rec.Ref().ID,
		Title:       rec.Field("title").DisplayText(),
		Description: rec.Field("description").DisplayText(),
		Stages:      stages,
		UpdatedAt:   rec.Field("updatedAt").DisplayText(),
	}
}

func (a *pipelinesPortAdapter) pipelineRunSnapshot(run pipeline.Run) webproto.PipelineRunSnapshot {
	latestBySlug := map[string]pipeline.Step{}
	for _, st := range run.Steps() {
		latestBySlug[st.StageSlug()] = st
	}
	pipeTitle := run.Title()
	if pref := run.PipelineRef(); !pref.IsZero() {
		if prec, err := a.records.Load(pref); err == nil && strings.TrimSpace(prec.Title()) != "" {
			pipeTitle = prec.Title()
		}
	}
	resolvedStages := run.Stages()
	stages := make([]webproto.PipelineRunStageSnapshot, 0, len(resolvedStages))
	var totalElapsed int64
	for _, stg := range resolvedStages {
		snap := webproto.PipelineRunStageSnapshot{
			StageID: stg.Slug(),
			Name:    stg.Title(),
			Harness: stg.AgentProfile(),
			Model:   stg.Model(),
			Status:  pipeline.StepStatusPending,
		}
		if step, ok := latestBySlug[stg.Slug()]; ok {
			snap.Status = cmp.Or(step.Status(), pipeline.StepStatusPending)
			snap.Harness = cmp.Or(step.AgentProfile(), snap.Harness)
			snap.Model = cmp.Or(step.Model(), snap.Model)
			snap.Summary = step.Summary()
			snap.ElapsedMs = stepElapsedMs(step.StartedAt(), step.FinishedAt())
			totalElapsed += snap.ElapsedMs
			var details []string
			if pane := step.PaneRef(); !pane.IsZero() {
				details = append(details, "pane="+pane.String())
			}
			if lane := step.LaneRef(); !lane.IsZero() {
				details = append(details, "lane="+lane.String())
			}
			if chk := strings.TrimSpace(step.CheckJSON()); chk != "" {
				details = append(details, chk)
			}
			snap.Output = strings.Join(details, "\n")
		}
		stages = append(stages, snap)
	}
	startedAt := run.Record().Field("createdAt").DisplayText()
	if startedAt == "" && len(run.Steps()) > 0 {
		startedAt = run.Steps()[0].StartedAt()
	}
	return webproto.PipelineRunSnapshot{
		ID:               run.Ref().ID,
		PipelineID:       run.PipelineRef().ID,
		PipelineTitle:    pipeTitle,
		Status:           run.Status(),
		StartedAt:        startedAt,
		ElapsedMs:        totalElapsed,
		ActiveStageIndex: run.CurrentStageIndex(),
		Stages:           stages,
	}
}

func stepElapsedMs(started, finished string) int64 {
	if strings.TrimSpace(started) == "" {
		return 0
	}
	startTime, err := time.Parse(time.RFC3339, started)
	if err != nil {
		return 0
	}
	endTime := time.Now().UTC()
	if strings.TrimSpace(finished) != "" {
		if parsed, ferr := time.Parse(time.RFC3339, finished); ferr == nil {
			endTime = parsed
		}
	}
	if endTime.Before(startTime) {
		return 0
	}
	return endTime.Sub(startTime).Milliseconds()
}

func slugifyName(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return fmt.Sprintf("stage-%d", time.Now().UnixNano()%100000)
	}
	return out
}
