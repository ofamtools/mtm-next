package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	pipelineNavKind    = "pipeline.nav"
	pipelineScreenKind = "pipeline.screen"
)

func (p *Prototype) registerPipelineWorkspaceProjections() {
	p.ui.RegisterCollectionProjection(pipelineNavKind, p.projectPipelineNav)
	p.ui.RegisterCollectionProjection(pipelineScreenKind, p.projectPipelineScreen)
}

type pipelineNavSpec struct {
	screen, section, label, subtitle string
	count                            int
	hasCount                         bool
}

func (p *Prototype) projectPipelineNav(_ values.Route, _ values.Record) (values.RecordSet, error) {
	runs := p.safeCount(pipeline.KindRun)
	qa := p.safeCount("checklist")
	ideas := p.safeCount("concept") + p.safeCount("task")
	queues := p.safeCount("queue") + p.safeCount("schedule")
	kits := p.safeCount(pipeline.KindConfig)
	pipes := p.safeCount(pipeline.KindPipeline)
	phases := p.safeCount(pipeline.KindStage)
	agents := p.safeCount("agent.profile")
	contexts := p.safeCount(pipeline.KindContextPreset)
	providers := p.safeCount("harness") + p.safeCount("model")
	_ = p.safeCount("setting")
	_ = p.safeCount("decision")

	specs := []pipelineNavSpec{
		{"runs", "Operations", "Runs", "Live runs, stage progress, QA gates & conflicts", runs, true},
		{"qa", "Operations", "QA Checklists", "1-by-1 verification checklists & punch lists", qa, true},
		{"ideas", "Operations", "Ideas & Tasks", "Refine raw concepts into scoped pipeline tasks", ideas, true},
		{"queues", "Operations", "Queues & Schedules", "Work queues, watch modes & recurring schedules", queues, true},
		{"kits", "Design & Config", "Launch Kits", "Playbooks, Runbooks, Blueprints & Profiles", kits, true},
		{"pipelines", "Design & Config", "Pipelines", "Ordered reusable stage topologies", pipes, true},
		{"phases", "Design & Config", "Phases", "Agent, deterministic & human QA building blocks", phases, true},
		{"agents", "Design & Config", "Agents", "Harness, model & reasoning profiles", agents, true},
		{"contexts", "Design & Config", "Context Presets", "Curated directories, tags & official-only bundles", contexts, true},
		{"providers", "Runtime & Tools", "Providers & Models", "Local AI harnesses, commands & context windows", providers, true},
		{"playground", "Runtime & Tools", "Playground", "4-level override cascade, lint & transition preview", 0, false},
		{"settings", "Runtime & Tools", "Settings & Gates", "Pipeline defaults & disk/CPU/worktree resource gates", 0, false},
	}

	rows := make([]values.Record, 0, len(specs))
	for _, spec := range specs {
		title := spec.label
		if spec.hasCount {
			title = fmt.Sprintf("%s (%d)", spec.label, spec.count)
		}
		target := pipelineWorkspaceRoute(spec.screen, spec.label, spec.subtitle)
		props := values.Map{
			"id": spec.screen, "screen": spec.screen, "section": spec.section,
			"title": title, "subtitle": spec.subtitle, "count": spec.count, "route": target,
		}
		rec := values.NewRecord(values.Ref{Kind: pipelineNavKind, ID: spec.screen}, values.Schema{}, props, nil, nil).
			WithDefaultRoute(target)
		rows = append(rows, rec)
	}
	return values.NewRecordSet(rows, p.reader), nil
}

func pipelineWorkspaceRoute(screen, title, subtitle string) values.Route {
	params := values.Map{"screen": screen, "title": title}
	if subtitle != "" {
		params["subtitle"] = subtitle
	}
	return values.Route{View: "pipeline_workspace", Params: params}
}

