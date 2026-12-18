// Package webproto implements the strictly encapsulated web prototyping
// workspace and live 5-layer UI spec inspector for Matomeru Next.
package webproto

import (
	"context"
	"errors"
)

// Sentinel errors returned by port implementations and webproto operations.
var (
	ErrNotFound     = errors.New("webproto: not found")
	ErrInvalidInput = errors.New("webproto: invalid input")
	ErrUnavailable  = errors.New("webproto: port unavailable")
)

// TodoPort provides daily Today bucket, task outline, retire, and rollover operations.
type TodoPort interface {
	ActiveToday(ctx context.Context) (TodoBucketSnapshot, error)
	AddTask(ctx context.Context, input TaskCreateInput) (TaskSnapshot, error)
	RetireToday(ctx context.Context) (TodoBucketSnapshot, error)
	PastBuckets(ctx context.Context) ([]TodoBucketSnapshot, error)
	RolloverTask(ctx context.Context, input RolloverInput) ([]TaskSnapshot, error)
	UpdateTask(ctx context.Context, id string, patch TaskPatch) (TaskSnapshot, error)
	ArchiveTask(ctx context.Context, id string) (TaskSnapshot, error)
}

// StepsPort provides per-task step breakdown, assignee, and AI-capability operations.
type StepsPort interface {
	ListSteps(ctx context.Context, taskID string) ([]StepSnapshot, error)
	AddStep(ctx context.Context, taskID string, input StepCreateInput) (StepSnapshot, error)
	ToggleStepAI(ctx context.Context, stepID string) (StepSnapshot, error)
	UpdateStep(ctx context.Context, stepID string, patch StepPatch) (StepSnapshot, error)
	ArchiveStep(ctx context.Context, stepID string) (StepSnapshot, error)
}

// ChecklistsPort provides arbitrary-state checklists and saved smart lists.
type ChecklistsPort interface {
	ListAll(ctx context.Context) ([]ListSummary, error)
	CreateList(ctx context.Context, input ListCreateInput) (ListDetail, error)
	GetList(ctx context.Context, id string) (ListDetail, error)
	AddItem(ctx context.Context, listID string, input ListItemCreateInput) (ListItemSnapshot, error)
	UpdateItem(ctx context.Context, listID, itemID string, patch ListItemPatch) (ListItemSnapshot, error)
	UpdateStates(ctx context.Context, listID string, input StatesUpdateInput) (ListDetail, error)
}

// RecordsPort provides cross-record faceted search and grouping.
type RecordsPort interface {
	Search(ctx context.Context, query SearchQuery) (SearchResult, error)
}

// PipelinesPort provides visual pipeline configuration and live run tracking.
type PipelinesPort interface {
	ListPipelines(ctx context.Context) ([]PipelineSnapshot, error)
	UpdatePipeline(ctx context.Context, id string, patch PipelinePatch) (PipelineSnapshot, error)
	AddStage(ctx context.Context, pipelineID string, input StageCreateInput) (PipelineSnapshot, error)
	StartRun(ctx context.Context, pipelineID string, input RunStartInput) (PipelineRunSnapshot, error)
	ListRuns(ctx context.Context) ([]PipelineRunSnapshot, error)
	GetRun(ctx context.Context, runID string) (PipelineRunSnapshot, error)
}

// ActionsPort invokes named composable workspace actions from declarative behaviors.
type ActionsPort interface {
	Invoke(ctx context.Context, verb string, args map[string]any) (ActionResult, error)
}

// Ports is the explicit boundary configuration bundle passed into New.
type Ports struct {
	Todo       TodoPort
	Steps      StepsPort
	Checklists ChecklistsPort
	Records    RecordsPort
	Pipelines  PipelinesPort
	Actions    ActionsPort
}

// ActionResult is the JSON boundary payload returned by ActionsPort.Invoke.
type ActionResult struct {
	Verb   string         `json:"verb"`
	Status string         `json:"status"`
	Data   map[string]any `json:"data,omitempty"`
}

// RolloverOrigin captures provenance for a task rolled over from a prior day.
type RolloverOrigin struct {
	TaskID   string `json:"taskId"`
	BucketID string `json:"bucketId"`
	Date     string `json:"date"`
	Title    string `json:"title,omitempty"`
}

// TodoBucketSnapshot represents one day's Today bucket (active or retired).
type TodoBucketSnapshot struct {
	ID        string         `json:"id"`
	Date      string         `json:"date"`
	Title     string         `json:"title"`
	EODHour   int            `json:"eodHour"`
	Active    bool           `json:"active"`
	RetiredAt string         `json:"retiredAt,omitempty"`
	OpenCount int            `json:"openCount"`
	DoneCount int            `json:"doneCount"`
	Tasks     []TaskSnapshot `json:"tasks"`
}

