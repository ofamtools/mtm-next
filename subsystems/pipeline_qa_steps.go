package subsystems

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/checklists"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/refiner"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepPipelineQAOpen(rs values.RunState, args values.Args) values.RunState {
	runRef, ok := p.resolvePipelineRunRef(rs, args)
	if !ok || runRef.IsZero() {
		return rs.Fail(errors.New("pipeline.qa.open: run ref is required"))
	}
	run, err := p.pipeline.OpenRun(runRef)
	if err != nil {
		return rs.Fail(err)
	}

	items, err := decodeQAItemsArg(args["items"])
	if err != nil {
		return rs.Fail(fmt.Errorf("pipeline.qa.open: %w", err))
	}

	if existingRef := run.QAChecklistRef(); !existingRef.IsZero() && len(items) == 0 && !args.Bool("recreate", false) {
		if existing, oerr := p.checklists.Open(existingRef); oerr == nil {
			out := values.Map{
				"checklist": existing.Ref(),
				"run":       run.Ref(),
				"itemCount": len(existing.Items()),
				"title":     existing.Title(),
				"existing":  true,
			}
			next := p.pipelineNotify(rs.WithValue(args.String("as", ""), out), "success", fmt.Sprintf("Opened QA checklist (%d items)", len(existing.Items())))
			if len(next.Screen().Layers()) > 0 && !args.Bool("noNavigate", false) {
				next = next.Invoke(values.Command{
					Verb: "route.open",
					Args: values.Args{"view": "checklist_items", "ref": existing.Ref()},
				})
			}
			return next
		}
	}

	if len(items) == 0 {
		items = p.defaultQAItemsForRun(run)
	}
	trialLaunch := cmp.Or(strings.TrimSpace(args.String("trialBin", "")), run.TrialBin())
	plan := pipeline.BuildQAChecklistPlan(run, trialLaunch, items)

	itemSpecs := make([]checklists.ItemSpec, 0, len(plan.Items))
	for _, it := range plan.Items {
		itemSpecs = append(itemSpecs, checklists.ItemSpec{
			Title:    it.Title,
			Notes:    it.Notes,
			Assignee: it.Assignee,
			Checked:  it.Checked,
		})
	}

	cl, err := p.checklists.Create(checklists.ChecklistSpec{
		Title:       plan.Title,
		Description: plan.Description,
		OwnerKind:   plan.OwnerKind,
		Items:       itemSpecs,
	})
	if err != nil {
		return rs.Fail(err)
	}

	patch := values.Map{"qaChecklist": cl.Ref()}
	if tb := strings.TrimSpace(args.String("trialBin", "")); tb != "" {
		patch["trialBin"] = tb
	}
	if _, err := p.records.Writer().Patch(run.Ref(), patch); err != nil {
		return rs.Fail(err)
	}

	_, _ = p.records.Writer().Relate("qaChecklist", run.Ref(), cl.Ref())
	if !run.LaneRef().IsZero() {
		_, _ = p.records.Writer().Relate("qaChecklist", run.LaneRef(), cl.Ref())
	}
	for _, taskRef := range run.TaskRefs() {
		_, _ = p.records.Writer().Relate("qaChecklist", taskRef, cl.Ref())
	}

	out := values.Map{
		"checklist":      cl.Ref(),
		"run":            run.Ref(),
		"itemCount":      len(cl.Items()),
		"title":          cl.Title(),
		"trialLaunchCmd": plan.TrialLaunchCmd,
	}
	next := p.pipelineNotify(rs.WithValue(args.String("as", ""), out), "success", fmt.Sprintf("Opened QA checklist (%d items)", len(cl.Items())))
	if len(next.Screen().Layers()) > 0 && !args.Bool("noNavigate", false) {
		next = next.Invoke(values.Command{
			Verb: "route.open",
			Args: values.Args{"view": "checklist_items", "ref": cl.Ref()},
		})
	}
	return next
}

