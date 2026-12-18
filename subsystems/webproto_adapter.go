package subsystems

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/checklists"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/steps"
	"ofam.dev/mtm-next/subsystems/todo"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/webproto"
)

func (p *Prototype) initWebPrototype() {
	searcher := &recordsPortAdapter{records: p.Records()}
	ports := webproto.Ports{
		Todo: &todoPortAdapter{
			todo:    p.Todo(),
			steps:   p.Steps(),
			records: p.Records(),
			clock:   p.todoNow,
		},
		Steps: &stepsPortAdapter{
			steps: p.Steps(),
		},
		Checklists: &checklistsPortAdapter{
			checklists: p.Checklists(),
			records:    p.Records(),
			searcher:   searcher,
		},
		Records: searcher,
		Pipelines: &pipelinesPortAdapter{
			pipeline: p.Pipeline(),
			records:  p.Records(),
			actions:  p.Actions(),
		},
		Actions: &actionsPortAdapter{
			actions: p.Actions(),
			catalog: p.Catalog(),
		},
	}
	var opts []webproto.Option
	if cfg := p.Config(); cfg != nil {
		if dir := strings.TrimSpace(cfg.Dir()); dir != "" {
			opts = append(opts, webproto.WithSpecPath(filepath.Join(dir, "webproto-spec.json")))
		}
	}
	p.webproto = webproto.New(ports, opts...)
}

func mapWebprotoError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, data.ErrNotFound), errors.Is(err, checklists.ErrItemNotFound):
		return fmt.Errorf("%w: %v", webproto.ErrNotFound, err)
	case errors.Is(err, todo.ErrInvalidTaskRef):
		return fmt.Errorf("%w: %v", webproto.ErrInvalidInput, err)
	default:
		return err
	}
}

// --- TodoPort adapter --------------------------------------------------------

type todoPortAdapter struct {
	todo    *todo.Service
	steps   *steps.Service
	records *records.Records
	clock   func() time.Time
}

func (a *todoPortAdapter) now() time.Time {
	if a.clock != nil {
		return a.clock()
	}
	return time.Now()
}

func (a *todoPortAdapter) ActiveToday(_ context.Context) (webproto.TodoBucketSnapshot, error) {
	bucket, err := a.todo.Today(a.now())
	if err != nil {
		return webproto.TodoBucketSnapshot{}, mapWebprotoError(err)
	}
	return a.bucketSnapshot(bucket), nil
}

func (a *todoPortAdapter) AddTask(_ context.Context, input webproto.TaskCreateInput) (webproto.TaskSnapshot, error) {
	var parentRef values.Ref
	if pid := strings.TrimSpace(input.ParentID); pid != "" {
		parentRef = values.Ref{Kind: todo.TaskKind, ID: pid}
	}
	rec, err := a.todo.AddTask(a.now(), input.Title, parentRef)
	if err != nil {
		return webproto.TaskSnapshot{}, mapWebprotoError(err)
	}
	extra := values.Map{}
	if status := normalizeTaskWorkStatus(input.WorkStatus); status != "" {
		extra["workStatus"] = status
	}
	if prio := normalizeTaskPriority(input.Priority); prio != "" {
		extra["priority"] = prio
	}
	if q := strings.TrimSpace(input.QueueName); q != "" {
		extra["queueName"] = q
	}
	if assignee := strings.TrimSpace(input.Assignee); assignee != "" {
		extra["agentAssignee"] = assignee
	}
	if notes := strings.TrimSpace(input.Notes); notes != "" {
		extra["description"] = notes
	}
	if len(extra) > 0 {
		saved, patchErr := a.records.Writer().Patch(rec.Ref(), extra)
		if patchErr != nil {
			return webproto.TaskSnapshot{}, mapWebprotoError(patchErr)
		}
		rec = saved.Record()
	}
	bucketID := rec.Field("todoDate").DisplayText()
	if bucketID == "" {
		bucketID = a.todo.ActiveKey(a.now())
	}
	return a.taskSnapshotFromRecord(rec, bucketID, parentRef.ID, nil), nil
}

func (a *todoPortAdapter) RetireToday(ctx context.Context) (webproto.TodoBucketSnapshot, error) {
	if _, err := a.todo.RetireToday(a.now()); err != nil {
		return webproto.TodoBucketSnapshot{}, mapWebprotoError(err)
	}
	return a.ActiveToday(ctx)
}

