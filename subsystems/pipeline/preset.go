package pipeline

import (
	"encoding/json"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// ResolvedStage is an immutable snapshot produced by layering
// pipeline.phase -> pipeline -> pipeline.config -> pipeline.run overrides.
type ResolvedStage struct {
	stageRef       values.Ref
	slug           string
	title          string
	executor       string
	basePrompt     string
	agentProfile   string
	model          string
	contextPresets []string
	command        string
	action         string
	checkSchema    []string
	loopBackTo     string
	lockArtifacts  []string
	timeoutSec     int
	enabled        bool
}

// StageRef identifies the source pipeline.phase record, if loaded from the graph.
func (s ResolvedStage) StageRef() values.Ref { return s.stageRef }

// Slug returns the stage's stable identifier.
func (s ResolvedStage) Slug() string { return s.slug }

// Title returns the human-readable stage title.
func (s ResolvedStage) Title() string { return s.title }

// Executor returns the stage execution mode (agent, deterministic, human_qa, action).
func (s ResolvedStage) Executor() string { return s.executor }

// BasePrompt returns the resolved prompt template for this stage.
func (s ResolvedStage) BasePrompt() string { return s.basePrompt }

// AgentProfile returns the resolved agent profile slug or ref.
func (s ResolvedStage) AgentProfile() string { return s.agentProfile }

// Model returns the resolved model identifier.
func (s ResolvedStage) Model() string { return s.model }

// ContextPresets returns a copy of the resolved context preset slugs.
func (s ResolvedStage) ContextPresets() []string { return slices.Clone(s.contextPresets) }

// Command returns the deterministic shell command configured for this stage.
func (s ResolvedStage) Command() string { return s.command }

// Action returns the registered action name configured for this stage.
func (s ResolvedStage) Action() string { return s.action }

// CheckSchema returns a copy of the required StepCheck item names.
func (s ResolvedStage) CheckSchema() []string { return slices.Clone(s.checkSchema) }

// LoopBackTo returns the target stage slug to re-enter when this stage fails.
func (s ResolvedStage) LoopBackTo() string { return s.loopBackTo }

// LockArtifacts returns a copy of the artifact glob patterns locked by this stage.
func (s ResolvedStage) LockArtifacts() []string { return slices.Clone(s.lockArtifacts) }

// TimeoutSec returns the stage timeout in seconds.
func (s ResolvedStage) TimeoutSec() int { return s.timeoutSec }

// Enabled reports whether this stage participates in the run.
func (s ResolvedStage) Enabled() bool { return s.enabled }

// IsQA reports whether this stage represents a human QA verification gate.
func (s ResolvedStage) IsQA() bool {
	if strings.EqualFold(strings.TrimSpace(s.executor), ExecutorHumanQA) {
		return true
	}
	slug := strings.ToLower(strings.TrimSpace(s.slug))
	return slug == "qa" || slug == "human_qa" || slug == "pre-merge-qa" || slug == "pre_merge_qa"
}

// ToSpec projects the resolved stage back into a serializable StageSpec snapshot.
func (s ResolvedStage) ToSpec() StageSpec {
	enabled := s.enabled
	return StageSpec{
		Ref:              s.stageRef,
		Slug:             s.slug,
		Title:            s.title,
		Executor:         s.executor,
		BasePrompt:       s.basePrompt,
		DefaultAgent:     s.agentProfile,
		RecommendedModel: s.model,
		DefaultContexts:  slices.Clone(s.contextPresets),
		Command:          s.command,
		Action:           s.action,
		CheckSchema:      slices.Clone(s.checkSchema),
		LoopBackTo:       s.loopBackTo,
		LockArtifacts:    slices.Clone(s.lockArtifacts),
		TimeoutSec:       s.timeoutSec,
		Enabled:          &enabled,
	}
}

// ResolveStage deterministically layers zero or more override levels
// (pipeline -> pipeline.config -> pipeline.run) onto a base StageSpec without mutating base.
func ResolveStage(base StageSpec, overrides ...StageOverride) ResolvedStage {
	enabled := true
	if base.Enabled != nil {
		enabled = *base.Enabled
	}
	resolved := ResolvedStage{
		stageRef:       base.Ref,
		slug:           strings.TrimSpace(base.Slug),
		title:          strings.TrimSpace(base.Title),
		executor:       strings.TrimSpace(base.Executor),
		basePrompt:     strings.TrimSpace(base.BasePrompt),
		agentProfile:   strings.TrimSpace(base.DefaultAgent),
		model:          strings.TrimSpace(base.RecommendedModel),
		contextPresets: dedupeStrings(base.DefaultContexts),
		command:        strings.TrimSpace(base.Command),
		action:         strings.TrimSpace(base.Action),
		checkSchema:    dedupeStrings(base.CheckSchema),
		loopBackTo:     strings.TrimSpace(base.LoopBackTo),
		lockArtifacts:  dedupeStrings(base.LockArtifacts),
		timeoutSec:     base.TimeoutSec,
		enabled:        enabled,
	}
	if resolved.title == "" {
		resolved.title = resolved.slug
	}
	if resolved.executor == "" {
		resolved.executor = ExecutorAgent
	}
	for _, ov := range overrides {
		resolved = applyOverride(resolved, ov)
	}
	return resolved
}

// ResolvePlan resolves an ordered slice of stages through all 4 cascade levels:
// pipeline.phase (base) -> pipeline -> pipeline.config (defaults + overrides) -> pipeline.run.
func ResolvePlan(
	stages []StageSpec,
	pipelineOverrides map[string]StageOverride,
	configDefaults StageOverride,
	configOverrides map[string]StageOverride,
	runOverrides map[string]StageOverride,
) []ResolvedStage {
	return resolvePlanLayers(stages, pipelineOverrides, configDefaults, configOverrides, StageOverride{}, runOverrides)
}

// resolvePlanLayers is ResolvePlan with a run-level defaults layer between the config
// layers and the per-stage run overrides. Agent and model defaults (config and run) apply
// to agent stages only; default contexts are additive.
func resolvePlanLayers(
	stages []StageSpec,
	pipelineOverrides map[string]StageOverride,
	configDefaults StageOverride,
	configOverrides map[string]StageOverride,
	runDefaults StageOverride,
	runOverrides map[string]StageOverride,
) []ResolvedStage {
	out := make([]ResolvedStage, 0, len(stages))
	for _, base := range stages {
		slug := strings.TrimSpace(base.Slug)
		cfgBase, runBase := configDefaults, runDefaults
		if len(cfgBase.ContextPresets) > 0 {
			cfgBase.ContextPresets = mergeUniqueStrings(cfgBase.ContextPresets, base.DefaultContexts)
		}
		layered := func(cfg, run StageOverride, withRun bool) ResolvedStage {
			layers := []StageOverride{pipelineOverrides["*"], pipelineOverrides[slug], cfg, configOverrides["*"], configOverrides[slug]}
			if withRun {
				layers = append(layers, run, runOverrides["*"], runOverrides[slug])
			}
			return ResolveStage(base, layers...)
		}
		if layered(StageOverride{}, StageOverride{}, true).Executor() != ExecutorAgent {
			cfgBase.AgentProfile, cfgBase.Model = "", ""
			runBase.AgentProfile, runBase.Model = "", ""
		}
		if len(runBase.ContextPresets) > 0 {
			runBase.ContextPresets = mergeUniqueStrings(layered(cfgBase, runBase, false).ContextPresets(), runBase.ContextPresets)
		}
		out = append(out, layered(cfgBase, runBase, true))
	}
	return out
}

func applyOverride(s ResolvedStage, ov StageOverride) ResolvedStage {
	if v := strings.TrimSpace(ov.Title); v != "" {
		s.title = v
	}
	if v := strings.TrimSpace(ov.Executor); v != "" {
		s.executor = v
	}
	if v := strings.TrimSpace(ov.BasePrompt); v != "" {
		s.basePrompt = v
	}
	if v := strings.TrimSpace(ov.AppendPrompt); v != "" {
		if s.basePrompt == "" {
			s.basePrompt = v
		} else {
			s.basePrompt = s.basePrompt + "\n\n" + v
		}
	}
	if v := strings.TrimSpace(ov.AgentProfile); v != "" {
		s.agentProfile = v
	}
	if v := strings.TrimSpace(ov.Model); v != "" {
		s.model = v
	}
	if len(ov.ContextPresets) > 0 {
		s.contextPresets = dedupeStrings(ov.ContextPresets)
	}
	if v := strings.TrimSpace(ov.Command); v != "" {
		s.command = v
	}
	if v := strings.TrimSpace(ov.Action); v != "" {
		s.action = v
	}
	if len(ov.CheckSchema) > 0 {
		s.checkSchema = dedupeStrings(ov.CheckSchema)
	}
	if v := strings.TrimSpace(ov.LoopBackTo); v != "" {
		s.loopBackTo = v
	}
	if len(ov.LockArtifacts) > 0 {
		s.lockArtifacts = dedupeStrings(ov.LockArtifacts)
	}
	if ov.TimeoutSec > 0 {
		s.timeoutSec = ov.TimeoutSec
	}
	if ov.Enabled != nil {
		s.enabled = *ov.Enabled
	}
	return s
}

func stageSpecFromRecord(rec values.Record) StageSpec {
	var enabled *bool
	if raw, ok := rec.Raw()["enabled"]; ok && raw != nil {
		b, okBool := rec.Field("enabled").AsBool()
		if okBool {
			enabled = Bool(b)
		}
	}
	slug := stringField(rec, "slug")
	if slug == "" {
		slug = rec.Ref().ID
	}
	return StageSpec{
		Ref:              rec.Ref(),
		Slug:             slug,
		Title:            stringField(rec, "title"),
		Executor:         stringField(rec, "executor"),
		BasePrompt:       stringField(rec, "basePrompt"),
		DefaultAgent:     stringField(rec, "defaultAgent"),
		RecommendedModel: stringField(rec, "recommendedModel"),
		DefaultContexts:  stringListField(rec, "defaultContexts"),
		Command:          stringField(rec, "command"),
		Action:           stringField(rec, "action"),
		CheckSchema:      stringListField(rec, "checkSchema"),
		LoopBackTo:       stringField(rec, "loopBackTo"),
		LockArtifacts:    stringListField(rec, "lockArtifacts"),
		TimeoutSec:       intField(rec, "timeoutSec"),
		Enabled:          enabled,
	}
}

func stageOverridesFromValue(raw any) map[string]StageOverride {
	if raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case map[string]StageOverride:
		out := make(map[string]StageOverride, len(v))
		for k, ov := range v {
			out[k] = ov
		}
		return out
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		var out map[string]StageOverride
		if err := json.Unmarshal([]byte(trimmed), &out); err == nil {
			return out
		}
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		var out map[string]StageOverride
		if err := json.Unmarshal(encoded, &out); err == nil {
			return out
		}
	}
	return nil
}

func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, item := range in {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

func mergeUniqueStrings(groups ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, group := range groups {
		for _, item := range group {
			item = strings.TrimSpace(item)
			if item == "" || seen[item] {
				continue
			}
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}
