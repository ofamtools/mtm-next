package webproto_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"ofam.dev/mtm-next/subsystems/webproto"
)

// fakeWorkspace implements all six narrow webproto ports purely in memory.
type fakeWorkspace struct {
	mu        sync.Mutex
	seq       int
	dayNum    int
	active    webproto.TodoBucketSnapshot
	past      []webproto.TodoBucketSnapshot
	steps     map[string][]webproto.StepSnapshot
	lists     map[string]webproto.ListDetail
	listOrder []string
	pipelines map[string]webproto.PipelineSnapshot
	pipeOrder []string
	runs      []webproto.PipelineRunSnapshot
}

func newFakeWorkspace() *fakeWorkspace {
	fw := &fakeWorkspace{
		seq:    10,
		dayNum: 17,
		active: webproto.TodoBucketSnapshot{
			ID:      "day-2026-12-17",
			Date:    "2026-12-17",
			Title:   "Today",
			EODHour: 0,
			Active:  true,
			Tasks: []webproto.TaskSnapshot{
				{
					ID:         "task-1",
					BucketID:   "day-2026-12-17",
					Title:      "Ship web workspace prototype",
					WorkStatus: "open",
					Priority:   "high",
					QueueName:  "web",
					Tags:       []string{"prototype", "ui"},
					Assignee:   "fable",
					Order:      1,
				},
			},
			OpenCount: 1,
		},
		steps: map[string][]webproto.StepSnapshot{
			"task-1": {
				{
					ID:         "step-1",
					TaskID:     "task-1",
					Title:      "Wire REST endpoints",
					Assignee:   "fable",
					AICapable:  true,
					StepStatus: "done",
					Order:      1,
				},
				{
					ID:         "step-2",
					TaskID:     "task-1",
					Title:      "Review layout ergonomics",
					Assignee:   "owner",
					AICapable:  false,
					StepStatus: "pending",
					Order:      2,
				},
			},
		},
		lists: map[string]webproto.ListDetail{
			"chk-release": {
				ID:          "chk-release",
				Kind:        "checklist",
				Title:       "Release Readiness",
				Description: "Arbitrary-state checklist for wave ship.",
				States:      []string{"not_started", "started", "completed", "blocked"},
				StateCounts: map[string]int{"not_started": 1, "started": 0, "completed": 0, "blocked": 0},
				Items: []webproto.ListItemSnapshot{
					{ID: "li-1", ListID: "chk-release", Title: "Run gate script", ItemStatus: "not_started", Assignee: "sol", Order: 1},
				},
			},
			"smart-ai": {
				ID:        "smart-ai",
				Kind:      "smart",
				Title:     "AI-Capable Steps",
				QueryText: "REST",
				Filters:   map[string]string{"aiCapable": "true"},
				Items:     []webproto.ListItemSnapshot{},
			},
		},
		listOrder: []string{"chk-release", "smart-ai"},
		pipelines: map[string]webproto.PipelineSnapshot{
			"pipe-ship": {
				ID:          "pipe-ship",
				Title:       "Feature Ship Pipeline",
				Description: "Plan, implement, verify, and review.",
				Stages: []webproto.PipelineStageSnapshot{
					{ID: "stg-1", Name: "Implement", Harness: "claude-fable", Model: "inherit", ContextPreset: "repo-diff", Prompt: "Build feature cleanly.", Gate: "tests-green", Order: 1},
					{ID: "stg-2", Name: "Neon Review", Harness: "antigravity", Model: "neon", ContextPreset: "pr-review", Prompt: "Audit boundaries.", Gate: "approved", Order: 2},
				},
			},
		},
		pipeOrder: []string{"pipe-ship"},
	}
	return fw
}

func (f *fakeWorkspace) nextID(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s-%d", prefix, f.seq)
}

func (f *fakeWorkspace) recountBucketLocked(b *webproto.TodoBucketSnapshot) {
	open, done := 0, 0
	for _, t := range b.Tasks {
		if t.Archived || t.IsBlank {
			continue
		}
		if t.WorkStatus == "done" {
			done++
		} else {
			open++
		}
	}
	b.OpenCount = open
	b.DoneCount = done
}

func (f *fakeWorkspace) ActiveToday(_ context.Context) (webproto.TodoBucketSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recountBucketLocked(&f.active)
	cp := f.active
	cp.Tasks = slices.Clone(f.active.Tasks)
	return cp, nil
}

func (f *fakeWorkspace) AddTask(_ context.Context, input webproto.TaskCreateInput) (webproto.TaskSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	status := input.WorkStatus
	if status == "" {
		status = "open"
	}
	task := webproto.TaskSnapshot{
		ID:         f.nextID("task"),
		ParentID:   input.ParentID,
		BucketID:   f.active.ID,
		Title:      input.Title,
		WorkStatus: status,
		Priority:   input.Priority,
		QueueName:  input.QueueName,
		Tags:       slices.Clone(input.Tags),
		Assignee:   input.Assignee,
		Notes:      input.Notes,
		IsBlank:    input.Title == "",
		Order:      len(f.active.Tasks) + 1,
	}
	f.active.Tasks = append(f.active.Tasks, task)
	f.recountBucketLocked(&f.active)
	return task, nil
}

func (f *fakeWorkspace) RetireToday(_ context.Context) (webproto.TodoBucketSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	retired := f.active
	retired.Active = false
	retired.RetiredAt = "2026-12-17T23:59:00Z"
	retired.Tasks = slices.Clone(f.active.Tasks)
	f.recountBucketLocked(&retired)
	f.past = append([]webproto.TodoBucketSnapshot{retired}, f.past...)

	f.dayNum++
	date := fmt.Sprintf("2026-12-%02d", f.dayNum)
	f.active = webproto.TodoBucketSnapshot{
		ID:      "day-" + date,
		Date:    date,
		Title:   "Today",
		EODHour: 0,
		Active:  true,
		Tasks:   []webproto.TaskSnapshot{},
	}
	return f.active, nil
}