func (a *todoPortAdapter) PastBuckets(_ context.Context) ([]webproto.TodoBucketSnapshot, error) {
	buckets, err := a.todo.PastDays(a.now())
	if err != nil {
		return nil, mapWebprotoError(err)
	}
	out := make([]webproto.TodoBucketSnapshot, 0, len(buckets))
	for _, b := range buckets {
		out = append(out, a.bucketSnapshot(b))
	}
	return out, nil
}

func (a *todoPortAdapter) RolloverTask(_ context.Context, input webproto.RolloverInput) ([]webproto.TaskSnapshot, error) {
	now := a.now()
	activeKey := a.todo.ActiveKey(now)
	var roots []values.Record

	if srcID := strings.TrimSpace(input.SourceID); srcID != "" {
		created, err := a.todo.Rollover(now, values.Ref{Kind: todo.TaskKind, ID: srcID}, input.IncludeOpenSubtasks)
		if err != nil {
			return nil, mapWebprotoError(err)
		}
		roots = append(roots, created)
	} else if bucketID := strings.TrimSpace(input.BucketID); bucketID != "" {
		past, err := a.todo.PastDays(now)
		if err != nil {
			return nil, mapWebprotoError(err)
		}
		var target *todo.DayBucket
		for i := range past {
			if past[i].Key() == bucketID {
				target = &past[i]
				break
			}
		}
		if target == nil {
			return nil, fmt.Errorf("%w: bucket %q", webproto.ErrNotFound, bucketID)
		}
		for _, node := range target.Tasks() {
			if node.IsBlank() || node.Status() == "done" {
				continue
			}
			created, err := a.todo.Rollover(now, node.Ref(), input.IncludeOpenSubtasks)
			if err != nil {
				return nil, mapWebprotoError(err)
			}
			roots = append(roots, created)
		}
		if len(roots) == 0 {
			return nil, fmt.Errorf("%w: no open tasks in bucket %q", webproto.ErrNotFound, bucketID)
		}
	} else {
		return nil, fmt.Errorf("%w: sourceId or bucketId is required", webproto.ErrInvalidInput)
	}

	out := make([]webproto.TaskSnapshot, 0, len(roots))
	for _, rec := range roots {
		out = append(out, a.taskSnapshotFromRecord(rec, activeKey, "", nil))
		if input.IncludeOpenSubtasks {
			children := a.collectClonedSubtasks(rec.Ref(), activeKey)
			out = append(out, children...)
		}
	}
	return out, nil
}

func (a *todoPortAdapter) collectClonedSubtasks(parentRef values.Ref, bucketID string) []webproto.TaskSnapshot {
	set, err := a.records.Query(values.QuerySpec{Kind: todo.TaskKind, Where: values.Map{"parent": parentRef}})
	if err != nil {
		return nil
	}
	var out []webproto.TaskSnapshot
	for _, rec := range set.Items() {
		if rec.Field("archiveStatus").DisplayText() == "archived" {
			continue
		}
		out = append(out, a.taskSnapshotFromRecord(rec, bucketID, parentRef.ID, nil))
		out = append(out, a.collectClonedSubtasks(rec.Ref(), bucketID)...)
	}
	return out
}

func (a *todoPortAdapter) UpdateTask(_ context.Context, id string, patch webproto.TaskPatch) (webproto.TaskSnapshot, error) {
	ref := values.Ref{Kind: todo.TaskKind, ID: strings.TrimSpace(id)}
	rec, err := a.records.Load(ref)
	if err != nil {
		return webproto.TaskSnapshot{}, mapWebprotoError(err)
	}
	fields := values.Map{}
	if patch.Title != nil {
		fields["title"] = *patch.Title
	}
	if patch.WorkStatus != nil {
		if status := normalizeTaskWorkStatus(*patch.WorkStatus); status != "" {
			fields["workStatus"] = status
		}
	}
	if patch.Priority != nil {
		if prio := normalizeTaskPriority(*patch.Priority); prio != "" {
			fields["priority"] = prio
		}
	}
	if patch.QueueName != nil {
		fields["queueName"] = strings.TrimSpace(*patch.QueueName)
	}
	if patch.Assignee != nil {
		fields["agentAssignee"] = strings.TrimSpace(*patch.Assignee)
	}
	if patch.Notes != nil {
		fields["description"] = *patch.Notes
	}
	if len(fields) > 0 {
		saved, patchErr := a.records.Writer().Patch(ref, fields)
		if patchErr != nil {
			return webproto.TaskSnapshot{}, mapWebprotoError(patchErr)
		}
		rec = saved.Record()
	}
	parentRef, _ := rec.Field("parent").AsRef()
	return a.taskSnapshotFromRecord(rec, rec.Field("todoDate").DisplayText(), parentRef.ID, nil), nil
}

