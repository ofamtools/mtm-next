package config_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/defaults/verbs"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

func TestPipelineNounBundlesLoadAndShareableInvariants(t *testing.T) {
	t.Parallel()
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}

	wantNouns := []struct {
		kind             string
		requiredFields   []string
		notShareable     []string
		wantUniqueFields []string
	}{
		{
			kind:             "context.preset",
			requiredFields:   []string{"title", "slug", "description", "contexts", "paths", "notes"},
			wantUniqueFields: []string{"slug"},
		},
		{
			kind: "pipeline.phase",
			requiredFields: []string{
				"title", "slug", "description", "executor", "basePrompt",
				"defaultAgent", "recommendedModel", "defaultContexts",
				"command", "action", "checkSchema", "loopBackTo",
				"lockArtifacts", "timeoutSec",
			},
			notShareable:     []string{"timeoutSec"},
			wantUniqueFields: []string{"slug"},
		},
		{
			kind:             "pipeline",
			requiredFields:   []string{"title", "slug", "description", "stages", "defaultRequireQA", "repoKind"},
			notShareable:     []string{"defaultRequireQA"},
			wantUniqueFields: []string{"slug"},
		},
		{
			kind: "pipeline.config",
			requiredFields: []string{
				"title", "slug", "pipeline", "defaultAgent", "defaultModel",
				"defaultContexts", "stageOverrides", "refinerPreset",
				"defaultRequireQA", "project",
			},
			notShareable:     []string{"refinerPreset", "defaultRequireQA"},
			wantUniqueFields: []string{"slug"},
		},
		{
			kind: "pipeline.run",
			requiredFields: []string{
				"title", "runStatus", "pipeline", "config", "tasks", "lane", "kickoffPane", "project",
				"repoPath", "baseBranch", "branch", "worktreePath", "requireQA",
				"currentStageIndex", "contractSHA", "lockedFiles", "ownedGlobs",
				"touchedFiles", "conflictCount", "conflictsWith", "qaChecklist",
				"trialBin", "overrides", "summary",
			},
			notShareable: []string{"requireQA", "currentStageIndex", "conflictCount"},
		},
		{
			kind: "pipeline.step",
			requiredFields: []string{
				"title", "run", "stage", "stageSlug", "attempt", "stepStatus",
				"executor", "agentProfile", "model", "lane", "pane", "checkOverall",
				"checkJSON", "newWorkJSON", "summary", "startedAt", "finishedAt",
			},
			notShareable: []string{"attempt", "checkJSON", "newWorkJSON", "startedAt", "finishedAt"},
		},
	}

	for _, tc := range wantNouns {
		t.Run(tc.kind, func(t *testing.T) {
			rec, err := cfg.Load(values.Ref{Kind: "noun", ID: tc.kind})
			if err != nil {
				t.Fatalf("load noun %q: %v", tc.kind, err)
			}
			raw := values.CopyJSONMap(rec.Raw())
			// Hierarchy keys live on config bundles rather than data.Schema.
			delete(raw, "parent")
			delete(raw, "refs")
			delete(raw, "paths")
			encoded, err := json.Marshal(raw)
			if err != nil {
				t.Fatalf("marshal noun %q: %v", tc.kind, err)
			}
			schema, err := data.DecodeSchema(encoded)
			if err != nil {
				t.Fatalf("decode schema %q: %v", tc.kind, err)
			}
			if problems := data.ValidateSchema(schema); len(problems) != 0 {
				t.Fatalf("validate schema %q: %v", tc.kind, problems)
			}
			schema = data.NormalizeSchema(schema)

			for _, name := range tc.requiredFields {
				if _, ok := schema.Field(name); !ok {
					t.Errorf("%s: missing required field %q", tc.kind, name)
				}
			}
			for _, key := range tc.wantUniqueFields {
				if !slices.Contains(schema.UniqueFields, key) {
					t.Errorf("%s: uniqueFields = %v, want %q", tc.kind, schema.UniqueFields, key)
				}
			}

			// Hard invariant: id and recordKind are always shareable and cannot be suppressed.
			sample := data.Record{
				Kind: tc.kind,
				ID:   "sample-1",
				Fields: map[string]any{
					"title":           "Sample",
					"shareableFields": map[string]bool{data.ColID: false, data.ColRecordKind: false},
				},
			}
			for _, idField := range []string{data.ColID, data.ColRecordKind} {
				if !data.IsFieldShareableAsContext(schema, sample, idField) {
					t.Errorf("%s: identity field %q was suppressed", tc.kind, idField)
				}
			}
			// Hard invariant: uniqueFields and summaryField must always be shareable.
			for _, key := range append(slices.Clone(schema.UniqueFields), schema.SummaryField) {
				if key == "" || key == data.ColID {
					continue
				}
				field, ok := schema.Field(key)
				if !ok || !field.ShareableAsContext {
					t.Errorf("%s: lookup/summary field %q must have shareableAsContext=true", tc.kind, key)
				}
			}
			// Hard invariant: bookkeeping and timestamp fields must not default to shareable.
			for _, field := range schema.AllFields() {
				if (field.Bookkeeping || field.Name == data.ColCreatedAt || field.Name == data.ColUpdatedAt ||
					field.Name == data.ColChangeSetNumber) && field.ShareableAsContext {
					t.Errorf("%s: bookkeeping field %q should not be shareableAsContext", tc.kind, field.Name)
				}
			}
			for _, excluded := range tc.notShareable {
				field, ok := schema.Field(excluded)
				if !ok {
					t.Errorf("%s: expected non-shareable field %q missing", tc.kind, excluded)
					continue
				}
				if field.ShareableAsContext {
					t.Errorf("%s: field %q should not default to shareableAsContext=true", tc.kind, excluded)
				}
			}
		})
	}
}

