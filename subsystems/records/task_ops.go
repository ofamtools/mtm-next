package records

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// ToggleTaskIdeas toggles each selected task between idea and raw in one
// undoable change set.
func (r *Records) ToggleTaskIdeas(ids []string, actorID string) (*data.ChangeSet, error) {
	return r.engine.ToggleTaskIdeas(ids, actorID)
}

// PromoteTaskIdeas creates a fresh raw task from each source task idea,
// preserving the source idea and linking derived_from.
func (r *Records) PromoteTaskIdeas(ids []string, actorID string) ([]data.Record, error) {
	return r.engine.PromoteTaskIdeas(ids, actorID)
}

// MarkWorkReviewed stamps ownerReviewedAt on the selected tasks in one undoable
// change set.
func (r *Records) MarkWorkReviewed(ids []string, at time.Time, actorID string) (*data.ChangeSet, error) {
	return r.engine.MarkWorkReviewed(ids, at, actorID)
}

// SetTaskAgentFlag atomically updates a task's forAgent, agentStatus, and
// optional agentAssignee fields.
func (r *Records) SetTaskAgentFlag(taskID string, forAgent bool, status, assignee, actorID string) (data.Record, error) {
	return r.engine.SetTaskAgentFlag(taskID, forAgent, status, assignee, actorID)
}

// AppendTaskNote appends a note to a task's chronological thread and returns
// both the created note and the updated task record.
func (r *Records) AppendTaskNote(in data.AppendTaskNoteInput, actorID string) (data.Record, *data.Record, error) {
	return r.engine.AppendTaskNote(in, actorID)
}

// MarkTaskNotesRead stamps unread agent notes on taskID with readAt and syncs local writes.
func (r *Records) MarkTaskNotesRead(taskID string, readAt time.Time, actorID string) (int, error) {
	return r.engine.MarkTaskNotesRead(taskID, readAt, actorID)
}

// TaskThread reads a task with its chronological note thread, deduplicated
// attachments (across the task and its notes), and active outgoing context.
func (r *Records) TaskThread(taskID string) (values.Map, error) {
	return r.engine.TaskThread(taskID)
}

// DispatchAgentQueue queries the agent task queue and renders a deterministic
// Markdown pickup prompt with full metadata, notes, attachments, and context.
func (r *Records) DispatchAgentQueue(filter data.AgentQueueFilter, extraPrompt string) (values.Map, error) {
	return r.engine.DispatchAgentQueue(filter, extraPrompt)
}

// RewriteTask creates a rewrite of sourceID linked via derived_from.
func (r *Records) RewriteTask(sourceID, title, body string, opts data.LineageOptions, actorID string) (*data.Record, error) {
	return r.engine.RewriteTask(sourceID, title, body, opts, actorID)
}

// SplitTask splits sourceID into multiple sibling tasks linked via split_from.
func (r *Records) SplitTask(sourceID string, parts []data.TaskSplitPart, opts data.LineageOptions, actorID string) ([]data.Record, error) {
	return r.engine.SplitTask(sourceID, parts, opts, actorID)
}

// JoinTasks combines two or more distinct source tasks into one task linked
// via joined_from.
func (r *Records) JoinTasks(sourceIDs []string, title, body string, opts data.LineageOptions, actorID string) (*data.Record, error) {
	return r.engine.JoinTasks(sourceIDs, title, body, opts, actorID)
}

func parseTaskRefs(ids []string) ([]core.Ref, error) {
	var refs []core.Ref
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), data.KindTask+":"))
		if id == "" || strings.Contains(id, ":") {
			return nil, errors.New("expected task IDs")
		}
		if !seen[id] {
			seen[id] = true
			refs = append(refs, core.Ref{Kind: data.KindTask, ID: id})
		}
	}
	if len(refs) == 0 {
		return nil, errors.New("id or ids is required")
	}
	return refs, nil
}

func stripTaskPrefix(raw string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), data.KindTask+":"))
}

func (e *engine) ToggleTaskIdeas(ids []string, actorID string) (*data.ChangeSet, error) {
	refs, err := parseTaskRefs(ids)
	if err != nil {
		return nil, err
	}
	cs, err := e.store.ToggleTaskIdeas(refs, actorOf(actorID, e.actor))
	if err != nil {
		return nil, err
	}
	e.SyncLocalWrites()
	return cs, nil
}

func (e *engine) PromoteTaskIdeas(ids []string, actorID string) ([]data.Record, error) {
	refs, err := parseTaskRefs(ids)
	if err != nil {
		return nil, err
	}
	actor := actorOf(actorID, e.actor)
	tasks := make([]data.Record, 0, len(refs))
	for _, ref := range refs {
		task, err := e.store.PromoteTaskIdea(ref.ID, actor)
		if err != nil {
			e.SyncLocalWrites()
			return nil, err
		}
		tasks = append(tasks, *task)
	}
	e.SyncLocalWrites()
	return tasks, nil
}