func (p *Prototype) stepPipelineQAComplete(rs values.RunState, args values.Args) values.RunState {
	runRef, ok := p.resolvePipelineRunRef(rs, args)
	if !ok || runRef.IsZero() {
		return rs.Fail(errors.New("pipeline.qa.complete: run ref is required"))
	}
	run, err := p.pipeline.OpenRun(runRef)
	if err != nil {
		return rs.Fail(err)
	}

	clRef, ok := args.Ref("checklist")
	if !ok || clRef.IsZero() {
		clRef = run.QAChecklistRef()
	}
	if clRef.IsZero() {
		return rs.Fail(errors.New("pipeline.qa.complete: no QA checklist linked to run"))
	}
	cl, err := p.checklists.Open(clRef)
	if err != nil {
		return rs.Fail(err)
	}

	clItems := cl.Items()
	outcomes := make([]pipeline.QAOutcome, 0, len(clItems))
	for _, item := range clItems {
		outcomes = append(outcomes, pipeline.QAOutcome{
			ItemRef: item.Ref(),
			Title:   item.Title(),
			Passed:  item.IsChecked(),
			Notes:   item.Notes(),
		})
	}

	punch := pipeline.CompilePunchList(outcomes)
	notes := strings.TrimSpace(args.String("notes", ""))
	stage, _ := run.CurrentStage()
	schema := stage.CheckSchema()

	if !punch.HasFailures() {
		summary := cmp.Or(notes, fmt.Sprintf("QA passed (%d/%d items checked)", punch.PassedCount, len(outcomes)))
		check := buildQAStepCheck(schema, "pass", summary)
		updated, err := p.pipeline.Advance(runRef, check)
		if err != nil {
			return rs.Fail(err)
		}
		out := rs.WithValue(args.String("as", ""), values.Map{
			"run":           updated.Ref(),
			"checklist":     cl.Ref(),
			"passed":        true,
			"unlockedMerge": true,
			"status":        updated.Status(),
			"currentStage":  currentStageSlug(updated),
			"canMerge":      updated.CanMerge(),
			"passedCount":   punch.PassedCount,
			"failedCount":   0,
		})
		return p.pipelineNotify(out, "success", "QA passed — run ready to merge")
	}

	summary := punch.Markdown
	if notes != "" {
		summary = notes + "\n\n" + summary
	}
	check := buildQAStepCheck(schema, "fail", summary)
	updated, err := p.pipeline.Advance(runRef, check)
	if err != nil {
		return rs.Fail(err)
	}
	_, _ = p.records.Writer().Patch(runRef, values.Map{"summary": summary})

	out := rs.WithValue(args.String("as", ""), values.Map{
		"run":           updated.Ref(),
		"checklist":     cl.Ref(),
		"passed":        false,
		"unlockedMerge": false,
		"status":        updated.Status(),
		"loopedBackTo":  currentStageSlug(updated),
		"passedCount":   punch.PassedCount,
		"failedCount":   punch.FailedCount,
		"punchList":     punch,
	})
	return p.pipelineNotify(out, "warning", fmt.Sprintf("QA punch list (%d items) sent back to implementation", punch.FailedCount))
}

