package pipeline

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// DefaultRepeatStopCount bounds consecutive identical loop-back retries in a dry-run simulation.
const DefaultRepeatStopCount = 3

// PlaygroundSpec supplies inputs for side-effect-free pipeline preview and simulation.
type PlaygroundSpec struct {
	Title             string                   `json:"title,omitempty"`
	Stages            []StageSpec              `json:"stages,omitempty"`
	PipelineOverrides map[string]StageOverride `json:"pipelineOverrides,omitempty"`
	ConfigOverrides   map[string]StageOverride `json:"configOverrides,omitempty"`
	RunOverrides      map[string]StageOverride `json:"runOverrides,omitempty"`
	DefaultAgent      string                   `json:"defaultAgent,omitempty"`
	DefaultModel      string                   `json:"defaultModel,omitempty"`
	DefaultContexts   []string                 `json:"defaultContexts,omitempty"`
	RequireQA         bool                     `json:"requireQA,omitempty"`
	SampleInput       string                   `json:"sampleInput,omitempty"`
	OwnedGlobs        []string                 `json:"ownedGlobs,omitempty"`
	TouchedFiles      []string                 `json:"touchedFiles,omitempty"`
	ActiveRuns        []Run                    `json:"activeRuns,omitempty"`
	MaxRepeatLoops    int                      `json:"maxRepeatLoops,omitempty"`
}

// PlaygroundStagePreview is a sealed, immutable preview of one resolved stage in the playground.
type PlaygroundStagePreview struct {
	index                     int
	stage                     ResolvedStage
	promptPreview, skipReason string
	skipped                   bool
}

func (p PlaygroundStagePreview) Index() int               { return p.index }
func (p PlaygroundStagePreview) Slug() string             { return p.stage.Slug() }
func (p PlaygroundStagePreview) Title() string            { return p.stage.Title() }
func (p PlaygroundStagePreview) Executor() string         { return p.stage.Executor() }
func (p PlaygroundStagePreview) AgentProfile() string     { return p.stage.AgentProfile() }
func (p PlaygroundStagePreview) Model() string            { return p.stage.Model() }
func (p PlaygroundStagePreview) ContextPresets() []string { return p.stage.ContextPresets() }
func (p PlaygroundStagePreview) Command() string          { return p.stage.Command() }
func (p PlaygroundStagePreview) Action() string           { return p.stage.Action() }
func (p PlaygroundStagePreview) PromptPreview() string    { return p.promptPreview }
func (p PlaygroundStagePreview) CheckSchema() []string    { return p.stage.CheckSchema() }
func (p PlaygroundStagePreview) LoopBackTo() string       { return p.stage.LoopBackTo() }
func (p PlaygroundStagePreview) Enabled() bool            { return p.stage.Enabled() }
func (p PlaygroundStagePreview) Skipped() bool            { return p.skipped }
func (p PlaygroundStagePreview) SkipReason() string       { return p.skipReason }

// PlaygroundReport is a sealed dry-run cascade preview with diagnostics and conflict visibility.
type PlaygroundReport struct {
	title, markdown string
	requireQA       bool
	skippedStages   int
	stages          []PlaygroundStagePreview
	warnings        []string
	conflicts       ConflictReport
}

func (r PlaygroundReport) Title() string                    { return r.title }
func (r PlaygroundReport) RequireQA() bool                  { return r.requireQA }
func (r PlaygroundReport) Stages() []PlaygroundStagePreview { return slices.Clone(r.stages) }
func (r PlaygroundReport) TotalStages() int                 { return len(r.stages) }
func (r PlaygroundReport) SkippedStages() int               { return r.skippedStages }
func (r PlaygroundReport) Warnings() []string               { return slices.Clone(r.warnings) }
func (r PlaygroundReport) Conflicts() ConflictReport        { return r.conflicts }
func (r PlaygroundReport) Markdown() string                 { return r.markdown }

// SimulationTraceStep is a sealed record of one simulated stage execution or transition.
type SimulationTraceStep struct {
	sequence, stageIndex, attempt                                             int
	stageSlug, stageTitle, executor, outcome, checkStatus, nextStage, summary string
}

