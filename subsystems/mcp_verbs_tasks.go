package subsystems

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	promptContextSettingKey    = "agents.promptContext"
	autoInjectPromptContextKey = "context.autoInjectProjectContext"
	promptSubtasksSettingKey   = "agents.promptSubtasks"
	lineagePlaceAtSourceKey    = "lineage.placeAtSource"
	lineageJoinPlacementKey    = "lineage.joinPlacement"
	lineageRelateAuthorPaneKey = "lineage.relateAuthorPane"
	refinerFoldOriginalsKey    = "refiner.foldOriginals"
)

func (p *Prototype) registerTaskMCPPhase2Steps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	// Work ideas & review (3).
	steps["work.idea.mark"] = p.stepWorkIdeaMark
	steps["work.idea.promote"] = p.stepWorkIdeaPromote
	steps["work.mark_reviewed"] = p.stepWorkMarkReviewed

	// Tasks, threads & dispatch.
	steps["task.flag_agent"] = p.stepTaskFlagAgent
	steps["task.note"] = p.stepTaskNote
	steps["task.thread"] = p.stepTaskThread
	steps["task.dispatch"] = p.stepTaskDispatch
	p.registerTaskThreadSteps(steps)

	// Task lineage (3).
	steps["task.rewrite"] = p.stepTaskRewrite
	steps["task.split"] = p.stepTaskSplit
	steps["task.join"] = p.stepTaskJoin

	// Triage (2).
	steps["triage.ingest"] = p.stepTriageIngest
	steps["triage.evaluate"] = p.stepTriageEvaluate
}