func (a *todoPortAdapter) ArchiveTask(_ context.Context, id string) (webproto.TaskSnapshot, error) {
	ref := values.Ref{Kind: todo.TaskKind, ID: strings.TrimSpace(id)}
	rec, err := a.records.Load(ref)
	if err != nil {
		return webproto.TaskSnapshot{}, mapWebprotoError(err)
	}
	saved, err := a.records.Writer().Archive(ref)
	if err != nil {
		return webproto.TaskSnapshot{}, mapWebprotoError(err)
	}
	if !saved.Record().Ref().IsZero() {
		rec = saved.Record()
	}
	parentRef, _ := rec.Field("parent").AsRef()
	snap := a.taskSnapshotFromRecord(rec, rec.Field("todoDate").DisplayText(), parentRef.ID, nil)
	snap.Archived = true
	return snap, nil
}

func (a *todoPortAdapter) bucketSnapshot(bucket todo.DayBucket) webproto.TodoBucketSnapshot {
	tasks := make([]webproto.TaskSnapshot, 0)
	var walk func(nodes []todo.TaskNode, parentID string)
	walk = func(nodes []todo.TaskNode, parentID string) {
		for _, node := range nodes {
			rec, err := a.records.Load(node.Ref())
			var snap webproto.TaskSnapshot
			if err == nil {
				snap = a.taskSnapshotFromRecord(rec, bucket.Key(), parentID, node.Steps())
			} else {
				snap = webproto.TaskSnapshot{
					ID:         node.ID(),
					ParentID:   parentID,
					BucketID:   bucket.Key(),
					Title:      node.Title(),
					WorkStatus: node.Status(),
					IsBlank:    node.IsBlank(),
					Steps:      stepSnapshotsFromMaps(node.Steps(), node.ID()),
				}
				if origin := a.rolloverOrigin(node.RolledFrom()); origin != nil {
					snap.RolledFrom = origin
				}
			}
			tasks = append(tasks, snap)
			walk(node.Children(), node.ID())
		}
	}
	walk(bucket.Tasks(), "")

	title := bucket.Label()
	if bucket.IsActive() {
		title = "Today"
	}
	return webproto.TodoBucketSnapshot{
		ID:        bucket.Key(),
		Date:      bucket.Key(),
		Title:     title,
		EODHour:   a.todo.EODHour(),
		Active:    bucket.IsActive(),
		OpenCount: bucket.OpenCount(),
		DoneCount: bucket.DoneCount(),
		Tasks:     tasks,
	}
}

func (a *todoPortAdapter) taskSnapshotFromRecord(rec values.Record, bucketID, parentID string, stepMaps []values.Map) webproto.TaskSnapshot {
	title := rec.Field("title").DisplayText()
	status := strings.TrimSpace(rec.Field("workStatus").DisplayText())
	if status == "" {
		status = "todo"
	}
	if parentID == "" {
		if pref, ok := rec.Field("parent").AsRef(); ok {
			parentID = pref.ID
		}
	}
	if bucketID == "" {
		bucketID = strings.TrimSpace(rec.Field("todoDate").DisplayText())
	}
	var stepSnaps []webproto.StepSnapshot
	if len(stepMaps) > 0 {
		stepSnaps = stepSnapshotsFromMaps(stepMaps, rec.Ref().ID)
	} else if a.steps != nil {
		if list, err := a.steps.ForTask(rec.Ref()); err == nil && len(list) > 0 {
			stepSnaps = make([]webproto.StepSnapshot, 0, len(list))
			for _, st := range list {
				stepSnaps = append(stepSnaps, stepSnapshot(st, false))
			}
		}
	}
	rolledRef, _ := rec.Field("rolledFrom").AsRef()
	return webproto.TaskSnapshot{
		ID:         rec.Ref().ID,
		ParentID:   parentID,
		BucketID:   bucketID,
		Title:      title,
		WorkStatus: status,
		Priority:   strings.TrimSpace(rec.Field("priority").DisplayText()),
		QueueName:  strings.TrimSpace(rec.Field("queueName").DisplayText()),
		Assignee:   strings.TrimSpace(rec.Field("agentAssignee").DisplayText()),
		Notes:      rec.Field("description").DisplayText(),
		RolledFrom: a.rolloverOrigin(rolledRef),
		Archived:   rec.Field("archiveStatus").DisplayText() == "archived",
		IsBlank:    strings.TrimSpace(title) == "",
		Order:      recordIntField(rec, "order"),
		Steps:      stepSnaps,
	}
}