func (s SimulationTraceStep) Sequence() int       { return s.sequence }
func (s SimulationTraceStep) StageIndex() int     { return s.stageIndex }
func (s SimulationTraceStep) StageSlug() string   { return s.stageSlug }
func (s SimulationTraceStep) StageTitle() string  { return s.stageTitle }
func (s SimulationTraceStep) Attempt() int        { return s.attempt }
func (s SimulationTraceStep) Executor() string    { return s.executor }
func (s SimulationTraceStep) Outcome() string     { return s.outcome }
func (s SimulationTraceStep) CheckStatus() string { return s.checkStatus }
func (s SimulationTraceStep) NextStage() string   { return s.nextStage }
func (s SimulationTraceStep) Summary() string     { return s.summary }

// SimulationReport is a sealed dry-run execution trace produced by SimulatePlayground.
type SimulationReport struct {
	title, finalStatus, breakerReason, markdown string
	steps                                       []SimulationTraceStep
	breakerTripped                              bool
	warnings                                    []string
}

func (r SimulationReport) Title() string                { return r.title }
func (r SimulationReport) FinalStatus() string          { return r.finalStatus }
func (r SimulationReport) Steps() []SimulationTraceStep { return slices.Clone(r.steps) }
func (r SimulationReport) StepCount() int               { return len(r.steps) }
func (r SimulationReport) BreakerTripped() bool         { return r.breakerTripped }
func (r SimulationReport) BreakerReason() string        { return r.breakerReason }
func (r SimulationReport) Warnings() []string           { return slices.Clone(r.warnings) }
func (r SimulationReport) Markdown() string             { return r.markdown }

// PreviewPlayground runs the 4-level ResolvePlan cascade without side effects, checks stage
// wiring and active-run conflicts, and formats a scannable Markdown preview.
func PreviewPlayground(spec PlaygroundSpec) PlaygroundReport {
	title := cmp.Or(strings.TrimSpace(spec.Title), "Pipeline Playground")
	resolved := resolvePlaygroundStages(spec)
	var warnings []string
	if len(resolved) == 0 {
		warnings = append(warnings, "no stages configured")
	}
	bySlug := make(map[string]ResolvedStage, len(resolved))
	for i, st := range resolved {
		if st.Slug() == "" {
			warnings = append(warnings, fmt.Sprintf("stage #%d has empty slug", i+1))
		} else {
			if _, dup := bySlug[st.Slug()]; dup {
				warnings = append(warnings, fmt.Sprintf("duplicate stage slug %q", st.Slug()))
			}
			bySlug[st.Slug()] = st
		}
	}
	previews := make([]PlaygroundStagePreview, 0, len(resolved))
	skippedCount := 0
	for i, st := range resolved {
		skipped, reason := stageSkipState(st, spec.RequireQA)
		if skipped {
			skippedCount++
		}
		warnings = append(warnings, stageWarnings(st, skipped, bySlug)...)
		previews = append(previews, PlaygroundStagePreview{i, st, assemblePromptPreview(st, spec.SampleInput), reason, skipped})
	}
	conflicts, conflictWarnings := previewPlaygroundConflicts(title, spec, resolved)
	report := PlaygroundReport{title: title, requireQA: spec.RequireQA, skippedStages: skippedCount, stages: previews, warnings: append(warnings, conflictWarnings...), conflicts: conflicts}
	report.markdown = formatPlaygroundMarkdown(report)
	return report
}

