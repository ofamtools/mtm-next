package mcpui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	agentcfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/triage"
	"ofam.dev/ochazuke/core"
)

const (
	ToolLaneStart           = "lane.start"
	ToolLaneUpdate          = "lane.update"
	ToolLaneLog             = "lane.log"
	ToolLaneAttach          = "lane.attach"
	EnvPaneID               = "MTM_PANE_ID"
	EnvTaskID               = "MTM_TASK_ID"
	ToolTaskQueue           = "task.queue"
	ToolTaskFlagAgent       = "task.flag_agent"
	ToolTaskNote            = "task.note"
	ToolTaskThread          = "task.thread"
	ToolTaskDispatch        = "task.dispatch"
	ToolTaskRewrite         = "task." + data.TaskTypeRewrite
	ToolTaskSplit           = "task." + data.TaskTypeSplit
	ToolTaskJoin            = "task." + data.TaskTypeJoin
	ToolWorkIdeaMark        = "work.idea.mark"
	ToolWorkIdeaPromote     = "work.idea.promote"
	ToolWorkMarkReviewed    = "work.mark_reviewed"
	ToolRefinerRun          = "refiner.run"
	ToolRefinerPropose      = "refiner.propose"
	ToolRefinerApprove      = "refiner.approve"
	ToolRefinerApproveQueue = "refiner.approve_queue"
	ToolRefinerLeaveRaw     = "refiner.leave_raw"
	ToolRefinerDeny         = "refiner.deny"
	ToolTriageIngest        = "triage.ingest"
	ToolTriageEvaluate      = "triage.evaluate"
)

var (
	attachRelations = map[string]string{
		data.KindDocument: data.RelCreated, data.KindPage: data.RelCreated,
		data.KindQuestion: data.RelCreated, data.KindCommand: data.RelCreated,
		data.KindContext: data.RelContext, data.KindRun: data.RelRun, data.KindPane: data.RelClaim,
	}
	laneAliases       = map[string]string{"status": "laneStatus"}
	laneStartSkip     = map[string]bool{"id": true, "pane": true, "by": true}
	laneUpdateSkip    = map[string]bool{"lane": true, "by": true}
	signalIngestSkip  = map[string]bool{"by": true}
	taskQueueStatuses = []string{data.AgentStatusQueued, data.AgentStatusWorking, data.AgentStatusNeedsYou, data.AgentStatusDone, "open", "all"}
)

// --- lanes --------------------------------------------------------------------

type LaneTools struct {
	store  *data.Store
	Getenv func(string) string
}

func NewLaneTools(store *data.Store) *LaneTools { return &LaneTools{store: store} }
func laneRef(id string) core.Ref                { return core.Ref{Kind: data.KindLane, ID: id} }
func LogTitle(kind, text string) string         { return cmp.Or(kind, "note") + ": " + text }

type (
	laneLogArgs struct {
		Lane string `json:"lane"`
		Kind string `json:"kind,omitempty"`
		Text string `json:"text"`
		Body string `json:"body,omitempty"`
		By   string `json:"by,omitempty"`
	}
	laneAttachArgs struct {
		Lane     string `json:"lane"`
		Kind     string `json:"kind"`
		ID       string `json:"id"`
		Relation string `json:"relation,omitempty"`
		By       string `json:"by,omitempty"`
	}
	LaneResult struct {
		Lane  *data.Record   `json:"lane"`
		Claim *data.Relation `json:"claim,omitempty"`
	}
	LaneLogResult struct {
		Note     *data.Record   `json:"note"`
		Relation *data.Relation `json:"relation"`
	}
	LaneAttachResult struct {
		Relation *data.Relation `json:"relation"`
	}
)