func (a *todoPortAdapter) rolloverOrigin(ref values.Ref) *webproto.RolloverOrigin {
	if ref.IsZero() {
		return nil
	}
	origin := &webproto.RolloverOrigin{
		TaskID: ref.ID,
	}
	if src, err := a.records.Load(ref); err == nil {
		origin.Title = src.Field("title").DisplayText()
		origin.BucketID = strings.TrimSpace(src.Field("todoDate").DisplayText())
		origin.Date = origin.BucketID
	}
	return origin
}

func normalizeTaskWorkStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return ""
	case "open", "todo":
		return "todo"
	case "active", "in_progress":
		return "active"
	case "blocked":
		return "blocked"
	case "done", "completed":
		return "done"
	default:
		return strings.TrimSpace(raw)
	}
}

func normalizeTaskPriority(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return ""
	case "urgent", "critical", "p0":
		return "P0"
	case "high", "p1":
		return "P1"
	case "medium", "normal", "p2":
		return "P2"
	case "low", "p3":
		return "P3"
	case "p5":
		return "P5"
	default:
		return strings.TrimSpace(raw)
	}
}

// --- StepsPort adapter -------------------------------------------------------

type stepsPortAdapter struct {
	steps *steps.Service
}

func (a *stepsPortAdapter) ListSteps(_ context.Context, taskID string) ([]webproto.StepSnapshot, error) {
	list, err := a.steps.ForTask(values.Ref{Kind: steps.TaskKind, ID: strings.TrimSpace(taskID)})
	if err != nil {
		return nil, mapWebprotoError(err)
	}
	out := make([]webproto.StepSnapshot, 0, len(list))
	for _, st := range list {
		out = append(out, stepSnapshot(st, false))
	}
	return out, nil
}

func (a *stepsPortAdapter) AddStep(_ context.Context, taskID string, input webproto.StepCreateInput) (webproto.StepSnapshot, error) {
	created, err := a.steps.Add(values.Ref{Kind: steps.TaskKind, ID: strings.TrimSpace(taskID)}, steps.AddSpec{
		Title:     input.Title,
		Assignee:  input.Assignee,
		AICapable: input.AICapable,
		Status:    input.StepStatus,
		Notes:     input.Notes,
	})
	if err != nil {
		return webproto.StepSnapshot{}, mapWebprotoError(err)
	}
	return stepSnapshot(created, false), nil
}

func (a *stepsPortAdapter) ToggleStepAI(_ context.Context, stepID string) (webproto.StepSnapshot, error) {
	updated, err := a.steps.ToggleAI(values.Ref{Kind: steps.Kind, ID: strings.TrimSpace(stepID)})
	if err != nil {
		return webproto.StepSnapshot{}, mapWebprotoError(err)
	}
	return stepSnapshot(updated, false), nil
}

func (a *stepsPortAdapter) UpdateStep(_ context.Context, stepID string, patch webproto.StepPatch) (webproto.StepSnapshot, error) {
	ref := values.Ref{Kind: steps.Kind, ID: strings.TrimSpace(stepID)}
	cur, err := a.steps.Open(ref)
	if err != nil {
		return webproto.StepSnapshot{}, mapWebprotoError(err)
	}
	if patch.Title != nil {
		cur, err = a.steps.Rename(ref, *patch.Title)
		if err != nil {
			return webproto.StepSnapshot{}, mapWebprotoError(err)
		}
	}
	if patch.Assignee != nil {
		cur, err = a.steps.Assign(ref, *patch.Assignee)
		if err != nil {
			return webproto.StepSnapshot{}, mapWebprotoError(err)
		}
	}
	if patch.StepStatus != nil {
		cur, err = a.steps.SetStatus(ref, *patch.StepStatus)
		if err != nil {
			return webproto.StepSnapshot{}, mapWebprotoError(err)
		}
	}
	if patch.Notes != nil {
		cur, err = a.steps.SetNotes(ref, *patch.Notes)
		if err != nil {
			return webproto.StepSnapshot{}, mapWebprotoError(err)
		}
	}
	if patch.AICapable != nil && *patch.AICapable != cur.AICapable() {
		cur, err = a.steps.ToggleAI(ref)
		if err != nil {
			return webproto.StepSnapshot{}, mapWebprotoError(err)
		}
	}
	return stepSnapshot(cur, false), nil
}

