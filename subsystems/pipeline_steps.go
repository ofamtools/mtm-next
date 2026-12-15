package subsystems

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerPipelineSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["pipeline.start"] = p.stepPipelineStart
	steps["pipeline.check"] = p.stepPipelineCheck
	steps["pipeline.submit_check"] = p.stepPipelineSubmitCheck
	steps["pipeline.conflicts"] = p.stepPipelineConflicts
	steps["pipeline.qa.open"] = p.stepPipelineQAOpen
	steps["pipeline.qa.complete"] = p.stepPipelineQAComplete
	steps["pipeline.ideas.refine"] = p.stepPipelineIdeasRefine
	steps["pipeline.presets.seed"] = p.stepPipelinePresetsSeed
}

func (p *Prototype) pipelineNotify(rs values.RunState, tone, msg string) values.RunState {
	screen := rs.Screen()
	if p.reader != nil && len(screen.Layers()) > 0 {
		if refreshed, err := screen.AtRev(p.reader.Rev()).RefreshTop(); err == nil {
			screen = refreshed
		} else {
			screen = screen.AtRev(p.reader.Rev())
		}
	}
	return rs.WithScreen(screen.Notify(values.Toast{Message: msg, Tone: tone}))
}

func (p *Prototype) stepPipelineStart(rs values.RunState, args values.Args) values.RunState {
	pipeRef, err := p.resolvePipelineRef(args, "pipeline", pipeline.KindPipeline)
	if err != nil {
		return rs.Fail(err)
	}
	cfgRef, err := p.resolvePipelineRef(args, "config", pipeline.KindConfig)
	if err != nil {
		return rs.Fail(err)
	}
	hasExplicitStages := len(stringListArg(args, "stages")) > 0 || len(refList(args["stages"])) > 0
	if !hasExplicitStages {
		if specs, ok := args["stages"].([]pipeline.StageSpec); ok && len(specs) > 0 {
			hasExplicitStages = true
		}
	}
	if pipeRef.IsZero() && cfgRef.IsZero() && !hasExplicitStages {
		configs, qerr := p.reader.Query(values.QuerySpec{Kind: pipeline.KindConfig, SortBy: "title"})
		if qerr != nil {
			return rs.Fail(qerr)
		}
		if configs.Len() == 0 {
			return p.pipelineNotify(rs, "warning", "No pipeline configs found — run Seed Defaults (pipeline.presets.seed) first")
		}
		if len(rs.Screen().Layers()) > 0 {
			params := values.Map{
				"title": "Start Pipeline",
				"items": configs,
			}
			return p.openRecordPicker(rs, "modal.picker", params, func(state values.RunState, picked values.Record) values.RunState {
				nextArgs := make(values.Args, len(args)+2)
				for k, v := range args {
					nextArgs[k] = v
				}
				nextArgs["config"] = picked.Ref()
				if _, hasQA := nextArgs["requireQA"]; !hasQA {
					nextArgs["requireQA"] = p.settings.Bool("pipeline.qa.defaultRequired", true)
				}
				return state.WithScreen(state.Screen().Pop()).Invoke(values.Command{
					Verb: "pipeline.start",
					Args: nextArgs,
				})
			})
		}
		if first, ok := configs.First(); ok {
			cfgRef = first.Ref()
		}
	}
	tasks := refList(args["tasks"])
	if len(tasks) == 0 {
		if single, ok := args.Ref("task"); ok && !single.IsZero() && single.Kind == "task" {
			tasks = []values.Ref{single}
		} else if len(rs.Screen().Layers()) > 0 {
			if _, region := rs.Screen().Top().Page().FocusedLeaf(); true {
				if sel, ok := region.Selected(); ok && sel.Kind() == "task" && !sel.Ref().IsZero() {
					tasks = []values.Ref{sel.Ref()}
				}
			}
		}
	}
	laneRef, _ := args.Ref("lane")
	projRef, _ := args.Ref("project")
	repoPath := strings.TrimSpace(args.String("repoPath", ""))
	if len(tasks) > 0 && p.reader != nil {
		if taskRec, lerr := p.reader.Load(tasks[0]); lerr == nil {
			if projRef.IsZero() {
				if pref, ok := taskRec.Field("project").AsRef(); ok && !pref.IsZero() {
					projRef = pref
				}
			}
			if repoPath == "" {
				repoPath = strings.TrimSpace(cmp.Or(
					taskRec.Field("baseDir").DisplayText(),
					taskRec.Field("repoPath").DisplayText(),
				))
			}
		}
	}
	if repoPath == "" && !projRef.IsZero() && p.reader != nil {
		if projRec, lerr := p.reader.Load(projRef); lerr == nil {
			repoPath = strings.TrimSpace(cmp.Or(
				projRec.Field("defaultDir").DisplayText(),
				projRec.Field("path").DisplayText(),
				projRec.Field("baseDir").DisplayText(),
			))
		}
	}

	var requireQA *bool
	if _, hasExplicit := args["requireQA"]; hasExplicit {
		requireQA = pipeline.Bool(args.Bool("requireQA", true))
	} else if !cfgRef.IsZero() {
		if cfgRec, lerr := p.reader.Load(cfgRef); lerr == nil {
			if b, ok := cfgRec.Field("defaultRequireQA").AsBool(); ok {
				requireQA = pipeline.Bool(b)
			}
		}
	}

	overrides, overridesRaw, err := decodeStageOverridesArg(args["overrides"])
	if err != nil {
		return rs.Fail(fmt.Errorf("pipeline.start: %w", err))
	}

	title := strings.TrimSpace(args.String("title", ""))
	if title == "" {
		title = p.deriveRunTitle(tasks, cfgRef, pipeRef)
	}

	spec := pipeline.RunSpec{
		Title:        title,
		PipelineRef:  pipeRef,
		ConfigRef:    cfgRef,
		TaskRefs:     tasks,
		LaneRef:      laneRef,
		ProjectRef:   projRef,
		RepoPath:     repoPath,
		BaseBranch:   strings.TrimSpace(args.String("baseBranch", "")),
		Branch:       strings.TrimSpace(args.String("branch", "")),
		WorktreePath: strings.TrimSpace(args.String("worktreePath", "")),
		RequireQA:    requireQA,
		ContractSHA:  strings.TrimSpace(args.String("contractSHA", "")),
		LockedFiles:  stringListArg(args, "lockedFiles"),
		OwnedGlobs:   stringListArg(args, "ownedGlobs"),
		TouchedFiles: stringListArg(args, "touchedFiles"),
		TrialBin:     strings.TrimSpace(args.String("trialBin", "")),
		Overrides:    overrides,
	}

	run, err := p.pipeline.StartRun(spec)
	if err != nil {
		return rs.Fail(err)
	}
	if overridesRaw != "" {
		if _, perr := p.records.Writer().Patch(run.Ref(), values.Map{"overrides": overridesRaw}); perr == nil {
			if reloaded, oerr := p.pipeline.OpenRun(run.Ref()); oerr == nil {
				run = reloaded
			}
		}
	}
	out := rs.WithValue(args.String("as", ""), runSummaryMap(run))
	return p.pipelineNotify(out, "success", fmt.Sprintf("Started pipeline run: %s", run.Title()))
}