func (p *Prototype) projectPipelineScreen(route values.Route, _ values.Record) (values.RecordSet, error) {
	screen := strings.ToLower(strings.TrimSpace(values.Args(route.Params).String("screen", "runs")))
	var b pwBuilder
	switch screen {
	case "qa":
		b = p.buildQAScreen()
	case "ideas":
		b = p.buildIdeasScreen()
	case "queues":
		b = p.buildQueuesScreen()
	case "kits":
		b = p.buildKitsScreen()
	case "pipelines":
		b = p.buildPipelinesScreen()
	case "phases":
		b = p.buildPhasesScreen()
	case "agents":
		b = p.buildAgentsScreen()
	case "contexts":
		b = p.buildContextsScreen()
	case "providers":
		b = p.buildProvidersScreen()
	case "playground":
		b = p.buildPlaygroundScreen()
	case "settings":
		b = p.buildSettingsScreen()
	default:
		b = p.buildRunsScreen(route)
	}
	return values.NewRecordSet(b.rows, p.reader), nil
}

type pwItem struct {
	id, itemKind, section, title, subtitle, badge, badgeTone, secondaryBadge string
	checked, hasCheck                                                        bool
	meta, stepper, detail, verb                                              string
	verbArgs                                                                 values.Args
}

type pwBuilder struct {
	proto                               *Prototype
	screen, screenTitle, screenSubtitle string
	rows                                []values.Record
	seenRefs                            map[values.Ref]bool
}

func (p *Prototype) newPWBuilder(screen, title, subtitle string) pwBuilder {
	return pwBuilder{proto: p, screen: screen, screenTitle: title, screenSubtitle: subtitle, seenRefs: map[values.Ref]bool{}}
}

func (b *pwBuilder) add(item pwItem) {
	id := cmp.Or(strings.TrimSpace(item.id), fmt.Sprintf("%s-%d", b.screen, len(b.rows)+1))
	ref := values.Ref{Kind: pipelineScreenKind, ID: id}
	schema := values.Schema{}
	props := values.Map{}
	if item.itemKind != "action" && item.itemKind != "kpi" && b.proto != nil && b.proto.reader != nil {
		if targetRef, ok := pwBackingRef(item.verbArgs); ok && !b.seenRefs[targetRef] {
			if src, err := b.proto.reader.Load(targetRef); err == nil && !src.Ref().IsZero() {
				ref = src.Ref()
				schema = src.Schema()
				props = values.CopyJSONMap(src.Raw())
				b.seenRefs[targetRef] = true
			}
		}
	}
	props["screen"] = b.screen
	props["screenTitle"] = b.screenTitle
	props["screenSubtitle"] = b.screenSubtitle
	props["itemKind"] = cmp.Or(item.itemKind, "record")
	props["section"] = cmp.Or(item.section, "Items")
	props["title"] = b.proto.sanitizeText(item.title)
	props["subtitle"] = b.proto.sanitizeText(item.subtitle)
	props["badge"] = b.proto.sanitizeText(item.badge)
	props["badgeTone"] = item.badgeTone
	props["secondaryBadge"] = b.proto.sanitizeText(item.secondaryBadge)
	props["checked"] = item.checked
	props["hasCheck"] = item.hasCheck
	props["meta"] = b.proto.sanitizeText(item.meta)
	props["stepper"] = b.proto.sanitizeText(item.stepper)
	props["detail"] = b.proto.sanitizeText(item.detail)
	if ref.Kind == pipelineScreenKind {
		props["id"] = id
	}
	if item.verb != "" {
		props["action"] = values.Command{Verb: item.verb, Args: item.verbArgs}
	}
	var reader values.GraphReader
	if b.proto != nil {
		reader = b.proto.reader
	}
	b.rows = append(b.rows, values.NewRecord(ref, schema, props, reader, nil))
}