func TestPipelinePagesParseAndOpen(t *testing.T) {
	t.Parallel()
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}

	wantPages := []struct {
		id         string
		title      string
		layout     string
		regions    []string
		wantAction string
	}{
		{
			id:         "pipelines",
			title:      "Pipelines",
			layout:     "",
			regions:    []string{"nav", "focus"},
			wantAction: "+ Launch New Run",
		},
		{
			id:         "pipeline_workspace",
			title:      "Pipeline Workspace",
			layout:     "",
			regions:    []string{"main"},
			wantAction: "+ Launch New Run",
		},
		{
			id:         "pipeline_config",
			title:      "Pipeline Config",
			layout:     "three-pane",
			regions:    []string{"types", "catalog", "detail"},
			wantAction: "Seed Defaults",
		},
		{
			id:         "context_presets",
			title:      "Context Presets",
			layout:     "three-pane",
			regions:    []string{"types", "catalog", "detail"},
			wantAction: "Seed Defaults",
		},
		{
			id:         "pipeline_playground",
			title:      "Playground",
			layout:     "three-pane",
			regions:    []string{"types", "catalog", "detail"},
			wantAction: "Seed Defaults",
		},
	}

	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "pipeline_pages.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	for _, kind := range []string{"context.preset", "pipeline.phase", "pipeline", "pipeline.config", "pipeline.run", "pipeline.step"} {
		rec, err := cfg.Load(values.Ref{Kind: "noun", ID: kind})
		if err != nil {
			t.Fatalf("load noun %q: %v", kind, err)
		}
		raw := values.CopyJSONMap(rec.Raw())
		delete(raw, "parent")
		delete(raw, "refs")
		delete(raw, "paths")
		encoded, err := json.Marshal(raw)
		if err != nil {
			t.Fatalf("marshal noun %q: %v", kind, err)
		}
		schema, err := data.DecodeSchema(encoded)
		if err != nil {
			t.Fatalf("decode noun %q: %v", kind, err)
		}
		store.Registry().Register(data.NormalizeSchema(schema))
	}

	loader := ui.NewConfigured(cfg.Over(records.New(store).Reader()), cfg.Settings(), cfg.Pages())
	loader.RegisterCollectionProjection("pipeline.nav", func(_ values.Route, _ values.Record) (values.RecordSet, error) {
		target := values.Route{View: "pipeline_workspace", Params: values.Map{"screen": "runs", "title": "Runs"}}
		item := values.NewRecord(values.Ref{Kind: "pipeline.nav", ID: "runs"}, values.Schema{}, values.Map{
			"title":   "Runs (0)",
			"section": "Operations",
			"route":   target,
		}, nil, nil).WithDefaultRoute(target)
		return values.NewRecordSet([]values.Record{item}, nil), nil
	})
	loader.RegisterCollectionProjection("pipeline.screen", func(_ values.Route, _ values.Record) (values.RecordSet, error) {
		item := values.NewRecord(values.Ref{Kind: "pipeline.screen", ID: "start"}, values.Schema{}, values.Map{
			"screen":   "runs",
			"itemKind": "action",
			"section":  "Actions",
			"title":    "+ Launch New Run",
			"action":   values.Command{Verb: "pipeline.start"},
		}, nil, nil)
		return values.NewRecordSet([]values.Record{item}, nil), nil
	})
	for _, tc := range wantPages {
		t.Run(tc.id, func(t *testing.T) {
			pageCfg, ok, err := cfg.Pages().PageConfig(tc.id)
			if err != nil {
				t.Fatalf("PageConfig(%q): %v", tc.id, err)
			}
			if !ok {
				t.Fatalf("PageConfig(%q) not found", tc.id)
			}
			if pageCfg.ID != tc.id || pageCfg.Title != tc.title {
				t.Errorf("page identity = (%q, %q), want (%q, %q)", pageCfg.ID, pageCfg.Title, tc.id, tc.title)
			}
			if pageCfg.Layout != tc.layout {
				t.Errorf("page %q layout = %q, want %q", tc.id, pageCfg.Layout, tc.layout)
			}
			if !pageCfg.CanOpenStandalone() {
				t.Errorf("page %q cannot open standalone", tc.id)
			}

			gotRegions := make([]string, 0, len(pageCfg.Regions))
			regionSet := make(map[string]bool, len(pageCfg.Regions))
			for _, r := range pageCfg.Regions {
				gotRegions = append(gotRegions, r.ID)
				regionSet[r.ID] = true
				if r.BaseMode == "outline" {
					t.Errorf("page %q region %q must not use baseMode=outline (Tab trap)", tc.id, r.ID)
				}
			}
			if !slices.Equal(gotRegions, tc.regions) {
				t.Errorf("page %q regions = %v, want %v", tc.id, gotRegions, tc.regions)
			}
			for _, r := range pageCfg.Regions {
				if r.Follows != "" && !regionSet[r.Follows] {
					t.Errorf("page %q region %q follows unknown sibling %q", tc.id, r.ID, r.Follows)
				}
			}

			opened, err := loader.Open(values.Route{View: tc.id})
			if err != nil {
				t.Fatalf("ui.Open(%q): %v", tc.id, err)
			}
			if len(opened.Regions()) != len(tc.regions) {
				t.Errorf("opened %q has %d regions, want %d", tc.id, len(opened.Regions()), len(tc.regions))
			}
			synced, err := opened.SyncCollections()
			if err != nil {
				t.Fatalf("SyncCollections(%q): %v", tc.id, err)
			}
			screen := loader.Mount(synced).WithSize(values.Size{Width: 140, Height: 42})
			tree := loader.Project(screen)
			actionRegionID := synced.Regions()[0].ID()
			if len(synced.Regions()) > 1 {
				actionRegionID = synced.Regions()[1].ID()
			}
			actions := tree.ActionsAt(values.RegionViewID(0, actionRegionID))
			if len(actions) == 0 {
				actions = tree.ActionsAt(tree.Root().ID)
			}
			foundAction := false
			for _, action := range actions {
				if action.Label == tc.wantAction {
					foundAction = true
					break
				}
			}
			if !foundAction {
				t.Errorf("page %q catalog/view ActionsAt missing %q; got %+v", tc.id, tc.wantAction, actions)
			}
		})
	}
	t.Run("pipeline_run", func(t *testing.T) {
		create := func(kind, title string, fields values.Map) values.Ref {
			t.Helper()
			if fields == nil {
				fields = values.Map{}
			}
			fields["title"] = title
			rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, records.DefaultActor)
			if err != nil {
				t.Fatalf("create %s: %v", kind, err)
			}
			return values.Ref{Kind: kind, ID: rec.ID}
		}
		pane := create("pane", "Build Agent", values.Map{"runStatus": "running"})
		lane := create("lane", "Build Lane", nil)
		checklist := create("checklist", "Release QA", nil)
		run := create("pipeline.run", "Release Build", values.Map{"runStatus": "running", "qaChecklist": checklist.String()})
		document := create("document", "Release Notes", nil)
		if _, _, err := store.Relate(data.RelateInput{
			Kind: "document", From: core.Ref(run), To: core.Ref(document),
		}, records.DefaultActor); err != nil {
			t.Fatal(err)
		}
		other := create("pipeline.run", "Other Release", nil)
		create("pipeline.step", "Unrelated Step", values.Map{"run": other.String()})
		second := create("pipeline.step", "Review", values.Map{"run": run.String(), "stepSeq": 2})
		first := create("pipeline.step", "Build", values.Map{
			"run": run.String(), "stepSeq": 1, "stepStatus": "running", "pane": pane.String(), "lane": lane.String(),
		})

		route := values.Route{View: "pipeline_run", Ref: &run}
		page, err := loader.Open(route)
		if err != nil {
			t.Fatal(err)
		}
		if page.Title() != "Release Build" {
			t.Errorf("run page title = %q", page.Title())
		}
		steps, ok := page.RegionByID(route.Key() + "/steps")
		if !ok {
			t.Fatal("missing step timeline")
		}
		var order []values.Ref
		for _, row := range steps.Nav().Items().Items() {
			order = append(order, row.Ref())
		}
		if !slices.Equal(order, []values.Ref{first, second}) {
			t.Errorf("step timeline = %v, want %v", order, []values.Ref{first, second})
		}
		related, ok := page.RegionByID(route.Key() + "/related")
		if !ok {
			t.Fatal("missing run context")
		}
		want := map[string]values.Ref{"Panes": pane, "Lanes": lane, "Documents": document, "QA Checklist": checklist}
		for _, group := range related.Nav().Groups() {
			if ref, exists := want[group.Label]; exists {
				rows := group.Items.Items()
				if len(rows) != 1 || rows[0].Ref() != ref {
					t.Errorf("group %q = %v, want %v", group.Label, rows, ref)
				}
				delete(want, group.Label)
			}
		}
		if len(want) != 0 {
			t.Errorf("missing linked groups: %v", want)
		}
		tree := loader.Project(loader.Mount(page).WithSize(values.Size{Width: 60, Height: 24}))
		actions := tree.ActionsAt(values.RegionViewID(0, route.Key()+"/run"))
		wantVerbs := map[string]bool{
			"pipeline.step.dispatch": true, "pipeline.run.pause": true, "pipeline.run.cancel": true,
			"pipeline.check": true, "pipeline.qa.open": true, "pipeline.conflicts": true,
		}
		var hasProperties bool
		for _, action := range actions {
			if ref, _ := action.Command.Args.Ref("run"); ref == run {
				delete(wantVerbs, action.Command.Verb)
			}
			if ref, _ := action.Command.Args.Ref("ref"); ref == run && action.Command.Verb == "record.inspect" {
				hasProperties = true
			}
		}
		if len(wantVerbs) != 0 || !hasProperties {
			t.Errorf("run header missing scoped verbs %v or Show access (present: %t)", wantVerbs, hasProperties)
		}
	})
}