func (p *Prototype) resolvePipelineRunRef(rs values.RunState, args values.Args) (values.Ref, bool) {
	if ref, ok := args.Ref("run"); ok && !ref.IsZero() {
		return p.coercePipelineRunRef(ref)
	}
	if ref, ok := args.Ref("subject"); ok && !ref.IsZero() {
		if coerced, ok := p.coercePipelineRunRef(ref); ok {
			return coerced, true
		}
	}
	if len(rs.Screen().Layers()) > 0 {
		top := rs.Screen().Top()
		if _, region := top.Page().FocusedLeaf(); region.ID() != "" {
			if sel, ok := region.Selected(); ok && !sel.Ref().IsZero() {
				if ref, ok := p.coercePipelineRunRef(sel.Ref()); ok {
					return ref, true
				}
			}
		}
		if rref := top.Page().Route().Ref; rref != nil && !rref.IsZero() {
			if ref, ok := p.coercePipelineRunRef(*rref); ok {
				return ref, true
			}
		}
	}
	return values.Ref{}, false
}

func (p *Prototype) coercePipelineRunRef(ref values.Ref) (values.Ref, bool) {
	switch ref.Kind {
	case pipeline.KindRun:
		return ref, true
	case pipeline.KindStep:
		if rec, err := p.reader.Load(ref); err == nil {
			if runRef, ok := rec.Field("run").AsRef(); ok && !runRef.IsZero() {
				return runRef, true
			}
		}
	case "checklist":
		if runs, err := p.pipeline.ActiveRuns(); err == nil {
			for _, run := range runs {
				if run.QAChecklistRef() == ref {
					return run.Ref(), true
				}
			}
		}
	}
	return values.Ref{}, false
}