func pwBackingRef(args values.Args) (values.Ref, bool) {
	if args == nil {
		return values.Ref{}, false
	}
	for _, key := range []string{"ref", "record", "run", "item"} {
		if ref, ok := args.Ref(key); ok && !ref.IsZero() && ref.Kind != pipelineScreenKind && ref.Kind != pipelineNavKind {
			return ref, true
		}
	}
	switch list := args["ideas"].(type) {
	case []values.Ref:
		if len(list) == 1 && !list[0].IsZero() {
			return list[0], true
		}
	case []any:
		if len(list) == 1 {
			if ref, ok := (values.Args{"ref": list[0]}).Ref("ref"); ok && !ref.IsZero() {
				return ref, true
			}
		}
	}
	return values.Ref{}, false
}

func (b *pwBuilder) addAction(id, title, tone, verb string, args values.Args) {
	b.add(pwItem{id: id, itemKind: "action", section: "Actions", title: title, badgeTone: tone, verb: verb, verbArgs: args})
}

func (b *pwBuilder) addKPI(id, title string, value int, tone, subtitle string) {
	b.add(pwItem{id: id, itemKind: "kpi", section: "Overview", title: title, subtitle: subtitle, badge: strconv.Itoa(value), badgeTone: tone})
}

func (p *Prototype) safeQuery(spec values.QuerySpec) values.RecordSet {
	if p == nil || p.reader == nil {
		return values.RecordSet{}
	}
	set, err := p.reader.Query(spec)
	if err != nil {
		return values.RecordSet{}
	}
	return set
}

func (p *Prototype) safeCount(kind string) int {
	return p.safeQuery(values.QuerySpec{Kind: kind}).Len()
}

func (p *Prototype) settingsInt(key string, fallback int) int {
	if p == nil || p.settings == nil {
		return fallback
	}
	return p.settings.Int(key, fallback)
}

func (p *Prototype) settingsBool(key string, fallback bool) bool {
	if p == nil || p.settings == nil {
		return fallback
	}
	return p.settings.Bool(key, fallback)
}

func (p *Prototype) loadPipelineRuns() []pipeline.Run {
	if p.pipeline != nil {
		if runs, err := p.pipeline.ActiveRuns(); err == nil {
			return runs
		}
	}
	set := p.safeQuery(values.QuerySpec{Kind: pipeline.KindRun, SortBy: "updatedAt", Desc: true})
	out := make([]pipeline.Run, 0, set.Len())
	for _, rec := range set.Items() {
		out = append(out, pipeline.RunFromRecord(rec, nil, nil))
	}
	return out
}

// openDecisions lists the decisions still waiting on the owner, newest first.
func (p *Prototype) openDecisions() []values.Record {
	var out []values.Record
	for _, rec := range p.safeQuery(values.QuerySpec{Kind: "decision", SortBy: "updatedAt", Desc: true}).Items() {
		if st := strings.ToLower(strings.TrimSpace(rec.Field("status").DisplayText())); st == "" || st == "open" {
			out = append(out, rec)
		}
	}
	return out
}

func (p *Prototype) stageTitleIndex() map[string]string {
	idx := map[string]string{}
	for _, ph := range p.safeQuery(values.QuerySpec{Kind: pipeline.KindStage}).Items() {
		title := p.recordTitle(ph)
		if slug := strings.TrimSpace(ph.Field("slug").DisplayText()); slug != "" {
			idx[strings.ToLower(slug)] = title
		}
		idx[strings.ToLower(ph.Ref().ID)] = title
	}
	return idx
}

func (p *Prototype) resolveStageLabel(entry string, titleBySlug map[string]string) string {
	trimmed := strings.TrimSpace(entry)
	if trimmed == "" {
		return ""
	}
	if ref, ok := values.ParseRef(trimmed); ok {
		return p.refTitle(ref)
	}
	if title := titleBySlug[strings.ToLower(trimmed)]; title != "" {
		return title
	}
	return humanizeSlug(trimmed)
}

