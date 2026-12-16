package subsystems

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) buildRunsScreen(routes ...values.Route) pwBuilder {
	b := p.newPWBuilder("runs", "Live & Completed Runs", "Active pipeline runs, stage steppers, QA gates, and branch file-touch conflicts")
	b.addAction("act-launch", "+ Launch New Run", "accent", "pipeline.start", nil)
	b.addAction("act-conflicts", "Check Conflicts", "info", "pipeline.conflicts", nil)
	b.addAction("act-seed", "Seed Defaults", "muted", "pipeline.presets.seed", nil)
	b.addAction("act-view", "Switch Mockup View (g V)", "accent", "view.pick", nil)

	runs := p.workspaceRuns(routes...)
	report := pipeline.CheckConflicts(runs)
	decisions := p.workspaceDecisions(runs)

	liveCount, awaitingQA := 0, 0
	runTitles := make(map[values.Ref]string, len(runs))
	for _, r := range runs {
		runTitles[r.Ref()] = p.recordTitle(r.Record())
		switch r.Status() {
		case pipeline.RunStatusRunning, pipeline.RunStatusPaused:
			liveCount++
		case pipeline.RunStatusAwaitingQA:
			liveCount++
			awaitingQA++
		}
	}

	b.addKPI("kpi-live", "Live Runs", liveCount, toneIfPos(liveCount, "accent"), "In-flight pipeline runs")
	b.addKPI("kpi-qa", "Awaiting QA", awaitingQA, toneIfPos(awaitingQA, "warning"), "Paused for 1-by-1 verification")
	b.addKPI("kpi-safe", "Safe to Merge", len(report.SafeToMerge()), toneIfPos(len(report.SafeToMerge()), "success"), "Zero file-touch collisions")
	b.addKPI("kpi-decisions", "Open Decisions", len(decisions), toneIfPos(len(decisions), "warning"), "Waiting on owner input")

	if len(runs) == 0 {
		b.add(pwItem{id: "runs-empty", itemKind: "record", section: "Pipeline Runs", title: "No pipeline runs yet", subtitle: "Launch a run or seed starter launch kits first", badge: "Ready", verb: "pipeline.start"})
	}
	for i, run := range runs {
		title := runTitles[run.Ref()]
		statusLabel, statusTone := runStatusDisplay(run.Status())
		qaLabel := boolBadge(run.RequireQA(), "QA Required", "QA Optional")
		if run.ConflictCount() > 0 {
			qaLabel += fmt.Sprintf(" · %d conflict(s)", run.ConflictCount())
		}
		branchInfo := cmp.Or(strings.TrimSpace(run.Branch()), "No branch assigned")
		if br, base := strings.TrimSpace(run.Branch()), strings.TrimSpace(run.BaseBranch()); br != "" && base != "" {
			branchInfo = br + " → " + base
		}
		meta := p.workspaceActorLabels(run)
		if !run.ConfigRef().IsZero() {
			meta = append(meta, "Kit: "+p.refTitle(run.ConfigRef()))
		} else if !run.PipelineRef().IsZero() {
			meta = append(meta, "Pipeline: "+p.refTitle(run.PipelineRef()))
		}
		if n := len(run.TouchedFiles()); n > 0 {
			meta = append(meta, fmt.Sprintf("%d files touched", n))
		}
		if run.CanMerge() {
			meta = append(meta, "Ready to merge")
		}
		detail := strings.TrimSpace(run.Record().Field("summary").DisplayText())
		if detail == "" {
			if st, ok := run.CurrentStage(); ok {
				detail = "Active phase: " + cmp.Or(st.Title(), humanizeSlug(st.Slug()))
			}
		}
		b.add(pwItem{
			id: fmt.Sprintf("run-%d", i+1), itemKind: "run", section: "Pipeline Runs",
			title: title, subtitle: branchInfo, badge: statusLabel, badgeTone: statusTone,
			secondaryBadge: qaLabel, stepper: formatRunStepper(run),
			meta: strings.Join(meta, " · "), detail: truncateLine(detail, 140),
			verb: "route.open", verbArgs: values.Args{"view": "pipeline_run", "ref": run.Ref()},
		})
		if i < 3 {
			for _, q := range []pwItem{
				{id: fmt.Sprintf("run-%d-qa-open", i+1), title: "Open QA · " + title, subtitle: "Create or open 1-by-1 QA checklist", badge: "QA", verb: "pipeline.qa.open", verbArgs: values.Args{"run": run.Ref()}},
				{id: fmt.Sprintf("run-%d-qa-complete", i+1), title: "Complete QA · " + title, subtitle: "Unlock merge or compile failure punch list", badge: "Verify", verb: "pipeline.qa.complete", verbArgs: values.Args{"run": run.Ref()}},
				{id: fmt.Sprintf("run-%d-check", i+1), title: "Check Run · " + title, subtitle: "Verify contract lock and branch file touches", badge: "Check", verb: "pipeline.check", verbArgs: values.Args{"run": run.Ref()}},
				{id: fmt.Sprintf("run-%d-toggle-qa", i+1), title: "Require QA · " + title, subtitle: "Toggle pre-merge 1-by-1 human QA gate", badge: boolBadge(run.RequireQA(), "Required", "Optional"), badgeTone: boolTone(run.RequireQA()), hasCheck: true, checked: run.RequireQA(), verb: "record.prop.toggle", verbArgs: values.Args{"record": run.Ref(), "field": "requireQA", "on": true, "off": false}},
			} {
				q.itemKind, q.section = "link", "Run Quick Actions"
				b.add(q)
			}
		}
	}

	conflicts := report.AllConflicts()
	for i, c := range conflicts {
		labelA := cmp.Or(runTitles[c.RunA], p.refTitle(c.RunA))
		labelB := cmp.Or(runTitles[c.RunB], p.refTitle(c.RunB))
		kindLabel, tone := "Glob Overlap", "warning"
		if c.IsExactFileConflict() {
			kindLabel, tone = "File Conflict", "error"
			if len(c.Globs) > 0 {
				kindLabel = "File + Glob"
			}
		}
		var details []string
		if len(c.Files) > 0 {
			details = append(details, "Files: "+strings.Join(c.Files, ", "))
		}
		if len(c.Globs) > 0 {
			details = append(details, "Globs: "+strings.Join(c.Globs, ", "))
		}
		b.add(pwItem{
			id: fmt.Sprintf("conflict-%d", i+1), itemKind: "conflict", section: "Branch File-Touch Conflicts",
			title: labelA + " ↔ " + labelB, subtitle: strings.Join(details, " · "),
			badge: kindLabel, badgeTone: tone, verb: "pipeline.conflicts", verbArgs: values.Args{"run": c.RunA},
		})
	}
	if len(conflicts) == 0 && len(runs) > 0 {
		b.add(pwItem{
			id: "conflicts-clear", itemKind: "conflict", section: "Branch File-Touch Conflicts",
			title: "No overlapping branch edits", subtitle: fmt.Sprintf("All %d active run(s) touch disjoint file sets", len(runs)),
			badge: "Clear", badgeTone: "success", verb: "pipeline.conflicts",
		})
	}

	for i, q := range decisions {
		prompt := cmp.Or(strings.TrimSpace(q.Field("prompt").DisplayText()), p.recordTitle(q))
		b.add(pwItem{
			id: fmt.Sprintf("decision-%d", i+1), itemKind: "decision", section: "Open Agent Decisions",
			title: truncateLine(prompt, 96), subtitle: truncateLine(q.Field("details").DisplayText(), 120),
			badge: "Needs Input", badgeTone: "warning", verb: "route.open", verbArgs: values.Args{"ref": q.Ref()},
		})
	}
	return b
}