// TaskSnapshot represents a task or blank spacer row in a Today bucket.
type TaskSnapshot struct {
	ID         string          `json:"id"`
	ParentID   string          `json:"parentId,omitempty"`
	BucketID   string          `json:"bucketId,omitempty"`
	Title      string          `json:"title"`
	WorkStatus string          `json:"workStatus"`
	Priority   string          `json:"priority,omitempty"`
	QueueName  string          `json:"queueName,omitempty"`
	Tags       []string        `json:"tags,omitempty"`
	Assignee   string          `json:"assignee,omitempty"`
	Notes      string          `json:"notes,omitempty"`
	RolledFrom *RolloverOrigin `json:"rolledFrom,omitempty"`
	Archived   bool            `json:"archived"`
	IsBlank    bool            `json:"isBlank"`
	Order      int             `json:"order"`
	Steps      []StepSnapshot  `json:"steps,omitempty"`
}

// TaskCreateInput is the JSON input for creating a Today task or blank spacer row.
type TaskCreateInput struct {
	ParentID   string   `json:"parentId,omitempty"`
	Title      string   `json:"title"`
	WorkStatus string   `json:"workStatus,omitempty"`
	Priority   string   `json:"priority,omitempty"`
	QueueName  string   `json:"queueName,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Assignee   string   `json:"assignee,omitempty"`
	Notes      string   `json:"notes,omitempty"`
}

// TaskPatch is the JSON input for partially updating a task.
type TaskPatch struct {
	Title      *string   `json:"title,omitempty"`
	WorkStatus *string   `json:"workStatus,omitempty"`
	Priority   *string   `json:"priority,omitempty"`
	QueueName  *string   `json:"queueName,omitempty"`
	Tags       *[]string `json:"tags,omitempty"`
	Assignee   *string   `json:"assignee,omitempty"`
	Notes      *string   `json:"notes,omitempty"`
}

// RolloverInput is the JSON input for rolling one task or an entire past bucket's open items to Today.
type RolloverInput struct {
	SourceID            string `json:"sourceId,omitempty"`
	BucketID            string `json:"bucketId,omitempty"`
	IncludeOpenSubtasks bool   `json:"includeOpenSubtasks"`
}

// StepSnapshot represents one actionable step under a task.
type StepSnapshot struct {
	ID         string `json:"id"`
	TaskID     string `json:"taskId"`
	Title      string `json:"title"`
	Assignee   string `json:"assignee,omitempty"`
	AICapable  bool   `json:"aiCapable"`
	StepStatus string `json:"stepStatus"`
	Notes      string `json:"notes,omitempty"`
	Archived   bool   `json:"archived"`
	Order      int    `json:"order"`
}

// StepCreateInput is the JSON input for adding a step to a task.
type StepCreateInput struct {
	Title      string `json:"title"`
	Assignee   string `json:"assignee,omitempty"`
	AICapable  bool   `json:"aiCapable"`
	StepStatus string `json:"stepStatus,omitempty"`
	Notes      string `json:"notes,omitempty"`
}

// StepPatch is the JSON input for updating a step.
type StepPatch struct {
	Title      *string `json:"title,omitempty"`
	Assignee   *string `json:"assignee,omitempty"`
	StepStatus *string `json:"stepStatus,omitempty"`
	AICapable  *bool   `json:"aiCapable,omitempty"`
	Notes      *string `json:"notes,omitempty"`
}

// ListSummary summarizes a Today bucket, arbitrary-state checklist, or saved smart list.
type ListSummary struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	States      []string          `json:"states,omitempty"`
	StateCounts map[string]int    `json:"stateCounts,omitempty"`
	TotalCount  int               `json:"totalCount"`
	QueryText   string            `json:"queryText,omitempty"`
	Filters     map[string]string `json:"filters,omitempty"`
	Pinned      bool              `json:"pinned"`
	UpdatedAt   string            `json:"updatedAt,omitempty"`
}

// ListsHubSnapshot is returned by GET /prototype/api/lists.
type ListsHubSnapshot struct {
	Today      *ListSummary  `json:"today,omitempty"`
	Checklists []ListSummary `json:"checklists"`
	SmartLists []ListSummary `json:"smartLists"`
}

// ListItemSnapshot represents an item or blank spacer line inside a checklist.
type ListItemSnapshot struct {
	ID         string `json:"id"`
	ListID     string `json:"listId"`
	Title      string `json:"title"`
	ItemStatus string `json:"itemStatus"`
	Assignee   string `json:"assignee,omitempty"`
	Notes      string `json:"notes,omitempty"`
	Archived   bool   `json:"archived"`
	IsBlank    bool   `json:"isBlank"`
	Order      int    `json:"order"`
}

// ListDetail is the full view of a checklist or saved smart list.
type ListDetail struct {
	ID          string             `json:"id"`
	Kind        string             `json:"kind"`
	Title       string             `json:"title"`
	Description string             `json:"description,omitempty"`
	States      []string           `json:"states,omitempty"`
	StateCounts map[string]int     `json:"stateCounts,omitempty"`
	Items       []ListItemSnapshot `json:"items"`
	QueryText   string             `json:"queryText,omitempty"`
	Filters     map[string]string  `json:"filters,omitempty"`
	UpdatedAt   string             `json:"updatedAt,omitempty"`
}

// ListCreateInput creates either an arbitrary-state checklist or a saved smart list.
type ListCreateInput struct {
	Kind        string            `json:"kind"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	States      []string          `json:"states,omitempty"`
	QueryText   string            `json:"queryText,omitempty"`
	Filters     map[string]string `json:"filters,omitempty"`
}