func (p *Prototype) resolvePhaseRecord(entry string, bySlug map[string]values.Record) (values.Record, bool) {
	trimmed := strings.TrimSpace(entry)
	if trimmed == "" {
		return values.Record{}, false
	}
	if ref, ok := values.ParseRef(trimmed); ok && p.reader != nil {
		if rec, err := p.reader.Load(ref); err == nil {
			return rec, true
		}
	}
	rec, ok := bySlug[trimmed]
	return rec, ok
}

func (p *Prototype) recordTitle(rec values.Record) string { return p.sanitizeText(rec.HumanTitle()) }

func (p *Prototype) recordTitleIfPresent(rec values.Record) string {
	if rec.Ref().IsZero() {
		return ""
	}
	return p.recordTitle(rec)
}

func (p *Prototype) refTitle(ref values.Ref) string {
	if ref.IsZero() {
		return ""
	}
	if p != nil && p.reader != nil {
		if rec, err := p.reader.Load(ref); err == nil {
			return p.sanitizeText(rec.HumanTitle())
		}
	}
	return humanizeSlug(ref.ID)
}

func (p *Prototype) fieldRefTitle(rec values.Record, field string) string {
	if rec.Ref().IsZero() {
		return ""
	}
	f := rec.Field(field)
	if ref, ok := f.AsRef(); ok && !ref.IsZero() {
		return p.refTitle(ref)
	}
	return p.resolveDisplayToken(f.DisplayText())
}

func (p *Prototype) resolveDisplayToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if ref, ok := p.parseKnownRef(trimmed); ok {
		return p.refTitle(ref)
	}
	return p.sanitizeText(trimmed)
}

func (p *Prototype) sanitizeText(s string) string {
	if !strings.Contains(s, ":") {
		return s
	}
	fields := strings.Fields(s)
	changed := false
	for i, tok := range fields {
		lead := strings.TrimLeft(tok, "`\"'([")
		prefix := tok[:len(tok)-len(lead)]
		core := strings.TrimRight(lead, "`\"')],.;!?")
		suffix := lead[len(core):]
		if ref, ok := p.parseKnownRef(core); ok {
			fields[i] = prefix + p.refTitle(ref) + suffix
			changed = true
		}
	}
	if !changed {
		return s
	}
	return strings.Join(fields, " ")
}

func (p *Prototype) parseKnownRef(tok string) (values.Ref, bool) {
	if tok == "" || strings.Contains(tok, "://") {
		return values.Ref{}, false
	}
	ref, ok := values.ParseRef(tok)
	if !ok || ref.Kind == "" || ref.ID == "" || ref.Kind[0] < 'a' || ref.Kind[0] > 'z' {
		return values.Ref{}, false
	}
	if p != nil && p.reader != nil {
		if _, exists := p.reader.Schema(ref.Kind); exists {
			return ref, true
		}
	}
	switch ref.Kind {
	case pipeline.KindRun, pipeline.KindStep, pipeline.KindStage, pipeline.KindPipeline,
		pipeline.KindConfig, pipeline.KindContextPreset, "agent.profile", "checklist",
		"checklist_item", "task", "project", "lane", "pane", "concept", "decision", "question",
		"queue", "schedule", "harness", "model", "setting", "document", "note", "tag":
		return ref, true
	}
	return values.Ref{}, false
}

func formatRunStepper(run pipeline.Run) string {
	stages, slugs := run.Stages(), run.StageSlugs()
	n := cmp.Or(len(stages), len(slugs))
	if n == 0 {
		return ""
	}
	cur := run.CurrentStageIndex()
	done := run.IsDone()
	parts := make([]string, 0, n)
	for i := 0; i < n; i++ {
		label := ""
		if i < len(stages) {
			label = cmp.Or(strings.TrimSpace(stages[i].Title()), humanizeSlug(stages[i].Slug()))
		} else {
			label = humanizeSlug(slugs[i])
		}
		glyph := "○"
		switch {
		case done || i < cur:
			glyph = "✓"
		case i == cur:
			glyph = "●"
			if run.IsFailed() {
				glyph = "✕"
			}
		}
		parts = append(parts, glyph+" "+label)
	}
	return strings.Join(parts, " → ")
}

