package webproto

import (
	"context"
	"fmt"
	"strings"
)

type engine struct {
	todo       TodoPort
	steps      StepsPort
	checklists ChecklistsPort
	records    RecordsPort
	pipelines  PipelinesPort
	actions    ActionsPort
	specs      *specStore
	trace      *traceLog
}

func newEngine(ports Ports, specPath string) *engine {
	return &engine{
		todo:       ports.Todo,
		steps:      ports.Steps,
		checklists: ports.Checklists,
		records:    ports.Records,
		pipelines:  ports.Pipelines,
		actions:    ports.Actions,
		specs:      newSpecStore(specPath),
		trace:      newTraceLog(80),
	}
}

func (e *engine) spec() SpecSnapshot {
	return e.specs.snapshot()
}

func (e *engine) updateElement(id string, patch ElementPatch) (SpecSnapshot, error) {
	return e.specs.updateElement(id, patch)
}

func (e *engine) addElement(parentID string, spec ElementSpec) (SpecSnapshot, error) {
	return e.specs.addElement(parentID, spec)
}

func (e *engine) removeElement(id string) (SpecSnapshot, error) {
	return e.specs.removeElement(id)
}

func (e *engine) resetSpec() (SpecSnapshot, error) {
	return e.specs.reset()
}

func (e *engine) exportMarkdownMap() string {
	return renderLayeredMapMarkdown(e.specs.snapshot())
}

func (e *engine) recordTrace(method, path string, status int, durationMs int64, detail string) {
	e.trace.record(method, path, status, durationMs, detail)
}

func (e *engine) traceEntries() []TraceEntry {
	return e.trace.snapshot()
}

func (e *engine) activeToday(ctx context.Context) (TodoBucketSnapshot, error) {
	if e.todo == nil {
		return TodoBucketSnapshot{}, fmt.Errorf("%w: todo port not configured", ErrUnavailable)
	}
	bucket, err := e.todo.ActiveToday(ctx)
	if err != nil {
		return TodoBucketSnapshot{}, err
	}
	if bucket.Tasks == nil {
		bucket.Tasks = []TaskSnapshot{}
	}
	if e.steps != nil {
		for i := range bucket.Tasks {
			if bucket.Tasks[i].IsBlank || len(bucket.Tasks[i].Steps) > 0 {
				continue
			}
			steps, stepErr := e.steps.ListSteps(ctx, bucket.Tasks[i].ID)
			if stepErr == nil && len(steps) > 0 {
				bucket.Tasks[i].Steps = steps
			}
		}
	}
	return bucket, nil
}

func (e *engine) addTask(ctx context.Context, input TaskCreateInput) (TaskSnapshot, error) {
	if e.todo == nil {
		return TaskSnapshot{}, fmt.Errorf("%w: todo port not configured", ErrUnavailable)
	}
	return e.todo.AddTask(ctx, input)
}

func (e *engine) retireToday(ctx context.Context) (TodoBucketSnapshot, error) {
	if e.todo == nil {
		return TodoBucketSnapshot{}, fmt.Errorf("%w: todo port not configured", ErrUnavailable)
	}
	return e.todo.RetireToday(ctx)
}

func (e *engine) pastBuckets(ctx context.Context) ([]TodoBucketSnapshot, error) {
	if e.todo == nil {
		return nil, fmt.Errorf("%w: todo port not configured", ErrUnavailable)
	}
	buckets, err := e.todo.PastBuckets(ctx)
	if err != nil {
		return nil, err
	}
	if buckets == nil {
		return []TodoBucketSnapshot{}, nil
	}
	return buckets, nil
}