func (p *Prototype) buildQAScreen() pwBuilder {
	b := p.newPWBuilder("qa", "Pre-Merge 1-by-1 QA Checklists", "Step through verification items, toggle checks, and compile failure punch lists")
	runs := p.loadPipelineRuns()
	var qaRun *pipeline.Run
	for i := range runs {
		if runs[i].IsAwaitingQA() || !runs[i].QAChecklistRef().IsZero() {
			qaRun = &runs[i]
			break
		}
	}
	if qaRun == nil && len(runs) > 0 {
		qaRun = &runs[0]
	}

	if qaRun != nil {
		b.addAction("act-qa-open", "Open Run QA", "accent", "pipeline.qa.open", values.Args{"run": qaRun.Ref()})
		completeArgs := values.Args{"run": qaRun.Ref()}
		if !qaRun.QAChecklistRef().IsZero() {
			completeArgs["checklist"] = qaRun.QAChecklistRef()
		}
		b.addAction("act-qa-complete", "Complete QA", "success", "pipeline.qa.complete", completeArgs)
	} else {
		b.addAction("act-qa-create", "+ New QA Checklist", "accent", "checklist.create", values.Args{"title": "Pre-Merge QA Checklist", "ownerKind": "human"})
		b.addAction("act-qa-start", "Start Pipeline", "info", "pipeline.start", nil)
	}
	b.addAction("act-qa-runs", "Back to Runs", "muted", "route.open", values.Args{"view": "pipeline_workspace", "params": values.Map{"screen": "runs", "title": "Runs"}})

	checklists := p.safeQuery(values.QuerySpec{Kind: "checklist", SortBy: "updatedAt", Desc: true}).Items()
	items := p.safeQuery(values.QuerySpec{Kind: "checklist_item", SortBy: "order"}).Items()

	checklistTitles := make(map[values.Ref]string, len(checklists))
	itemsByParent := map[values.Ref][]values.Record{}
	for _, cl := range checklists {
		checklistTitles[cl.Ref()] = p.recordTitle(cl)
	}
	for _, it := range items {
		parent, _ := it.Field("parent").AsRef()
		itemsByParent[parent] = append(itemsByParent[parent], it)
	}

	for i, cl := range checklists {
		children := itemsByParent[cl.Ref()]
		passed := 0
		for _, child := range children {
			if checked, _ := child.Field("checked").AsBool(); checked {
				passed++
			}
		}
		tone := "warning"
		if len(children) > 0 && passed == len(children) {
			tone = "success"
		}
		b.add(pwItem{
			id: fmt.Sprintf("cl-%d", i+1), itemKind: "record", section: "QA Checklists",
			title: checklistTitles[cl.Ref()], subtitle: truncateLine(cl.Field("description").DisplayText(), 120),
			badge: fmt.Sprintf("%d/%d passed", passed, len(children)), badgeTone: tone,
			meta: cmp.Or(humanizeSlug(cl.Field("ownerKind").DisplayText()), "Shared"),
			verb: "route.open", verbArgs: values.Args{"view": "checklist_items", "ref": cl.Ref()},
		})
	}

	var punchItems []values.Record
	toggleArgsFor := func(it values.Record) (values.Ref, values.Args) {
		parent, _ := it.Field("parent").AsRef()
		args := values.Args{"item": it.Ref()}
		if !parent.IsZero() {
			args["checklist"] = parent
		}
		return parent, args
	}
	for i, it := range items {
		checked, _ := it.Field("checked").AsBool()
		parent, toggleArgs := toggleArgsFor(it)
		if !checked {
			punchItems = append(punchItems, it)
		}
		b.add(pwItem{
			id: fmt.Sprintf("qa-item-%d", i+1), itemKind: "qa_item", section: "1-by-1 Verification Items",
			title: p.recordTitle(it), subtitle: cmp.Or(checklistTitles[parent], p.refTitle(parent)), detail: truncateLine(it.Field("notes").DisplayText(), 140),
			badge: boolBadge(checked, "Passed", "Pending"), badgeTone: boolTone(checked),
			hasCheck: true, checked: checked, verb: "checklist.toggleItem", verbArgs: toggleArgs,
		})
	}

	if len(items) > 0 && len(punchItems) == 0 {
		b.add(pwItem{id: "qa-punch-clear", itemKind: "record", section: "Punch List Summary", title: "All QA verification items passed", subtitle: "Ready to complete QA and unlock merge", badge: "Clear", badgeTone: "success", verb: "pipeline.conflicts"})
	}
	for i, it := range punchItems {
		_, toggleArgs := toggleArgsFor(it)
		b.add(pwItem{
			id: fmt.Sprintf("qa-punch-%d", i+1), itemKind: "record", section: "Punch List Summary",
			title: p.recordTitle(it), subtitle: cmp.Or(truncateLine(it.Field("notes").DisplayText(), 110), "Unchecked item blocks merge"),
			badge: "Unchecked", badgeTone: "warning", verb: "checklist.toggleItem", verbArgs: toggleArgs,
		})
	}
	return b
}