// SimulatePlayground dry-runs stage transitions against checks without mutating any store or repo.
func SimulatePlayground(spec PlaygroundSpec, checks []StepCheck) SimulationReport {
	title := cmp.Or(strings.TrimSpace(spec.Title), "Pipeline Playground")
	resolved := resolvePlaygroundStages(spec)
	if len(resolved) == 0 {
		rep := SimulationReport{title: title, finalStatus: RunStatusFailed, warnings: []string{"no stages configured"}}
		rep.markdown = formatSimulationMarkdown(rep)
		return rep
	}
	limit, attempts, repeatLoops := cmp.Or(spec.MaxRepeatLoops, DefaultRepeatStopCount), map[string]int{}, map[string]int{}
	if limit < 0 {
		limit = DefaultRepeatStopCount
	}
	var trace []SimulationTraceStep
	var warnings []string
	breakerTripped, breakerReason, finalStatus := false, "", RunStatusDone
	appendStep := func(idx int, st ResolvedStage, att int, out, chk, next, sum string) {
		trace = append(trace, SimulationTraceStep{len(trace) + 1, idx, att, st.Slug(), st.Title(), st.Executor(), out, chk, next, sum})
	}

	for stageIdx, checkIdx := 0, 0; stageIdx < len(resolved); {
		st := resolved[stageIdx]
		if skipped, reason := stageSkipState(st, spec.RequireQA); skipped {
			appendStep(stageIdx, st, 0, StepStatusSkipped, "", nextActiveSlug(resolved, stageIdx+1, spec.RequireQA), reason)
			stageIdx++
			continue
		}
		attempts[st.Slug()]++
		attempt := attempts[st.Slug()]
		if checkIdx >= len(checks) {
			out, status, sum := StepStatusPending, RunStatusRunning, "awaiting next StepCheck"
			if st.IsQA() {
				out, status, sum = RunStatusAwaitingQA, RunStatusAwaitingQA, "paused for 1-by-1 human QA"
			}
			appendStep(stageIdx, st, attempt, out, "", "", sum)
			finalStatus = status
			break
		}
		check := checks[checkIdx]
		checkIdx++
		valErr := check.Validate(st.CheckSchema())
		checkStatus := normalizeCheckStatus(check.OverallStatus)
		if valErr != nil {
			warnings = append(warnings, fmt.Sprintf("stage %q attempt %d: %v", st.Slug(), attempt, valErr))
		}
		if valErr == nil && check.Passed() {
			for k := range repeatLoops {
				if strings.HasPrefix(k, st.Slug()+"->") {
					delete(repeatLoops, k)
				}
			}
			appendStep(stageIdx, st, attempt, StepStatusPassed, checkStatus, nextActiveSlug(resolved, stageIdx+1, spec.RequireQA), check.summaryText())
			stageIdx++
			continue
		}
		summary := check.summaryText()
		if valErr != nil {
			summary = valErr.Error()
		}
		targetIdx := findStageIndex(resolved, st.LoopBackTo())
		if targetIdx < 0 || !resolved[targetIdx].Enabled() {
			appendStep(stageIdx, st, attempt, StepStatusFailed, checkStatus, "", summary)
			finalStatus = RunStatusFailed
			break
		}
		targetSlug := resolved[targetIdx].Slug()
		loopKey := st.Slug() + "->" + targetSlug
		repeatLoops[loopKey]++
		if repeatLoops[loopKey] >= limit {
			breakerTripped, breakerReason = true, fmt.Sprintf("repeat loop %s reached safety limit (%d)", loopKey, limit)
			appendStep(stageIdx, st, attempt, "breaker_tripped", checkStatus, targetSlug, breakerReason)
			finalStatus = RunStatusPaused
			break
		}
		appendStep(stageIdx, st, attempt, StepStatusFailed, checkStatus, targetSlug, summary)
		stageIdx = targetIdx
	}
	rep := SimulationReport{title: title, finalStatus: finalStatus, breakerReason: breakerReason, steps: trace, breakerTripped: breakerTripped, warnings: warnings}
	rep.markdown = formatSimulationMarkdown(rep)
	return rep
}

func resolvePlaygroundStages(spec PlaygroundSpec) []ResolvedStage {
	return ResolvePlan(spec.Stages, spec.PipelineOverrides, StageOverride{AgentProfile: spec.DefaultAgent, Model: spec.DefaultModel, ContextPresets: spec.DefaultContexts}, spec.ConfigOverrides, spec.RunOverrides)
}

func stageSkipState(st ResolvedStage, requireQA bool) (bool, string) {
	if !st.Enabled() {
		return true, "disabled"
	}
	if st.IsQA() && !requireQA {
		return true, "requireQA=false"
	}
	return false, ""
}

func stageWarnings(st ResolvedStage, skipped bool, bySlug map[string]ResolvedStage) []string {
	var out []string
	slug := st.Slug()
	if target := st.LoopBackTo(); target != "" {
		if dst, ok := bySlug[target]; !ok {
			out = append(out, fmt.Sprintf("stage %q loopBackTo %q does not match any stage", slug, target))
		} else if !dst.Enabled() {
			out = append(out, fmt.Sprintf("stage %q loopBackTo %q targets a disabled stage", slug, target))
		}
	}
	if skipped {
		return out
	}
	switch strings.ToLower(st.Executor()) {
	case ExecutorAgent:
		if st.AgentProfile() == "" {
			out = append(out, fmt.Sprintf("stage %q (agent) has no agent profile", slug))
		}
		if st.BasePrompt() == "" {
			out = append(out, fmt.Sprintf("stage %q (agent) has an empty prompt", slug))
		}
	case ExecutorDeterministic, ExecutorAction:
		if st.Command() == "" && st.Action() == "" {
			out = append(out, fmt.Sprintf("stage %q (%s) has neither command nor action", slug, st.Executor()))
		}
	case ExecutorHumanQA, "human":
	default:
		out = append(out, fmt.Sprintf("stage %q has unknown executor %q", slug, st.Executor()))
	}
	return out
}

