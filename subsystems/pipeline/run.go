package pipeline

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// Run is a sealed aggregate snapshot of a pipeline.run record, its resolved stages,
// and its ordered step attempts.
type Run struct {
	record values.Record
	stages []ResolvedStage
	steps  []Step
}

func newRun(record values.Record, stages []ResolvedStage, steps []Step) Run {
	return Run{
		record: record,
		stages: slices.Clone(stages),
		steps:  slices.Clone(steps),
	}
}

// RunFromRecord builds a sealed Run snapshot from a stored record and optional resolved context.
func RunFromRecord(record values.Record, stages []ResolvedStage, steps []Step) Run {
	return newRun(record, stages, steps)
}

// Record returns the underlying inspectable pipeline.run record.
func (r Run) Record() values.Record { return r.record }

// Ref identifies this pipeline.run record.
func (r Run) Ref() values.Ref { return r.record.Ref() }

// Title returns the run title.
func (r Run) Title() string { return r.record.Title() }

// Status returns the current runStatus (running, awaiting_qa, done, failed, paused, cancelled).
func (r Run) Status() string { return stringField(r.record, "runStatus") }

// IsRunning reports whether the run is actively executing stages.
func (r Run) IsRunning() bool { return r.Status() == RunStatusRunning }

// IsAwaitingQA reports whether the run is paused waiting for 1-by-1 human QA.
func (r Run) IsAwaitingQA() bool { return r.Status() == RunStatusAwaitingQA }

// IsDone reports whether the run completed all stages.
func (r Run) IsDone() bool { return r.Status() == RunStatusDone }

// IsFailed reports whether the run terminated in a failed state.
func (r Run) IsFailed() bool { return r.Status() == RunStatusFailed }

// IsPaused reports whether the run was paused and waits for Resume.
func (r Run) IsPaused() bool { return r.Status() == RunStatusPaused }

// IsCancelled reports whether the run was cancelled.
func (r Run) IsCancelled() bool { return r.Status() == RunStatusCancelled }

// IsFinished reports whether the run reached a terminal status (done, failed, or cancelled).
func (r Run) IsFinished() bool { return r.IsDone() || r.IsFailed() || r.IsCancelled() }

// IsLive reports whether the run is non-archived and not finished.
func (r Run) IsLive() bool {
	return stringField(r.record, "archiveStatus") != "archived" && !r.IsFinished()
}

// ActiveStatus returns the status the run holds while its current stage executes:
// awaiting_qa on a required QA stage, otherwise running.
func (r Run) ActiveStatus() string {
	if stage, ok := r.CurrentStage(); ok && stage.IsQA() && r.RequireQA() {
		return RunStatusAwaitingQA
	}
	return RunStatusRunning
}

// RequireQA reports whether human QA gates are enforced for this run.
func (r Run) RequireQA() bool {
	b, _ := boolField(r.record, "requireQA")
	return b
}

// CurrentStageIndex returns the 0-based index of the active stage.
func (r Run) CurrentStageIndex() int { return intField(r.record, "currentStageIndex") }

// StageCount returns the total number of stages configured on this run.
func (r Run) StageCount() int {
	if len(r.stages) > 0 {
		return len(r.stages)
	}
	return len(stringListField(r.record, "stageSlugs"))
}

// StageSlugs returns the ordered slugs of all stages configured on this run.
func (r Run) StageSlugs() []string {
	if len(r.stages) > 0 {
		out := make([]string, len(r.stages))
		for i, stage := range r.stages {
			out[i] = stage.Slug()
		}
		return out
	}
	return stringListField(r.record, "stageSlugs")
}

// Stages returns a copy of the resolved stages for this run.
func (r Run) Stages() []ResolvedStage { return slices.Clone(r.stages) }

// CurrentStage returns the resolved stage at CurrentStageIndex, if within bounds.
func (r Run) CurrentStage() (ResolvedStage, bool) {
	idx := r.CurrentStageIndex()
	if idx < 0 || idx >= len(r.stages) {
		return ResolvedStage{}, false
	}
	return r.stages[idx], true
}