func (p *Prototype) buildIdeasScreen() pwBuilder {
	b := p.newPWBuilder("ideas", "Unrefined Ideas & Tasks", "Capture rough concepts, refine them into scoped tasks, and launch pipeline runs")
	concepts := p.safeQuery(values.QuerySpec{Kind: "concept", SortBy: "updatedAt", Desc: true}).Items()
	tasks := p.safeQuery(values.QuerySpec{Kind: "task", SortBy: "updatedAt", Desc: true, Limit: 20}).Items()

	var refineRefs []values.Ref
	for _, c := range concepts {
		if st := strings.ToLower(strings.TrimSpace(c.Field("conceptStatus").DisplayText())); st == "" || st == "idea" || st == "proposed" {
			refineRefs = append(refineRefs, c.Ref())
		}
	}
	newIdeaArgs := values.Args{"kind": "concept", "fields": values.Map{"title": "New pipeline idea", "conceptStatus": "idea"}}
	if len(refineRefs) > 0 {
		b.addAction("act-refine", "Refine Selected Ideas", "accent", "pipeline.ideas.refine", values.Args{"ideas": refineRefs})
	} else {
		b.addAction("act-refine-new", "Refine Selected Ideas", "accent", "records.create", newIdeaArgs)
	}
	b.addAction("act-new-idea", "New Idea", "info", "records.create", newIdeaArgs)
	b.addAction("act-launch", "Launch Run", "success", "pipeline.start", nil)

	for i, c := range concepts {
		st := cmp.Or(strings.TrimSpace(c.Field("conceptStatus").DisplayText()), "idea")
		refined := strings.EqualFold(st, "active") || strings.EqualFold(st, "implemented")
		verb, verbArgs := "pipeline.ideas.refine", values.Args{"ideas": []values.Ref{c.Ref()}}
		if refined {
			verb, verbArgs = "route.open", values.Args{"ref": c.Ref()}
		}
		b.add(pwItem{
			id: fmt.Sprintf("idea-%d", i+1), itemKind: "idea", section: "Unrefined Ideas",
			title: p.recordTitle(c), subtitle: truncateLine(c.Field("summary").DisplayText(), 120),
			badge: humanizeSlug(st), badgeTone: boolTone(refined),
			meta:     humanizeSlug(c.Field("conceptKind").DisplayText()),
			hasCheck: true, checked: refined, verb: verb, verbArgs: verbArgs,
		})
	}

	for i, t := range tasks {
		st := cmp.Or(strings.TrimSpace(t.Field("taskStatus").DisplayText()), strings.TrimSpace(t.Field("status").DisplayText()), "open")
		b.add(pwItem{
			id: fmt.Sprintf("task-%d", i+1), itemKind: "record", section: "Active Tasks",
			title: p.recordTitle(t), subtitle: truncateLine(t.Field("description").DisplayText(), 120),
			badge: humanizeSlug(st), badgeTone: statusTone(st),
			secondaryBadge: humanizeSlug(t.Field("priority").DisplayText()),
			verb:           "route.open", verbArgs: values.Args{"ref": t.Ref()},
		})
	}
	return b
}