func (p *Prototype) stepPipelineCheck(rs values.RunState, args values.Args) values.RunState {
	runRef, ok := p.resolvePipelineRunRef(rs, args)
	if !ok || runRef.IsZero() {
		return rs.Fail(errors.New("pipeline.check: run ref is required"))
	}
	run, err := p.pipeline.OpenRun(runRef)
	if err != nil {
		return rs.Fail(err)
	}

	baseBranch := cmp.Or(strings.TrimSpace(args.String("baseBranch", "")), run.BaseBranch())
	dryRun := args.Bool("dryRun", false)

	var touched []string
	if _, explicit := args["touchedFiles"]; explicit {
		touched = stringListArg(args, "touchedFiles")
	} else {
		touched = p.detectRunTouchedFiles(run, baseBranch)
	}

	updated, err := p.pipeline.SyncTouchedFiles(runRef, touched)
	if err != nil {
		return rs.Fail(err)
	}

	lock := pipeline.ContractLock{
		ContractSHA: updated.ContractSHA(),
		LockedFiles: updated.LockedFiles(),
	}
	violation := pipeline.VerifyContractLock(lock, updated.TouchedFiles())

	activeRuns, err := p.pipeline.ActiveRuns()
	if err != nil {
		return rs.Fail(err)
	}
	report := pipeline.CheckConflicts(activeRuns)
	safeToMerge := slices.Contains(report.SafeToMerge(), updated.Ref())
	passed := !violation.HasViolations()

	summary := fmt.Sprintf("check passed (%d touched files, %d conflicts)", len(updated.TouchedFiles()), updated.ConflictCount())
	if violation.HasViolations() {
		summary = violation.Error()
	}

	toastTone := "success"
	toastMsg := "Pipeline check passed (0 conflicts)"
	if violation.HasViolations() {
		toastTone = "warning"
		toastMsg = fmt.Sprintf("Pipeline check failed: %s", violation.Error())
	} else if updated.ConflictCount() > 0 {
		toastTone = "warning"
		toastMsg = fmt.Sprintf("Pipeline check: %d conflict(s) detected", updated.ConflictCount())
	}

	out := rs.WithValue(args.String("as", ""), values.Map{
		"run":           updated.Ref(),
		"passed":        passed,
		"dryRun":        dryRun,
		"lockViolation": lockViolationMap(violation),
		"touchedFiles":  updated.TouchedFiles(),
		"conflictCount": updated.ConflictCount(),
		"conflictsWith": updated.ConflictsWith(),
		"conflicts":     formatConflicts(report.ConflictsFor(updated.Ref())),
		"safeToMerge":   safeToMerge,
		"summary":       summary,
	})
	return p.pipelineNotify(out, toastTone, toastMsg)
}

func (p *Prototype) stepPipelineSubmitCheck(rs values.RunState, args values.Args) values.RunState {
	runRef, ok := p.resolvePipelineRunRef(rs, args)
	if !ok || runRef.IsZero() {
		return rs.Fail(errors.New("pipeline.submit_check: run ref is required"))
	}
	check, err := decodeStepCheckArg(args["checkJSON"])
	if err != nil {
		return rs.Fail(fmt.Errorf("pipeline.submit_check: %w", err))
	}
	if summary := strings.TrimSpace(args.String("summary", "")); summary != "" && check.Summary == "" {
		check.Summary = summary
	}

	run, err := p.pipeline.Advance(runRef, check)
	if err != nil {
		return rs.Fail(err)
	}

	out := runSummaryMap(run)
	if args.Bool("createNewWork", false) && check.HasNewWork() && len(check.NewWork.Tasks) > 0 {
		created := p.createFollowUpTasks(run, check.NewWork.Tasks)
		out["createdTasks"] = created
	}
	stageSlug := currentStageSlug(run)
	toastMsg := fmt.Sprintf("Pipeline run %s", run.Status())
	if stageSlug != "" {
		toastMsg = fmt.Sprintf("Pipeline run %s · stage %s", run.Status(), stageSlug)
	}
	toastTone := "success"
	switch run.Status() {
	case pipeline.RunStatusFailed, pipeline.RunStatusPaused, "qa_failed", "cancelled":
		toastTone = "warning"
	}
	if strings.EqualFold(check.OverallStatus, "fail") || strings.EqualFold(check.OverallStatus, "need_input") {
		toastTone = "warning"
	}
	return p.pipelineNotify(rs.WithValue(args.String("as", ""), out), toastTone, toastMsg)
}