func stageSpecFromPhaseRecord(rec values.Record) pipeline.StageSpec {
	return pipeline.StageSpec{
		Ref: rec.Ref(), Slug: strings.TrimSpace(rec.Field("slug").DisplayText()),
		Title: rec.HumanTitle(), Executor: cmp.Or(strings.TrimSpace(rec.Field("executor").DisplayText()), pipeline.ExecutorAgent),
		BasePrompt:       strings.TrimSpace(rec.Field("basePrompt").DisplayText()),
		DefaultAgent:     strings.TrimSpace(rec.Field("defaultAgent").DisplayText()),
		RecommendedModel: strings.TrimSpace(rec.Field("recommendedModel").DisplayText()),
		DefaultContexts:  recordStringList(rec, "defaultContexts"),
		Command:          strings.TrimSpace(rec.Field("command").DisplayText()),
		Action:           strings.TrimSpace(rec.Field("action").DisplayText()),
		CheckSchema:      recordStringList(rec, "checkSchema"),
		LoopBackTo:       strings.TrimSpace(rec.Field("loopBackTo").DisplayText()),
		LockArtifacts:    recordStringList(rec, "lockArtifacts"),
	}
}

func decodeStageOverrideMap(raw string) map[string]pipeline.StageOverride {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		var out map[string]pipeline.StageOverride
		if json.Unmarshal([]byte(trimmed), &out) == nil {
			return out
		}
	}
	return nil
}

func countJSONMapKeys(raw string) int {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		var m map[string]any
		if json.Unmarshal([]byte(trimmed), &m) == nil {
			return len(m)
		}
	}
	return 0
}

func recordStringList(rec values.Record, field string) []string {
	switch v := rec.Field(field).Value.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			var out []string
			for _, part := range strings.Split(trimmed, ",") {
				if p := strings.TrimSpace(part); p != "" {
					out = append(out, p)
				}
			}
			return out
		}
	}
	return nil
}

func isPipelineSettingKey(key string) bool {
	return strings.HasPrefix(key, "pipeline.") || strings.HasPrefix(key, "pipelines.") ||
		strings.HasPrefix(key, "pipeline_config.") || strings.HasPrefix(key, "pipeline_playground.")
}

func runStatusDisplay(status string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case pipeline.RunStatusRunning:
		return "Running", "accent"
	case pipeline.RunStatusAwaitingQA:
		return "Awaiting QA", "warning"
	case pipeline.RunStatusDone:
		return humanizeSlug(status), "success"
	case pipeline.RunStatusFailed:
		return humanizeSlug(status), "error"
	case pipeline.RunStatusPaused:
		return "Paused", "warning"
	default:
		return cmp.Or(humanizeSlug(status), "Unknown"), "muted"
	}
}

func executorDisplay(exec string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(exec)) {
	case pipeline.ExecutorAgent:
		return "Agent", "accent"
	case pipeline.ExecutorDeterministic:
		return "Deterministic", "info"
	case pipeline.ExecutorHumanQA, "human":
		return "Human QA", "warning"
	case pipeline.ExecutorAction:
		return "Action", "success"
	default:
		return cmp.Or(humanizeSlug(exec), "Agent"), "muted"
	}
}

func statusTone(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "done", "completed", "merged", "active":
		return "success"
	case "running", "in_progress":
		return "accent"
	case "blocked", "failed", "error":
		return "error"
	case "review", "waiting", "pending":
		return "warning"
	default:
		return "muted"
	}
}

func formatContextWindow(raw string) string {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return ""
	}
	if n >= 1000000 {
		return fmt.Sprintf("%.1fM ctx", float64(n)/1000000)
	}
	if n >= 1000 {
		return fmt.Sprintf("%dk ctx", n/1000)
	}
	return fmt.Sprintf("%d ctx", n)
}