// PipelineRef returns the linked pipeline blueprint record ref.
func (r Run) PipelineRef() values.Ref { return refField(r.record, "pipeline") }

// ConfigRef returns the linked pipeline.config record ref.
func (r Run) ConfigRef() values.Ref { return refField(r.record, "config") }

// TaskRefs returns the linked task refs targeted by this run.
func (r Run) TaskRefs() []values.Ref { return refListField(r.record, "tasks") }

// LaneRef returns the linked lane ref, if any.
func (r Run) LaneRef() values.Ref { return refField(r.record, "lane") }

// ProjectRef returns the linked project ref, if any.
func (r Run) ProjectRef() values.Ref { return refField(r.record, "project") }

// RepoPath returns the repository root path for this run.
func (r Run) RepoPath() string { return stringField(r.record, "repoPath") }

// BaseBranch returns the base branch targeted for merge.
func (r Run) BaseBranch() string { return stringField(r.record, "baseBranch") }

// Branch returns the isolated worktree branch name for this run.
func (r Run) Branch() string { return stringField(r.record, "branch") }

// WorktreePath returns the filesystem path of this run's worktree.
func (r Run) WorktreePath() string { return stringField(r.record, "worktreePath") }

// ContractSHA returns the Git commit SHA that locked Step 1 contract tests.
func (r Run) ContractSHA() string { return stringField(r.record, "contractSHA") }

// LockedFiles returns the immutable Step 1 contract test file paths.
func (r Run) LockedFiles() []string { return stringListField(r.record, "lockedFiles") }

// OwnedGlobs returns the declared file ownership globs for this run.
func (r Run) OwnedGlobs() []string { return stringListField(r.record, "ownedGlobs") }

// TouchedFiles returns the latest recorded set of files modified on this run's branch.
func (r Run) TouchedFiles() []string { return stringListField(r.record, "touchedFiles") }

// ConflictCount returns how many peer runs currently collide on touched files.
func (r Run) ConflictCount() int { return intField(r.record, "conflictCount") }

// ConflictsWith returns the peer pipeline.run refs colliding with this run.
func (r Run) ConflictsWith() []values.Ref { return refListField(r.record, "conflictsWith") }

// QAChecklistRef returns the linked pre-merge QA checklist ref, if created.
func (r Run) QAChecklistRef() values.Ref { return refField(r.record, "qaChecklist") }

// TrialBin returns the trial binary path or launch command built for QA.
func (r Run) TrialBin() string { return stringField(r.record, "trialBin") }

// Steps returns a copy of all step attempt snapshots in execution order.
func (r Run) Steps() []Step { return slices.Clone(r.steps) }

// CurrentStep returns the active running step, or the latest step for the current stage.
func (r Run) CurrentStep() (Step, bool) {
	for i := len(r.steps) - 1; i >= 0; i-- {
		if r.steps[i].IsRunning() {
			return r.steps[i], true
		}
	}
	if stage, ok := r.CurrentStage(); ok {
		for i := len(r.steps) - 1; i >= 0; i-- {
			if r.steps[i].StageSlug() == stage.Slug() {
				return r.steps[i], true
			}
		}
	}
	if len(r.steps) == 0 {
		return Step{}, false
	}
	return r.steps[len(r.steps)-1], true
}

// Harness returns the run-level harness override, if any.
func (r Run) Harness() string { return stringField(r.record, "harness") }

// Model returns the run-level model override, if any.
func (r Run) Model() string { return stringField(r.record, "model") }

// AgentProfile returns the run-level agent profile override, if any.
func (r Run) AgentProfile() values.Ref { return refField(r.record, "agentProfile") }

// AppendPrompt returns the run-level instructions appended to every agent stage prompt.
func (r Run) AppendPrompt() string { return stringField(r.record, "appendPrompt") }

// ContextPresetRef returns the run-level context preset, if any.
func (r Run) ContextPresetRef() values.Ref { return refField(r.record, "contextPreset") }

// KickoffPane returns the pane that started the run, if any.
func (r Run) KickoffPane() values.Ref { return refField(r.record, "kickoffPane") }