func (p *Prototype) stepPipelineConflicts(rs values.RunState, args values.Args) values.RunState {
	runs, err := p.pipeline.ActiveRuns()
	if err != nil {
		return rs.Fail(err)
	}
	if projRef, ok := args.Ref("project"); ok && !projRef.IsZero() {
		filtered := make([]pipeline.Run, 0, len(runs))
		for _, r := range runs {
			if r.ProjectRef() == projRef {
				filtered = append(filtered, r)
			}
		}
		runs = filtered
	}

	report := pipeline.CheckConflicts(runs)
	conflicts := report.AllConflicts()
	if focusRef, ok := args.Ref("run"); ok && !focusRef.IsZero() {
		conflicts = report.ConflictsFor(focusRef)
	}

	toastTone := "info"
	toastMsg := "No active pipeline runs"
	if len(runs) > 0 {
		safeCount := len(report.SafeToMerge())
		if len(conflicts) > 0 {
			toastTone = "warning"
			toastMsg = fmt.Sprintf("%d runs safe to merge · %d conflict pair(s)", safeCount, len(conflicts))
		} else {
			toastMsg = fmt.Sprintf("%d runs safe to merge · 0 conflicts", safeCount)
		}
	}

	out := rs.WithValue(args.String("as", ""), values.Map{
		"runCount":         len(runs),
		"hasConflicts":     report.HasConflicts(),
		"hasFileConflicts": report.HasFileConflicts(),
		"safeToMerge":      report.SafeToMerge(),
		"conflicts":        formatConflicts(conflicts),
	})
	return p.pipelineNotify(out, toastTone, toastMsg)
}

func (p *Prototype) resolvePipelineRef(args values.Args, key, kind string) (values.Ref, error) {
	if ref, ok := args.Ref(key); ok && !ref.IsZero() {
		return ref, nil
	}
	raw := strings.TrimSpace(args.String(key, ""))
	if raw == "" {
		return values.Ref{}, nil
	}
	if parsed, ok := values.ParseRef(raw); ok {
		return parsed, nil
	}
	set, err := p.reader.Query(values.QuerySpec{Kind: kind, Where: values.Map{"slug": raw}})
	if err != nil {
		return values.Ref{}, err
	}
	if rec, ok := set.First(); ok {
		return rec.Ref(), nil
	}
	direct := values.Ref{Kind: kind, ID: raw}
	if rec, err := p.reader.Load(direct); err == nil {
		return rec.Ref(), nil
	}
	return values.Ref{}, fmt.Errorf("pipeline: %s %q not found", kind, raw)
}

func (p *Prototype) deriveRunTitle(tasks []values.Ref, cfgRef, pipeRef values.Ref) string {
	for _, ref := range tasks {
		if rec, err := p.reader.Load(ref); err == nil && strings.TrimSpace(rec.Title()) != "" {
			return rec.Title()
		}
	}
	for _, ref := range []values.Ref{cfgRef, pipeRef} {
		if !ref.IsZero() {
			if rec, err := p.reader.Load(ref); err == nil && strings.TrimSpace(rec.Title()) != "" {
				return rec.Title()
			}
		}
	}
	return "Pipeline Run"
}

func (p *Prototype) detectRunTouchedFiles(run pipeline.Run, baseBranch string) []string {
	dir := cmp.Or(strings.TrimSpace(run.WorktreePath()), strings.TrimSpace(run.RepoPath()))
	if dir == "" || p.shell == nil {
		return run.TouchedFiles()
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return run.TouchedFiles()
	}

	var argv []string
	if baseBranch != "" {
		argv = []string{"git", "diff", "--name-only", baseBranch}
	} else {
		argv = []string{"git", "status", "--porcelain"}
	}
	res := p.shell.Run(context.Background(), shellio.Request{
		Argv:    argv,
		Dir:     dir,
		Timeout: 10 * time.Second,
	})
	if !res.OK() {
		return run.TouchedFiles()
	}

	var files []string
	for _, line := range strings.Split(res.Stdout, "\n") {
		if baseBranch != "" {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				files = append(files, trimmed)
			}
			continue
		}
		if len(line) > 3 {
			entry := strings.TrimSpace(line[3:])
			if _, after, found := strings.Cut(entry, " -> "); found {
				entry = strings.TrimSpace(after)
			}
			if entry != "" {
				files = append(files, entry)
			}
		}
	}
	if len(files) == 0 && len(run.TouchedFiles()) > 0 {
		return run.TouchedFiles()
	}
	return files
}