func assemblePromptPreview(st ResolvedStage, sampleInput string) string {
	prompt, sample := strings.TrimSpace(st.BasePrompt()), strings.TrimSpace(sampleInput)
	if prompt == "" && sample != "" && strings.EqualFold(st.Executor(), ExecutorAgent) {
		return "## Sample Input\n" + sample
	}
	if prompt == "" || sample == "" {
		return prompt
	}
	return prompt + "\n\n## Sample Input\n" + sample
}

func previewPlaygroundConflicts(title string, spec PlaygroundSpec, stages []ResolvedStage) (ConflictReport, []string) {
	if len(spec.ActiveRuns) == 0 || (len(spec.TouchedFiles) == 0 && len(spec.OwnedGlobs) == 0) {
		return ConflictReport{}, nil
	}
	previewRef := values.Ref{Kind: KindRun, ID: "playground-preview"}
	rec := values.NewRecord(previewRef, values.Schema{Kind: KindRun}, values.Map{"title": title, "runStatus": RunStatusRunning, "touchedFiles": normalizePathList(spec.TouchedFiles), "ownedGlobs": normalizePathList(spec.OwnedGlobs)}, nil, nil)
	report := CheckConflicts(append([]Run{RunFromRecord(rec, stages, nil)}, spec.ActiveRuns...))
	var warnings []string
	for _, c := range report.ConflictsFor(previewRef) {
		if len(c.Files) > 0 {
			warnings = append(warnings, fmt.Sprintf("file conflict with %s: %s", c.Other(previewRef), strings.Join(c.Files, ", ")))
		} else if len(c.Globs) > 0 {
			warnings = append(warnings, fmt.Sprintf("glob overlap with %s: %s", c.Other(previewRef), strings.Join(c.Globs, ", ")))
		}
	}
	return report, warnings
}

func nextActiveSlug(stages []ResolvedStage, from int, requireQA bool) string {
	for i := from; i < len(stages); i++ {
		if skipped, _ := stageSkipState(stages[i], requireQA); !skipped {
			return stages[i].Slug()
		}
	}
	return "done"
}

func formatPlaygroundMarkdown(r PlaygroundReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Pipeline Playground: %s\n\n- **Stages:** %d (%d skipped)\n- **Require QA:** %t\n- **Warnings:** %d\n- **Conflicts:** %d\n", r.Title(), r.TotalStages(), r.SkippedStages(), r.RequireQA(), len(r.Warnings()), len(r.Conflicts().AllConflicts()))
	if r.TotalStages() > 0 {
		b.WriteString("\n| # | Stage | Executor | Agent / Model | Status |\n| --- | --- | --- | --- | --- |\n")
		for _, st := range r.Stages() {
			status := "active"
			if st.Skipped() {
				status = "skipped (" + st.SkipReason() + ")"
			}
			actor := cmp.Or(strings.Trim(strings.Join([]string{st.AgentProfile(), st.Model()}, " / "), " /"), st.Action(), st.Command(), "—")
			fmt.Fprintf(&b, "| %d | `%s` | `%s` | %s | %s |\n", st.Index()+1, st.Slug(), st.Executor(), actor, status)
		}
	}
	if warnings := r.Warnings(); len(warnings) > 0 {
		b.WriteString("\n## Warnings\n- " + strings.Join(warnings, "\n- "))
	}
	return strings.TrimRight(b.String(), "\n")
}

func formatSimulationMarkdown(r SimulationReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Simulation: %s\n\n- **Final Status:** `%s`\n- **Steps:** %d\n", r.Title(), r.FinalStatus(), r.StepCount())
	if r.BreakerTripped() {
		fmt.Fprintf(&b, "- **Safety Breaker:** %s\n", r.BreakerReason())
	}
	if steps := r.Steps(); len(steps) > 0 {
		b.WriteString("\n| # | Stage | Attempt | Outcome | Next |\n| --- | --- | --- | --- | --- |\n")
		for _, step := range steps {
			fmt.Fprintf(&b, "| %d | `%s` | %d | `%s` | `%s` |\n", step.Sequence(), step.StageSlug(), step.Attempt(), step.Outcome(), cmp.Or(step.NextStage(), "—"))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
