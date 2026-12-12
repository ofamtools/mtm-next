package mcpui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	agentcfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/ochazuke/core"
)

// Task queue and inline note thread MCP tool names.
const (
	ToolTaskQueue     = "task.queue"
	ToolTaskFlagAgent = "task.flag_agent"
	ToolTaskNote      = "task.note"
	ToolTaskThread    = "task.thread"
	ToolTaskDispatch  = "task.dispatch"
)

var taskQueueStatuses = []string{
	data.AgentStatusQueued,
	data.AgentStatusWorking,
	data.AgentStatusNeedsYou,
	data.AgentStatusDone,
	"open",
	"all",
}

// TaskTools serves the task.* MCP tools over a store.
type TaskTools struct {
	store *data.Store
	// ConfigDir holds settings.json for the lineage settings; empty gives
	// the defaults.
	ConfigDir string
}

// NewTaskTools returns the task queue and note thread tools over store.
func NewTaskTools(store *data.Store) *TaskTools { return &TaskTools{store: store} }

// --- arguments and results ----------------------------------------------------

// TaskQueueArgs are the arguments of task.queue.
type TaskQueueArgs struct {
	Project               string   `json:"project,omitempty"`
	Status                string   `json:"status,omitempty"`
	IncludeNotes          *bool    `json:"includeNotes,omitempty"`
	IncludeContext        *bool    `json:"includeContext,omitempty"`
	IncludeProjectContext *bool    `json:"includeProjectContext,omitempty"`
	ContextIDs            []string `json:"contextIds,omitempty"`
	// PromptContext overrides the agents.promptContext set for this call.
	PromptContext string `json:"promptContext,omitempty"`
}

// TaskQueueResult is what task.queue returns.
type TaskQueueResult struct {
	Items []data.AgentQueueItem `json:"items"`
	Count int                   `json:"count"`
}

// TaskFlagAgentArgs are the arguments of task.flag_agent.
type TaskFlagAgentArgs struct {
	Task        string `json:"task"`
	ForAgent    *bool  `json:"forAgent,omitempty"`
	Status      string `json:"status,omitempty"`
	AgentStatus string `json:"agentStatus,omitempty"`
	Assignee    string `json:"assignee,omitempty"`
	By          string `json:"by,omitempty"`
}

// TaskFlagAgentResult is what task.flag_agent returns.
type TaskFlagAgentResult struct {
	Task *data.Record `json:"task"`
}

// TaskNoteArgs are the arguments of task.note.
type TaskNoteArgs struct {
	Task        string            `json:"task"`
	Body        string            `json:"body,omitempty"`
	Title       string            `json:"title,omitempty"`
	AuthorKind  string            `json:"authorKind,omitempty"`
	AuthorLabel string            `json:"authorLabel,omitempty"`
	Pane        string            `json:"pane,omitempty"`
	Attachments []data.Attachment `json:"attachments,omitempty"`
	By          string            `json:"by,omitempty"`
}

// TaskNoteResult is what task.note returns.
type TaskNoteResult struct {
	Note *data.Record `json:"note"`
	Task *data.Record `json:"task"`
}

// TaskThreadArgs are the arguments of task.thread.
type TaskThreadArgs struct {
	Task string `json:"task"`
}

// TaskThreadResult is what task.thread returns.
type TaskThreadResult struct {
	Task        *data.Record      `json:"task"`
	Notes       []data.Record     `json:"notes"`
	Attachments []data.Attachment `json:"attachments"`
	Context     []data.Record     `json:"context"`
}

// TaskDispatchArgs are the arguments of task.dispatch.
type TaskDispatchArgs struct {
	Project               string   `json:"project,omitempty"`
	Status                string   `json:"status,omitempty"`
	Prompt                string   `json:"prompt,omitempty"`
	IncludeProjectContext *bool    `json:"includeProjectContext,omitempty"`
	ContextIDs            []string `json:"contextIds,omitempty"`
	// PromptContext overrides the agents.promptContext set for this call.
	PromptContext string `json:"promptContext,omitempty"`
}

// TaskDispatchResult is what task.dispatch returns.
type TaskDispatchResult struct {
	Prompt string                `json:"prompt"`
	Count  int                   `json:"count"`
	Tasks  []data.AgentQueueItem `json:"tasks"`
}

// ToolSpecs returns the task.* tool schemas from tools.json.
func (t *TaskTools) ToolSpecs() []ToolSpec {
	var st *data.Store
	if t != nil {
		st = t.store
	}
	return toolSpecsForGroup("task", st)
}

func normalizeQueueStatus(raw string) (string, error) {
	st := strings.TrimSpace(raw)
	if st == "" {
		return data.AgentStatusQueued, nil
	}
	if !slices.Contains(taskQueueStatuses, st) {
		return "", fmt.Errorf("invalid status %q (want %s)", st, strings.Join(taskQueueStatuses, ", "))
	}
	return st, nil
}