func (p *Prototype) buildQueuesScreen() pwBuilder {
	b := p.newPWBuilder("queues", "Queues & Schedules", "Work dispatch queues, watch modes, and recurring automation schedules")
	b.addAction("act-new-queue", "+ New Queue", "accent", "records.create", values.Args{"kind": "queue", "fields": values.Map{"title": "Pipeline Work Queue"}})
	b.addAction("act-new-sched", "+ New Schedule", "info", "records.create", values.Args{"kind": "schedule", "fields": values.Map{"title": "Pipeline Check Schedule", "scheduleKind": "check"}})
	b.addAction("act-queue-start", "Start Pipeline", "success", "pipeline.start", nil)

	for i, q := range p.safeQuery(values.QuerySpec{Kind: "queue", SortBy: "updatedAt", Desc: true}).Items() {
		paused, _ := q.Field("paused").AsBool()
		status := cmp.Or(strings.TrimSpace(q.Field("status").DisplayText()), boolBadge(!paused, "Active", "Paused"))
		var meta []string
		if wm := strings.TrimSpace(q.Field("watchMode").DisplayText()); wm != "" {
			meta = append(meta, "Watch: "+humanizeSlug(wm))
		}
		if mc := strings.TrimSpace(q.Field("maxConcurrent").DisplayText()); mc != "" && mc != "0" {
			meta = append(meta, "Max: "+mc)
		}
		if h := strings.TrimSpace(q.Field("defaultHarness").DisplayText()); h != "" {
			meta = append(meta, "Harness: "+p.resolveDisplayToken(h))
		}
		b.add(pwItem{
			id: fmt.Sprintf("queue-%d", i+1), itemKind: "record", section: "Work Queues",
			title: p.recordTitle(q), subtitle: truncateLine(q.Field("description").DisplayText(), 120),
			badge: humanizeSlug(status), badgeTone: boolTone(!paused), meta: strings.Join(meta, " · "),
			verb: "route.open", verbArgs: values.Args{"ref": q.Ref()},
		})
	}

	for i, s := range p.safeQuery(values.QuerySpec{Kind: "schedule", SortBy: "updatedAt", Desc: true}).Items() {
		kind := cmp.Or(strings.TrimSpace(s.Field("scheduleKind").DisplayText()), "remind")
		cadence := cmp.Or(strings.TrimSpace(s.Field("cron").DisplayText()), strings.TrimSpace(s.Field("timeOfDay").DisplayText()), "Manual trigger")
		b.add(pwItem{
			id: fmt.Sprintf("sched-%d", i+1), itemKind: "record", section: "Schedules",
			title: p.recordTitle(s), subtitle: cadence, badge: humanizeSlug(kind), badgeTone: "info",
			secondaryBadge: humanizeSlug(s.Field("notifyChannel").DisplayText()),
			verb:           "route.open", verbArgs: values.Args{"ref": s.Ref()},
		})
	}
	return b
}

func (p *Prototype) buildKitsScreen() pwBuilder {
	b := p.newPWBuilder("kits", "Launch Kits (Pipeline Configs)", "Playbooks, Runbooks, Blueprints & Profiles binding pipelines, agents, models, and overrides")
	b.addAction("act-new-kit", "+ New Launch Kit", "accent", "records.create", values.Args{"kind": pipeline.KindConfig, "fields": values.Map{"title": "New Launch Kit", "defaultRequireQA": true}})
	b.addAction("act-seed-kits", "Seed Defaults", "info", "pipeline.presets.seed", nil)
	b.addAction("act-playground", "Open Playground", "muted", "route.open", values.Args{"view": "pipeline_workspace", "params": values.Map{"screen": "playground", "title": "Playground"}})

	for i, cfg := range p.safeQuery(values.QuerySpec{Kind: pipeline.KindConfig, SortBy: "title"}).Items() {
		reqQA, hasQA := cfg.Field("defaultRequireQA").AsBool()
		if !hasQA {
			reqQA = true
		}
		isRefiner, _ := cfg.Field("refinerPreset").AsBool()
		var meta []string
		if pipeLabel := p.fieldRefTitle(cfg, "pipeline"); pipeLabel != "" {
			meta = append(meta, "Pipeline: "+pipeLabel)
		}
		if agentLabel := p.fieldRefTitle(cfg, "defaultAgent"); agentLabel != "" {
			meta = append(meta, "Agent: "+agentLabel)
		}
		if modelLabel := p.fieldRefTitle(cfg, "defaultModel"); modelLabel != "" {
			meta = append(meta, "Model: "+modelLabel)
		}
		meta = append(meta, fmt.Sprintf("%d override(s)", countJSONMapKeys(cfg.Field("stageOverrides").DisplayText())))
		b.add(pwItem{
			id: fmt.Sprintf("kit-%d", i+1), itemKind: "record", section: "Launch Kits",
			title: p.recordTitle(cfg), subtitle: truncateLine(cfg.Field("description").DisplayText(), 120),
			badge: boolBadge(reqQA, "QA On", "QA Off"), badgeTone: boolTone(reqQA),
			secondaryBadge: boolBadge(isRefiner, "Refiner", ""), meta: strings.Join(meta, " · "),
			verb: "route.open", verbArgs: values.Args{"ref": cfg.Ref()},
		})
	}
	return b
}