func decodeSchemaMap(st *data.Store, kind string, raw json.RawMessage, aliases map[string]string, skip map[string]bool, forUpdate bool) (map[string]any, map[string]any, error) {
	var m map[string]any
	if err := json.Unmarshal(normalizeRawArgs(raw), &m); err != nil {
		return nil, nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if m == nil {
		m = map[string]any{}
	}
	schema, ok := st.Registry().Get(kind)
	if !ok {
		return nil, nil, fmt.Errorf("%s schema missing", kind)
	}
	fields, err := extractSchemaFields(schema, m, aliases, skip, forUpdate)
	return m, fields, err
}

func strFromMap(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func (l *LaneTools) handleStart(ctx context.Context, raw json.RawMessage) (any, error) {
	m, fields, err := decodeSchemaMap(l.store, data.KindLane, raw, laneAliases, laneStartSkip, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(data.Text(fields["title"])) == "" {
		return nil, errors.New("title is required")
	}
	actor := callActor(ctx, strFromMap(m, "by"))
	pane := cmp.Or(strFromMap(m, "pane"), resolveEnv(ctx, l.Getenv, EnvPaneID))
	task := contentPaneTask(lookupContentPane(l.store, pane), cmp.Or(strFromMap(m, "task"), resolveEnv(ctx, l.Getenv, EnvTaskID)))
	if task != "" {
		fields["task"] = taskRef(task)
	}
	lane, _, err := l.store.Create(data.CreateInput{Kind: data.KindLane, ID: strFromMap(m, "id"), Fields: fields}, actor)
	if err != nil {
		return nil, err
	}
	out := &LaneResult{Lane: lane}
	if pane != "" {
		if out.Claim, _, err = l.store.Relate(data.RelateInput{From: lane.Ref(), Kind: data.RelClaim, To: paneRef(pane)}, actor); err != nil {
			return nil, err
		}
		if task != "" {
			if _, _, err = l.store.Relate(data.RelateInput{From: taskRef(task), Kind: data.RelClaim, To: paneRef(pane)}, actor); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (l *LaneTools) handleUpdate(ctx context.Context, raw json.RawMessage) (any, error) {
	m, fields, err := decodeSchemaMap(l.store, data.KindLane, raw, laneAliases, laneUpdateSkip, true)
	if err != nil {
		return nil, err
	}
	laneID := strFromMap(m, "lane")
	if laneID == "" {
		return nil, errors.New("lane is required")
	}
	if _, err := l.store.Get(laneRef(laneID)); err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return nil, errors.New("nothing to update: give status, summary or another field")
	}
	lane, _, err := l.store.Patch(data.PatchInput{Ref: laneRef(laneID), Fields: fields}, callActor(ctx, strFromMap(m, "by")))
	if err != nil {
		return nil, err
	}
	return &LaneResult{Lane: lane}, nil
}

func (l *LaneTools) Log(actor core.Actor, args laneLogArgs) (*LaneLogResult, error) {
	if args.Lane == "" || strings.TrimSpace(args.Text) == "" {
		return nil, errors.New("lane and text are required")
	}
	lane, err := l.store.Get(laneRef(args.Lane))
	if err != nil {
		return nil, err
	}
	kind := cmp.Or(strings.ToLower(strings.TrimSpace(args.Kind)), "note")
	fields := map[string]any{"title": LogTitle(kind, args.Text), "logKind": kind, "loggedAt": time.Now().UTC().Format(data.TimeFormat)}
	setIfNonEmpty(fields, "body", args.Body)
	if task, ok := lane.RefField("task"); ok {
		fields["task"] = task
	}
	note, _, err := l.store.Create(data.CreateInput{Kind: data.KindNote, Fields: fields}, actor)
	if err != nil {
		return nil, err
	}
	rel, _, err := l.store.Relate(data.RelateInput{From: note.Ref(), Kind: data.RelAbout, To: lane.Ref()}, actor)
	if err != nil {
		return nil, err
	}
	return &LaneLogResult{Note: note, Relation: rel}, nil
}

func (l *LaneTools) Attach(actor core.Actor, args laneAttachArgs) (*LaneAttachResult, error) {
	if args.Lane == "" || args.Kind == "" || args.ID == "" {
		return nil, errors.New("lane, kind and id are required")
	}
	if _, err := l.store.Get(laneRef(args.Lane)); err != nil {
		return nil, err
	}
	rel, _, err := l.store.Relate(data.RelateInput{From: laneRef(args.Lane), Kind: cmp.Or(args.Relation, attachRelations[args.Kind], data.RelCreated), To: core.Ref{Kind: args.Kind, ID: args.ID}}, actor)
	if err != nil {
		return nil, err
	}
	return &LaneAttachResult{Relation: rel}, nil
}

// --- tasks & lineage ----------------------------------------------------------

type TaskTools struct {
	store     *data.Store
	ConfigDir string
}

func NewTaskTools(store *data.Store) *TaskTools { return &TaskTools{store: store} }
func (t *TaskTools) ToolSpecs() []ToolSpec      { return toolSpecsForGroup("task", storeOf(t)) }

type (
	TaskQueueArgs struct {
		Project               string   `json:"project,omitempty"`
		Status                string   `json:"status,omitempty"`
		IncludeNotes          *bool    `json:"includeNotes,omitempty"`
		IncludeContext        *bool    `json:"includeContext,omitempty"`
		IncludeProjectContext *bool    `json:"includeProjectContext,omitempty"`
		ContextIDs            []string `json:"contextIds,omitempty"`
		PromptContext         string   `json:"promptContext,omitempty"`
	}
	TaskFlagAgentArgs struct {
		Task        string `json:"task"`
		ForAgent    *bool  `json:"forAgent,omitempty"`
		Status      string `json:"status,omitempty"`
		AgentStatus string `json:"agentStatus,omitempty"`
		Assignee    string `json:"assignee,omitempty"`
		By          string `json:"by,omitempty"`
	}
	TaskNoteArgs struct {
		Task        string            `json:"task"`
		Body        string            `json:"body,omitempty"`
		Title       string            `json:"title,omitempty"`
		AuthorKind  string            `json:"authorKind,omitempty"`
		AuthorLabel string            `json:"authorLabel,omitempty"`
		Pane        string            `json:"pane,omitempty"`
		Attachments []data.Attachment `json:"attachments,omitempty"`
		By          string            `json:"by,omitempty"`
	}
	TaskThreadArgs struct {
		Task string `json:"task"`
	}
	TaskDispatchArgs struct {
		Project               string   `json:"project,omitempty"`
		Status                string   `json:"status,omitempty"`
		Prompt                string   `json:"prompt,omitempty"`
		IncludeProjectContext *bool    `json:"includeProjectContext,omitempty"`
		ContextIDs            []string `json:"contextIds,omitempty"`
		PromptContext         string   `json:"promptContext,omitempty"`
	}
	taskRewriteArgs struct {
		Pane     string `json:"pane,omitempty"`
		SourceID string `json:"sourceID"`
		Title    string `json:"title"`
		Body     string `json:"body,omitempty"`
		By       string `json:"by,omitempty"`
	}
	taskSplitArgs struct {
		Pane     string               `json:"pane,omitempty"`
		SourceID string               `json:"sourceID"`
		Parts    []data.TaskSplitPart `json:"parts"`
		By       string               `json:"by,omitempty"`
	}
	taskJoinArgs struct {
		Pane      string   `json:"pane,omitempty"`
		SourceIDs []string `json:"sourceIDs"`
		Title     string   `json:"title"`
		Body      string   `json:"body,omitempty"`
		By        string   `json:"by,omitempty"`
	}
	taskLineageArgs struct {
		taskRewriteArgs
		Op        string               `json:"op,omitempty"`
		SourceIDs []string             `json:"sourceIDs,omitempty"`
		Parts     []data.TaskSplitPart `json:"parts,omitempty"`
	}
	taskLineageResult struct {
		Task  *data.Record  `json:"task,omitempty"`
		Tasks []data.Record `json:"tasks,omitempty"`
	}
)

func boolOr(p *bool, def bool) bool {
	if p != nil {
		return *p
	}
	return def
}

func (t *TaskTools) needTask(raw string) (string, error) {
	if err := needStore(storeOf(t)); err != nil {
		return "", err
	}
	if id := strings.TrimSpace(raw); id != "" {
		return id, nil
	}
	return "", errors.New("task is required")
}

func (t *TaskTools) queryQueue(ctx context.Context, project, rawStatus string, incNotes, incCtx bool, incProjCtx *bool, ctxIDs []string, promptCtx string) ([]data.AgentQueueItem, error) {
	if err := needStore(storeOf(t)); err != nil {
		return nil, err
	}
	st := cmp.Or(strings.TrimSpace(rawStatus), data.AgentStatusQueued)
	if !slices.Contains(taskQueueStatuses, st) {
		return nil, fmt.Errorf("invalid status %q (want %s)", st, strings.Join(taskQueueStatuses, ", "))
	}
	projID := strings.TrimSpace(project)
	items, err := t.store.QueryAgentQueue(data.AgentQueueFilter{
		ProjectID: projID, Status: st, IncludeSubtree: projID != "",
		IncludeNotes: incNotes, IncludeContext: incCtx, IncludeProjectContext: incProjCtx,
		ContextIDs: ctxIDs, ContextSet: agentcfg.ResolvePromptContextSet(promptCtx, incProjCtx, resolveConfigDir(ctx, t.ConfigDir, nil)),
	})
	if err != nil {
		return nil, err
	}
	return nonNil(items), nil
}

func (t *TaskTools) queueCtx(ctx context.Context, args TaskQueueArgs) (map[string]any, error) {
	items, err := t.queryQueue(ctx, args.Project, args.Status, boolOr(args.IncludeNotes, true), boolOr(args.IncludeContext, true), args.IncludeProjectContext, args.ContextIDs, args.PromptContext)
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": items, "count": len(items)}, nil
}

func (t *TaskTools) dispatchCtx(ctx context.Context, args TaskDispatchArgs) (map[string]any, error) {
	items, err := t.queryQueue(ctx, args.Project, args.Status, true, true, args.IncludeProjectContext, args.ContextIDs, args.PromptContext)
	if err != nil {
		return nil, err
	}
	cats, segment := agentcfg.LoadQueueDispatch(resolveConfigDir(ctx, t.ConfigDir, nil))
	prompt := cats.QueueDispatchPrompt(segment, "", agentcfg.PromptSelection{}, data.FormatAgentQueuePrompt(items, args.Prompt)).Prompt
	return map[string]any{"prompt": prompt, "count": len(items), "tasks": items}, nil
}

func (t *TaskTools) FlagAgent(actor core.Actor, args TaskFlagAgentArgs) (map[string]any, error) {
	taskID, err := t.needTask(args.Task)
	if err != nil {
		return nil, err
	}
	status, agentStatus := strings.TrimSpace(args.Status), strings.TrimSpace(args.AgentStatus)
	if status != "" && agentStatus != "" && status != agentStatus {
		return nil, fmt.Errorf("conflicting status %q and agentStatus %q", status, agentStatus)
	}
	status = cmp.Or(status, agentStatus)
	rec, err := t.store.SetTaskAgentFlag(taskRef(taskID), boolOr(args.ForAgent, status != data.AgentStatusNone), status, args.Assignee, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"task": &rec}, nil
}

func (t *TaskTools) Note(actor core.Actor, args TaskNoteArgs) (map[string]any, error) {
	taskID, err := t.needTask(args.Task)
	if err != nil {
		return nil, err
	}
	note, err := t.store.AppendTaskNote(data.AppendTaskNoteInput{
		TaskID: taskID, Title: args.Title, Body: args.Body,
		AuthorKind:  cmp.Or(strings.TrimSpace(args.AuthorKind), "agent"),
		AuthorLabel: args.AuthorLabel, PaneID: args.Pane, Attachments: args.Attachments,
	}, actor)
	if err != nil {
		return nil, err
	}
	taskRec, err := t.store.Get(taskRef(taskID))
	if err != nil {
		return nil, err
	}
	return map[string]any{"note": &note, "task": taskRec}, nil
}

func (t *TaskTools) Thread(args TaskThreadArgs) (map[string]any, error) {
	taskID, err := t.needTask(args.Task)
	if err != nil {
		return nil, err
	}
	taskRec, err := t.store.Get(taskRef(taskID))
	if err != nil {
		return nil, err
	}
	notes, err := t.store.TaskNotes(taskID)
	if err != nil {
		return nil, err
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
	type attKey struct{ kind, path, ref string }
	seen, atts := map[attKey]bool{}, []data.Attachment{}
	for _, rec := range append([]data.Record{*taskRec}, notes...) {
		if v, ok := rec.Value("attachments"); ok {
			for _, a := range data.DecodeAttachments(v) {
				if k := (attKey{a.Kind, a.Path, a.Ref}); !seen[k] {
					seen[k], atts = true, append(atts, a)
				}
			}
		}
	}
	return map[string]any{"task": taskRec, "notes": nonNil(notes), "attachments": atts, "context": activeCtx}, nil
}

func (t *TaskTools) runLineage(ctx context.Context, actor core.Actor, args taskLineageArgs) (taskLineageResult, error) {
	var res taskLineageResult
	dir := resolveConfigDir(ctx, t.ConfigDir, nil)
	settings, err := agentcfg.LoadLineageSettings(dir)
	if err != nil {
		return res, fmt.Errorf("lineage settings: %w", err)
	}
	refiner, err := agentcfg.LoadRefinerSettings(dir)
	if err != nil {
		return res, fmt.Errorf("refiner settings: %w", err)
	}
	opts, who := settings.Options(refiner.FoldOriginals, args.Pane), agentActor(actor, args.By)
	switch args.Op {
	case data.TaskTypeRewrite:
		res.Task, err = t.store.RewriteTask(args.SourceID, args.Title, args.Body, who, opts)
	case data.TaskTypeSplit:
		res.Tasks, err = t.store.SplitTask(args.SourceID, args.Parts, who, opts)
	case data.TaskTypeJoin:
		res.Task, err = t.store.JoinTasks(args.SourceIDs, args.Title, args.Body, who, opts)
	default:
		return res, fmt.Errorf("unknown task lineage op %q", args.Op)
	}
	return res, err
}

// --- work ideas & refiner -----------------------------------------------------

type (
	WorkIdeaArgs struct {
		ID  string   `json:"id,omitempty"`
		IDs []string `json:"ids,omitempty"`
	}
	workIdeaOpArgs struct {
		WorkIdeaArgs
		Op string `json:"op,omitempty"`
	}
	WorkIdeaResult struct {
		Tasks     []data.Record   `json:"tasks,omitempty"`
		ChangeSet *data.ChangeSet `json:"changeSet,omitempty"`
	}
	refinerTaskArgs struct {
		Sources []string `json:"sources"`
		Items   []string `json:"items"`
		Project string   `json:"project"`
		Queue   string   `json:"queue"`
	}
	refinerActionArgs struct {
		refinerTaskArgs
		Op string `json:"op,omitempty"`
	}
)

func (b *Toolbox) callWorkIdea(_ context.Context, actor core.Actor, args workIdeaOpArgs) (WorkIdeaResult, error) {
	var res WorkIdeaResult
	st := b.store()
	if st == nil {
		return res, errors.New("store unavailable")
	}
	ids := append([]string{}, args.IDs...)
	if args.ID != "" {
		ids = append(ids, args.ID)
	}
	var refs []core.Ref
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(id), data.KindTask+":"))
		if id == "" || strings.Contains(id, ":") {
			return res, errors.New("expected task IDs")
		}
		if !seen[id] {
			refs, seen[id] = append(refs, taskRef(id)), true
		}
	}
	if len(refs) == 0 {
		return res, errors.New("id or ids is required")
	}
	var err error
	switch args.Op {
	case "mark":
		res.ChangeSet, err = st.ToggleTaskIdeas(refs, actor)
	case "mark_reviewed":
		res.ChangeSet, err = st.MarkWorkReviewed(refs, time.Now().UTC(), actor)
	case "promote":
		for _, ref := range refs {
			task, e := st.PromoteTaskIdea(ref.ID, actor)
			if e != nil {
				return res, e
			}
			res.Tasks = append(res.Tasks, *task)
		}
	default:
		return res, fmt.Errorf("unknown work op %q", args.Op)
	}
	return res, err
}

func refinerTaskRefs(ids []string) []core.Ref {
	refs := make([]core.Ref, len(ids))
	for i, id := range ids {
		refs[i] = taskRef(strings.TrimSpace(id))
	}
	return refs
}

func refinerConfig(ctx context.Context) (string, agentcfg.RefinerSettings, error) {
	dir := resolveConfigDir(ctx, "", nil)
	s, err := agentcfg.LoadRefinerSettings(dir)
	if err != nil {
		return "", s, fmt.Errorf("refiner settings: %w", err)
	}
	return dir, s, nil
}

func (b *Toolbox) callRefinerPropose(ctx context.Context, actor core.Actor, req data.RefineProposalRequest) (any, error) {
	dir, settings, err := refinerConfig(ctx)
	if err != nil {
		return nil, err
	}
	lineage, err := agentcfg.LoadLineageSettings(dir)
	if err != nil {
		return nil, fmt.Errorf("lineage settings: %w", err)
	}
	return data.ProposeRefinementWith(b.Data.store, req.Input(), settings.AutoAccept, actor, lineage.Options(settings.FoldOriginals, firstTrim(req.Pane, resolveEnv(ctx, nil, EnvPaneID))))
}

func (b *Toolbox) callRefinerRun(ctx context.Context, actor core.Actor, args refinerTaskArgs) (map[string]any, error) {
	dir, settings, err := refinerConfig(ctx)
	if err != nil {
		return nil, err
	}
	if b.Panes == nil || b.Panes.Runtime == nil {
		return nil, errors.New("refiner: live daemon runtime not available")
	}
	project := strings.TrimSpace(args.Project)
	if project == "" {
		if id := firstTrim(append(args.Sources, resolveEnv(ctx, nil, EnvTaskID))...); id != "" {
			project = b.Data.store.RootTaskID(id)
		}
	}
	body, count, err := b.Data.store.RefinerHandoff(project, refinerTaskRefs(args.Sources))
	if err != nil {
		return nil, err
	}
	catalog, err := agentcfg.LoadAgentCatalogs(dir)
	if err != nil {
		return nil, err
	}
	dispatch, err := catalog.ComposeSelected(settings.PromptSegment, nil, body, agentcfg.PromptSelection{ProfileID: settings.AgentProfile})
	if err != nil {
		return nil, err
	}
	if dispatch, err = agentcfg.CompleteRefinerDispatch(dispatch, settings.AgentProfile); err != nil {
		return nil, err
	}
	warnings := dispatch.Warnings
	if model := strings.TrimSpace(dispatch.Profile.Model); model != "" {
		warnings = append(warnings, fmt.Sprintf("launching without model %s: pane.spawn does not select a model", model))
	}
	pane, err := b.Panes.Spawn(ctx, actor, PaneSpawnArgs{Title: "Refiner", Project: project, Harness: dispatch.Profile.Harness, Prompt: dispatch.Prompt})
	out := map[string]any{"pane": pane, "count": count}
	if len(warnings) > 0 {
		out["warnings"] = warnings
	}
	return out, err
}

func (b *Toolbox) callRefinerAction(ctx context.Context, actor core.Actor, args refinerActionArgs) (any, error) {
	_, settings, err := refinerConfig(ctx)
	if err != nil {
		return nil, err
	}
	st := b.Data.store
	switch args.Op {
	case "approve":
		return st.RefinerApprove(refinerTaskRefs(args.Items), settings.FoldOriginals, actor)
	case "approve_queue":
		return st.RefinerApproveQueue(refinerTaskRefs(args.Items), args.Queue, settings.FoldOriginals, actor)
	case "leave_raw":
		return st.RefinerLeaveRawItems(refinerTaskRefs(args.Sources), actor)
	case "deny":
		return st.RefinerDeny(refinerTaskRefs(args.Items), actor)
	default:
		return nil, fmt.Errorf("unknown refiner op %q", args.Op)
	}
}

// --- triage -------------------------------------------------------------------

type TriageTools struct{ store *data.Store }

func NewTriageTools(store *data.Store) *TriageTools { return &TriageTools{store: store} }

type (
	triageEvaluateArgs struct {
		Signal string `json:"signal,omitempty"`
		By     string `json:"by,omitempty"`
	}
	TriageResult struct {
		Signal *data.Record `json:"signal,omitempty"`
		triage.Result
	}
)

func (t *TriageTools) handleIngest(ctx context.Context, raw json.RawMessage) (any, error) {
	m, fields, err := decodeSchemaMap(t.store, data.KindSignal, raw, nil, signalIngestSkip, false)
	if err != nil {
		return nil, err
	}
	rec, res, err := triage.Ingest(t.store, fields, callActor(ctx, strFromMap(m, "by")))
	if err != nil {
		return nil, err
	}
	return &TriageResult{Signal: rec, Result: res}, nil
}

func (t *TriageTools) Evaluate(actor core.Actor, args triageEvaluateArgs) (*TriageResult, error) {
	if args.Signal == "" {
		res, err := triage.ApplyAll(t.store, actor)
		return &TriageResult{Result: res}, err
	}
	rec, err := t.store.Get(core.Ref{Kind: data.KindSignal, ID: args.Signal})
	if err != nil {
		return nil, err
	}
	res, err := triage.Evaluate(t.store, *rec, actor)
	if err != nil {
		return nil, err
	}
	if fresh, gerr := t.store.Get(rec.Ref()); gerr == nil {
		rec = fresh
	}
	return &TriageResult{Signal: rec, Result: res}, nil
}