func taskMCPPhase2VerbSpecs() []values.VerbSpec {
	return []values.VerbSpec{
		{
			ID:          "work.idea.mark",
			Description: "Toggle tasks between idea and raw in one undoable change set",
			Params: []values.ParamSpec{
				{Name: "id", Type: "string", Description: "one task ID"},
				{Name: "ids", Type: "list", Description: "task IDs; supply id or ids"},
				{Name: "by", Type: "string", Description: "agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "work.idea.promote",
			Description: "Create a new raw task from each task idea, keeping the source and linking derived_from",
			Params: []values.ParamSpec{
				{Name: "id", Type: "string", Description: "one task ID"},
				{Name: "ids", Type: "list", Description: "task IDs; supply id or ids"},
				{Name: "by", Type: "string", Description: "agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "work.mark_reviewed",
			Description: "Record that the owner reviewed the selected tasks in one undoable change set",
			Params: []values.ParamSpec{
				{Name: "id", Type: "string", Description: "one task ID"},
				{Name: "ids", Type: "list", Description: "task IDs; supply id or ids"},
				{Name: "by", Type: "string", Description: "agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "task.flag_agent",
			Description: "Flag or unflag a task for agent queue pickup and update its agentStatus and optional assignee",
			Params: []values.ParamSpec{
				{Name: "task", Type: "string", Description: "task ID; default $MTM_TASK_ID"},
				{Name: "forAgent", Type: "bool", Description: "whether the task is flagged for agent pickup; defaults to true unless status is none"},
				{Name: "status", Type: "string", Enum: []string{"queued", "working", "needs_you", "done", "none"}, Description: "agent workflow status"},
				{Name: "agentStatus", Type: "string", Enum: []string{"queued", "working", "needs_you", "done", "none"}, Description: "alias for status"},
				{Name: "assignee", Type: "string", Description: "agent harness or worker assigned to this task"},
				{Name: "by", Type: "string", Description: "agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "task.note",
			Description: "Append an inline note to a task's chronological note thread with optional attachments",
			Params: []values.ParamSpec{
				{Name: "task", Type: "string", Description: "task ID; default $MTM_TASK_ID"},
				{Name: "body", Type: "string", Description: "note body text (required unless title is given)"},
				{Name: "details", Type: "string", Description: "detailed answer or analysis in Markdown"},
				{Name: "title", Type: "string", Description: "optional note title; derived from the first body line when omitted"},
				{Name: "authorKind", Type: "string", Enum: []string{"owner", "agent", "system"}, Description: "who authored the note; default agent"},
				{Name: "authorLabel", Type: "string", Description: "display name of the note author"},
				{Name: "pane", Type: "string", Description: "pane ID the note was written from; default $MTM_PANE_ID"},
				{Name: "attachments", Type: "list", Description: "attached files, images, URLs, or context references"},
				{Name: "by", Type: "string", Description: "agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "task.thread",
			Description: "Read a task together with its chronological note thread, deduplicated attachments, and linked context records",
			Params: []values.ParamSpec{
				{Name: "task", Type: "string", Description: "task ID; default $MTM_TASK_ID"},
			},
		},
		{
			ID:          "task.dispatch",
			Description: "Query the agent task queue and render a deterministic Markdown pickup prompt",
			Params: []values.ParamSpec{
				{Name: "project", Type: "string", Description: "filter to this project/parent task ID and its descendants"},
				{Name: "status", Type: "string", Enum: []string{"queued", "working", "needs_you", "done", "open", "all"}, Description: "agent status filter; default queued"},
				{Name: "prompt", Type: "string", Description: "optional extra instructions prepended to the generated prompt"},
				{Name: "includeProjectContext", Type: "bool", Description: "include the project's prompt context; default true"},
				{Name: "contextIds", Type: "list", Description: "explicit context record IDs overriding the project's default official context bundle"},
				{Name: "promptContext", Type: "string", Description: "prompt-context set overriding agents.promptContext (marks joined with +, or none)"},
			},
		},
		{
			ID:          "task.rewrite",
			Description: "Create a rewrite of a task and link it to its source via derived_from",
			Params: []values.ParamSpec{
				{Name: "sourceID", Type: "string", Required: true, Description: "source task ID"},
				{Name: "title", Type: "string", Required: true, Description: "title of the new task"},
				{Name: "body", Type: "string", Description: "Markdown body of the new task"},
				{Name: "pane", Type: "string", Description: "pane that authored this write; default $MTM_PANE_ID"},
				{Name: "by", Type: "string", Description: "agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "task.split",
			Description: "Create tasks from a list of parts and link each to its source via split_from",
			Params: []values.ParamSpec{
				{Name: "sourceID", Type: "string", Required: true, Description: "source task ID"},
				{Name: "parts", Type: "list", Required: true, Description: "array of {title, body} parts to create"},
				{Name: "pane", Type: "string", Description: "pane that authored this write; default $MTM_PANE_ID"},
				{Name: "by", Type: "string", Description: "agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "task.join",
			Description: "Create a joined task and link it to all sources via joined_from",
			Params: []values.ParamSpec{
				{Name: "sourceIDs", Type: "list", Required: true, Description: "at least two source task IDs"},
				{Name: "title", Type: "string", Required: true, Description: "title of the new task"},
				{Name: "body", Type: "string", Description: "Markdown body of the new task"},
				{Name: "pane", Type: "string", Description: "pane that authored this write; default $MTM_PANE_ID"},
				{Name: "by", Type: "string", Description: "agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "triage.ingest",
			Description: "Record a signal and run all enabled triage rules on it immediately",
			Params: []values.ParamSpec{
				{Name: "title", Type: "string", Description: "what happened; default source and eventKind"},
				{Name: "source", Type: "string", Description: "where it came from: github, slack, ci, mail"},
				{Name: "eventKind", Type: "string", Description: "what kind of event it is: mention, review_request, failure"},
				{Name: "author", Type: "string", Description: "who or what caused it"},
				{Name: "container", Type: "string", Description: "where it happened: a repository, channel, or thread"},
				{Name: "body", Type: "string", Description: "the text of the event"},
				{Name: "url", Type: "string", Description: "link to the event"},
				{Name: "occurredAt", Type: "string", Description: "when it happened (RFC 3339); default now"},
				{Name: "task", Type: "string", Description: "task ID the signal belongs to"},
				{Name: "by", Type: "string", Description: "agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "triage.evaluate",
			Description: "Run enabled triage rules on one signal or on every unreviewed signal",
			Params: []values.ParamSpec{
				{Name: "signal", Type: "string", Description: "signal ID; empty evaluates every unreviewed signal"},
				{Name: "by", Type: "string", Description: "agent ID recorded on the change set; default mcp"},
			},
		},
	}
}

// --- Work ideas & review (3) -------------------------------------------------

func (p *Prototype) stepWorkIdeaMark(rs values.RunState, args values.Args) values.RunState {
	cs, err := p.records.ToggleTaskIdeas(collectTaskIDArgs(rs, args), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"changeSet": cs})
}

func (p *Prototype) stepWorkIdeaPromote(rs values.RunState, args values.Args) values.RunState {
	tasks, err := p.records.PromoteTaskIdeas(collectTaskIDArgs(rs, args), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"tasks": tasks})
}

func (p *Prototype) stepWorkMarkReviewed(rs values.RunState, args values.Args) values.RunState {
	cs, err := p.records.MarkWorkReviewed(collectTaskIDArgs(rs, args), time.Now().UTC(), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"changeSet": cs})
}

// --- Tasks, threads & dispatch (4) -------------------------------------------

func (p *Prototype) stepTaskFlagAgent(rs values.RunState, args values.Args) values.RunState {
	taskID := resolveTaskIDArg(rs, args, "task")
	if taskID == "" {
		return rs.Fail(errors.New("task is required"))
	}
	status := strings.TrimSpace(args.String("status", ""))
	agentStatus := strings.TrimSpace(args.String("agentStatus", ""))
	if status != "" && agentStatus != "" && status != agentStatus {
		return rs.Fail(fmt.Errorf("conflicting status %q and agentStatus %q", status, agentStatus))
	}
	status = cmp.Or(status, agentStatus)
	forAgent := status != data.AgentStatusNone
	if explicit, ok := args["forAgent"].(bool); ok {
		forAgent = explicit
	}
	rec, err := p.records.SetTaskAgentFlag(taskID, forAgent, status, args.String("assignee", ""), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"task": rec})
}

func (p *Prototype) stepTaskNote(rs values.RunState, args values.Args) values.RunState {
	taskID := resolveTaskIDArg(rs, args, "task")
	if taskID == "" {
		return rs.Fail(errors.New("task is required"))
	}
	var atts []data.Attachment
	if raw := args["attachments"]; raw != nil {
		if err := decodeJSONValue(raw, &atts); err != nil {
			return rs.Fail(fmt.Errorf("invalid attachments: %w", err))
		}
	}
	note, taskRec, err := p.records.AppendTaskNote(data.AppendTaskNoteInput{
		TaskID:      taskID,
		Title:       args.String("title", ""),
		Body:        args.String("body", ""),
		Details:     args.String("details", ""),
		AuthorKind:  cmp.Or(strings.TrimSpace(args.String("authorKind", "")), "agent"),
		AuthorLabel: args.String("authorLabel", ""),
		PaneID:      callPaneID(rs, args, "pane"),
		Attachments: atts,
	}, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"note": note, "task": taskRec})
}

func (p *Prototype) stepTaskThread(rs values.RunState, args values.Args) values.RunState {
	taskID := resolveTaskIDArg(rs, args, "task")
	if taskID == "" {
		return rs.Fail(errors.New("task is required"))
	}
	res, err := p.records.TaskThread(taskID)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepTaskDispatch(rs values.RunState, args values.Args) values.RunState {
	status := cmp.Or(strings.TrimSpace(args.String("status", "")), data.AgentStatusQueued)
	if !slices.Contains(validTaskQueueStatuses, status) {
		return rs.Fail(fmt.Errorf("invalid status %q (want %s)", status, strings.Join(validTaskQueueStatuses, ", ")))
	}
	projID := strings.TrimPrefix(strings.TrimSpace(args.String("project", "")), data.KindTask+":")
	var incProjCtx *bool
	if raw, ok := args["includeProjectContext"].(bool); ok {
		incProjCtx = &raw
	}
	ctxSet := p.resolvePromptContextSet(args.String("promptContext", ""), incProjCtx)
	res, err := p.records.DispatchAgentQueue(data.AgentQueueFilter{
		ProjectID:             projID,
		Status:                status,
		IncludeSubtree:        projID != "",
		IncludeNotes:          true,
		IncludeContext:        true,
		IncludeProjectContext: incProjCtx,
		ContextIDs:            stringListArg(args, "contextIds"),
		ContextSet:            ctxSet,
	}, args.String("prompt", ""))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) resolvePromptContextSet(explicit string, include *bool) string {
	if set := strings.TrimSpace(explicit); set != "" {
		return set
	}
	autoInject := p.settings == nil || p.settings.Bool(autoInjectPromptContextKey, true)
	if !autoInject && (include == nil || !*include) {
		return data.PromptContextNone
	}
	if p.settings == nil {
		return data.PromptContextDefault
	}
	return cmp.Or(strings.TrimSpace(p.settings.String(promptContextSettingKey, data.PromptContextDefault)), data.PromptContextDefault)
}

// --- Task lineage (3) --------------------------------------------------------

func (p *Prototype) lineageOptions(rs values.RunState, args values.Args) data.LineageOptions {
	opts := data.DefaultLineageOptions()
	relatePane := true
	if p.settings != nil {
		opts.PlaceAtSource = p.settings.Bool(lineagePlaceAtSourceKey, opts.PlaceAtSource)
		opts.JoinPlacement = cmp.Or(strings.TrimSpace(p.settings.String(lineageJoinPlacementKey, opts.JoinPlacement)), data.JoinPlacementFirst)
		opts.Fold = p.settings.Bool(refinerFoldOriginalsKey, opts.Fold)
		relatePane = p.settings.Bool(lineageRelateAuthorPaneKey, true)
	}
	if relatePane {
		opts.Pane = callPaneID(rs, args, "pane")
	}
	return opts
}

func (p *Prototype) stepTaskRewrite(rs values.RunState, args values.Args) values.RunState {
	sourceID := resolveTaskIDArg(rs, args, "sourceID")
	rec, err := p.records.RewriteTask(
		sourceID,
		args.String("title", ""),
		args.String("body", ""),
		p.lineageOptions(rs, args),
		callActorID(rs, args),
	)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"task": rec})
}

func (p *Prototype) stepTaskSplit(rs values.RunState, args values.Args) values.RunState {
	sourceID := resolveTaskIDArg(rs, args, "sourceID")
	parts, err := decodeTaskSplitParts(args["parts"])
	if err != nil {
		return rs.Fail(err)
	}
	recs, err := p.records.SplitTask(sourceID, parts, p.lineageOptions(rs, args), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"tasks": recs})
}

func (p *Prototype) stepTaskJoin(rs values.RunState, args values.Args) values.RunState {
	sourceIDs := taskIDListArg(args["sourceIDs"])
	rec, err := p.records.JoinTasks(
		sourceIDs,
		args.String("title", ""),
		args.String("body", ""),
		p.lineageOptions(rs, args),
		callActorID(rs, args),
	)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"task": rec})
}

// --- Triage (2) --------------------------------------------------------------

var triageIngestSkip = map[string]bool{
	"by":                  true,
	"contextRef":          true,
	values.CallContextKey: true,
}

func (p *Prototype) stepTriageIngest(rs values.RunState, args values.Args) values.RunState {
	fields := values.Map{}
	for k, v := range args {
		if triageIngestSkip[k] {
			continue
		}
		fields[k] = v
	}
	res, err := p.records.IngestSignal(fields, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", triageResultMap(res))
}

func (p *Prototype) stepTriageEvaluate(rs values.RunState, args values.Args) values.RunState {
	actor := callActorID(rs, args)
	signalID := strings.TrimSpace(args.String("signal", ""))
	if signalID == "" {
		res, err := p.records.EvaluateAllSignals(actor)
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithValue("", triageResultMap(res))
	}
	res, err := p.records.EvaluateSignal(signalID, actor)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", triageResultMap(res))
}

func triageResultMap(res records.TriageResult) values.Map {
	applied := res.Applied
	if applied == nil {
		applied = []records.TriageApplied{}
	}
	out := values.Map{
		"evaluated": res.Evaluated,
		"matched":   res.Matched,
		"applied":   applied,
	}
	if res.Signal != nil {
		out["signal"] = res.Signal
	}
	if len(res.Problems) > 0 {
		out["problems"] = res.Problems
	}
	if res.Duplicate {
		out["duplicate"] = true
	}
	if res.Outcome != nil {
		out["outcome"] = *res.Outcome
	}
	return out
}

// --- Argument helpers --------------------------------------------------------

func subjectTaskID(rs values.RunState) string {
	subject, ok := rs.Value("$subject")
	if !ok {
		return ""
	}
	if rec, ok := subject.(values.Record); ok && rec.Kind() == data.KindTask {
		return rec.Ref().ID
	}
	if ref, ok := (values.Args{"s": subject}).Ref("s"); ok && ref.Kind == data.KindTask {
		return ref.ID
	}
	return ""
}

func resolveTaskIDArg(rs values.RunState, args values.Args, key string) string {
	if raw := strings.TrimSpace(args.String(key, "")); raw != "" {
		return strings.TrimPrefix(raw, data.KindTask+":")
	}
	if ref, ok := args.Ref(key); ok && ref.Kind == data.KindTask && ref.ID != "" {
		return ref.ID
	}
	if key == "task" {
		if id := callTaskID(rs, nil); id != "" {
			return id
		}
	}
	return subjectTaskID(rs)
}

func collectTaskIDArgs(rs values.RunState, args values.Args) []string {
	ids := taskIDListArg(args["ids"])
	if raw := strings.TrimSpace(args.String("id", "")); raw != "" {
		ids = append(ids, raw)
	} else if ref, ok := args.Ref("id"); ok && ref.ID != "" {
		if ref.Kind != "" && ref.Kind != data.KindTask {
			ids = append(ids, ref.String())
		} else {
			ids = append(ids, ref.ID)
		}
	}
	if len(ids) == 0 {
		if sid := subjectTaskID(rs); sid != "" {
			ids = append(ids, sid)
		}
	}
	return ids
}

func taskIDListArg(raw any) []string {
	switch list := raw.(type) {
	case []string:
		return slices.Clone(list)
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			switch v := item.(type) {
			case string:
				out = append(out, v)
			case map[string]any:
				if ref, ok := (values.Args{"r": v}).Ref("r"); ok && ref.ID != "" {
					if ref.Kind != "" && ref.Kind != data.KindTask {
						out = append(out, ref.String())
					} else {
						out = append(out, ref.ID)
					}
				}
			}
		}
		return out
	default:
		return nil
	}
}

func decodeTaskSplitParts(raw any) ([]data.TaskSplitPart, error) {
	if raw == nil {
		return nil, errors.New("parts is required")
	}
	if items, ok := raw.([]any); ok {
		parts := make([]data.TaskSplitPart, 0, len(items))
		for _, item := range items {
			switch v := item.(type) {
			case string:
				parts = append(parts, data.TaskSplitPart{Title: v})
			case map[string]any:
				a := values.Args(v)
				parts = append(parts, data.TaskSplitPart{
					Title: a.String("title", ""),
					Body:  a.String("body", ""),
				})
			default:
				return nil, errors.New("each split part must be an object with title")
			}
		}
		return parts, nil
	}
	var direct []data.TaskSplitPart
	if err := decodeJSONValue(raw, &direct); err != nil {
		return nil, fmt.Errorf("invalid parts: %w", err)
	}
	return direct, nil
}