// Queue implements task.queue.
func (t *TaskTools) Queue(args TaskQueueArgs) (*TaskQueueResult, error) {
	if t == nil || t.store == nil {
		return nil, errors.New("store is nil")
	}
	status, err := normalizeQueueStatus(args.Status)
	if err != nil {
		return nil, err
	}
	includeNotes := true
	if args.IncludeNotes != nil {
		includeNotes = *args.IncludeNotes
	}
	includeContext := true
	if args.IncludeContext != nil {
		includeContext = *args.IncludeContext
	}
	projectID := strings.TrimSpace(args.Project)
	items, err := t.store.QueryAgentQueue(data.AgentQueueFilter{
		ProjectID:             projectID,
		Status:                status,
		IncludeSubtree:        projectID != "",
		IncludeNotes:          includeNotes,
		IncludeContext:        includeContext,
		IncludeProjectContext: args.IncludeProjectContext,
		ContextIDs:            args.ContextIDs,
		ContextSet:            agentcfg.ResolvePromptContextSet(args.PromptContext, args.IncludeProjectContext, t.ConfigDir),
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []data.AgentQueueItem{}
	}
	return &TaskQueueResult{Items: items, Count: len(items)}, nil
}

// FlagAgent implements task.flag_agent.
func (t *TaskTools) FlagAgent(actor core.Actor, args TaskFlagAgentArgs) (*TaskFlagAgentResult, error) {
	if t == nil || t.store == nil {
		return nil, errors.New("store is nil")
	}
	taskID := strings.TrimSpace(args.Task)
	if taskID == "" {
		return nil, errors.New("task is required")
	}
	status := strings.TrimSpace(args.Status)
	agentStatus := strings.TrimSpace(args.AgentStatus)
	if status != "" && agentStatus != "" && status != agentStatus {
		return nil, fmt.Errorf("conflicting status %q and agentStatus %q", status, agentStatus)
	}
	if status == "" {
		status = agentStatus
	}
	forAgent := status != data.AgentStatusNone
	if args.ForAgent != nil {
		forAgent = *args.ForAgent
	}
	rec, err := t.store.SetTaskAgentFlag(core.Ref{Kind: data.KindTask, ID: taskID}, forAgent, status, args.Assignee, actor)
	if err != nil {
		return nil, err
	}
	return &TaskFlagAgentResult{Task: &rec}, nil
}

// Note implements task.note.
func (t *TaskTools) Note(actor core.Actor, args TaskNoteArgs) (*TaskNoteResult, error) {
	if t == nil || t.store == nil {
		return nil, errors.New("store is nil")
	}
	taskID := strings.TrimSpace(args.Task)
	if taskID == "" {
		return nil, errors.New("task is required")
	}
	authorKind := strings.TrimSpace(args.AuthorKind)
	if authorKind == "" {
		authorKind = "agent"
	}
	note, err := t.store.AppendTaskNote(data.AppendTaskNoteInput{
		TaskID:      taskID,
		Title:       args.Title,
		Body:        args.Body,
		AuthorKind:  authorKind,
		AuthorLabel: args.AuthorLabel,
		PaneID:      args.Pane,
		Attachments: args.Attachments,
	}, actor)
	if err != nil {
		return nil, err
	}
	taskRec, err := t.store.Get(core.Ref{Kind: data.KindTask, ID: taskID})
	if err != nil {
		return nil, err
	}
	return &TaskNoteResult{Note: &note, Task: taskRec}, nil
}

// Thread implements task.thread.
func (t *TaskTools) Thread(args TaskThreadArgs) (*TaskThreadResult, error) {
	if t == nil || t.store == nil {
		return nil, errors.New("store is nil")
	}
	taskID := strings.TrimSpace(args.Task)
	if taskID == "" {
		return nil, errors.New("task is required")
	}
	taskRec, err := t.store.Get(core.Ref{Kind: data.KindTask, ID: taskID})
	if err != nil {
		return nil, err
	}
	notes, err := t.store.TaskNotes(taskID)
	if err != nil {
		return nil, err
	}
	if notes == nil {
		notes = []data.Record{}
	}
	ctxRecs, err := t.store.RelatedRecords(taskRec.Ref(), data.RelContext, data.Outgoing)
	if err != nil {
		return nil, err
	}
	activeCtx := make([]data.Record, 0, len(ctxRecs))
	for _, cr := range ctxRecs {
		if !cr.IsArchived() {
			activeCtx = append(activeCtx, cr)
		}
	}
	attachments := collectThreadAttachments(*taskRec, notes)
	return &TaskThreadResult{
		Task:        taskRec,
		Notes:       notes,
		Attachments: attachments,
		Context:     activeCtx,
	}, nil
}

func collectThreadAttachments(task data.Record, notes []data.Record) []data.Attachment {
	type attKey struct {
		kind string
		path string
		ref  string
	}
	seen := map[attKey]bool{}
	out := []data.Attachment{}
	add := func(v any) {
		for _, a := range data.DecodeAttachments(v) {
			k := attKey{kind: a.Kind, path: a.Path, ref: a.Ref}
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, a)
		}
	}
	if v, ok := task.Value("attachments"); ok {
		add(v)
	}
	for _, n := range notes {
		if v, ok := n.Value("attachments"); ok {
			add(v)
		}
	}
	return out
}

// Dispatch implements task.dispatch.
func (t *TaskTools) Dispatch(args TaskDispatchArgs) (*TaskDispatchResult, error) {
	if t == nil || t.store == nil {
		return nil, errors.New("store is nil")
	}
	status, err := normalizeQueueStatus(args.Status)
	if err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(args.Project)
	items, err := t.store.QueryAgentQueue(data.AgentQueueFilter{
		ProjectID:             projectID,
		Status:                status,
		IncludeSubtree:        projectID != "",
		IncludeNotes:          true,
		IncludeContext:        true,
		IncludeProjectContext: args.IncludeProjectContext,
		ContextIDs:            args.ContextIDs,
		ContextSet:            agentcfg.ResolvePromptContextSet(args.PromptContext, args.IncludeProjectContext, t.ConfigDir),
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []data.AgentQueueItem{}
	}
	cats, segment := agentcfg.LoadQueueDispatch(t.ConfigDir)
	prompt := cats.QueueDispatchPrompt(segment, "", agentcfg.PromptSelection{}, data.FormatAgentQueuePrompt(items, args.Prompt)).Prompt
	return &TaskDispatchResult{
		Prompt: prompt,
		Count:  len(items),
		Tasks:  items,
	}, nil
}