// CanMerge reports whether this run has completed all stages (including QA if required)
// and has zero active branch file collisions.
func (r Run) CanMerge() bool { return r.IsDone() && r.ConflictCount() == 0 }

func buildRunFields(spec RunSpec, pipelineRef values.Ref, requireQA bool, stages []ResolvedStage) (values.Map, string, error) {
	stagesJSON, err := encodeResolvedStages(stages)
	if err != nil {
		return nil, "", err
	}
	slugs := make([]string, len(stages))
	for i, s := range stages {
		slugs[i] = s.Slug()
	}
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = "Pipeline Run"
	}
	fields := values.Map{
		"title":              title,
		"runStatus":          RunStatusRunning,
		"pipeline":           pipelineRef,
		"config":             spec.ConfigRef,
		"tasks":              refsToStrings(spec.TaskRefs),
		"lane":               spec.LaneRef,
		"project":            spec.ProjectRef,
		"repoPath":           strings.TrimSpace(spec.RepoPath),
		"baseBranch":         strings.TrimSpace(spec.BaseBranch),
		"branch":             strings.TrimSpace(spec.Branch),
		"worktreePath":       strings.TrimSpace(spec.WorktreePath),
		"requireQA":          requireQA,
		"currentStageIndex":  0,
		"contractSHA":        strings.TrimSpace(spec.ContractSHA),
		"lockedFiles":        normalizePathList(spec.LockedFiles),
		"ownedGlobs":         normalizePathList(spec.OwnedGlobs),
		"touchedFiles":       normalizePathList(spec.TouchedFiles),
		"conflictCount":      0,
		"conflictsWith":      []string{},
		"trialBin":           strings.TrimSpace(spec.TrialBin),
		"stageSlugs":         slugs,
		"resolvedStagesJSON": stagesJSON,
	}
	for name, value := range map[string]string{
		"harness":      strings.TrimSpace(spec.DefaultHarness),
		"model":        strings.TrimSpace(spec.DefaultModel),
		"appendPrompt": strings.TrimSpace(spec.AppendPrompt),
	} {
		if value != "" {
			fields[name] = value
		}
	}
	for name, ref := range map[string]values.Ref{
		"agentProfile":  spec.DefaultAgentProfile,
		"contextPreset": spec.ContextPresetRef,
		"kickoffPane":   spec.KickoffPane,
	} {
		if !ref.IsZero() {
			fields[name] = ref
		}
	}
	return fields, title, nil
}

func resolveRunInputs(reader values.GraphReader, spec RunSpec) ([]ResolvedStage, values.Ref, bool, error) {
	pipelineRef := spec.PipelineRef
	var cfgDefaults StageOverride
	var cfgOverrides map[string]StageOverride
	var cfgRequireQA *bool

	if !spec.ConfigRef.IsZero() && reader != nil {
		cfgRec, err := reader.Load(spec.ConfigRef)
		if err != nil {
			return nil, values.Ref{}, false, fmt.Errorf("pipeline: load config %s: %w", spec.ConfigRef, err)
		}
		if pipelineRef.IsZero() {
			pipelineRef = resolveKindRef(reader, cfgRec, "pipeline", KindPipeline)
		}
		cfgDefaults = StageOverride{
			AgentProfile:   stringField(cfgRec, "defaultAgent"),
			Model:          stringField(cfgRec, "defaultModel"),
			ContextPresets: stringListField(cfgRec, "defaultContexts"),
		}
		cfgOverrides = stageOverridesFromValue(cfgRec.Field("stageOverrides").Value)
		cfgRequireQA = configRequireQA(cfgRec)
	}

	var baseStages []StageSpec
	var pipelineOverrides map[string]StageOverride
	pipelineDefaultQA := false

	if !pipelineRef.IsZero() && reader != nil {
		pipeRec, err := reader.Load(pipelineRef)
		if err != nil {
			return nil, values.Ref{}, false, fmt.Errorf("pipeline: load pipeline %s: %w", pipelineRef, err)
		}
		if b, ok := boolField(pipeRec, "defaultRequireQA"); ok {
			pipelineDefaultQA = b
		}
		pipelineOverrides = stageOverridesFromValue(pipeRec.Field("stageOverrides").Value)
		for _, entry := range stringListField(pipeRec, "stages") {
			loaded, ok, err := loadStageEntry(reader, entry)
			if err != nil {
				return nil, values.Ref{}, false, err
			}
			if ok {
				baseStages = append(baseStages, loaded)
			}
		}
	}

	if len(baseStages) == 0 {
		baseStages = spec.Stages
	}
	requireQA := pipelineDefaultQA
	if cfgRequireQA != nil {
		requireQA = *cfgRequireQA
	}
	if spec.RequireQA != nil {
		requireQA = *spec.RequireQA
	}
	return resolvePlanLayers(baseStages, pipelineOverrides, cfgDefaults, cfgOverrides, spec.runDefaults(), spec.Overrides), pipelineRef, requireQA, nil
}