func (f *fakeWorkspace) PastBuckets(_ context.Context) ([]webproto.TodoBucketSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]webproto.TodoBucketSnapshot, len(f.past))
	for i, b := range f.past {
		cp := b
		cp.Tasks = slices.Clone(b.Tasks)
		out[i] = cp
	}
	return out, nil
}

func (f *fakeWorkspace) RolloverTask(_ context.Context, input webproto.RolloverInput) ([]webproto.TaskSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	var rolled []webproto.TaskSnapshot
	for _, bucket := range f.past {
		if input.BucketID != "" && bucket.ID != input.BucketID {
			continue
		}
		for _, t := range bucket.Tasks {
			if input.SourceID != "" && t.ID != input.SourceID {
				continue
			}
			if input.SourceID == "" && (t.Archived || t.IsBlank || t.WorkStatus == "done" || t.ParentID != "") {
				continue
			}
			clone := t
			clone.ID = f.nextID("task")
			clone.BucketID = f.active.ID
			clone.ParentID = ""
			clone.RolledFrom = &webproto.RolloverOrigin{
				TaskID:   t.ID,
				BucketID: bucket.ID,
				Date:     bucket.Date,
				Title:    t.Title,
			}
			clone.Order = len(f.active.Tasks) + 1
			f.active.Tasks = append(f.active.Tasks, clone)
			rolled = append(rolled, clone)

			if input.IncludeOpenSubtasks {
				for _, sub := range bucket.Tasks {
					if sub.ParentID == t.ID && !sub.Archived && sub.WorkStatus != "done" {
						subClone := sub
						subClone.ID = f.nextID("task")
						subClone.BucketID = f.active.ID
						subClone.ParentID = clone.ID
						subClone.RolledFrom = &webproto.RolloverOrigin{
							TaskID:   sub.ID,
							BucketID: bucket.ID,
							Date:     bucket.Date,
							Title:    sub.Title,
						}
						subClone.Order = len(f.active.Tasks) + 1
						f.active.Tasks = append(f.active.Tasks, subClone)
						rolled = append(rolled, subClone)
					}
				}
			}
		}
	}
	if len(rolled) == 0 {
		return nil, webproto.ErrNotFound
	}
	f.recountBucketLocked(&f.active)
	return rolled, nil
}

func (f *fakeWorkspace) UpdateTask(_ context.Context, id string, patch webproto.TaskPatch) (webproto.TaskSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.active.Tasks {
		if f.active.Tasks[i].ID != id {
			continue
		}
		t := &f.active.Tasks[i]
		if patch.Title != nil {
			t.Title = *patch.Title
			t.IsBlank = *patch.Title == ""
		}
		if patch.WorkStatus != nil {
			t.WorkStatus = *patch.WorkStatus
		}
		if patch.Priority != nil {
			t.Priority = *patch.Priority
		}
		if patch.QueueName != nil {
			t.QueueName = *patch.QueueName
		}
		if patch.Tags != nil {
			t.Tags = slices.Clone(*patch.Tags)
		}
		if patch.Assignee != nil {
			t.Assignee = *patch.Assignee
		}
		if patch.Notes != nil {
			t.Notes = *patch.Notes
		}
		f.recountBucketLocked(&f.active)
		return *t, nil
	}
	return webproto.TaskSnapshot{}, webproto.ErrNotFound
}

func (f *fakeWorkspace) ArchiveTask(_ context.Context, id string) (webproto.TaskSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.active.Tasks {
		if f.active.Tasks[i].ID == id {
			f.active.Tasks[i].Archived = true
			f.recountBucketLocked(&f.active)
			return f.active.Tasks[i], nil
		}
	}
	return webproto.TaskSnapshot{}, webproto.ErrNotFound
}

func (f *fakeWorkspace) ListSteps(_ context.Context, taskID string) ([]webproto.StepSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.steps[taskID]), nil
}

func (f *fakeWorkspace) AddStep(_ context.Context, taskID string, input webproto.StepCreateInput) (webproto.StepSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	status := input.StepStatus
	if status == "" {
		status = "pending"
	}
	step := webproto.StepSnapshot{
		ID:         f.nextID("step"),
		TaskID:     taskID,
		Title:      input.Title,
		Assignee:   input.Assignee,
		AICapable:  input.AICapable,
		StepStatus: status,
		Notes:      input.Notes,
		Order:      len(f.steps[taskID]) + 1,
	}
	f.steps[taskID] = append(f.steps[taskID], step)
	return step, nil
}

func (f *fakeWorkspace) ToggleStepAI(_ context.Context, stepID string) (webproto.StepSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for taskID, list := range f.steps {
		for i := range list {
			if list[i].ID == stepID {
				list[i].AICapable = !list[i].AICapable
				f.steps[taskID] = list
				return list[i], nil
			}
		}
	}
	return webproto.StepSnapshot{}, webproto.ErrNotFound
}

func (f *fakeWorkspace) UpdateStep(_ context.Context, stepID string, patch webproto.StepPatch) (webproto.StepSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for taskID, list := range f.steps {
		for i := range list {
			if list[i].ID != stepID {
				continue
			}
			if patch.Title != nil {
				list[i].Title = *patch.Title
			}
			if patch.Assignee != nil {
				list[i].Assignee = *patch.Assignee
			}
			if patch.StepStatus != nil {
				list[i].StepStatus = *patch.StepStatus
			}
			if patch.AICapable != nil {
				list[i].AICapable = *patch.AICapable
			}
			if patch.Notes != nil {
				list[i].Notes = *patch.Notes
			}
			f.steps[taskID] = list
			return list[i], nil
		}
	}
	return webproto.StepSnapshot{}, webproto.ErrNotFound
}