func (e *engine) rollover(ctx context.Context, input RolloverInput) ([]TaskSnapshot, error) {
	if e.todo == nil {
		return nil, fmt.Errorf("%w: todo port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(input.SourceID) == "" && strings.TrimSpace(input.BucketID) == "" {
		return nil, fmt.Errorf("%w: sourceId or bucketId is required", ErrInvalidInput)
	}
	rolled, err := e.todo.RolloverTask(ctx, input)
	if err != nil {
		return nil, err
	}
	if rolled == nil {
		return []TaskSnapshot{}, nil
	}
	return rolled, nil
}

func (e *engine) updateTask(ctx context.Context, id string, patch TaskPatch) (TaskSnapshot, error) {
	if e.todo == nil {
		return TaskSnapshot{}, fmt.Errorf("%w: todo port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(id) == "" {
		return TaskSnapshot{}, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	return e.todo.UpdateTask(ctx, id, patch)
}

func (e *engine) archiveTask(ctx context.Context, id string) (TaskSnapshot, error) {
	if e.todo == nil {
		return TaskSnapshot{}, fmt.Errorf("%w: todo port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(id) == "" {
		return TaskSnapshot{}, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	return e.todo.ArchiveTask(ctx, id)
}

func (e *engine) listSteps(ctx context.Context, taskID string) ([]StepSnapshot, error) {
	if e.steps == nil {
		return nil, fmt.Errorf("%w: steps port not configured", ErrUnavailable)
	}
	steps, err := e.steps.ListSteps(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if steps == nil {
		return []StepSnapshot{}, nil
	}
	return steps, nil
}

func (e *engine) addStep(ctx context.Context, taskID string, input StepCreateInput) (StepSnapshot, error) {
	if e.steps == nil {
		return StepSnapshot{}, fmt.Errorf("%w: steps port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(taskID) == "" {
		return StepSnapshot{}, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(input.Title) == "" {
		return StepSnapshot{}, fmt.Errorf("%w: step title is required", ErrInvalidInput)
	}
	return e.steps.AddStep(ctx, taskID, input)
}

func (e *engine) toggleStepAI(ctx context.Context, stepID string) (StepSnapshot, error) {
	if e.steps == nil {
		return StepSnapshot{}, fmt.Errorf("%w: steps port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(stepID) == "" {
		return StepSnapshot{}, fmt.Errorf("%w: step id is required", ErrInvalidInput)
	}
	return e.steps.ToggleStepAI(ctx, stepID)
}

func (e *engine) updateStep(ctx context.Context, stepID string, patch StepPatch) (StepSnapshot, error) {
	if e.steps == nil {
		return StepSnapshot{}, fmt.Errorf("%w: steps port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(stepID) == "" {
		return StepSnapshot{}, fmt.Errorf("%w: step id is required", ErrInvalidInput)
	}
	return e.steps.UpdateStep(ctx, stepID, patch)
}

func (e *engine) archiveStep(ctx context.Context, stepID string) (StepSnapshot, error) {
	if e.steps == nil {
		return StepSnapshot{}, fmt.Errorf("%w: steps port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(stepID) == "" {
		return StepSnapshot{}, fmt.Errorf("%w: step id is required", ErrInvalidInput)
	}
	return e.steps.ArchiveStep(ctx, stepID)
}

func (e *engine) listsHub(ctx context.Context) (ListsHubSnapshot, error) {
	if e.checklists == nil && e.todo == nil {
		return ListsHubSnapshot{}, fmt.Errorf("%w: checklists port not configured", ErrUnavailable)
	}
	hub := ListsHubSnapshot{
		Checklists: []ListSummary{},
		SmartLists: []ListSummary{},
	}
	if e.todo != nil {
		if bucket, err := e.todo.ActiveToday(ctx); err == nil {
			title := bucket.Title
			if strings.TrimSpace(title) == "" {
				title = "Today"
			}
			hub.Today = &ListSummary{
				ID:     bucket.ID,
				Kind:   "today",
				Title:  title,
				States: []string{"open", "done"},
				StateCounts: map[string]int{
					"open": bucket.OpenCount,
					"done": bucket.DoneCount,
				},
				TotalCount: bucket.OpenCount + bucket.DoneCount,
				Pinned:     true,
				UpdatedAt:  bucket.Date,
			}
		}
	}
	if e.checklists != nil {
		all, err := e.checklists.ListAll(ctx)
		if err != nil {
			return ListsHubSnapshot{}, err
		}
		for _, item := range all {
			if strings.EqualFold(item.Kind, "smart") {
				hub.SmartLists = append(hub.SmartLists, item)
			} else {
				hub.Checklists = append(hub.Checklists, item)
			}
		}
	}
	return hub, nil
}

func (e *engine) createList(ctx context.Context, input ListCreateInput) (ListDetail, error) {
	if e.checklists == nil {
		return ListDetail{}, fmt.Errorf("%w: checklists port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(input.Title) == "" {
		return ListDetail{}, fmt.Errorf("%w: list title is required", ErrInvalidInput)
	}
	if strings.TrimSpace(input.Kind) == "" {
		input.Kind = "checklist"
	}
	return e.checklists.CreateList(ctx, input)
}

func (e *engine) getList(ctx context.Context, id string) (ListDetail, error) {
	if e.checklists == nil {
		return ListDetail{}, fmt.Errorf("%w: checklists port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(id) == "" {
		return ListDetail{}, fmt.Errorf("%w: list id is required", ErrInvalidInput)
	}
	detail, err := e.checklists.GetList(ctx, id)
	if err != nil {
		return ListDetail{}, err
	}
	if detail.Items == nil {
		detail.Items = []ListItemSnapshot{}
	}
	return detail, nil
}

func (e *engine) addListItem(ctx context.Context, listID string, input ListItemCreateInput) (ListItemSnapshot, error) {
	if e.checklists == nil {
		return ListItemSnapshot{}, fmt.Errorf("%w: checklists port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(listID) == "" {
		return ListItemSnapshot{}, fmt.Errorf("%w: list id is required", ErrInvalidInput)
	}
	return e.checklists.AddItem(ctx, listID, input)
}

func (e *engine) updateListItem(ctx context.Context, listID, itemID string, patch ListItemPatch) (ListItemSnapshot, error) {
	if e.checklists == nil {
		return ListItemSnapshot{}, fmt.Errorf("%w: checklists port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(listID) == "" || strings.TrimSpace(itemID) == "" {
		return ListItemSnapshot{}, fmt.Errorf("%w: list id and item id are required", ErrInvalidInput)
	}
	return e.checklists.UpdateItem(ctx, listID, itemID, patch)
}

func (e *engine) updateListStates(ctx context.Context, listID string, input StatesUpdateInput) (ListDetail, error) {
	if e.checklists == nil {
		return ListDetail{}, fmt.Errorf("%w: checklists port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(listID) == "" {
		return ListDetail{}, fmt.Errorf("%w: list id is required", ErrInvalidInput)
	}
	if len(input.States) == 0 {
		return ListDetail{}, fmt.Errorf("%w: at least one state is required", ErrInvalidInput)
	}
	return e.checklists.UpdateStates(ctx, listID, input)
}

func (e *engine) search(ctx context.Context, query SearchQuery) (SearchResult, error) {
	if e.records == nil {
		return SearchResult{}, fmt.Errorf("%w: records port not configured", ErrUnavailable)
	}
	res, err := e.records.Search(ctx, query)
	if err != nil {
		return SearchResult{}, err
	}
	if res.Items == nil {
		res.Items = []SearchRecordSnapshot{}
	}
	if res.Facets == nil {
		res.Facets = []FacetGroup{}
	}
	return res, nil
}

func (e *engine) listPipelines(ctx context.Context) ([]PipelineSnapshot, error) {
	if e.pipelines == nil {
		return nil, fmt.Errorf("%w: pipelines port not configured", ErrUnavailable)
	}
	pipes, err := e.pipelines.ListPipelines(ctx)
	if err != nil {
		return nil, err
	}
	if pipes == nil {
		return []PipelineSnapshot{}, nil
	}
	return pipes, nil
}

func (e *engine) updatePipeline(ctx context.Context, id string, patch PipelinePatch) (PipelineSnapshot, error) {
	if e.pipelines == nil {
		return PipelineSnapshot{}, fmt.Errorf("%w: pipelines port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(id) == "" {
		return PipelineSnapshot{}, fmt.Errorf("%w: pipeline id is required", ErrInvalidInput)
	}
	return e.pipelines.UpdatePipeline(ctx, id, patch)
}

func (e *engine) addStage(ctx context.Context, pipelineID string, input StageCreateInput) (PipelineSnapshot, error) {
	if e.pipelines == nil {
		return PipelineSnapshot{}, fmt.Errorf("%w: pipelines port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(pipelineID) == "" || strings.TrimSpace(input.Name) == "" {
		return PipelineSnapshot{}, fmt.Errorf("%w: pipeline id and stage name are required", ErrInvalidInput)
	}
	return e.pipelines.AddStage(ctx, pipelineID, input)
}

func (e *engine) startRun(ctx context.Context, pipelineID string, input RunStartInput) (PipelineRunSnapshot, error) {
	if e.pipelines == nil {
		return PipelineRunSnapshot{}, fmt.Errorf("%w: pipelines port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(pipelineID) == "" {
		return PipelineRunSnapshot{}, fmt.Errorf("%w: pipeline id is required", ErrInvalidInput)
	}
	return e.pipelines.StartRun(ctx, pipelineID, input)
}

func (e *engine) listRuns(ctx context.Context) ([]PipelineRunSnapshot, error) {
	if e.pipelines == nil {
		return nil, fmt.Errorf("%w: pipelines port not configured", ErrUnavailable)
	}
	runs, err := e.pipelines.ListRuns(ctx)
	if err != nil {
		return nil, err
	}
	if runs == nil {
		return []PipelineRunSnapshot{}, nil
	}
	return runs, nil
}

func (e *engine) getRun(ctx context.Context, runID string) (PipelineRunSnapshot, error) {
	if e.pipelines == nil {
		return PipelineRunSnapshot{}, fmt.Errorf("%w: pipelines port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(runID) == "" {
		return PipelineRunSnapshot{}, fmt.Errorf("%w: run id is required", ErrInvalidInput)
	}
	return e.pipelines.GetRun(ctx, runID)
}

func (e *engine) invokeAction(ctx context.Context, verb string, args map[string]any) (ActionResult, error) {
	if e.actions == nil {
		return ActionResult{}, fmt.Errorf("%w: actions port not configured", ErrUnavailable)
	}
	if strings.TrimSpace(verb) == "" {
		return ActionResult{}, fmt.Errorf("%w: verb is required", ErrInvalidInput)
	}
	return e.actions.Invoke(ctx, verb, args)
}