// configRequireQA reads the config QA default: defaultRequireQA first, then requireQA.
func configRequireQA(cfgRec values.Record) *bool {
	for _, name := range []string{"defaultRequireQA", "requireQA"} {
		if b, ok := boolField(cfgRec, name); ok {
			return Bool(b)
		}
	}
	return nil
}

func resolveKindRef(reader values.GraphReader, rec values.Record, name, kind string) values.Ref {
	if ref := refField(rec, name); !ref.IsZero() {
		return ref
	}
	raw := strings.TrimSpace(rec.Field(name).DisplayText())
	if raw == "" || reader == nil {
		return values.Ref{}
	}
	if set, err := reader.Query(values.QuerySpec{Kind: kind, Where: values.Map{"slug": raw}}); err == nil {
		if found, ok := set.First(); ok {
			return found.Ref()
		}
	}
	if found, err := reader.Load(values.Ref{Kind: kind, ID: raw}); err == nil {
		return found.Ref()
	}
	return values.Ref{}
}

func loadStageEntry(reader values.GraphReader, entry string) (StageSpec, bool, error) {
	if ref, ok := values.ParseRef(entry); ok {
		rec, err := reader.Load(ref)
		if err != nil {
			return StageSpec{}, false, fmt.Errorf("pipeline: load stage %s: %w", ref, err)
		}
		return stageSpecFromRecord(rec), true, nil
	}
	set, err := reader.Query(values.QuerySpec{Kind: KindStage, Where: values.Map{"slug": entry}})
	if err != nil {
		return StageSpec{}, false, err
	}
	if rec, ok := set.First(); ok {
		return stageSpecFromRecord(rec), true, nil
	}
	if rec, err := reader.Load(values.Ref{Kind: KindStage, ID: entry}); err == nil {
		return stageSpecFromRecord(rec), true, nil
	}
	return StageSpec{}, false, nil
}

func isMergeStage(stage ResolvedStage) bool {
	slug := strings.ToLower(strings.TrimSpace(stage.Slug()))
	action := strings.ToLower(strings.TrimSpace(stage.Action()))
	return slug == "merge" || slug == "merge-release" || strings.Contains(action, "merge")
}

func findStageIndex(stages []ResolvedStage, slug string) int {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return -1
	}
	for i, stage := range stages {
		if stage.Slug() == slug {
			return i
		}
	}
	return -1
}

func encodeResolvedStages(stages []ResolvedStage) (string, error) {
	specs := make([]StageSpec, len(stages))
	for i, s := range stages {
		specs[i] = s.ToSpec()
	}
	raw, err := json.Marshal(specs)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func decodeResolvedStages(raw string) []ResolvedStage {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var specs []StageSpec
	if err := json.Unmarshal([]byte(trimmed), &specs); err != nil {
		return nil
	}
	out := make([]ResolvedStage, len(specs))
	for i, spec := range specs {
		out[i] = ResolveStage(spec)
	}
	return out
}

func refsToStrings(refs []values.Ref) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		if !ref.IsZero() {
			out = append(out, ref.String())
		}
	}
	return out
}