func (p *Prototype) buildPipelinesScreen() pwBuilder {
	b := p.newPWBuilder("pipelines", "Pipelines (Pure Phase Flows)", "Ordered phase sequences shared across launch kits and repositories")
	b.addAction("act-new-pipe", "+ New Pipeline", "accent", "records.create", values.Args{"kind": pipeline.KindPipeline, "fields": values.Map{"title": "New Pipeline", "defaultRequireQA": true}})
	b.addAction("act-seed-pipes", "Seed Defaults", "info", "pipeline.presets.seed", nil)

	stageTitleBySlug := p.stageTitleIndex()
	for i, pipe := range p.safeQuery(values.QuerySpec{Kind: pipeline.KindPipeline, SortBy: "title"}).Items() {
		stages := recordStringList(pipe, "stages")
		labels := make([]string, 0, len(stages))
		for _, entry := range stages {
			labels = append(labels, p.resolveStageLabel(entry, stageTitleBySlug))
		}
		reqQA, _ := pipe.Field("defaultRequireQA").AsBool()
		repoKind := cmp.Or(strings.TrimSpace(pipe.Field("repoKind").DisplayText()), "Generic")
		b.add(pwItem{
			id: fmt.Sprintf("pipe-%d", i+1), itemKind: "record", section: "Pipelines",
			title: p.recordTitle(pipe), subtitle: truncateLine(pipe.Field("description").DisplayText(), 120),
			badge: strings.ToUpper(repoKind), badgeTone: "info",
			secondaryBadge: boolBadge(reqQA, "QA Default", "QA Optional"),
			stepper:        strings.Join(labels, " → "), meta: fmt.Sprintf("%d phases", len(labels)),
			verb: "route.open", verbArgs: values.Args{"ref": pipe.Ref()},
		})
	}
	return b
}

func (p *Prototype) buildPhasesScreen() pwBuilder {
	b := p.newPWBuilder("phases", "Reusable Phases", "Composable agent, deterministic, and human QA stage building blocks")
	b.addAction("act-new-phase", "+ New Phase", "accent", "records.create", values.Args{"kind": pipeline.KindStage, "fields": values.Map{"title": "New Phase", "executor": pipeline.ExecutorAgent}})
	b.addAction("act-seed-phases", "Seed Defaults", "info", "pipeline.presets.seed", nil)

	stageTitleBySlug := p.stageTitleIndex()
	for i, ph := range p.safeQuery(values.QuerySpec{Kind: pipeline.KindStage, SortBy: "title"}).Items() {
		execLabel, execTone := executorDisplay(cmp.Or(strings.TrimSpace(ph.Field("executor").DisplayText()), pipeline.ExecutorAgent))
		var meta []string
		if agent := p.fieldRefTitle(ph, "defaultAgent"); agent != "" {
			meta = append(meta, "Agent: "+agent)
		}
		if loop := strings.TrimSpace(ph.Field("loopBackTo").DisplayText()); loop != "" {
			meta = append(meta, "Loop back: "+p.resolveStageLabel(loop, stageTitleBySlug))
		}
		if timeout := strings.TrimSpace(ph.Field("timeoutSec").DisplayText()); timeout != "" && timeout != "0" {
			meta = append(meta, timeout+"s timeout")
		}
		b.add(pwItem{
			id: fmt.Sprintf("phase-%d", i+1), itemKind: "phase", section: "Reusable Phases",
			title: p.recordTitle(ph), subtitle: truncateLine(ph.Field("description").DisplayText(), 120),
			badge: execLabel, badgeTone: execTone, secondaryBadge: p.fieldRefTitle(ph, "recommendedModel"),
			meta: strings.Join(meta, " · "), verb: "route.open", verbArgs: values.Args{"ref": ph.Ref()},
		})
	}
	return b
}

func (p *Prototype) buildAgentsScreen() pwBuilder {
	b := p.newPWBuilder("agents", "Agent Presets", "Reusable harness, model, and reasoning profiles assigned to pipeline phases")
	b.addAction("act-new-agent", "+ New Agent Profile", "accent", "records.create", values.Args{"kind": "agent.profile", "fields": values.Map{"name": "New Agent Profile"}})
	b.addAction("act-seed-agents", "Seed Defaults", "info", "pipeline.presets.seed", nil)

	for i, ag := range p.safeQuery(values.QuerySpec{Kind: "agent.profile", SortBy: "name"}).Items() {
		var meta []string
		if harness := p.fieldRefTitle(ag, "harness"); harness != "" {
			meta = append(meta, "Harness: "+harness)
		}
		if model := p.fieldRefTitle(ag, "model"); model != "" {
			meta = append(meta, "Model: "+model)
		}
		if provider := strings.TrimSpace(ag.Field("provider").DisplayText()); provider != "" {
			meta = append(meta, "Provider: "+provider)
		}
		b.add(pwItem{
			id: fmt.Sprintf("agent-%d", i+1), itemKind: "record", section: "Agent Profiles",
			title: p.recordTitle(ag), subtitle: truncateLine(ag.Field("notes").DisplayText(), 120),
			badge: cmp.Or(humanizeSlug(ag.Field("reasoningLevel").DisplayText()), "Default"), badgeTone: "accent",
			secondaryBadge: p.fieldRefTitle(ag, "role"), meta: strings.Join(meta, " · "),
			verb: "route.open", verbArgs: values.Args{"ref": ag.Ref()},
		})
	}
	return b
}