func (p *Prototype) stepPipelineIdeasRefine(rs values.RunState, args values.Args) values.RunState {
	ideas := refList(args["ideas"])
	if len(ideas) == 0 {
		return rs.Fail(errors.New("pipeline.ideas.refine: at least one idea ref is required"))
	}
	for _, ref := range ideas {
		if _, err := p.reader.Load(ref); err != nil {
			return rs.Fail(fmt.Errorf("pipeline.ideas.refine: load %s: %w", ref, err))
		}
	}

	cfgRef, err := p.resolvePipelineRef(args, "config", pipeline.KindConfig)
	if err != nil {
		return rs.Fail(err)
	}
	pipelineConfig := cfgRef
	if cfgRef.IsZero() {
		cfgRef = p.findDefaultRefinerConfig()
	}
	parentPane := p.kickoffPaneRef(rs, args)
	taskRef, projRef := p.refineSource(rs, args, ideas, parentPane)

	agent := ""
	if !cfgRef.IsZero() {
		if cfgRec, lerr := p.reader.Load(cfgRef); lerr == nil {
			agent = strings.TrimSpace(cfgRec.Field("defaultAgent").DisplayText())
		}
	}

	promptParts := []string{}
	if stagePrompt := p.loadStageBasePrompt("idea-refiner"); stagePrompt != "" {
		promptParts = append(promptParts, stagePrompt)
	}
	if extra := strings.TrimSpace(args.String("prompt", "")); extra != "" {
		promptParts = append(promptParts, extra)
	}
	combinedPrompt := strings.Join(promptParts, "\n\n")

	targetPane := strings.TrimPrefix(strings.TrimSpace(args.String("targetPane", "")), data.KindPane+":")
	if ref, ok := args.Ref("targetPane"); targetPane == "" && ok {
		targetPane = ref.ID
	}

	if targetPane != "" || p.paneCtrl != nil {
		spec := refiner.RefineSpec{
			Roots:      ideas,
			Prompt:     combinedPrompt,
			FromPane:   callPaneID(rs, args),
			TargetPane: targetPane,
		}
		dispatch := p.refiner.Dispatch
		if targetPane == "" {
			spec.Agent = cmp.Or(agent, "claude-opus")
			spawner := prototypeRefinerSpawner{proto: p, task: taskRef, project: projRef, parentPane: parentPane}
			dispatch = spawner.dispatch
		}
		proposal, err := dispatch(spec)
		if err != nil {
			return rs.Fail(err)
		}
		out := proposalMap(proposal)
		if !pipelineConfig.IsZero() {
			updated, err := p.records.Writer().Patch(proposal.Ref(), values.Map{"pipelineConfig": pipelineConfig})
			if err != nil {
				return rs.Fail(err)
			}
			out["record"] = mcpRecord(updated.Record())
			out["pipelineConfig"] = pipelineConfig
		}
		out["dispatched"] = true
		out["config"] = cfgRef
		out["ideaCount"] = len(ideas)
		return p.pipelineNotify(rs.WithValue(args.String("as", ""), out), "success", fmt.Sprintf("Refining %d idea(s)...", len(ideas)))
	}

	selection, err := p.refiner.CollectSubtree(ideas...)
	if err != nil {
		return rs.Fail(err)
	}
	var body strings.Builder
	body.WriteString("# Idea Refinement Staging\n")
	for _, node := range selection.Nodes() {
		fmt.Fprintf(&body, "- %s\n", node.Record().HumanTitle())
	}
	if combinedPrompt != "" {
		fmt.Fprintf(&body, "\n## Refiner Instructions\n%s\n", combinedPrompt)
	}
	docFields := values.Map{
		"title":   fmt.Sprintf("Refine %d idea(s)", len(ideas)),
		"summary": body.String(),
	}
	if !projRef.IsZero() {
		docFields["project"] = projRef
	}
	if !pipelineConfig.IsZero() {
		docFields["pipelineConfig"] = pipelineConfig
	}
	stagedDoc, err := p.records.Create("document", docFields)
	if err != nil {
		return rs.Fail(err)
	}
	for _, ref := range ideas {
		_, _ = p.records.Writer().Relate("about", stagedDoc.Ref(), ref)
	}
	out := rs.WithValue(args.String("as", ""), values.Map{
		"dispatched": false,
		"mode":       "staged",
		"document":   stagedDoc.Ref(),
		"config":     cfgRef,
		"ideas":      ideas,
		"ideaCount":  len(ideas),
		"nodeCount":  len(selection.Nodes()),
		"prompt":     combinedPrompt,
	})
	return p.pipelineNotify(out, "success", fmt.Sprintf("Refining %d idea(s)...", len(ideas)))
}