func (f *fakeWorkspace) ArchiveStep(_ context.Context, stepID string) (webproto.StepSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for taskID, list := range f.steps {
		for i := range list {
			if list[i].ID == stepID {
				list[i].Archived = true
				f.steps[taskID] = list
				return list[i], nil
			}
		}
	}
	return webproto.StepSnapshot{}, webproto.ErrNotFound
}

func (f *fakeWorkspace) recountListLocked(d *webproto.ListDetail) {
	counts := make(map[string]int, len(d.States))
	for _, st := range d.States {
		counts[st] = 0
	}
	for _, item := range d.Items {
		if item.Archived || item.IsBlank {
			continue
		}
		counts[item.ItemStatus]++
	}
	d.StateCounts = counts
}

func (f *fakeWorkspace) ListAll(_ context.Context) ([]webproto.ListSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]webproto.ListSummary, 0, len(f.listOrder))
	for _, id := range f.listOrder {
		d := f.lists[id]
		f.recountListLocked(&d)
		f.lists[id] = d
		total := 0
		for _, item := range d.Items {
			if !item.Archived && !item.IsBlank {
				total++
			}
		}
		out = append(out, webproto.ListSummary{
			ID:          d.ID,
			Kind:        d.Kind,
			Title:       d.Title,
			Description: d.Description,
			States:      slices.Clone(d.States),
			StateCounts: d.StateCounts,
			TotalCount:  total,
			QueryText:   d.QueryText,
			Filters:     d.Filters,
		})
	}
	return out, nil
}

func (f *fakeWorkspace) CreateList(_ context.Context, input webproto.ListCreateInput) (webproto.ListDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.nextID(input.Kind)
	states := slices.Clone(input.States)
	if input.Kind == "checklist" && len(states) == 0 {
		states = []string{"not_started", "started", "completed"}
	}
	detail := webproto.ListDetail{
		ID:          id,
		Kind:        input.Kind,
		Title:       input.Title,
		Description: input.Description,
		States:      states,
		Items:       []webproto.ListItemSnapshot{},
		QueryText:   input.QueryText,
		Filters:     input.Filters,
	}
	f.recountListLocked(&detail)
	f.lists[id] = detail
	f.listOrder = append(f.listOrder, id)
	return detail, nil
}

func (f *fakeWorkspace) GetList(_ context.Context, id string) (webproto.ListDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.lists[id]
	if !ok {
		return webproto.ListDetail{}, webproto.ErrNotFound
	}
	f.recountListLocked(&d)
	return d, nil
}

func (f *fakeWorkspace) AddItem(_ context.Context, listID string, input webproto.ListItemCreateInput) (webproto.ListItemSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.lists[listID]
	if !ok {
		return webproto.ListItemSnapshot{}, webproto.ErrNotFound
	}
	st := input.ItemStatus
	if st == "" && len(d.States) > 0 {
		st = d.States[0]
	}
	item := webproto.ListItemSnapshot{
		ID:         f.nextID("li"),
		ListID:     listID,
		Title:      input.Title,
		ItemStatus: st,
		Assignee:   input.Assignee,
		Notes:      input.Notes,
		IsBlank:    input.Title == "",
		Order:      len(d.Items) + 1,
	}
	d.Items = append(d.Items, item)
	f.recountListLocked(&d)
	f.lists[listID] = d
	return item, nil
}

func (f *fakeWorkspace) UpdateItem(_ context.Context, listID, itemID string, patch webproto.ListItemPatch) (webproto.ListItemSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.lists[listID]
	if !ok {
		return webproto.ListItemSnapshot{}, webproto.ErrNotFound
	}
	for i := range d.Items {
		if d.Items[i].ID != itemID {
			continue
		}
		if patch.Title != nil {
			d.Items[i].Title = *patch.Title
			d.Items[i].IsBlank = *patch.Title == ""
		}
		if patch.ItemStatus != nil {
			d.Items[i].ItemStatus = *patch.ItemStatus
		}
		if patch.Assignee != nil {
			d.Items[i].Assignee = *patch.Assignee
		}
		if patch.Notes != nil {
			d.Items[i].Notes = *patch.Notes
		}
		if patch.Archive != nil {
			d.Items[i].Archived = *patch.Archive
		}
		f.recountListLocked(&d)
		f.lists[listID] = d
		return d.Items[i], nil
	}
	return webproto.ListItemSnapshot{}, webproto.ErrNotFound
}

func (f *fakeWorkspace) UpdateStates(_ context.Context, listID string, input webproto.StatesUpdateInput) (webproto.ListDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.lists[listID]
	if !ok {
		return webproto.ListDetail{}, webproto.ErrNotFound
	}
	d.States = slices.Clone(input.States)
	for i := range d.Items {
		if renamed, ok := input.Renames[d.Items[i].ItemStatus]; ok {
			d.Items[i].ItemStatus = renamed
		}
	}
	f.recountListLocked(&d)
	f.lists[listID] = d
	return d, nil
}