func (p *Prototype) buildContextsScreen() pwBuilder {
	b := p.newPWBuilder("contexts", "Context & Directory Presets", "Curated directories, subscribed tags, and official-only prompt bundles")
	b.addAction("act-new-ctx", "+ New Context Preset", "accent", "records.create", values.Args{"kind": pipeline.KindContextPreset, "fields": values.Map{"title": "New Context Preset", "officialOnly": true}})
	b.addAction("act-seed-ctx", "Seed Defaults", "info", "pipeline.presets.seed", nil)

	for i, ctx := range p.safeQuery(values.QuerySpec{Kind: pipeline.KindContextPreset, SortBy: "title"}).Items() {
		official, hasOfficial := ctx.Field("officialOnly").AsBool()
		if !hasOfficial {
			official = true
		}
		dirs := recordStringList(ctx, "directories")
		if len(dirs) == 0 {
			dirs = recordStringList(ctx, "paths")
		}
		tags := recordStringList(ctx, "subscribeTags")
		var meta []string
		if len(dirs) > 0 {
			meta = append(meta, fmt.Sprintf("%d dir(s): %s", len(dirs), strings.Join(dirs, ", ")))
		}
		if len(tags) > 0 {
			meta = append(meta, "Tags: "+strings.Join(tags, ", "))
		}
		b.add(pwItem{
			id: fmt.Sprintf("ctx-%d", i+1), itemKind: "record", section: "Context Presets",
			title: p.recordTitle(ctx), subtitle: truncateLine(ctx.Field("description").DisplayText(), 120),
			badge: boolBadge(official, "Official Only", "Subscribed + Curated"), badgeTone: boolTone(official),
			hasCheck: true, checked: official, meta: strings.Join(meta, " · "),
			verb: "route.open", verbArgs: values.Args{"ref": ctx.Ref()},
		})
	}
	return b
}

func (p *Prototype) buildProvidersScreen() pwBuilder {
	b := p.newPWBuilder("providers", "Providers, Harnesses & Models", "Local AI harness executables, launch commands, and model context windows")
	b.addAction("act-lib-harnesses", "Open Harnesses Library", "accent", "library.harnesses.open", nil)
	b.addAction("act-lib-models", "Open Models Library", "info", "library.models.open", nil)
	b.addAction("act-seed-models", "Seed Defaults", "muted", "pipeline.presets.seed", nil)

	for i, h := range p.safeQuery(values.QuerySpec{Kind: "harness", SortBy: "label"}).Items() {
		var meta []string
		if cmd := strings.Join(recordStringList(h, "command"), " "); cmd != "" {
			meta = append(meta, "Command: "+cmd)
		}
		if defModel := p.fieldRefTitle(h, "defaultModel"); defModel != "" {
			meta = append(meta, "Default model: "+defModel)
		}
		b.add(pwItem{
			id: fmt.Sprintf("harness-%d", i+1), itemKind: "record", section: "Harnesses",
			title: p.recordTitle(h), subtitle: strings.Join(meta, " · "),
			badge: humanizeSlug(cmp.Or(strings.TrimSpace(h.Field("promptMode").DisplayText()), "positional")), badgeTone: "accent",
			verb: "route.open", verbArgs: values.Args{"ref": h.Ref()},
		})
	}

	for i, m := range p.safeQuery(values.QuerySpec{Kind: "model", SortBy: "name"}).Items() {
		var harnessNames []string
		for _, raw := range recordStringList(m, "harnesses") {
			harnessNames = append(harnessNames, p.resolveDisplayToken(raw))
		}
		var meta []string
		if family := strings.TrimSpace(m.Field("family").DisplayText()); family != "" {
			meta = append(meta, "Family: "+family)
		}
		if len(harnessNames) > 0 {
			meta = append(meta, "Harnesses: "+strings.Join(harnessNames, ", "))
		}
		b.add(pwItem{
			id: fmt.Sprintf("model-%d", i+1), itemKind: "record", section: "Models",
			title: p.recordTitle(m), subtitle: truncateLine(m.Field("notes").DisplayText(), 110),
			badge: humanizeSlug(cmp.Or(strings.TrimSpace(m.Field("provider").DisplayText()), "Custom")), badgeTone: "info",
			secondaryBadge: formatContextWindow(m.Field("contextLimit").DisplayText()),
			meta:           strings.Join(meta, " · "), verb: "route.open", verbArgs: values.Args{"ref": m.Ref()},
		})
	}
	return b
}