// refineSource finds the task and project a refinement belongs to: the ideas
// name them first, then the calling pane supplies the task.
func (p *Prototype) refineSource(rs values.RunState, args values.Args, ideas []values.Ref, parentPane values.Ref) (task, project values.Ref) {
	project, _ = args.Ref("project")
	for _, idea := range ideas {
		rec, err := p.reader.Load(idea)
		if err != nil {
			continue
		}
		if task.IsZero() {
			if idea.Kind == data.KindTask {
				task = idea
			} else {
				task, _ = rec.Field("task").AsRef()
			}
		}
		if project.IsZero() {
			project, _ = rec.Field("project").AsRef()
		}
	}
	if task.IsZero() {
		if id := p.inheritPaneTask(callPaneID(rs, args), callTaskID(rs, args)); id != "" {
			task = values.Ref{Kind: data.KindTask, ID: id}
		}
	}
	if project.IsZero() {
		for _, source := range []values.Ref{task, parentPane} {
			if source.IsZero() {
				continue
			}
			if rec, err := p.reader.Load(source); err == nil {
				if project, _ = rec.Field("project").AsRef(); !project.IsZero() {
					break
				}
			}
		}
	}
	return task, project
}

func (p *Prototype) defaultQAItemsForRun(run pipeline.Run) []pipeline.QAItemSpec {
	var items []pipeline.QAItemSpec
	for _, taskRef := range run.TaskRefs() {
		title := taskRef.String()
		if rec, err := p.reader.Load(taskRef); err == nil && strings.TrimSpace(rec.Title()) != "" {
			title = rec.Title()
		}
		items = append(items, pipeline.QAItemSpec{
			Title:          "Verify " + title,
			HowToGetThere:  fmt.Sprintf("Launch trial build for branch `%s`", cmp.Or(run.Branch(), "current")),
			WhatToTest:     fmt.Sprintf("Exercise %s end-to-end including escape/cancel and reload persistence", title),
			ExpectedResult: "Behavior matches acceptance criteria with zero errors or regressions",
		})
	}
	if len(items) == 0 {
		items = append(items, pipeline.QAItemSpec{
			Title:          "Verify " + run.Title(),
			HowToGetThere:  fmt.Sprintf("Launch trial build for `%s`", run.Ref()),
			WhatToTest:     "Exercise the changed flow end-to-end and verify persistence after reload",
			ExpectedResult: "All observable behaviors work cleanly with zero regressions",
		})
	}
	return items
}

func decodeQAItemsArg(raw any) ([]pipeline.QAItemSpec, error) {
	if raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case []pipeline.QAItemSpec:
		return v, nil
	case []string:
		out := make([]pipeline.QAItemSpec, 0, len(v))
		for _, title := range v {
			if t := strings.TrimSpace(title); t != "" {
				out = append(out, pipeline.QAItemSpec{Title: t, WhatToTest: t, ExpectedResult: "Passes verification"})
			}
		}
		return out, nil
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("encode items: %w", err)
		}
		var out []pipeline.QAItemSpec
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, fmt.Errorf("decode QA items: %w", err)
		}
		return out, nil
	}
}

func buildQAStepCheck(schema []string, status, summary string) pipeline.StepCheck {
	items := make(map[string]pipeline.CheckItem, max(len(schema), 1))
	reason := strings.TrimSpace(summary)
	if reason == "" {
		reason = "qa " + status
	}
	if len(schema) == 0 {
		items["qa_checklist"] = pipeline.CheckItem{Status: status, SummaryOrReason: reason}
	} else {
		for _, name := range schema {
			if trimmed := strings.TrimSpace(name); trimmed != "" {
				items[trimmed] = pipeline.CheckItem{Status: status, SummaryOrReason: reason}
			}
		}
	}
	return pipeline.StepCheck{
		Items:         items,
		OverallStatus: status,
		Summary:       reason,
	}
}

func (p *Prototype) findDefaultRefinerConfig() values.Ref {
	set, err := p.reader.Query(values.QuerySpec{Kind: pipeline.KindConfig})
	if err != nil {
		return values.Ref{}
	}
	for _, rec := range set.Items() {
		if b, ok := rec.Field("refinerPreset").AsBool(); ok && b {
			return rec.Ref()
		}
	}
	return values.Ref{}
}

func (p *Prototype) loadStageBasePrompt(slug string) string {
	set, err := p.reader.Query(values.QuerySpec{Kind: pipeline.KindStage, Where: values.Map{"slug": slug}})
	if err != nil {
		return ""
	}
	if rec, ok := set.First(); ok {
		return strings.TrimSpace(rec.Field("basePrompt").DisplayText())
	}
	return ""
}