func (f *fakeWorkspace) Search(_ context.Context, query webproto.SearchQuery) (webproto.SearchResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var corpus []webproto.SearchRecordSnapshot
	for _, t := range f.active.Tasks {
		if t.Archived || t.IsBlank {
			continue
		}
		corpus = append(corpus, webproto.SearchRecordSnapshot{
			ID: t.ID, Kind: "task", Title: t.Title, Status: t.WorkStatus,
			Priority: t.Priority, QueueName: t.QueueName, Tags: t.Tags, Assignee: t.Assignee, BucketDate: f.active.Date,
		})
	}
	for _, list := range f.steps {
		for _, s := range list {
			if s.Archived {
				continue
			}
			corpus = append(corpus, webproto.SearchRecordSnapshot{
				ID: s.ID, Kind: "step", Title: s.Title, Status: s.StepStatus,
				Assignee: s.Assignee, AICapable: s.AICapable, ParentID: s.TaskID,
			})
		}
	}

	var matched []webproto.SearchRecordSnapshot
	statusCounts := map[string]int{}
	kindCounts := map[string]int{}
	for _, rec := range corpus {
		if query.Query != "" && !strings.Contains(strings.ToLower(rec.Title), strings.ToLower(query.Query)) {
			continue
		}
		if query.Status != "" && rec.Status != query.Status {
			continue
		}
		if query.Kind != "" && rec.Kind != query.Kind {
			continue
		}
		if query.Assignee != "" && rec.Assignee != query.Assignee {
			continue
		}
		if query.Tag != "" && !slices.Contains(rec.Tags, query.Tag) && rec.QueueName != query.Tag {
			continue
		}
		if query.AICapable != nil && rec.AICapable != *query.AICapable {
			continue
		}
		matched = append(matched, rec)
		statusCounts[rec.Status]++
		kindCounts[rec.Kind]++
	}
	return webproto.SearchResult{
		Query:      query,
		GroupBy:    query.GroupBy,
		TotalCount: len(matched),
		Items:      matched,
		Facets: []webproto.FacetGroup{
			{Field: "status", Label: "Status", Values: mapToFacetValues(statusCounts, query.Status)},
			{Field: "kind", Label: "Kind", Values: mapToFacetValues(kindCounts, query.Kind)},
		},
	}, nil
}

func mapToFacetValues(counts map[string]int, active string) []webproto.FacetValue {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]webproto.FacetValue, 0, len(keys))
	for _, k := range keys {
		out = append(out, webproto.FacetValue{Value: k, Label: k, Count: counts[k], Active: k == active})
	}
	return out
}

func (f *fakeWorkspace) ListPipelines(_ context.Context) ([]webproto.PipelineSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]webproto.PipelineSnapshot, 0, len(f.pipeOrder))
	for _, id := range f.pipeOrder {
		out = append(out, f.pipelines[id])
	}
	return out, nil
}

func (f *fakeWorkspace) UpdatePipeline(_ context.Context, id string, patch webproto.PipelinePatch) (webproto.PipelineSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.pipelines[id]
	if !ok {
		return webproto.PipelineSnapshot{}, webproto.ErrNotFound
	}
	if patch.Title != nil {
		p.Title = *patch.Title
	}
	if patch.Description != nil {
		p.Description = *patch.Description
	}
	if patch.Stages != nil {
		p.Stages = slices.Clone(*patch.Stages)
	}
	f.pipelines[id] = p
	return p, nil
}

func (f *fakeWorkspace) AddStage(_ context.Context, pipelineID string, input webproto.StageCreateInput) (webproto.PipelineSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.pipelines[pipelineID]
	if !ok {
		return webproto.PipelineSnapshot{}, webproto.ErrNotFound
	}
	stage := webproto.PipelineStageSnapshot{
		ID:            f.nextID("stg"),
		Name:          input.Name,
		Harness:       input.Harness,
		Model:         input.Model,
		ContextPreset: input.ContextPreset,
		Prompt:        input.Prompt,
		Gate:          input.Gate,
		Order:         len(p.Stages) + 1,
	}
	p.Stages = append(p.Stages, stage)
	f.pipelines[pipelineID] = p
	return p, nil
}

func (f *fakeWorkspace) StartRun(_ context.Context, pipelineID string, input webproto.RunStartInput) (webproto.PipelineRunSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.pipelines[pipelineID]
	if !ok {
		return webproto.PipelineRunSnapshot{}, webproto.ErrNotFound
	}
	stages := make([]webproto.PipelineRunStageSnapshot, len(p.Stages))
	for i, s := range p.Stages {
		st := "pending"
		if i == 0 {
			st = "running"
		}
		stages[i] = webproto.PipelineRunStageSnapshot{
			StageID: s.ID,
			Name:    s.Name,
			Harness: s.Harness,
			Model:   s.Model,
			Status:  st,
			Summary: "Stage initialized",
			Output:  "Running stage " + s.Name,
		}
	}
	run := webproto.PipelineRunSnapshot{
		ID:               f.nextID("run"),
		PipelineID:       p.ID,
		PipelineTitle:    p.Title,
		Status:           "running",
		Trigger:          input.Trigger,
		StartedAt:        "2026-12-17T23:45:00Z",
		ElapsedMs:        420,
		ActiveStageIndex: 0,
		Stages:           stages,
	}
	f.runs = append([]webproto.PipelineRunSnapshot{run}, f.runs...)
	return run, nil
}

func (f *fakeWorkspace) ListRuns(_ context.Context) ([]webproto.PipelineRunSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.runs), nil
}

func (f *fakeWorkspace) GetRun(_ context.Context, runID string) (webproto.PipelineRunSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.runs {
		if r.ID == runID {
			return r, nil
		}
	}
	return webproto.PipelineRunSnapshot{}, webproto.ErrNotFound
}

func (f *fakeWorkspace) Invoke(_ context.Context, verb string, args map[string]any) (webproto.ActionResult, error) {
	return webproto.ActionResult{Verb: verb, Status: "ok", Data: args}, nil
}

func newTestServer(t *testing.T, opts ...webproto.Option) (*httptest.Server, *webproto.Service) {
	t.Helper()
	fw := newFakeWorkspace()
	svc := webproto.New(webproto.Ports{
		Todo:       fw,
		Steps:      fw,
		Checklists: fw,
		Records:    fw,
		Pipelines:  fw,
		Actions:    fw,
	}, opts...)
	fallback := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "fallback-ok")
	})
	srv := httptest.NewServer(svc.Handler(fallback))
	t.Cleanup(srv.Close)
	return srv, svc
}

func doJSON(t *testing.T, client *http.Client, method, url string, payload any, out any) *http.Response {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("decode %s %s (%d): %v\nbody: %s", method, url, resp.StatusCode, err, string(raw))
		}
	}
	return resp
}