func TestPipelineVerbsCatalogLoadsWithRefKinds(t *testing.T) {
	t.Parallel()
	all, err := verbs.Load()
	if err != nil {
		t.Fatalf("verbs.Load: %v", err)
	}
	filesByID, err := verbs.FilesByID()
	if err != nil {
		t.Fatalf("verbs.FilesByID: %v", err)
	}

	byID := make(map[string]verbs.Verb, len(all))
	for _, v := range all {
		byID[v.ID] = v
	}

	wantVerbs := []string{
		"pipeline.start",
		"pipeline.check",
		"pipeline.submit_check",
		"pipeline.conflicts",
		"pipeline.qa.open",
		"pipeline.qa.complete",
		"pipeline.ideas.refine",
		"pipeline.presets.seed",
	}

	for _, id := range wantVerbs {
		v, ok := byID[id]
		if !ok {
			t.Errorf("missing verb %q from defaults/verbs", id)
			continue
		}
		if gotFile := filesByID[id]; gotFile != "pipelines.json" {
			t.Errorf("verb %q came from %q, want pipelines.json", id, gotFile)
		}
		if v.Description == "" {
			t.Errorf("verb %q has empty description", id)
		}
		for _, param := range v.Params {
			if param.Type == core.ParamRef && len(param.RefKinds) == 0 {
				t.Errorf("verb %q ref param %q is missing refKinds", id, param.Name)
			}
		}
	}
}