func (a *stepsPortAdapter) ArchiveStep(_ context.Context, stepID string) (webproto.StepSnapshot, error) {
	archived, err := a.steps.Archive(values.Ref{Kind: steps.Kind, ID: strings.TrimSpace(stepID)})
	if err != nil {
		return webproto.StepSnapshot{}, mapWebprotoError(err)
	}
	return stepSnapshot(archived, true), nil
}

func stepSnapshot(st steps.Step, archived bool) webproto.StepSnapshot {
	return webproto.StepSnapshot{
		ID:         st.ID(),
		TaskID:     st.TaskRef().ID,
		Title:      st.Title(),
		Assignee:   st.Assignee(),
		AICapable:  st.AICapable(),
		StepStatus: st.Status(),
		Notes:      st.Notes(),
		Archived:   archived,
		Order:      st.Order(),
	}
}

func stepSnapshotsFromMaps(items []values.Map, taskID string) []webproto.StepSnapshot {
	if len(items) == 0 {
		return nil
	}
	out := make([]webproto.StepSnapshot, 0, len(items))
	for _, m := range items {
		id, _ := m["id"].(string)
		title, _ := m["title"].(string)
		assignee, _ := m["assignee"].(string)
		aiCapable, _ := m["aiCapable"].(bool)
		status, _ := m["stepStatus"].(string)
		notes, _ := m["notes"].(string)
		order, _ := m["order"].(int)
		out = append(out, webproto.StepSnapshot{
			ID:         id,
			TaskID:     taskID,
			Title:      title,
			Assignee:   assignee,
			AICapable:  aiCapable,
			StepStatus: status,
			Notes:      notes,
			Order:      order,
		})
	}
	return out
}

// --- ActionsPort adapter -----------------------------------------------------

type actionsPortAdapter struct {
	actions *actions.Actions
	catalog *catalog.Catalog
}

func (a *actionsPortAdapter) Invoke(_ context.Context, verb string, args map[string]any) (webproto.ActionResult, error) {
	verbName := strings.TrimSpace(verb)
	if _, ok := a.catalog.Open().Verb(verbName); !ok {
		return webproto.ActionResult{}, fmt.Errorf("%w: unknown verb %q", webproto.ErrNotFound, verbName)
	}
	callArgs := values.Args{}
	maps.Copy(callArgs, args)
	eval := a.actions.Evaluate(values.CommandEvent{
		Command: values.Command{Verb: verbName, Args: callArgs},
	}, values.Screen{})
	run := a.actions.Execute(eval)
	if err := run.State().Err(); err != nil {
		return webproto.ActionResult{Verb: verbName, Status: "error"}, mapWebprotoError(err)
	}
	outData := map[string]any{}
	if prev, ok := run.State().Value("$prev"); ok && prev != nil {
		if m, ok := prev.(values.Map); ok {
			maps.Copy(outData, m)
		} else {
			outData["result"] = prev
		}
	}
	return webproto.ActionResult{Verb: verbName, Status: "ok", Data: outData}, nil
}

// --- Shared record-value helpers ---------------------------------------------

func recordIntField(rec values.Record, name string) int {
	field := rec.Field(name)
	switch v := field.Value.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(field.DisplayText()))
	return n
}

func recordStringListField(rec values.Record, name string) []string {
	switch v := rec.Field(name).Value.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			switch typed := item.(type) {
			case string:
				if s := strings.TrimSpace(typed); s != "" {
					out = append(out, s)
				}
			case values.Ref:
				if !typed.IsZero() {
					out = append(out, typed.String())
				}
			}
		}
		return out
	case []values.Ref:
		out := make([]string, 0, len(v))
		for _, ref := range v {
			if !ref.IsZero() {
				out = append(out, ref.String())
			}
		}
		return out
	}
	return nil
}
