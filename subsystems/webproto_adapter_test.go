package subsystems_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/webproto"
)

func TestWebPrototypeLiveServingIntegration(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "live.db")
	cfgDir := filepath.Join(tmp, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}

	store, err := records.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg, err := config.New(cfgDir)
	if err != nil {
		t.Fatalf("open config: %v", err)
	}

	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	t.Cleanup(proto.DetachConfig)

	if proto.WebPrototype() == nil {
		t.Fatal("Prototype.WebPrototype() returned nil")
	}

	server := httptest.NewServer(proto.Serving().Handler())
	t.Cleanup(server.Close)
	client := server.Client()

	// 1. GET /prototype/ returns 200 HTML.
	t.Run("serves HTML shell", func(t *testing.T) {
		resp, err := client.Get(server.URL + "/prototype/")
		if err != nil {
			t.Fatalf("GET /prototype/: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, body)
		}
		if !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
			t.Fatalf("content-type = %q, want text/html", resp.Header.Get("Content-Type"))
		}
		if !strings.Contains(string(body), "<html") && !strings.Contains(string(body), "<!doctype html") && !strings.Contains(string(body), "<!DOCTYPE html") {
			t.Fatalf("response did not look like HTML: %q", string(body[:min(len(body), 120)]))
		}
	})

	// 2. Today tasks (root, blank spacer, subtask) + steps + retire + past + rollover.
	var rootTask webproto.TaskSnapshot
	var blankTask webproto.TaskSnapshot
	var subTask webproto.TaskSnapshot
	var createdStep webproto.StepSnapshot

	t.Run("today tasks and blank spacer", func(t *testing.T) {
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/today/tasks", http.StatusCreated,
			webproto.TaskCreateInput{Title: "Ship live webproto", QueueName: "web", Assignee: "fable"}, &rootTask)
		if rootTask.ID == "" || rootTask.Title != "Ship live webproto" || rootTask.IsBlank {
			t.Fatalf("unexpected root task: %+v", rootTask)
		}

		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/today/tasks", http.StatusCreated,
			webproto.TaskCreateInput{Title: ""}, &blankTask)
		if blankTask.ID == "" || !blankTask.IsBlank || blankTask.Title != "" {
			t.Fatalf("expected blank spacer task, got %+v", blankTask)
		}

		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/today/tasks", http.StatusCreated,
			webproto.TaskCreateInput{Title: "Wire serving handler", ParentID: rootTask.ID}, &subTask)
		if subTask.ID == "" || subTask.ParentID != rootTask.ID {
			t.Fatalf("expected subtask under %s, got %+v", rootTask.ID, subTask)
		}

		var bucket webproto.TodoBucketSnapshot
		doProtoJSON(t, client, http.MethodGet, server.URL+"/prototype/api/today", http.StatusOK, nil, &bucket)
		if !bucket.Active || bucket.OpenCount != 2 {
			t.Fatalf("unexpected active bucket: %+v", bucket)
		}
		var sawRoot, sawBlank, sawSub bool
		for _, task := range bucket.Tasks {
			switch task.ID {
			case rootTask.ID:
				sawRoot = true
			case blankTask.ID:
				sawBlank = task.IsBlank
			case subTask.ID:
				sawSub = task.ParentID == rootTask.ID
			}
		}
		if !sawRoot || !sawBlank || !sawSub {
			t.Fatalf("missing tasks in Today bucket (root=%v blank=%v sub=%v): %+v", sawRoot, sawBlank, sawSub, bucket.Tasks)
		}
	})

	t.Run("steps lifecycle", func(t *testing.T) {
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/tasks/"+rootTask.ID+"/steps", http.StatusCreated,
			webproto.StepCreateInput{Title: "Verify SQLite integration", Assignee: "owner", AICapable: false}, &createdStep)
		if createdStep.ID == "" || createdStep.TaskID != rootTask.ID || createdStep.AICapable {
			t.Fatalf("unexpected created step: %+v", createdStep)
		}

		var toggled webproto.StepSnapshot
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/steps/"+createdStep.ID+"/toggle-ai", http.StatusOK, nil, &toggled)
		if !toggled.AICapable {
			t.Fatalf("expected aiCapable=true after toggle, got %+v", toggled)
		}

		assignee := "sol"
		status := "in_progress"
		var updated webproto.StepSnapshot
		doProtoJSON(t, client, http.MethodPatch, server.URL+"/prototype/api/steps/"+createdStep.ID, http.StatusOK,
			webproto.StepPatch{Assignee: &assignee, StepStatus: &status}, &updated)
		if updated.Assignee != "sol" || updated.StepStatus != "in_progress" {
			t.Fatalf("unexpected patched step: %+v", updated)
		}

		var listResp struct {
			Steps []webproto.StepSnapshot `json:"steps"`
		}
		doProtoJSON(t, client, http.MethodGet, server.URL+"/prototype/api/tasks/"+rootTask.ID+"/steps", http.StatusOK, nil, &listResp)
		if len(listResp.Steps) != 1 || listResp.Steps[0].ID != createdStep.ID || !listResp.Steps[0].AICapable || listResp.Steps[0].Assignee != "sol" {
			t.Fatalf("unexpected listed steps: %+v", listResp.Steps)
		}
	})

	t.Run("retire past and rollover provenance", func(t *testing.T) {
		var retiredNext webproto.TodoBucketSnapshot
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/today/retire", http.StatusOK, nil, &retiredNext)
		if !retiredNext.Active || len(retiredNext.Tasks) != 0 {
			t.Fatalf("expected fresh empty Today after retire, got %+v", retiredNext)
		}

		var pastResp struct {
			Buckets []webproto.TodoBucketSnapshot `json:"buckets"`
		}
		doProtoJSON(t, client, http.MethodGet, server.URL+"/prototype/api/today/past", http.StatusOK, nil, &pastResp)
		if len(pastResp.Buckets) == 0 {
			t.Fatalf("expected retired bucket in past, got empty")
		}
		foundRootInPast := false
		for _, task := range pastResp.Buckets[0].Tasks {
			if task.ID == rootTask.ID {
				foundRootInPast = true
				break
			}
		}
		if !foundRootInPast {
			t.Fatalf("expected root task %s in past bucket, got %+v", rootTask.ID, pastResp.Buckets[0].Tasks)
		}

		var rolloverResp struct {
			Tasks []webproto.TaskSnapshot `json:"tasks"`
		}
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/today/rollover", http.StatusOK,
			webproto.RolloverInput{SourceID: rootTask.ID, IncludeOpenSubtasks: true}, &rolloverResp)
		if len(rolloverResp.Tasks) < 2 {
			t.Fatalf("expected root + subtask rolled over, got %+v", rolloverResp.Tasks)
		}
		rolledRoot := rolloverResp.Tasks[0]
		if rolledRoot.ID == rootTask.ID || rolledRoot.RolledFrom == nil || rolledRoot.RolledFrom.TaskID != rootTask.ID {
			t.Fatalf("expected rolledFrom provenance pointing to %s, got %+v", rootTask.ID, rolledRoot)
		}
	})

	// 3. Arbitrary-state checklists + smart lists.
	t.Run("arbitrary state checklist and smart list", func(t *testing.T) {
		states := []string{"not_started", "started", "completed", "waiting_on_vendor"}
		var createdList webproto.ListDetail
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/lists", http.StatusCreated,
			webproto.ListCreateInput{
				Kind:        "checklist",
				Title:       "Vendor Launch Checklist",
				Description: "Custom states end-to-end",
				States:      states,
			}, &createdList)
		if createdList.ID == "" || !slices.Equal(createdList.States, states) {
			t.Fatalf("unexpected checklist detail: %+v", createdList)
		}

		var item webproto.ListItemSnapshot
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/lists/"+createdList.ID+"/items", http.StatusCreated,
			webproto.ListItemCreateInput{Title: "Get vendor API key", ItemStatus: "not_started", Assignee: "owner"}, &item)
		if item.ID == "" || item.ItemStatus != "not_started" {
			t.Fatalf("unexpected checklist item: %+v", item)
		}

		var blankItem webproto.ListItemSnapshot
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/lists/"+createdList.ID+"/items", http.StatusCreated,
			webproto.ListItemCreateInput{Title: ""}, &blankItem)
		if blankItem.ID == "" || !blankItem.IsBlank {
			t.Fatalf("expected blank checklist spacer item, got %+v", blankItem)
		}

		nextStatus := "waiting_on_vendor"
		var patchedItem webproto.ListItemSnapshot
		doProtoJSON(t, client, http.MethodPatch, server.URL+"/prototype/api/lists/"+createdList.ID+"/items/"+item.ID, http.StatusOK,
			webproto.ListItemPatch{ItemStatus: &nextStatus}, &patchedItem)
		if patchedItem.ItemStatus != "waiting_on_vendor" {
			t.Fatalf("expected itemStatus=waiting_on_vendor, got %+v", patchedItem)
		}

		var fetched webproto.ListDetail
		doProtoJSON(t, client, http.MethodGet, server.URL+"/prototype/api/lists/"+createdList.ID, http.StatusOK, nil, &fetched)
		if fetched.StateCounts["waiting_on_vendor"] != 1 || len(fetched.Items) != 2 {
			t.Fatalf("unexpected fetched checklist detail: %+v", fetched)
		}

		var smart webproto.ListDetail
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/lists", http.StatusCreated,
			webproto.ListCreateInput{
				Kind:      "smart",
				Title:     "AI Steps",
				QueryText: "SQLite",
				Filters:   map[string]string{"aiCapable": "true"},
			}, &smart)
		if smart.ID == "" || smart.Kind != "smart" || len(smart.Items) == 0 {
			t.Fatalf("expected saved smart list with matching AI step, got %+v", smart)
		}

		var hub webproto.ListsHubSnapshot
		doProtoJSON(t, client, http.MethodGet, server.URL+"/prototype/api/lists", http.StatusOK, nil, &hub)
		if hub.Today == nil || len(hub.Checklists) == 0 || len(hub.SmartLists) == 0 {
			t.Fatalf("expected today + checklists + smartLists in hub, got %+v", hub)
		}
	})

	// 4. Faceted search over real SQLite records.
	t.Run("search and live facets", func(t *testing.T) {
		var res webproto.SearchResult
		doProtoJSON(t, client, http.MethodGet, server.URL+"/prototype/api/search?q=SQLite&aiCapable=true&groupBy=status", http.StatusOK, nil, &res)
		if res.TotalCount == 0 || len(res.Items) == 0 || len(res.Facets) == 0 {
			t.Fatalf("expected matching search results and facets, got %+v", res)
		}
		if res.Items[0].ID != createdStep.ID || !res.Items[0].AICapable {
			t.Fatalf("expected matching AI step %s, got %+v", createdStep.ID, res.Items[0])
		}
	})

	// 5. Pipelines and pipeline runs.
	t.Run("pipelines and runs", func(t *testing.T) {
		pipeRec, err := proto.Records().Create("pipeline", values.Map{
			"title":       "Prototype Ship Flow",
			"slug":        "prototype-ship-flow",
			"description": "Live pipeline wired via webproto",
		})
		if err != nil {
			t.Fatalf("create pipeline record: %v", err)
		}

		var pipesResp struct {
			Pipelines []webproto.PipelineSnapshot `json:"pipelines"`
		}
		doProtoJSON(t, client, http.MethodGet, server.URL+"/prototype/api/pipelines", http.StatusOK, nil, &pipesResp)
		if !slices.ContainsFunc(pipesResp.Pipelines, func(p webproto.PipelineSnapshot) bool { return p.ID == pipeRec.Ref().ID }) {
			t.Fatalf("expected pipeline %s in list, got %+v", pipeRec.Ref().ID, pipesResp.Pipelines)
		}

		var withStage webproto.PipelineSnapshot
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/pipelines/"+pipeRec.Ref().ID+"/stages", http.StatusCreated,
			webproto.StageCreateInput{
				Name:          "Implement Feature",
				Harness:       "claude-fable",
				Model:         "inherit",
				ContextPreset: "repo-conventions",
				Prompt:        "Build cleanly.",
				Gate:          "tests_green",
			}, &withStage)
		if len(withStage.Stages) != 1 || withStage.Stages[0].Name != "Implement Feature" {
			t.Fatalf("unexpected pipeline stages after add: %+v", withStage)
		}

		var startedRun webproto.PipelineRunSnapshot
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/pipelines/"+pipeRec.Ref().ID+"/run", http.StatusCreated,
			webproto.RunStartInput{Trigger: "manual"}, &startedRun)
		if startedRun.ID == "" || startedRun.PipelineID != pipeRec.Ref().ID || len(startedRun.Stages) != 1 {
			t.Fatalf("unexpected started pipeline run: %+v", startedRun)
		}

		var runsResp struct {
			Runs []webproto.PipelineRunSnapshot `json:"runs"`
		}
		doProtoJSON(t, client, http.MethodGet, server.URL+"/prototype/api/pipelines/runs", http.StatusOK, nil, &runsResp)
		if !slices.ContainsFunc(runsResp.Runs, func(r webproto.PipelineRunSnapshot) bool { return r.ID == startedRun.ID }) {
			t.Fatalf("expected run %s in runs list, got %+v", startedRun.ID, runsResp.Runs)
		}

		var fetchedRun webproto.PipelineRunSnapshot
		doProtoJSON(t, client, http.MethodGet, server.URL+"/prototype/api/pipelines/runs/"+startedRun.ID, http.StatusOK, nil, &fetchedRun)
		if fetchedRun.ID != startedRun.ID {
			t.Fatalf("unexpected fetched run: %+v", fetchedRun)
		}
	})

	// 6. Spec inspector CRUD + Markdown map + on-disk persistence in configDir/webproto-spec.json.
	t.Run("spec inspector and persistence", func(t *testing.T) {
		var initial webproto.SpecSnapshot
		doProtoJSON(t, client, http.MethodGet, server.URL+"/prototype/api/spec", http.StatusOK, nil, &initial)
		if len(initial.Elements) == 0 {
			t.Fatal("expected seeded default elements in spec snapshot")
		}

		newLabel := "Today Workspace (Edited)"
		var updated webproto.SpecSnapshot
		doProtoJSON(t, client, http.MethodPut, server.URL+"/prototype/api/spec/elements/surface.today", http.StatusOK,
			webproto.ElementPatch{Label: &newLabel}, &updated)
		if !slices.ContainsFunc(updated.Elements, func(e webproto.ElementSpec) bool {
			return e.ID == "surface.today" && e.Label == newLabel
		}) {
			t.Fatalf("updated label %q not found in spec", newLabel)
		}

		var added webproto.SpecSnapshot
		doProtoJSON(t, client, http.MethodPost, server.URL+"/prototype/api/spec/elements", http.StatusCreated,
			map[string]any{
				"parentId": "region.today.header",
				"element": webproto.ElementSpec{
					ID:    "ctrl.today.quickSmoke",
					Layer: "L4",
					Kind:  "button",
					Label: "Quick Smoke",
				},
			}, &added)
		if !slices.ContainsFunc(added.Elements, func(e webproto.ElementSpec) bool { return e.ID == "ctrl.today.quickSmoke" }) {
			t.Fatalf("added element not found in spec")
		}

		// Verify spec file persisted under configDir/webproto-spec.json.
		specFile := filepath.Join(cfgDir, "webproto-spec.json")
		rawSpec, err := os.ReadFile(specFile)
		if err != nil {
			t.Fatalf("expected persisted spec file %s: %v", specFile, err)
		}
		if !strings.Contains(string(rawSpec), newLabel) || !strings.Contains(string(rawSpec), "ctrl.today.quickSmoke") {
			t.Fatalf("persisted spec file missing updates: %s", rawSpec)
		}

		// Verify Markdown export includes the edited label.
		resp, err := client.Get(server.URL + "/prototype/api/spec/map.md")
		if err != nil {
			t.Fatalf("GET /prototype/api/spec/map.md: %v", err)
		}
		defer resp.Body.Close()
		md, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(md), newLabel) {
			t.Fatalf("unexpected map.md status=%d body=%s", resp.StatusCode, string(md))
		}

		var removed webproto.SpecSnapshot
		doProtoJSON(t, client, http.MethodDelete, server.URL+"/prototype/api/spec/elements/ctrl.today.quickSmoke", http.StatusOK, nil, &removed)
		if slices.ContainsFunc(removed.Elements, func(e webproto.ElementSpec) bool { return e.ID == "ctrl.today.quickSmoke" }) {
			t.Fatalf("deleted element still present in spec")
		}
	})
}

func doProtoJSON(t *testing.T, client *http.Client, method, url string, wantStatus int, body any, dst any) {
	t.Helper()
	var reqBody io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal %s %s body: %v", method, url, err)
		}
		reqBody = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reqBody)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s status = %d, want %d; body=%s", method, url, resp.StatusCode, wantStatus, string(rawResp))
	}
	if dst != nil {
		if err := json.Unmarshal(rawResp, dst); err != nil {
			t.Fatalf("unmarshal %s %s response: %v; body=%s", method, url, err, string(rawResp))
		}
	}
}
