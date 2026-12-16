package pipeline

import (
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// Domain noun kinds, run/step statuses, executor types, event topics, and hook names.
const (
	KindContextPreset = "context.preset"
	KindStage         = "pipeline.phase"
	KindPipeline      = "pipeline"
	KindConfig        = "pipeline.config"
	KindRun           = "pipeline.run"
	KindStep          = "pipeline.step"

	RunStatusRunning    = "running"
	RunStatusAwaitingQA = "awaiting_qa"
	RunStatusDone       = "done"
	RunStatusFailed     = "failed"
	RunStatusPaused     = "paused"
	RunStatusCancelled  = "cancelled"

	StepStatusPending   = "pending"
	StepStatusRunning   = "running"
	StepStatusPassed    = "passed"
	StepStatusFailed    = "failed"
	StepStatusSkipped   = "skipped"
	StepStatusCancelled = "cancelled"

	ExecutorAgent         = "agent"
	ExecutorDeterministic = "deterministic"
	ExecutorHumanQA       = "human_qa"
	ExecutorAction        = "action"

	TopicRunStarted      = "pipeline.run.started"
	TopicRunCompleted    = "pipeline.run.completed"
	TopicRunFailed       = "pipeline.run.failed"
	TopicRunAwaitingQA   = "pipeline.run.awaiting_qa"
	TopicRunPaused       = "pipeline.run.paused"
	TopicRunResumed      = "pipeline.run.resumed"
	TopicRunCancelled    = "pipeline.run.cancelled"
	TopicStepStarted     = "pipeline.step.started"
	TopicStepAttached    = "pipeline.step.attached"
	TopicStepCompleted   = "pipeline.step.completed"
	TopicStepFailed      = "pipeline.step.failed"
	TopicStepSkipped     = "pipeline.step.skipped"
	TopicConflictsSynced = "pipeline.conflicts.synced"

	HookBeforeRun   = "before_run"
	HookStepStarted = "step_started"
	HookAfterStep   = "after_step"
	HookOnFail      = "on_fail"
	HookBeforeQA    = "before_qa"
	HookBeforeMerge = "before_merge"
	HookAfterRun    = "after_run"
)

// Bool returns a pointer to v for optional boolean override fields.
func Bool(v bool) *bool { return &v }

// RunSpec supplies the inputs used to kick off a new pipeline run.
type RunSpec struct {
	Title        string                   `json:"title"`
	PipelineRef  values.Ref               `json:"pipelineRef,omitempty"`
	ConfigRef    values.Ref               `json:"configRef,omitempty"`
	TaskRefs     []values.Ref             `json:"taskRefs,omitempty"`
	LaneRef      values.Ref               `json:"laneRef,omitempty"`
	ProjectRef   values.Ref               `json:"projectRef,omitempty"`
	RepoPath     string                   `json:"repoPath,omitempty"`
	BaseBranch   string                   `json:"baseBranch,omitempty"`
	Branch       string                   `json:"branch,omitempty"`
	WorktreePath string                   `json:"worktreePath,omitempty"`
	RequireQA    *bool                    `json:"requireQA,omitempty"`
	ContractSHA  string                   `json:"contractSHA,omitempty"`
	LockedFiles  []string                 `json:"lockedFiles,omitempty"`
	OwnedGlobs   []string                 `json:"ownedGlobs,omitempty"`
	TouchedFiles []string                 `json:"touchedFiles,omitempty"`
	TrialBin     string                   `json:"trialBin,omitempty"`
	Stages       []StageSpec              `json:"stages,omitempty"`
	Overrides    map[string]StageOverride `json:"overrides,omitempty"`

	// Run-level launch defaults. They layer over pipeline and config defaults, and
	// per-stage run Overrides still win over them.
	DefaultHarness      string     `json:"defaultHarness,omitempty"`
	DefaultModel        string     `json:"defaultModel,omitempty"`
	DefaultAgentProfile values.Ref `json:"defaultAgentProfile,omitempty"`
	AppendPrompt        string     `json:"appendPrompt,omitempty"`
	ContextPresetRef    values.Ref `json:"contextPresetRef,omitempty"`
	// KickoffPane is stored on the run record at creation, so stage 1 sees it.
	KickoffPane values.Ref `json:"kickoffPane,omitempty"`
}

// runDefaults projects the run-level launch defaults into one override layer.
// A harness fills the agent slot when no agent profile is named.
func (s RunSpec) runDefaults() StageOverride {
	agent := strings.TrimSpace(s.DefaultHarness)
	if !s.DefaultAgentProfile.IsZero() {
		agent = s.DefaultAgentProfile.String()
	}
	ov := StageOverride{AgentProfile: agent, Model: strings.TrimSpace(s.DefaultModel)}
	if !s.ContextPresetRef.IsZero() {
		ov.ContextPresets = []string{s.ContextPresetRef.String()}
	}
	return ov
}

// StageSpec describes one reusable pipeline stage definition (level 1 of the preset cascade).
type StageSpec struct {
	Ref              values.Ref `json:"ref,omitempty"`
	Slug             string     `json:"slug"`
	Title            string     `json:"title"`
	Executor         string     `json:"executor"`
	BasePrompt       string     `json:"basePrompt,omitempty"`
	DefaultAgent     string     `json:"defaultAgent,omitempty"`
	RecommendedModel string     `json:"recommendedModel,omitempty"`
	DefaultContexts  []string   `json:"defaultContexts,omitempty"`
	Command          string     `json:"command,omitempty"`
	Action           string     `json:"action,omitempty"`
	CheckSchema      []string   `json:"checkSchema,omitempty"`
	LoopBackTo       string     `json:"loopBackTo,omitempty"`
	LockArtifacts    []string   `json:"lockArtifacts,omitempty"`
	TimeoutSec       int        `json:"timeoutSec,omitempty"`
	Enabled          *bool      `json:"enabled,omitempty"`
}

// StageOverride carries partial overrides applied by pipeline, config, or run layers.
type StageOverride struct {
	Title          string   `json:"title,omitempty"`
	Executor       string   `json:"executor,omitempty"`
	BasePrompt     string   `json:"basePrompt,omitempty"`
	AppendPrompt   string   `json:"appendPrompt,omitempty"`
	AgentProfile   string   `json:"agentProfile,omitempty"`
	Model          string   `json:"model,omitempty"`
	ContextPresets []string `json:"contextPresets,omitempty"`
	Command        string   `json:"command,omitempty"`
	Action         string   `json:"action,omitempty"`
	CheckSchema    []string `json:"checkSchema,omitempty"`
	LoopBackTo     string   `json:"loopBackTo,omitempty"`
	LockArtifacts  []string `json:"lockArtifacts,omitempty"`
	TimeoutSec     int      `json:"timeoutSec,omitempty"`
	Enabled        *bool    `json:"enabled,omitempty"`
}

// StepCheck is the structured JSON payload reported on completion of a stage attempt.
type StepCheck struct {
	Items         map[string]CheckItem `json:"items"`
	OverallStatus string               `json:"overall_status"`
	Summary       string               `json:"summary,omitempty"`
	NewWork       *NewWorkSpec         `json:"new_work,omitempty"`
}

// CheckItem records the verdict and rationale for one named check item.
type CheckItem struct {
	Status          string `json:"status"`
	SummaryOrReason string `json:"summary_or_reason"`
}

// NewWorkSpec captures follow-up features and tasks discovered during a step.
type NewWorkSpec struct {
	Features []string      `json:"features,omitempty"`
	Tasks    []NewTaskSpec `json:"tasks,omitempty"`
}

// NewTaskSpec describes one follow-up task emitted by a step check.
type NewTaskSpec struct {
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Priority    string   `json:"priority,omitempty"`
	Labels      []string `json:"labels,omitempty"`
}

// ContractLock identifies the immutable Step 1 contract artifacts for a run.
type ContractLock struct {
	ContractSHA  string   `json:"contractSHA,omitempty"`
	LockedFiles  []string `json:"lockedFiles,omitempty"`
	TestPatterns []string `json:"testPatterns,omitempty"`
}

// LockViolation reports any forbidden modification to locked contract files.
type LockViolation struct {
	ModifiedFiles []string `json:"modifiedFiles,omitempty"`
	ContractSHA   string   `json:"contractSHA,omitempty"`
	Reason        string   `json:"reason,omitempty"`
}

// HasViolations reports whether one or more locked files were modified.
func (v LockViolation) HasViolations() bool { return len(v.ModifiedFiles) > 0 }

// Error implements the error interface when violations are present.
func (v LockViolation) Error() string { return v.Reason }

// PackageInfo describes one Go package for affected-package test selection.
type PackageInfo struct {
	ImportPath      string   `json:"importPath"`
	Dir             string   `json:"dir"`
	ModulePath      string   `json:"modulePath,omitempty"`
	Imports         []string `json:"imports,omitempty"`
	TestImports     []string `json:"testImports,omitempty"`
	XTestImports    []string `json:"xTestImports,omitempty"`
	EmbedFiles      []string `json:"embedFiles,omitempty"`
	TestEmbedFiles  []string `json:"testEmbedFiles,omitempty"`
	XTestEmbedFiles []string `json:"xTestEmbedFiles,omitempty"`
	TestFunctions   []string `json:"testFunctions,omitempty"`
}

// AffectedPlan is the deterministic set of packages and targeted -run expressions to test.
type AffectedPlan struct {
	OwnerPackages      []string          `json:"ownerPackages,omitempty"`
	DependentPackages  []string          `json:"dependentPackages,omitempty"`
	SelectedPackages   []string          `json:"selectedPackages,omitempty"`
	TargetedRun        map[string]string `json:"targetedRun,omitempty"`
	IncludeRootHygiene bool              `json:"includeRootHygiene,omitempty"`
}

// IsEmpty reports whether no packages are affected.
func (p AffectedPlan) IsEmpty() bool { return len(p.SelectedPackages) == 0 }

// QAItemSpec supplies one interactive pre-merge QA verification step.
type QAItemSpec struct {
	Title          string   `json:"title"`
	HowToGetThere  string   `json:"howToGetThere"`
	WhatToTest     string   `json:"whatToTest"`
	ExpectedResult string   `json:"expectedResult"`
	FramePaths     []string `json:"framePaths,omitempty"`
	Assignee       string   `json:"assignee,omitempty"`
}

// QAOutcome records the human verdict on one QA checklist item.
type QAOutcome struct {
	ItemRef      values.Ref `json:"itemRef,omitempty"`
	Title        string     `json:"title"`
	Passed       bool       `json:"passed"`
	Notes        string     `json:"notes,omitempty"`
	ActualResult string     `json:"actualResult,omitempty"`
	FramePaths   []string   `json:"framePaths,omitempty"`
}

// QAChecklistPlan is the pure specification for creating a 1-by-1 pre-merge QA checklist.
type QAChecklistPlan struct {
	RunRef         values.Ref        `json:"runRef"`
	Title          string            `json:"title"`
	Description    string            `json:"description"`
	TrialLaunchCmd string            `json:"trialLaunchCmd,omitempty"`
	OwnerKind      string            `json:"ownerKind,omitempty"`
	Items          []QAChecklistItem `json:"items"`
}

// QAChecklistItem is one formatted entry in a QAChecklistPlan.
type QAChecklistItem struct {
	Index    int    `json:"index"`
	Title    string `json:"title"`
	Notes    string `json:"notes"`
	Assignee string `json:"assignee,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
}

// PunchList holds failed QA outcomes compiled for routing back to implementation.
type PunchList struct {
	FailedCount int         `json:"failedCount"`
	PassedCount int         `json:"passedCount"`
	Items       []QAOutcome `json:"items,omitempty"`
	TargetStage string      `json:"targetStage,omitempty"`
	Markdown    string      `json:"markdown,omitempty"`
}

// HasFailures reports whether any QA outcome failed.
func (p PunchList) HasFailures() bool { return p.FailedCount > 0 }

// LifecycleEvent is delivered to registered lifecycle hooks.
type LifecycleEvent struct {
	Name      string     `json:"name"`
	RunRef    values.Ref `json:"runRef"`
	StepRef   values.Ref `json:"stepRef,omitempty"`
	StageSlug string     `json:"stageSlug,omitempty"`
	Status    string     `json:"status,omitempty"`
	Payload   values.Map `json:"payload,omitempty"`
	At        time.Time  `json:"at"`
}

// ActionResult is returned by registered deterministic or integration actions.
type ActionResult struct {
	Action  string     `json:"action"`
	OK      bool       `json:"ok"`
	Summary string     `json:"summary,omitempty"`
	Data    values.Map `json:"data,omitempty"`
}

// PresetCatalog bundles starter context presets, stages, pipelines, and configs.
type PresetCatalog struct {
	Contexts  []ContextPresetSpec     `json:"contexts"`
	Stages    []StageSpec             `json:"stages"`
	Pipelines []PipelineBlueprintSpec `json:"pipelines"`
	Configs   []PipelineConfigSpec    `json:"configs"`
}

// ContextPresetSpec defines a reusable named bundle of context files and notes.
type ContextPresetSpec struct {
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Contexts    []string `json:"contexts,omitempty"`
	Paths       []string `json:"paths,omitempty"`
	Notes       string   `json:"notes,omitempty"`
}

// PipelineBlueprintSpec defines an ordered pipeline blueprint referencing stage slugs.
type PipelineBlueprintSpec struct {
	Slug             string                   `json:"slug"`
	Title            string                   `json:"title"`
	Description      string                   `json:"description,omitempty"`
	RepoKind         string                   `json:"repoKind,omitempty"`
	DefaultRequireQA bool                     `json:"defaultRequireQA"`
	StageSlugs       []string                 `json:"stageSlugs"`
	StageOverrides   map[string]StageOverride `json:"stageOverrides,omitempty"`
}

// PipelineConfigSpec defines a reusable pipeline configuration binding agents, models, and overrides.
type PipelineConfigSpec struct {
	Slug            string                   `json:"slug"`
	Title           string                   `json:"title"`
	PipelineSlug    string                   `json:"pipelineSlug"`
	DefaultAgent    string                   `json:"defaultAgent,omitempty"`
	DefaultModel    string                   `json:"defaultModel,omitempty"`
	DefaultContexts []string                 `json:"defaultContexts,omitempty"`
	RefinerPreset   string                   `json:"refinerPreset,omitempty"`
	RequireQA       *bool                    `json:"requireQA,omitempty"`
	StageOverrides  map[string]StageOverride `json:"stageOverrides,omitempty"`
}