func (p *Prototype) buildPlaygroundScreen() pwBuilder {
	b := p.newPWBuilder("playground", "Interactive Playground", "Dry-run 4-level override cascade, stage lint checks, and transition preview")
	b.addAction("act-play-start", "Start Pipeline", "accent", "pipeline.start", nil)
	b.addAction("act-play-conflicts", "Check Conflicts", "info", "pipeline.conflicts", nil)
	b.addAction("act-play-seed", "Seed Defaults", "muted", "pipeline.presets.seed", nil)

	configs := p.safeQuery(values.QuerySpec{Kind: pipeline.KindConfig, SortBy: "title"}).Items()
	pipes := p.safeQuery(values.QuerySpec{Kind: pipeline.KindPipeline, SortBy: "title"}).Items()
	phases := p.safeQuery(values.QuerySpec{Kind: pipeline.KindStage, SortBy: "title"}).Items()
	runs := p.loadPipelineRuns()

	var cfgRec, pipeRec values.Record
	if len(configs) > 0 {
		cfgRec = configs[0]
		if ref, err := p.resolvePipelineRef(values.Args{"pipeline": cfgRec.Field("pipeline").Value}, "pipeline", pipeline.KindPipeline); err == nil && !ref.IsZero() && p.reader != nil {
			if loaded, err := p.reader.Load(ref); err == nil {
				pipeRec = loaded
			}
		}
	}
	if pipeRec.Ref().IsZero() && len(pipes) > 0 {
		pipeRec = pipes[0]
	}

	phaseBySlug := map[string]values.Record{}
	for _, ph := range phases {
		if slug := strings.TrimSpace(ph.Field("slug").DisplayText()); slug != "" {
			phaseBySlug[slug] = ph
		}
	}
	var stages []pipeline.StageSpec
	if !pipeRec.Ref().IsZero() {
		for _, entry := range recordStringList(pipeRec, "stages") {
			if rec, ok := p.resolvePhaseRecord(entry, phaseBySlug); ok {
				stages = append(stages, stageSpecFromPhaseRecord(rec))
			}
		}
	}
	if len(stages) == 0 {
		for _, ph := range phases {
			stages = append(stages, stageSpecFromPhaseRecord(ph))
		}
	}

	cfgOverrides := decodeStageOverrideMap(cfgRec.Field("stageOverrides").DisplayText())
	reqQA := p.settingsBool("pipeline.qa.defaultRequired", true)
	if !cfgRec.Ref().IsZero() {
		if v, ok := cfgRec.Field("defaultRequireQA").AsBool(); ok {
			reqQA = v
		}
	}
	spec := pipeline.PlaygroundSpec{
		Title:  cmp.Or(p.recordTitleIfPresent(cfgRec), p.recordTitleIfPresent(pipeRec), "Default Pipeline Preview"),
		Stages: stages, ConfigOverrides: cfgOverrides,
		DefaultAgent: p.fieldRefTitle(cfgRec, "defaultAgent"), DefaultModel: p.fieldRefTitle(cfgRec, "defaultModel"),
		RequireQA: reqQA, ActiveRuns: runs,
	}
	report := pipeline.PreviewPlayground(spec)
	sim := pipeline.SimulatePlayground(spec, nil)

	startArgs := values.Args{}
	if !cfgRec.Ref().IsZero() {
		startArgs["config"] = cfgRec.Ref()
	} else if !pipeRec.Ref().IsZero() {
		startArgs["pipeline"] = pipeRec.Ref()
	}

	for _, c := range []pwItem{
		{id: "cascade-1", title: "Level 1 · Phase Defaults", subtitle: fmt.Sprintf("%d reusable phase definition(s) supply base prompts, executors, and schemas", len(phases)), badge: "Base", badgeTone: "muted", verb: "route.open", verbArgs: values.Args{"view": "pipeline_workspace", "params": values.Map{"screen": "phases", "title": "Phases"}}},
		{id: "cascade-2", title: "Level 2 · Pipeline Topology", subtitle: cmp.Or(p.recordTitleIfPresent(pipeRec), "No pipeline selected") + fmt.Sprintf(" · %d ordered stage(s)", len(stages)), badge: "Flow", badgeTone: "info", verb: "route.open", verbArgs: values.Args{"view": "pipeline_workspace", "params": values.Map{"screen": "pipelines", "title": "Pipelines"}}},
		{id: "cascade-3", title: "Level 3 · Launch Kit Overrides", subtitle: cmp.Or(p.recordTitleIfPresent(cfgRec), "No launch kit selected") + fmt.Sprintf(" · %d stage override(s)", len(cfgOverrides)), badge: "Kit", badgeTone: "accent", verb: "route.open", verbArgs: values.Args{"view": "pipeline_workspace", "params": values.Map{"screen": "kits", "title": "Launch Kits"}}},
		{id: "cascade-4", title: "Level 4 · Run Overrides", subtitle: fmt.Sprintf("Require QA: %s · %d active peer run(s) checked for conflicts", boolBadge(reqQA, "On", "Off"), len(runs)), badge: humanizeSlug(sim.FinalStatus()), badgeTone: "success", verb: "pipeline.start", verbArgs: startArgs},
	} {
		c.itemKind, c.section = "cascade", "4-Level Override Cascade"
		b.add(c)
	}

	warnings := report.Warnings()
	if len(warnings) == 0 {
		b.add(pwItem{
			id: "lint-pass", itemKind: "lint", section: "Lint Checks",
			title: "All stage bindings & loop-backs valid", subtitle: fmt.Sprintf("%d stage(s) verified (%d skipped)", report.TotalStages(), report.SkippedStages()),
			badge: "Pass", badgeTone: "success", verb: "pipeline.conflicts",
		})
	}
	for i, w := range warnings {
		b.add(pwItem{
			id: fmt.Sprintf("lint-%d", i+1), itemKind: "lint", section: "Lint Checks",
			title: w, subtitle: "Review stage configuration before launching",
			badge: "Warning", badgeTone: "warning", verb: "pipeline.presets.seed",
		})
	}

	previewStages := report.Stages()
	for i, st := range previewStages {
		execLabel, execTone := executorDisplay(st.Executor())
		if st.Skipped() {
			execLabel, execTone = "Skipped", "muted"
		}
		nextTitle := "Complete"
		if i+1 < len(previewStages) {
			nextTitle = cmp.Or(previewStages[i+1].Title(), humanizeSlug(previewStages[i+1].Slug()))
		}
		title := cmp.Or(st.Title(), humanizeSlug(st.Slug()))
		stepper := title + " → " + nextTitle
		if loop := strings.TrimSpace(st.LoopBackTo()); loop != "" {
			stepper += " (fail ↩ " + humanizeSlug(loop) + ")"
		}
		actor := cmp.Or(strings.Trim(strings.Join([]string{p.resolveDisplayToken(st.AgentProfile()), p.resolveDisplayToken(st.Model())}, " / "), " /"), st.Action(), st.Command())
		var meta []string
		if len(st.CheckSchema()) > 0 {
			meta = append(meta, "Checks: "+strings.Join(st.CheckSchema(), ", "))
		}
		if st.SkipReason() != "" {
			meta = append(meta, "Skip: "+st.SkipReason())
		}
		b.add(pwItem{
			id: fmt.Sprintf("stage-preview-%d", i+1), itemKind: "phase", section: "Stage Transition Preview",
			title: fmt.Sprintf("%d. %s", st.Index()+1, title), subtitle: strings.Join(meta, " · "),
			badge: execLabel, badgeTone: execTone, secondaryBadge: actor, stepper: stepper,
			verb: "pipeline.start", verbArgs: startArgs,
		})
	}
	return b
}