func (p *Prototype) createFollowUpTasks(run pipeline.Run, specs []pipeline.NewTaskSpec) []values.Ref {
	var created []values.Ref
	for _, ts := range specs {
		title := strings.TrimSpace(ts.Title)
		if title == "" {
			continue
		}
		fields := values.Map{"title": title}
		if desc := strings.TrimSpace(ts.Description); desc != "" {
			fields["description"] = desc
		}
		if prio := strings.TrimSpace(ts.Priority); prio != "" {
			fields["priority"] = prio
		}
		if !run.ProjectRef().IsZero() {
			fields["project"] = run.ProjectRef()
		}
		rec, err := p.records.Create(data.KindTask, fields)
		if err != nil {
			continue
		}
		_, _ = p.records.Writer().Relate("follow_up", run.Ref(), rec.Ref())
		created = append(created, rec.Ref())
	}
	return created
}

func decodeStageOverridesArg(raw any) (map[string]pipeline.StageOverride, string, error) {
	if raw == nil {
		return nil, "", nil
	}
	var bytes []byte
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil, "", nil
		}
		bytes = []byte(trimmed)
	default:
		var err error
		bytes, err = json.Marshal(v)
		if err != nil {
			return nil, "", fmt.Errorf("encode overrides: %w", err)
		}
	}
	var overrides map[string]pipeline.StageOverride
	if err := json.Unmarshal(bytes, &overrides); err != nil {
		return nil, "", fmt.Errorf("invalid overrides JSON: %w", err)
	}
	return overrides, string(bytes), nil
}

func decodeStepCheckArg(raw any) (pipeline.StepCheck, error) {
	if raw == nil {
		return pipeline.StepCheck{}, errors.New("checkJSON is required")
	}
	var payload []byte
	switch v := raw.(type) {
	case string:
		payload = []byte(v)
	case []byte:
		payload = v
	default:
		var err error
		payload, err = json.Marshal(v)
		if err != nil {
			return pipeline.StepCheck{}, fmt.Errorf("encode checkJSON: %w", err)
		}
	}
	check, err := pipeline.ParseStepCheck(payload)
	if err != nil {
		return pipeline.StepCheck{}, err
	}
	check.OverallStatus = mapSelfCheckStatus(check.OverallStatus)
	for name, item := range check.Items {
		item.Status = mapSelfCheckStatus(item.Status)
		check.Items[name] = item
	}
	return check, nil
}

func mapSelfCheckStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "complete", "completed":
		return "pass"
	case "incomplete", "partial", "need_input":
		return "fail"
	default:
		return status
	}
}

func runSummaryMap(run pipeline.Run) values.Map {
	stageSlug := currentStageSlug(run)
	var currentStepRef values.Ref
	if step, ok := run.CurrentStep(); ok {
		currentStepRef = step.Ref()
	}
	return values.Map{
		"run":               run.Ref(),
		"title":             run.Title(),
		"status":            run.Status(),
		"requireQA":         run.RequireQA(),
		"currentStageIndex": run.CurrentStageIndex(),
		"currentStage":      stageSlug,
		"currentStep":       currentStepRef,
		"stageCount":        run.StageCount(),
		"stageSlugs":        run.StageSlugs(),
		"conflictCount":     run.ConflictCount(),
		"conflictsWith":     run.ConflictsWith(),
		"canMerge":          run.CanMerge(),
	}
}

func currentStageSlug(run pipeline.Run) string {
	if stage, ok := run.CurrentStage(); ok {
		return stage.Slug()
	}
	return ""
}

func lockViolationMap(v pipeline.LockViolation) values.Map {
	return values.Map{
		"hasViolations": v.HasViolations(),
		"modifiedFiles": slices.Clone(v.ModifiedFiles),
		"contractSHA":   v.ContractSHA,
		"reason":        v.Reason,
	}
}

func formatConflicts(conflicts []pipeline.RunConflict) []values.Map {
	out := make([]values.Map, 0, len(conflicts))
	for _, c := range conflicts {
		out = append(out, values.Map{
			"runA":             c.RunA,
			"runB":             c.RunB,
			"kind":             c.Kind,
			"overlappingFiles": c.CloneFiles(),
			"overlappingGlobs": slices.Clone(c.Globs),
		})
	}
	return out
}