func TestHTTPWorkspaceEndToEnd(t *testing.T) {
	specFile := filepath.Join(t.TempDir(), "spec.json")
	srv, _ := newTestServer(t, webproto.WithSpecPath(specFile))
	client := srv.Client()

	// 1. Static SPA, fallback, Cache-Control: no-store, CrossOriginProtection.
	t.Run("static assets fallback and csrf", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/prototype/")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `data-spec-id="shell.workspace"`) {
			t.Fatalf("unexpected /prototype/ response: %d", resp.StatusCode)
		}
		if resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("expected Cache-Control: no-store, got %q", resp.Header.Get("Cache-Control"))
		}

		fbResp, err := client.Get(srv.URL + "/other-route")
		if err != nil {
			t.Fatal(err)
		}
		fbResp.Body.Close()
		if fbResp.StatusCode != http.StatusTeapot {
			t.Fatalf("expected fallback 418, got %d", fbResp.StatusCode)
		}

		csrfReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/prototype/api/today/retire", strings.NewReader("{}"))
		csrfReq.Header.Set("Sec-Fetch-Site", "cross-site")
		csrfReq.Header.Set("Origin", "https://evil.example")
		csrfResp, err := client.Do(csrfReq)
		if err != nil {
			t.Fatal(err)
		}
		csrfResp.Body.Close()
		if csrfResp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected CrossOriginProtection 403, got %d", csrfResp.StatusCode)
		}
	})

	// 2. Today + blank spacer + subtask + retire + past + rollover + patch + archive.
	t.Run("today lifecycle blank lines retire and rollover", func(t *testing.T) {
		var today webproto.TodoBucketSnapshot
		resp := doJSON(t, client, http.MethodGet, srv.URL+"/prototype/api/today", nil, &today)
		if resp.StatusCode != http.StatusOK || len(today.Tasks) != 1 || len(today.Tasks[0].Steps) != 2 {
			t.Fatalf("unexpected today payload: %+v", today)
		}

		var blank webproto.TaskSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/today/tasks", map[string]any{"title": ""}, &blank)
		if resp.StatusCode != http.StatusCreated || !blank.IsBlank || blank.Title != "" {
			t.Fatalf("expected blank spacer task, got %d %+v", resp.StatusCode, blank)
		}

		var sub webproto.TaskSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/today/tasks", map[string]any{
			"title":    "Verify subtask rollover",
			"parentId": "task-1",
		}, &sub)
		if resp.StatusCode != http.StatusCreated || sub.ParentID != "task-1" {
			t.Fatalf("expected subtask under task-1, got %d %+v", resp.StatusCode, sub)
		}

		var updated webproto.TaskSnapshot
		resp = doJSON(t, client, http.MethodPatch, srv.URL+"/prototype/api/tasks/task-1", map[string]any{
			"priority": "urgent",
		}, &updated)
		if resp.StatusCode != http.StatusOK || updated.Priority != "urgent" {
			t.Fatalf("expected updated priority, got %d %+v", resp.StatusCode, updated)
		}

		var fresh webproto.TodoBucketSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/today/retire", map[string]any{}, &fresh)
		if resp.StatusCode != http.StatusOK || len(fresh.Tasks) != 0 {
			t.Fatalf("expected fresh empty today after retire, got %d %+v", resp.StatusCode, fresh)
		}

		var past struct {
			Buckets []webproto.TodoBucketSnapshot `json:"buckets"`
		}
		resp = doJSON(t, client, http.MethodGet, srv.URL+"/prototype/api/today/past", nil, &past)
		if resp.StatusCode != http.StatusOK || len(past.Buckets) != 1 {
			t.Fatalf("expected 1 past bucket, got %d %+v", resp.StatusCode, past)
		}

		var rolled struct {
			Tasks []webproto.TaskSnapshot `json:"tasks"`
		}
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/today/rollover", map[string]any{
			"sourceId":            "task-1",
			"includeOpenSubtasks": true,
		}, &rolled)
		if resp.StatusCode != http.StatusOK || len(rolled.Tasks) != 2 || rolled.Tasks[0].RolledFrom == nil {
			t.Fatalf("expected root + subtask rolled over with provenance, got %d %+v", resp.StatusCode, rolled)
		}

		var archived webproto.TaskSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/tasks/"+rolled.Tasks[0].ID+"/archive", map[string]any{}, &archived)
		if resp.StatusCode != http.StatusOK || !archived.Archived {
			t.Fatalf("expected archived task, got %d %+v", resp.StatusCode, archived)
		}
	})

	// 3. Steps + AI toggle + assignee edit + archive.
	t.Run("steps add toggle ai patch and archive", func(t *testing.T) {
		var created webproto.StepSnapshot
		resp := doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/tasks/task-1/steps", map[string]any{
			"title":      "Write AST encapsulation check",
			"assignee":   "fable",
			"aiCapable":  true,
			"stepStatus": "pending",
		}, &created)
		if resp.StatusCode != http.StatusCreated || !created.AICapable {
			t.Fatalf("unexpected created step: %d %+v", resp.StatusCode, created)
		}

		var toggled webproto.StepSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/steps/"+created.ID+"/toggle-ai", map[string]any{}, &toggled)
		if resp.StatusCode != http.StatusOK || toggled.AICapable {
			t.Fatalf("expected aiCapable flipped to false, got %d %+v", resp.StatusCode, toggled)
		}

		var patched webproto.StepSnapshot
		resp = doJSON(t, client, http.MethodPatch, srv.URL+"/prototype/api/steps/"+created.ID, map[string]any{
			"assignee":   "sol",
			"stepStatus": "in_progress",
		}, &patched)
		if resp.StatusCode != http.StatusOK || patched.Assignee != "sol" || patched.StepStatus != "in_progress" {
			t.Fatalf("unexpected patched step: %d %+v", resp.StatusCode, patched)
		}

		var listed struct {
			Steps []webproto.StepSnapshot `json:"steps"`
		}
		resp = doJSON(t, client, http.MethodGet, srv.URL+"/prototype/api/tasks/task-1/steps", nil, &listed)
		if resp.StatusCode != http.StatusOK || len(listed.Steps) < 3 {
			t.Fatalf("unexpected step list: %d %+v", resp.StatusCode, listed)
		}

		var archived webproto.StepSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/steps/"+created.ID+"/archive", map[string]any{}, &archived)
		if resp.StatusCode != http.StatusOK || !archived.Archived {
			t.Fatalf("expected archived step, got %d %+v", resp.StatusCode, archived)
		}
	})

	// 4. Arbitrary-state checklists + blank items + custom states + saved smart list.
	t.Run("lists checklists custom states and smart lists", func(t *testing.T) {
		var hub webproto.ListsHubSnapshot
		resp := doJSON(t, client, http.MethodGet, srv.URL+"/prototype/api/lists", nil, &hub)
		if resp.StatusCode != http.StatusOK || hub.Today == nil || len(hub.Checklists) != 1 || len(hub.SmartLists) != 1 {
			t.Fatalf("unexpected lists hub: %d %+v", resp.StatusCode, hub)
		}

		var created webproto.ListDetail
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/lists", map[string]any{
			"kind":   "checklist",
			"title":  "Agent Triage",
			"states": []string{"queued", "running", "verified"},
		}, &created)
		if resp.StatusCode != http.StatusCreated || len(created.States) != 3 {
			t.Fatalf("unexpected created checklist: %d %+v", resp.StatusCode, created)
		}

		var item webproto.ListItemSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/lists/"+created.ID+"/items", map[string]any{
			"title":      "Check API boundaries",
			"itemStatus": "queued",
		}, &item)
		if resp.StatusCode != http.StatusCreated || item.ItemStatus != "queued" {
			t.Fatalf("unexpected checklist item: %d %+v", resp.StatusCode, item)
		}

		var blankItem webproto.ListItemSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/lists/"+created.ID+"/items", map[string]any{
			"title": "",
		}, &blankItem)
		if resp.StatusCode != http.StatusCreated || !blankItem.IsBlank {
			t.Fatalf("expected blank checklist spacer, got %d %+v", resp.StatusCode, blankItem)
		}

		var updatedItem webproto.ListItemSnapshot
		resp = doJSON(t, client, http.MethodPatch, srv.URL+"/prototype/api/lists/"+created.ID+"/items/"+item.ID, map[string]any{
			"itemStatus": "verified",
		}, &updatedItem)
		if resp.StatusCode != http.StatusOK || updatedItem.ItemStatus != "verified" {
			t.Fatalf("unexpected updated item: %d %+v", resp.StatusCode, updatedItem)
		}

		var updatedStates webproto.ListDetail
		resp = doJSON(t, client, http.MethodPatch, srv.URL+"/prototype/api/lists/"+created.ID+"/states", map[string]any{
			"states":  []string{"queued", "running", "shipped"},
			"renames": map[string]string{"verified": "shipped"},
		}, &updatedStates)
		if resp.StatusCode != http.StatusOK || updatedStates.StateCounts["shipped"] != 1 {
			t.Fatalf("expected renamed state count=1, got %d %+v", resp.StatusCode, updatedStates)
		}
	})

	// 5. Faceted search.
	t.Run("faceted search", func(t *testing.T) {
		var res webproto.SearchResult
		resp := doJSON(t, client, http.MethodGet, srv.URL+"/prototype/api/search?aiCapable=true&groupBy=status", nil, &res)
		if resp.StatusCode != http.StatusOK || res.TotalCount == 0 || len(res.Facets) == 0 {
			t.Fatalf("unexpected search result: %d %+v", resp.StatusCode, res)
		}
	})

	// 6. Pipelines & Live Runs.
	t.Run("pipelines configure add stage and live run", func(t *testing.T) {
		var listed struct {
			Pipelines []webproto.PipelineSnapshot `json:"pipelines"`
		}
		resp := doJSON(t, client, http.MethodGet, srv.URL+"/prototype/api/pipelines", nil, &listed)
		if resp.StatusCode != http.StatusOK || len(listed.Pipelines) != 1 {
			t.Fatalf("unexpected pipelines: %d %+v", resp.StatusCode, listed)
		}

		var withStage webproto.PipelineSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/pipelines/pipe-ship/stages", map[string]any{
			"name":    "Release Sign",
			"harness": "codex-sol",
			"model":   "sol",
			"gate":    "signed",
		}, &withStage)
		if resp.StatusCode != http.StatusCreated || len(withStage.Stages) != 3 {
			t.Fatalf("expected 3 stages, got %d %+v", resp.StatusCode, withStage)
		}

		var patchedPipe webproto.PipelineSnapshot
		resp = doJSON(t, client, http.MethodPatch, srv.URL+"/prototype/api/pipelines/pipe-ship", map[string]any{
			"title": "Wave Release Pipeline",
		}, &patchedPipe)
		if resp.StatusCode != http.StatusOK || patchedPipe.Title != "Wave Release Pipeline" {
			t.Fatalf("unexpected patched pipeline: %d %+v", resp.StatusCode, patchedPipe)
		}

		var run webproto.PipelineRunSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/pipelines/pipe-ship/run", map[string]any{
			"trigger": "test",
		}, &run)
		if resp.StatusCode != http.StatusCreated || run.Status != "running" || len(run.Stages) != 3 {
			t.Fatalf("unexpected pipeline run: %d %+v", resp.StatusCode, run)
		}

		var fetched webproto.PipelineRunSnapshot
		resp = doJSON(t, client, http.MethodGet, srv.URL+"/prototype/api/pipelines/runs/"+run.ID, nil, &fetched)
		if resp.StatusCode != http.StatusOK || fetched.ID != run.ID {
			t.Fatalf("unexpected fetched run: %d %+v", resp.StatusCode, fetched)
		}
	})

	// 7. Live Spec Inspector CRUD, Markdown Map Export, and SpecPath Persistence.
	t.Run("spec crud markdown export and persistence", func(t *testing.T) {
		var spec webproto.SpecSnapshot
		resp := doJSON(t, client, http.MethodGet, srv.URL+"/prototype/api/spec", nil, &spec)
		if resp.StatusCode != http.StatusOK || len(spec.Elements) < 20 {
			t.Fatalf("expected rich default 5-layer spec, got %d elements", len(spec.Elements))
		}

		var updated webproto.SpecSnapshot
		resp = doJSON(t, client, http.MethodPut, srv.URL+"/prototype/api/spec/elements/surface.today", map[string]any{
			"label":      "Daily Focus",
			"properties": map[string]any{"eodHour": 4, "allowBlankRows": true, "visible": true, "order": 1},
		}, &updated)
		if resp.StatusCode != http.StatusOK || updated.Version <= spec.Version {
			t.Fatalf("expected spec update bump, got %d v%d", resp.StatusCode, updated.Version)
		}

		var added webproto.SpecSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/spec/elements", map[string]any{
			"parentId": "region.today.header",
			"element": map[string]any{
				"id":         "ctrl.today.zenMode",
				"layer":      "L4",
				"kind":       "control",
				"label":      "Zen Mode",
				"properties": map[string]any{"visible": true, "mode": "focus"},
				"propTypes":  map[string]string{"visible": "bool", "mode": "enum"},
				"behaviors": []map[string]any{
					{"id": "today.zenToggle", "label": "Toggle Zen Mode", "trigger": "click", "controlFlow": []string{`showToast("Zen mode toggled")`}},
				},
			},
		}, &added)
		if resp.StatusCode != http.StatusCreated || len(added.Elements) != len(spec.Elements)+1 {
			t.Fatalf("expected added element, got %d count=%d", resp.StatusCode, len(added.Elements))
		}

		// Verify persistence survives service restart, including propTypes and action labels.
		reloaded := webproto.New(webproto.Ports{}, webproto.WithSpecPath(specFile))
		reloadedSpec := reloaded.Spec()
		foundCustom := false
		for _, el := range reloadedSpec.Elements {
			if el.ID == "ctrl.today.zenMode" {
				foundCustom = true
				if el.PropTypes["mode"] != "enum" {
					t.Fatalf("expected persisted propTypes[mode]=enum, got %+v", el.PropTypes)
				}
				if len(el.Behaviors) != 1 || el.Behaviors[0].Label != "Toggle Zen Mode" {
					t.Fatalf("expected persisted behavior label, got %+v", el.Behaviors)
				}
			}
		}
		if !foundCustom {
			t.Fatalf("expected persisted element ctrl.today.zenMode after reload")
		}

		mdResp, err := client.Get(srv.URL + "/prototype/api/spec/map.md")
		if err != nil {
			t.Fatal(err)
		}
		mdBytes, _ := io.ReadAll(mdResp.Body)
		mdResp.Body.Close()
		md := string(mdBytes)
		if mdResp.StatusCode != http.StatusOK || !strings.Contains(md, "L0 — Shell") || !strings.Contains(md, "ctrl.today.zenMode") {
			t.Fatalf("unexpected map.md export (%d): %s", mdResp.StatusCode, md)
		}
		if !strings.Contains(md, "| Property | Type |") || !strings.Contains(md, "| `mode` | `enum` |") {
			t.Fatalf("expected clean Property | Type table in map.md, got:\n%s", md)
		}
		if !strings.Contains(md, "**Toggle Zen Mode** (`click`)") {
			t.Fatalf("expected clean Actions entry in map.md, got:\n%s", md)
		}
		if strings.Contains(md, "/prototype/api/") || strings.Contains(md, "callApi(") {
			t.Fatalf("map.md must not leak raw HTTP API paths or callApi steps:\n%s", md)
		}

		var removed webproto.SpecSnapshot
		resp = doJSON(t, client, http.MethodDelete, srv.URL+"/prototype/api/spec/elements/ctrl.today.zenMode", nil, &removed)
		if resp.StatusCode != http.StatusOK || len(removed.Elements) != len(spec.Elements) {
			t.Fatalf("expected element removed, got %d count=%d", resp.StatusCode, len(removed.Elements))
		}

		var reset webproto.SpecSnapshot
		resp = doJSON(t, client, http.MethodPost, srv.URL+"/prototype/api/spec/reset", map[string]any{}, &reset)
		if resp.StatusCode != http.StatusOK || len(reset.Elements) != len(spec.Elements) {
			t.Fatalf("expected reset spec, got %d count=%d", resp.StatusCode, len(reset.Elements))
		}

		var traceRes struct {
			Entries []webproto.TraceEntry `json:"entries"`
		}
		resp = doJSON(t, client, http.MethodGet, srv.URL+"/prototype/api/trace", nil, &traceRes)
		if resp.StatusCode != http.StatusOK || len(traceRes.Entries) == 0 {
			t.Fatalf("expected recorded API trace entries, got %d %+v", resp.StatusCode, traceRes)
		}
	})
}