func (p *Prototype) buildSettingsScreen() pwBuilder {
	b := p.newPWBuilder("settings", "Settings & Resource Gates", "Pipeline defaults, QA rules, and host disk, CPU, and worktree safety thresholds")
	b.addAction("act-set-seed", "Seed Defaults", "accent", "pipeline.presets.seed", nil)
	b.addAction("act-set-conflicts", "Check Conflicts", "info", "pipeline.conflicts", nil)
	b.addAction("act-set-runs", "Back to Runs", "muted", "route.open", values.Args{"view": "pipeline_workspace", "params": values.Map{"screen": "runs", "title": "Runs"}})

	var matched []values.Record
	for _, rec := range p.safeQuery(values.QuerySpec{Kind: "setting", SortBy: "key"}).Items() {
		if isPipelineSettingKey(strings.TrimSpace(rec.Field("key").DisplayText())) {
			matched = append(matched, rec)
		}
	}
	slices.SortFunc(matched, func(a, b values.Record) int {
		return strings.Compare(a.Field("key").DisplayText(), b.Field("key").DisplayText())
	})

	for i, rec := range matched {
		key := strings.TrimSpace(rec.Field("key").DisplayText())
		desc := strings.TrimSpace(rec.Field("description").DisplayText())
		valField := rec.Field("value")
		if boolVal, isBool := valField.AsBool(); isBool {
			b.add(pwItem{
				id: fmt.Sprintf("setting-%d", i+1), itemKind: "setting", section: "Pipeline Settings",
				title: key, subtitle: desc, badge: boolBadge(boolVal, "On", "Off"), badgeTone: boolTone(boolVal),
				hasCheck: true, checked: boolVal, verb: "record.prop.toggle",
				verbArgs: values.Args{"record": rec.Ref(), "field": "value", "on": true, "off": false},
			})
			continue
		}
		verb, verbArgs := "route.open", values.Args{"ref": rec.Ref()}
		if len(recordStringList(rec, "options")) > 0 {
			verb, verbArgs = "setting.cycleOption", values.Args{"key": key}
		}
		b.add(pwItem{
			id: fmt.Sprintf("setting-%d", i+1), itemKind: "setting", section: "Pipeline Settings",
			title: key, subtitle: desc, badge: cmp.Or(strings.TrimSpace(valField.DisplayText()), "default"),
			badgeTone: "info", verb: verb, verbArgs: verbArgs,
		})
	}

	autoPurge := p.settingsBool("pipeline.resources.autoPurgeWhenIdle", true)
	for _, g := range []pwItem{
		{id: "gate-disk-warn", title: "Disk Warning Threshold", subtitle: "Warn before launching worktrees when free disk drops below limit", badge: fmt.Sprintf("%d GB", p.settingsInt("pipeline.resources.warnFreeDiskGB", 30)), badgeTone: "warning", verb: "route.open", verbArgs: values.Args{"ref": values.Ref{Kind: "setting", ID: "pipeline.resources.warnFreeDiskGB"}}},
		{id: "gate-disk-block", title: "Disk Block Threshold", subtitle: "Gate new pipeline runs and worktrees below minimum free disk", badge: fmt.Sprintf("%d GB", p.settingsInt("pipeline.resources.minFreeDiskGB", 15)), badgeTone: "error", verb: "route.open", verbArgs: values.Args{"ref": values.Ref{Kind: "setting", ID: "pipeline.resources.minFreeDiskGB"}}},
		{id: "gate-cpu", title: "CPU Gate Limit", subtitle: "Hold heavy workers when host CPU reaches threshold", badge: fmt.Sprintf("%d%%", p.settingsInt("pipeline.resources.maxCPUPercent", 85)), badgeTone: "info", verb: "route.open", verbArgs: values.Args{"ref": values.Ref{Kind: "setting", ID: "pipeline.resources.maxCPUPercent"}}},
		{id: "gate-worktrees", title: "Max Active Worktrees", subtitle: "Maximum concurrent git worktrees managed by pipelines", badge: fmt.Sprintf("%d max", p.settingsInt("pipeline.resources.maxActiveWorktrees", 8)), badgeTone: "info", verb: "route.open", verbArgs: values.Args{"ref": values.Ref{Kind: "setting", ID: "pipeline.resources.maxActiveWorktrees"}}},
		{id: "gate-autopurge", title: "Auto-Purge Idle Caches", subtitle: "Purge stale cache paths automatically when disk is low and workers are idle", badge: boolBadge(autoPurge, "Enabled", "Disabled"), badgeTone: boolTone(autoPurge), hasCheck: true, checked: autoPurge, verb: "record.prop.toggle", verbArgs: values.Args{"record": values.Ref{Kind: "setting", ID: "pipeline.resources.autoPurgeWhenIdle"}, "field": "value", "on": true, "off": false}},
	} {
		g.itemKind, g.section = "setting", "Resource Gates"
		b.add(g)
	}
	return b
}