// ListItemCreateInput creates a checklist item or blank spacer row.
type ListItemCreateInput struct {
	Title      string `json:"title"`
	ItemStatus string `json:"itemStatus,omitempty"`
	Assignee   string `json:"assignee,omitempty"`
	Notes      string `json:"notes,omitempty"`
}

// ListItemPatch updates an item inside a checklist.
type ListItemPatch struct {
	Title      *string `json:"title,omitempty"`
	ItemStatus *string `json:"itemStatus,omitempty"`
	Assignee   *string `json:"assignee,omitempty"`
	Notes      *string `json:"notes,omitempty"`
	Archive    *bool   `json:"archive,omitempty"`
}

// StatesUpdateInput replaces, reorders, adds, or renames states on a checklist.
type StatesUpdateInput struct {
	States  []string          `json:"states"`
	Renames map[string]string `json:"renames,omitempty"`
}

// SearchQuery defines query text, active facet filters, and grouping for search.
type SearchQuery struct {
	Query     string `json:"q,omitempty"`
	Status    string `json:"status,omitempty"`
	Tag       string `json:"tag,omitempty"`
	Assignee  string `json:"assignee,omitempty"`
	AICapable *bool  `json:"aiCapable,omitempty"`
	Kind      string `json:"kind,omitempty"`
	GroupBy   string `json:"groupBy,omitempty"`
}

// SearchRecordSnapshot is one matching record returned from cross-record search.
type SearchRecordSnapshot struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Title      string   `json:"title"`
	Status     string   `json:"status"`
	Priority   string   `json:"priority,omitempty"`
	QueueName  string   `json:"queueName,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Assignee   string   `json:"assignee,omitempty"`
	AICapable  bool     `json:"aiCapable"`
	ParentID   string   `json:"parentId,omitempty"`
	ListID     string   `json:"listId,omitempty"`
	BucketDate string   `json:"bucketDate,omitempty"`
	Notes      string   `json:"notes,omitempty"`
}

// FacetValue is one selectable filter bucket with live match count.
type FacetValue struct {
	Value  string `json:"value"`
	Label  string `json:"label"`
	Count  int    `json:"count"`
	Active bool   `json:"active"`
}

// FacetGroup groups selectable filter values for a single field.
type FacetGroup struct {
	Field  string       `json:"field"`
	Label  string       `json:"label"`
	Values []FacetValue `json:"values"`
}

// SearchResult bundles matching records and live facet groups.
type SearchResult struct {
	Query      SearchQuery            `json:"query"`
	GroupBy    string                 `json:"groupBy,omitempty"`
	TotalCount int                    `json:"totalCount"`
	Items      []SearchRecordSnapshot `json:"items"`
	Facets     []FacetGroup           `json:"facets"`
}

// PipelineStageSnapshot represents a configured stage inside a pipeline.
type PipelineStageSnapshot struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Harness       string `json:"harness"`
	Model         string `json:"model"`
	ContextPreset string `json:"contextPreset"`
	Prompt        string `json:"prompt"`
	Gate          string `json:"gate"`
	Order         int    `json:"order"`
}

// PipelineSnapshot represents an editable multi-stage pipeline definition.
type PipelineSnapshot struct {
	ID          string                  `json:"id"`
	Title       string                  `json:"title"`
	Description string                  `json:"description,omitempty"`
	Stages      []PipelineStageSnapshot `json:"stages"`
	UpdatedAt   string                  `json:"updatedAt,omitempty"`
}

// PipelinePatch updates a pipeline's metadata or stage ordering/configuration.
type PipelinePatch struct {
	Title       *string                  `json:"title,omitempty"`
	Description *string                  `json:"description,omitempty"`
	Stages      *[]PipelineStageSnapshot `json:"stages,omitempty"`
}

// StageCreateInput appends a new stage to a pipeline.
type StageCreateInput struct {
	Name          string `json:"name"`
	Harness       string `json:"harness"`
	Model         string `json:"model"`
	ContextPreset string `json:"contextPreset"`
	Prompt        string `json:"prompt"`
	Gate          string `json:"gate"`
}

// RunStartInput starts a pipeline run with optional trigger metadata.
type RunStartInput struct {
	Trigger string         `json:"trigger,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
}