func TestStrictEncapsulationBoundaries(t *testing.T) {
	t.Run("Go stateful structs have zero exported fields and zero cross-type field access", func(t *testing.T) {
		statefulTypes := map[string]bool{
			"Service":        true,
			"engine":         true,
			"specStore":      true,
			"elementNode":    true,
			"traceLog":       true,
			"httpAPI":        true,
			"statusRecorder": true,
			"serviceConfig":  true,
		}

		fset := token.NewFileSet()
		entries, err := os.ReadDir(".")
		if err != nil {
			t.Fatal(err)
		}
		var files []*ast.File
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			file, parseErr := parser.ParseFile(fset, entry.Name(), nil, 0)
			if parseErr != nil {
				t.Fatalf("parse %s: %v", entry.Name(), parseErr)
			}
			files = append(files, file)
		}

		// 1. Check zero exported fields on every stateful struct.
		foundStateful := map[string]bool{}
		for _, file := range files {
			for _, decl := range file.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok || gen.Tok != token.TYPE {
					continue
				}
				for _, spec := range gen.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					if !statefulTypes[ts.Name.Name] {
						continue
					}
					foundStateful[ts.Name.Name] = true
					for _, field := range st.Fields.List {
						if len(field.Names) == 0 {
							t.Errorf("%s: stateful struct %s must not embed fields", fset.Position(field.Pos()), ts.Name.Name)
						}
						for _, name := range field.Names {
							if name.IsExported() {
								t.Errorf("%s: stateful struct %s exposes exported field %s", fset.Position(name.Pos()), ts.Name.Name, name.Name)
							}
						}
					}
				}
			}
		}
		for name := range statefulTypes {
			if !foundStateful[name] {
				t.Errorf("expected stateful struct %q to exist in package webproto", name)
			}
		}

		// 2. Type-check package and verify ZERO cross-type field access on any stateful struct.
		info := &types.Info{
			Selections: make(map[*ast.SelectorExpr]*types.Selection),
			Types:      make(map[ast.Expr]types.TypeAndValue),
		}
		conf := types.Config{Importer: newGoListImporter(t, fset)}
		pkg, err := conf.Check("ofam.dev/mtm-next/subsystems/webproto", fset, files, info)
		if err != nil {
			t.Fatalf("type check webproto: %v", err)
		}

		for _, file := range files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				ownerType := ""
				if fn.Recv != nil && len(fn.Recv.List) > 0 {
					ownerType = receiverTypeName(fn.Recv.List[0].Type)
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					sel, ok := n.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					selection, ok := info.Selections[sel]
					if !ok || selection.Kind() != types.FieldVal {
						return true
					}
					targetName := namedStructName(selection.Recv(), pkg)
					if statefulTypes[targetName] && targetName != ownerType {
						t.Errorf("%s: cross-type field access on %s.%s inside %s (receiver=%q)",
							fset.Position(sel.Pos()), targetName, sel.Sel.Name, fn.Name.Name, ownerType)
					}
					return true
				})
			}
		}
	})

	t.Run("JS classes use #private fields only with zero leaky conventions", func(t *testing.T) {
		requiredClasses := []string{
			"ApiClient",
			"SpecRegistry",
			"ControlFlowEngine",
			"WorkspaceShell",
			"TodaySurface",
			"ListsSurface",
			"SearchSurface",
			"PipelineSurface",
			"LayeredMapSurface",
			"InspectorDrawer",
			"SpecInspectorPanel",
		}
		foundClasses := map[string]bool{}

		classDeclRe := regexp.MustCompile(`\bclass\s+([A-Z][A-Za-z0-9_]*)\s*\{`)
		privateFieldRe := regexp.MustCompile(`(?m)^\s*#[a-zA-Z][a-zA-Z0-9_]*\s*;`)
		leakyUnderscoreRe := regexp.MustCompile(`\bthis\._[a-zA-Z0-9_]`)
		publicThisAssignRe := regexp.MustCompile(`\bthis\.([a-zA-Z$][a-zA-Z0-9_$]*)\s*=`)
		crossPrivateRe := regexp.MustCompile(`\b([a-zA-Z$][a-zA-Z0-9_$]*)\._[a-zA-Z0-9_]`)
		crossHashRe := regexp.MustCompile(`\b([a-zA-Z$][a-zA-Z0-9_$]*)\.#`)

		entries, err := os.ReadDir("web")
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".js") {
				continue
			}
			path := filepath.Join("web", entry.Name())
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			src := string(raw)

			if leakyUnderscoreRe.MatchString(src) {
				t.Errorf("%s: contains forbidden leaky `this._` property", path)
			}
			if m := publicThisAssignRe.FindStringSubmatch(src); m != nil {
				t.Errorf("%s: assigns public instance field `this.%s =`; use `#private` fields only", path, m[1])
			}
			for _, m := range crossPrivateRe.FindAllStringSubmatch(src, -1) {
				if m[1] != "this" {
					t.Errorf("%s: cross-object underscore access `%s._...` is forbidden", path, m[1])
				}
			}
			for _, m := range crossHashRe.FindAllStringSubmatch(src, -1) {
				if m[1] != "this" {
					t.Errorf("%s: cross-object private field access `%s.#...` is forbidden", path, m[1])
				}
			}

			matches := classDeclRe.FindAllStringSubmatch(src, -1)
			for _, m := range matches {
				clsName := m[1]
				foundClasses[clsName] = true
				if !privateFieldRe.MatchString(src) {
					t.Errorf("%s: class %s must declare `#private` class fields", path, clsName)
				}
			}
		}

		for _, cls := range requiredClasses {
			if !foundClasses[cls] {
				t.Errorf("required ES6 class %q not found in subsystems/webproto/web/*.js", cls)
			}
		}
	})
}

func newGoListImporter(t *testing.T, fset *token.FileSet) types.Importer {
	t.Helper()
	cmd := exec.Command("go", "list", "-export", "-deps", "-json", ".")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -export -deps: %v", err)
	}
	exports := map[string]string{}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p struct {
			ImportPath string `json:"ImportPath"`
			Export     string `json:"Export"`
		}
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		if p.ImportPath != "" && p.Export != "" {
			exports[p.ImportPath] = p.Export
		}
	}
	return importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		exp, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export file for %s", path)
		}
		return os.Open(exp)
	})
}

func receiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return receiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	default:
		return ""
	}
}

func namedStructName(t types.Type, pkg *types.Package) string {
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() != pkg {
		return ""
	}
	return named.Obj().Name()
}