func humanizeSlug(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	parts := strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(s))
	for i, part := range parts {
		switch strings.ToLower(part) {
		case "qa":
			parts[i] = "QA"
		case "tdd":
			parts[i] = "TDD"
		default:
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return strings.Join(parts, " ")
}

func truncateLine(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes || maxRunes <= 1 {
		return s
	}
	return string(runes[:maxRunes-1]) + "…"
}

func boolBadge(v bool, on, off string) string {
	if v {
		return on
	}
	return off
}

func boolTone(v bool) string {
	if v {
		return "success"
	}
	return "muted"
}

func toneIfPos(n int, tone string) string {
	if n > 0 {
		return tone
	}
	return "muted"
}

func (p *Prototype) workspaceRuns(routes ...values.Route) []pipeline.Run {
	runs := p.loadPipelineRuns()
	if len(routes) == 0 {
		return runs
	}
	args := values.Args(routes[0].Params)
	return slices.DeleteFunc(runs, func(run pipeline.Run) bool {
		for _, key := range []string{"task", "project"} {
			ref, ok := args.Ref(key)
			if !ok {
				raw := strings.TrimSpace(args.String(key, ""))
				if raw == "" {
					continue
				}
				ref = values.Ref{Kind: key, ID: raw}
			}
			if key == "task" && !slices.Contains(run.TaskRefs(), ref) {
				return true
			}
			if key == "project" && run.ProjectRef() != ref {
				return true
			}
		}
		return false
	})
}

func (p *Prototype) workspaceActorLabels(run pipeline.Run) []string {
	labels := []string{}
	lane := run.LaneRef()
	if step, ok := run.CurrentStep(); ok {
		if agent := step.AgentProfile(); agent != "" {
			ref, ok := values.ParseRef(agent)
			if !ok {
				ref = values.Ref{Kind: "agent.profile", ID: agent}
			}
			labels = append(labels, "Agent: "+p.refTitle(ref))
		}
		if !step.LaneRef().IsZero() {
			lane = step.LaneRef()
		}
		status := "Not attached"
		if ref := step.PaneRef(); !ref.IsZero() {
			status = "Unknown"
			if rec, err := p.reader.Load(ref); err == nil {
				status = cmp.Or(humanizeSlug(rec.Field("runStatus").DisplayText()), status)
			}
		}
		labels = append(labels, "Pane: "+status)
	}
	if !lane.IsZero() {
		labels = append(labels, "Lane: "+p.refTitle(lane))
	}
	docs, _ := p.reader.Related(run.Ref(), "document")
	labels = append(labels, fmt.Sprintf("%d documents", len(docs)))
	return labels
}

func (p *Prototype) workspaceDecisions(runs []pipeline.Run) []values.Record {
	scope := map[values.Ref]bool{}
	for _, run := range runs {
		if run.IsDone() || run.IsFailed() || run.Status() == pipeline.RunStatusCancelled {
			continue
		}
		scope[run.Ref()] = true
		if !run.LaneRef().IsZero() {
			scope[run.LaneRef()] = true
		}
		for _, step := range run.Steps() {
			if !step.LaneRef().IsZero() {
				scope[step.LaneRef()] = true
			}
			if !step.PaneRef().IsZero() {
				scope[step.PaneRef()] = true
			}
		}
		for _, kind := range []string{"lane", "pane"} {
			related, _ := p.reader.Related(run.Ref(), kind)
			for _, rec := range related {
				scope[rec.Ref()] = true
			}
		}
	}
	linked := map[values.Ref]bool{}
	for ref := range scope {
		decisions, _ := p.reader.Related(ref, "decision")
		for _, q := range decisions {
			linked[q.Ref()] = true
		}
	}
	out := []values.Record{}
	for _, q := range p.openDecisions() {
		if linked[q.Ref()] {
			out = append(out, q)
		}
	}
	return out
}