// PipelineRunStageSnapshot tracks live status and output for one executed stage.
type PipelineRunStageSnapshot struct {
	StageID   string `json:"stageId"`
	Name      string `json:"name"`
	Harness   string `json:"harness"`
	Model     string `json:"model"`
	Status    string `json:"status"`
	ElapsedMs int64  `json:"elapsedMs"`
	Summary   string `json:"summary,omitempty"`
	Output    string `json:"output,omitempty"`
}

// PipelineRunSnapshot tracks a live or completed pipeline execution.
type PipelineRunSnapshot struct {
	ID               string                     `json:"id"`
	PipelineID       string                     `json:"pipelineId"`
	PipelineTitle    string                     `json:"pipelineTitle"`
	Status           string                     `json:"status"`
	Trigger          string                     `json:"trigger,omitempty"`
	StartedAt        string                     `json:"startedAt"`
	FinishedAt       string                     `json:"finishedAt,omitempty"`
	ElapsedMs        int64                      `json:"elapsedMs"`
	ActiveStageIndex int                        `json:"activeStageIndex"`
	Stages           []PipelineRunStageSnapshot `json:"stages"`
}

// FlowStep is one ordered declarative control-flow instruction in a BehaviorSpec.
type FlowStep string

// APICallSpec declares the HTTP API endpoint triggered by a UI behavior.
type APICallSpec struct {
	Method          string         `json:"method"`
	Path            string         `json:"path"`
	PayloadTemplate map[string]any `json:"payloadTemplate,omitempty"`
}

// BehaviorSpec declares a UI element's action label, trigger, API call, and sequential control flow.
type BehaviorSpec struct {
	ID          string       `json:"id,omitempty"`
	Label       string       `json:"label,omitempty"`
	Trigger     string       `json:"trigger"`
	APICall     *APICallSpec `json:"apiCall,omitempty"`
	ControlFlow []FlowStep   `json:"controlFlow"`
}

// ElementSpec is the JSON boundary specification of one node in the 5-layer UI spec tree.
type ElementSpec struct {
	ID          string            `json:"id"`
	ParentID    string            `json:"parentId"`
	Layer       string            `json:"layer"`
	Kind        string            `json:"kind"`
	Label       string            `json:"label"`
	Description string            `json:"description,omitempty"`
	Properties  map[string]any    `json:"properties"`
	PropTypes   map[string]string `json:"propTypes,omitempty"`
	Behaviors   []BehaviorSpec    `json:"behaviors"`
}

// ElementPatch updates selected fields on an existing UI element spec.
type ElementPatch struct {
	ParentID    *string           `json:"parentId,omitempty"`
	Layer       *string           `json:"layer,omitempty"`
	Kind        *string           `json:"kind,omitempty"`
	Label       *string           `json:"label,omitempty"`
	Description *string           `json:"description,omitempty"`
	Properties  map[string]any    `json:"properties,omitempty"`
	PropTypes   map[string]string `json:"propTypes,omitempty"`
	Behaviors   *[]BehaviorSpec   `json:"behaviors,omitempty"`
}

// SpecSnapshot is the complete serialized 5-layer UI element tree.
type SpecSnapshot struct {
	Version   int           `json:"version"`
	UpdatedAt string        `json:"updatedAt"`
	Elements  []ElementSpec `json:"elements"`
}

// TraceEntry records one live executed API call or control-flow step.
type TraceEntry struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	Status    int    `json:"status"`
	Duration  int64  `json:"durationMs"`
	Detail    string `json:"detail,omitempty"`
}