func (e *engine) MarkWorkReviewed(ids []string, at time.Time, actorID string) (*data.ChangeSet, error) {
	refs, err := parseTaskRefs(ids)
	if err != nil {
		return nil, err
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	cs, err := e.store.MarkWorkReviewed(refs, at, actorOf(actorID, e.actor))
	if err != nil {
		return nil, err
	}
	e.SyncLocalWrites()
	return cs, nil
}

func (e *engine) SetTaskAgentFlag(taskID string, forAgent bool, status, assignee, actorID string) (data.Record, error) {
	id := stripTaskPrefix(taskID)
	if id == "" {
		return data.Record{}, errors.New("task is required")
	}
	rec, err := e.store.SetTaskAgentFlag(
		core.Ref{Kind: data.KindTask, ID: id},
		forAgent,
		strings.TrimSpace(status),
		assignee,
		actorOf(actorID, e.actor),
	)
	if err != nil {
		return data.Record{}, err
	}
	e.SyncLocalWrites()
	return rec, nil
}

func (e *engine) AppendTaskNote(in data.AppendTaskNoteInput, actorID string) (data.Record, *data.Record, error) {
	in.TaskID = stripTaskPrefix(in.TaskID)
	if in.TaskID == "" {
		return data.Record{}, nil, errors.New("task is required")
	}
	in.AuthorKind = cmp.Or(strings.TrimSpace(in.AuthorKind), "agent")
	in.PaneID = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(in.PaneID), data.KindPane+":"))

	note, err := e.store.AppendTaskNote(in, actorOf(actorID, e.actor))
	if err != nil {
		return data.Record{}, nil, err
	}
	e.SyncLocalWrites()
	taskRec, err := e.store.Get(core.Ref{Kind: data.KindTask, ID: in.TaskID})
	if err != nil {
		return data.Record{}, nil, err
	}
	return note, taskRec, nil
}

func (e *engine) MarkTaskNotesRead(taskID string, readAt time.Time, actorID string) (int, error) {
	id := stripTaskPrefix(taskID)
	if id == "" {
		return 0, errors.New("task is required")
	}
	marked, err := e.store.MarkTaskNotesRead(id, readAt, actorOf(actorID, e.actor))
	if err != nil {
		return 0, err
	}
	if marked > 0 {
		e.SyncLocalWrites()
	}
	return marked, nil
}

func (e *engine) TaskThread(taskID string) (values.Map, error) {
	id := stripTaskPrefix(taskID)
	if id == "" {
		return nil, errors.New("task is required")
	}
	taskRec, err := e.store.Get(core.Ref{Kind: data.KindTask, ID: id})
	if err != nil {
		return nil, err
	}
	notes, err := e.store.TaskNotes(id)
	if err != nil {
		return nil, err
	}
	if notes == nil {
		notes = []data.Record{}
	}
	ctxRecs, err := e.store.RelatedRecords(taskRec.Ref(), data.RelContext, data.Outgoing)
	if err != nil {
		return nil, err
	}
	activeCtx := make([]data.Record, 0, len(ctxRecs))
	for _, cr := range ctxRecs {
		if !cr.IsArchived() {
			activeCtx = append(activeCtx, cr)
		}
	}
	type attKey struct{ kind, path, ref string }
	seen := map[attKey]bool{}
	atts := []data.Attachment{}
	for _, rec := range append([]data.Record{*taskRec}, notes...) {
		if v, ok := rec.Value("attachments"); ok {
			for _, a := range data.DecodeAttachments(v) {
				if k := (attKey{a.Kind, a.Path, a.Ref}); !seen[k] {
					seen[k] = true
					atts = append(atts, a)
				}
			}
		}
	}
	return values.Map{
		"task":        taskRec,
		"notes":       notes,
		"attachments": atts,
		"context":     activeCtx,
	}, nil
}

func (e *engine) DispatchAgentQueue(filter data.AgentQueueFilter, extraPrompt string) (values.Map, error) {
	items, err := e.QueryAgentQueue(filter)
	if err != nil {
		return nil, err
	}
	prompt := data.FormatAgentQueuePrompt(items, extraPrompt)
	return values.Map{
		"prompt": prompt,
		"count":  len(items),
		"tasks":  items,
	}, nil
}

func (e *engine) RewriteTask(sourceID, title, body string, opts data.LineageOptions, actorID string) (*data.Record, error) {
	id := stripTaskPrefix(sourceID)
	if id == "" {
		return nil, errors.New("sourceID is required")
	}
	rec, err := e.store.RewriteTask(id, title, body, actorOf(actorID, e.actor), opts)
	if err != nil {
		return nil, err
	}
	e.SyncLocalWrites()
	return rec, nil
}

func (e *engine) SplitTask(sourceID string, parts []data.TaskSplitPart, opts data.LineageOptions, actorID string) ([]data.Record, error) {
	id := stripTaskPrefix(sourceID)
	if id == "" {
		return nil, errors.New("sourceID is required")
	}
	recs, err := e.store.SplitTask(id, parts, actorOf(actorID, e.actor), opts)
	if err != nil {
		return nil, err
	}
	e.SyncLocalWrites()
	return recs, nil
}

func (e *engine) JoinTasks(sourceIDs []string, title, body string, opts data.LineageOptions, actorID string) (*data.Record, error) {
	cleaned := make([]string, 0, len(sourceIDs))
	for _, raw := range sourceIDs {
		if id := stripTaskPrefix(raw); id != "" {
			cleaned = append(cleaned, id)
		}
	}
	if len(cleaned) < 2 {
		return nil, fmt.Errorf("sourceIDs needs at least two task IDs")
	}
	rec, err := e.store.JoinTasks(cleaned, title, body, actorOf(actorID, e.actor), opts)
	if err != nil {
		return nil, err
	}
	e.SyncLocalWrites()
	return rec, nil
}
