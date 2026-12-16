package subsystems

import (
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/checklists"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

var testANSIStripRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

var rawRefLeakPattern = regexp.MustCompile(
	`\b(pipeline\.run|pipeline\.step|pipeline\.phase|pipeline\.config|pipeline|context\.preset|agent\.profile|checklist_item|checklist|task|project|lane|pane|concept|question|queue|schedule|harness|model|setting):[A-Za-z0-9._-]+\b`,
)

func newPipelineWorkspaceTestProto(t *testing.T) *Prototype {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "pipeline_workspace.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return NewPrototype(store, nil)
}

func knownWorkspaceVerbs(p *Prototype) map[string]bool {
	out := map[string]bool{}
	for name := range p.globalSteps() {
		out[name] = true
	}
	for name := range serving.ChecklistSteps(p.Checklists()) {
		out[name] = true
	}
	for name := range serving.DeckSteps(p.Decks()) {
		out[name] = true
	}
	for _, verb := range p.Catalog().Reader().Open().AllVerbs() {
		out[verb.ID] = true
	}
	return out
}

func assertNoRawRefLeaks(t *testing.T, context string, rec values.Record) {
	t.Helper()
	for _, field := range []string{"title", "subtitle", "meta", "detail", "badge", "secondaryBadge", "stepper"} {
		val := rec.Field(field).DisplayText()
		if match := rawRefLeakPattern.FindString(val); match != "" {
			t.Errorf("%s (%s): raw ref leak %q in field %q (%q)", context, rec.Ref().ID, match, field, val)
		}
	}
}

func seedRichPipelineWorkspace(t *testing.T, p *Prototype) {
	t.Helper()
	steps := p.globalSteps()
	seedRS := steps["pipeline.presets.seed"](values.RunState{}, values.Args{})
	if seedRS.Err() != nil {
		t.Fatalf("pipeline.presets.seed failed: %v", seedRS.Err())
	}

	configs, err := p.reader.Query(values.QuerySpec{Kind: pipeline.KindConfig, SortBy: "title"})
	if err != nil || configs.Len() == 0 {
		t.Fatalf("expected seeded pipeline.config records, got len=%d err=%v", configs.Len(), err)
	}
	firstCfg, _ := configs.First()

	for _, spec := range []values.Args{
		{
			"title":        "Auth Middleware Rollout",
			"config":       firstCfg.Ref(),
			"branch":       "feat/auth-middleware",
			"baseBranch":   "main",
			"requireQA":    true,
			"touchedFiles": []string{"subsystems/auth.go", "subsystems/shared.go"},
		},
		{
			"title":        "Billing Webhook Cleanup",
			"config":       firstCfg.Ref(),
			"branch":       "feat/billing-hooks",
			"baseBranch":   "main",
			"requireQA":    false,
			"touchedFiles": []string{"subsystems/billing.go", "subsystems/shared.go"},
		},
	} {
		rs := steps["pipeline.start"](values.RunState{}, spec)
		if rs.Err() != nil {
			t.Fatalf("pipeline.start(%s) failed: %v", spec["title"], rs.Err())
		}
	}

	if _, err := p.Checklists().Create(checklists.ChecklistSpec{
		Title:       "Auth Middleware QA",
		Description: "Verify auth middleware flow",
		OwnerKind:   "human",
		Items: []checklists.ItemSpec{
			{Title: "Verify login redirects cleanly", Notes: "Test expired session", Checked: true},
			{Title: "Verify escape cancels modal", Notes: "Press Esc mid-edit", Checked: false},
		},
	}); err != nil {
		t.Fatalf("create checklist: %v", err)
	}

	if _, err := p.Records().Create("concept", values.Map{
		"title":         "Auto-group flaky CI logs",
		"conceptStatus": "idea",
		"conceptKind":   "workflow",
		"summary":       "Cluster repeated failure stacks before opening triage tasks",
	}); err != nil {
		t.Fatalf("create concept: %v", err)
	}
	if _, err := p.Records().Create("task", values.Map{
		"title":       "Wire live pipeline nav",
		"description": "Connect left rail screens to mockup renderers",
	}); err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := p.Records().Create("queue", values.Map{
		"title":          "Overnight Pipeline Queue",
		"description":    "Runs non-urgent refactors off-peak",
		"watchMode":      "schedule",
		"maxConcurrent":  2,
		"defaultHarness": "claude-fable",
	}); err != nil {
		t.Fatalf("create queue: %v", err)
	}
	if _, err := p.Records().Create("schedule", values.Map{
		"title":         "Morning Conflict Audit",
		"scheduleKind":  "check",
		"cron":          "0 9 * * 1-5",
		"notifyChannel": "mtm",
	}); err != nil {
		t.Fatalf("create schedule: %v", err)
	}
	if decision, err := p.Records().Create("decision", values.Map{
		"prompt":  "Should QA block merge on doc-only branches?",
		"details": "Two runs touched only markdown files",
		"status":  "open",
	}); err != nil {
		t.Fatalf("create decision: %v", err)
	} else if _, err := p.Records().RelateEdge(decision.Ref(), "pipeline.run", p.loadPipelineRuns()[0].Ref(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Records().Create("harness", values.Map{
		"label":      "Claude Code",
		"command":    []string{"claude", "--print"},
		"promptMode": "flag",
	}); err != nil {
		t.Fatalf("create harness: %v", err)
	}
}

func TestPipelineNavProjection(t *testing.T) {
	p := newPipelineWorkspaceTestProto(t)
	seedRichPipelineWorkspace(t, p)

	set, err := p.projectPipelineNav(values.Route{}, values.Record{})
	if err != nil {
		t.Fatalf("projectPipelineNav failed: %v", err)
	}

	wantScreens := []string{
		"runs", "qa", "ideas", "queues",
		"kits", "pipelines", "phases", "agents", "contexts",
		"providers", "playground", "settings",
	}
	items := set.Items()
	if len(items) != len(wantScreens) {
		t.Fatalf("nav len = %d, want %d", len(items), len(wantScreens))
	}

	firstRoute := items[0].DefaultRoute()
	if firstRoute.View != "pipeline_workspace" || values.Args(firstRoute.Params).String("screen", "") != "runs" {
		t.Fatalf("first nav item must route directly to pipeline_workspace runs, got %+v", firstRoute)
	}
	if _, hasAction := items[0].RouteAction(); hasAction {
		t.Fatalf("first nav item should use DefaultRoute without RouteAction so follower loads immediately")
	}

	sectionsSeen := map[string]int{}
	for i, rec := range items {
		wantScreen := wantScreens[i]
		gotScreen := rec.Field("screen").DisplayText()
		if gotScreen != wantScreen {
			t.Errorf("nav[%d] screen = %q, want %q", i, gotScreen, wantScreen)
		}
		route := rec.DefaultRoute()
		if route.View != "pipeline_workspace" {
			t.Errorf("nav[%d] (%s) route.View = %q, want pipeline_workspace", i, wantScreen, route.View)
		}
		if got := values.Args(route.Params).String("screen", ""); got != wantScreen {
			t.Errorf("nav[%d] (%s) route.Params[screen] = %q, want %q", i, wantScreen, got, wantScreen)
		}
		sec := rec.Field("section").DisplayText()
		if sec == "" {
			t.Errorf("nav[%d] (%s) missing section", i, wantScreen)
		}
		sectionsSeen[sec]++
		assertNoRawRefLeaks(t, "pipeline.nav/"+wantScreen, rec)
	}

	for _, wantSec := range []string{"Operations", "Design & Config", "Runtime & Tools"} {
		if sectionsSeen[wantSec] == 0 {
			t.Errorf("missing nav section %q (got %v)", wantSec, slices.Collect(maps.Keys(sectionsSeen)))
		}
	}
	if !strings.Contains(items[0].Title(), "(2)") {
		t.Errorf("expected Runs nav title to include live count (2), got %q", items[0].Title())
	}
}

func TestPipelineScreenProjectionsAll12Screens(t *testing.T) {
	p := newPipelineWorkspaceTestProto(t)
	seedRichPipelineWorkspace(t, p)
	validVerbs := knownWorkspaceVerbs(p)

	allScreens := []string{
		"runs", "qa", "ideas", "queues",
		"kits", "pipelines", "phases", "agents", "contexts",
		"providers", "playground", "settings",
	}

	for _, screen := range allScreens {
		t.Run(screen, func(t *testing.T) {
			route := values.Route{View: "pipeline_workspace", Params: values.Map{"screen": screen}}
			set, err := p.projectPipelineScreen(route, values.Record{})
			if err != nil {
				t.Fatalf("projectPipelineScreen(%s) error: %v", screen, err)
			}
			items := set.Items()
			if len(items) == 0 {
				t.Fatalf("screen %q emitted 0 items", screen)
			}

			kinds := map[string]int{}
			sections := map[string]int{}
			verbs := map[string]int{}
			hasStepper := false
			hasCheck := false

			for _, rec := range items {
				if got := rec.Field("screen").DisplayText(); got != screen {
					t.Errorf("item %s screen = %q, want %q", rec.Ref().ID, got, screen)
				}
				if rec.Field("screenTitle").DisplayText() == "" {
					t.Errorf("item %s missing screenTitle", rec.Ref().ID)
				}
				if rec.Title() == "" {
					t.Errorf("item %s missing title", rec.Ref().ID)
				}
				assertNoRawRefLeaks(t, "pipeline.screen/"+screen, rec)

				kinds[rec.Field("itemKind").DisplayText()]++
				sections[rec.Field("section").DisplayText()]++
				if strings.Contains(rec.Field("stepper").DisplayText(), "→") {
					hasStepper = true
				}
				if hc, ok := rec.Field("hasCheck").AsBool(); ok && hc {
					hasCheck = true
				}
				if cmd, ok := rec.RouteAction(); ok {
					verbs[cmd.Verb]++
					if !validVerbs[cmd.Verb] {
						t.Errorf("screen %q item %s references unknown verb %q", screen, rec.Ref().ID, cmd.Verb)
					}
				}
			}

			if kinds["action"] == 0 {
				t.Errorf("screen %q should expose at least one top action button", screen)
			}

			switch screen {
			case "runs":
				for _, wantKind := range []string{"kpi", "run", "conflict", "decision", "link"} {
					if kinds[wantKind] == 0 {
						t.Errorf("runs screen missing itemKind=%q (got %v)", wantKind, kinds)
					}
				}
				if !hasStepper {
					t.Errorf("runs screen expected formatted stepper with →")
				}
				for _, wantVerb := range []string{"pipeline.start", "pipeline.conflicts", "pipeline.presets.seed", "view.pick", "pipeline.qa.open", "pipeline.qa.complete", "pipeline.check", "record.prop.toggle"} {
					if verbs[wantVerb] == 0 {
						t.Errorf("runs screen missing expected verb %q", wantVerb)
					}
				}
			case "qa":
				if !hasCheck || verbs["checklist.toggleItem"] == 0 {
					t.Errorf("qa screen expected checkable checklist items with checklist.toggleItem (hasCheck=%v verbs=%v)", hasCheck, verbs)
				}
				if sections["Punch List Summary"] == 0 {
					t.Errorf("qa screen missing Punch List Summary section")
				}
			case "ideas":
				if !hasCheck || verbs["pipeline.ideas.refine"] == 0 {
					t.Errorf("ideas screen expected checkable concepts and pipeline.ideas.refine (hasCheck=%v verbs=%v)", hasCheck, verbs)
				}
				if sections["Active Tasks"] == 0 {
					t.Errorf("ideas screen missing Active Tasks section")
				}
			case "queues":
				if sections["Work Queues"] == 0 || sections["Schedules"] == 0 {
					t.Errorf("queues screen expected both Work Queues and Schedules sections, got %v", sections)
				}
			case "kits":
				if sections["Launch Kits"] == 0 {
					t.Errorf("kits screen missing Launch Kits rows")
				}
			case "pipelines":
				if !hasStepper {
					t.Errorf("pipelines screen expected stage flow stepper with →")
				}
			case "phases":
				if kinds["phase"] == 0 {
					t.Errorf("phases screen missing phase rows")
				}
			case "agents":
				if sections["Agent Profiles"] == 0 {
					t.Errorf("agents screen missing Agent Profiles rows")
				}
			case "contexts":
				if !hasCheck || sections["Context Presets"] == 0 {
					t.Errorf("contexts screen expected officialOnly check rows in Context Presets")
				}
			case "providers":
				if verbs["library.harnesses.open"] == 0 || verbs["library.models.open"] == 0 {
					t.Errorf("providers screen expected library.harnesses.open and library.models.open actions")
				}
				if sections["Harnesses"] == 0 || sections["Models"] == 0 {
					t.Errorf("providers screen expected Harnesses and Models sections, got %v", sections)
				}
			case "playground":
				if kinds["cascade"] != 4 {
					t.Errorf("playground screen expected 4 cascade rows, got %d", kinds["cascade"])
				}
				if kinds["lint"] == 0 || sections["Stage Transition Preview"] == 0 {
					t.Errorf("playground screen expected lint and Stage Transition Preview rows (kinds=%v sections=%v)", kinds, sections)
				}
			case "settings":
				if !hasCheck || sections["Pipeline Settings"] == 0 || sections["Resource Gates"] == 0 {
					t.Errorf("settings screen expected Pipeline Settings + Resource Gates with bool checks (hasCheck=%v sections=%v)", hasCheck, sections)
				}
				if verbs["record.prop.toggle"] == 0 {
					t.Errorf("settings screen expected record.prop.toggle on boolean settings")
				}
			}
		})
	}
}

func TestPipelineWorkspaceEmptyStoreSafe(t *testing.T) {
	p := newPipelineWorkspaceTestProto(t)

	nav, err := p.projectPipelineNav(values.Route{}, values.Record{})
	if err != nil {
		t.Fatalf("empty store projectPipelineNav error: %v", err)
	}
	if nav.Len() != 12 {
		t.Fatalf("empty store nav len = %d, want 12", nav.Len())
	}
	if first, ok := nav.First(); !ok || first.DefaultRoute().View != "pipeline_workspace" {
		t.Fatalf("empty store first nav item missing pipeline_workspace route: %+v", first.DefaultRoute())
	}

	screens := []string{"runs", "qa", "ideas", "queues", "kits", "pipelines", "phases", "agents", "contexts", "providers", "playground", "settings"}
	validVerbs := knownWorkspaceVerbs(p)
	for _, screen := range screens {
		set, err := p.projectPipelineScreen(values.Route{Params: values.Map{"screen": screen}}, values.Record{})
		if err != nil {
			t.Fatalf("empty store screen %q error: %v", screen, err)
		}
		if set.Len() == 0 {
			t.Errorf("empty store screen %q returned 0 rows", screen)
		}
		for _, rec := range set.Items() {
			assertNoRawRefLeaks(t, "empty/"+screen, rec)
			if cmd, ok := rec.RouteAction(); ok && !validVerbs[cmd.Verb] {
				t.Errorf("empty store screen %q item %s has unknown verb %q", screen, rec.Ref().ID, cmd.Verb)
			}
		}
	}

	// Ensure unknown screen falls back cleanly to runs.
	fallback, err := p.projectPipelineScreen(values.Route{Params: values.Map{"screen": "nonexistent"}}, values.Record{})
	if err != nil || fallback.Len() == 0 {
		t.Fatalf("fallback screen failed: len=%d err=%v", fallback.Len(), err)
	}
	if first, _ := fallback.First(); !slices.Contains([]string{"runs"}, first.Field("screen").DisplayText()) {
		t.Errorf("unknown screen fallback got %q, want runs", first.Field("screen").DisplayText())
	}
}

func TestPipelineLiveNavRenderedFrames(t *testing.T) {
	p := newPipelineWorkspaceTestProto(t)
	steps := p.globalSteps()
	rs := values.NewRunState(values.Screen{}, nil)
	if next := steps["pipeline.presets.seed"](rs, values.Args{}); next.Err() != nil {
		t.Fatalf("seed presets: %v", next.Err())
	}
	taskRec, _ := p.Records().Create("task", values.Map{"title": "Ship 2-pane Pipeline Live-Nav", "workStatus": "todo"})
	_ = steps["pipeline.start"](rs, values.Args{
		"title":     "Live-Nav Mockup Run",
		"config":    values.Ref{Kind: "pipeline.config", ID: "ofam-mtm-next"},
		"tasks":     []any{taskRec.Ref()},
		"requireQA": true,
	})

	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 140, Height: 34}}
	cases := []struct {
		viewKey string
		marker  string
	}{
		{"mockup_neon_a", "PLAYBOOKS"},
		{"mockup_neon_b", "RUNBOOKS STUDIO"},
		{"mockup_opus", "BLUEPRINTS"},
		{"mockup_fable", "PROFILES"},
	}
	for _, tc := range cases {
		settingRec, err := p.config.Load(values.Ref{Kind: "setting", ID: "pipelines.mockupView"})
		if err != nil {
			t.Fatalf("load pipelines.mockupView: %v", err)
		}
		if next := saveSwitchSetting(rs, settingRec, tc.viewKey); next.Err() != nil {
			t.Fatalf("saveSwitchSetting %s: %v", tc.viewKey, next.Err())
		}
		openedView, err := p.ui.Open(values.Route{View: "pipelines"})
		if err != nil {
			t.Fatalf("open %s: %v", tc.viewKey, err)
		}
		if len(openedView.Regions()) != 2 {
			t.Fatalf("%s regions = %d, want 2 (nav + focus)", tc.viewKey, len(openedView.Regions()))
		}
		_, frame, _, err := p.Step(p.ui.Mount(openedView), values.LayoutEvent{}, target)
		if err != nil {
			t.Fatalf("step %s: %v", tc.viewKey, err)
		}
		rendered := testANSIStripRe.ReplaceAllString(frame.String(), "")
		if !strings.Contains(rendered, "Runs (") {
			t.Errorf("%s frame missing left Live-Nav 'Runs (' item\n%s", tc.viewKey, rendered)
		}
		if !strings.Contains(rendered, tc.marker) {
			t.Errorf("%s frame missing expected mockup marker %q\n%s", tc.viewKey, tc.marker, rendered)
		}
		if m := rawRefLeakPattern.FindString(rendered); m != "" {
			t.Errorf("%s rendered frame leaked raw kind:id %q", tc.viewKey, m)
		}
		lines := strings.Split(rendered, "\n")
		if len(lines) > 18 {
			lines = lines[:18]
		}
		t.Logf("=== %s ===\n%s", tc.viewKey, strings.Join(lines, "\n"))
	}
}

func TestPipelineStartFromTaskOutlineInheritsTaskProjectAndRepo(t *testing.T) {
	p := newPipelineWorkspaceTestProto(t)
	steps := p.globalSteps()
	rs := values.NewRunState(values.Screen{}, nil)
	if next := steps["pipeline.presets.seed"](rs, values.Args{}); next.Err() != nil {
		t.Fatalf("seed presets: %v", next.Err())
	}

	proj, err := p.Records().Create("project", values.Map{"title": "Matomeru", "defaultDir": "/tmp/mtm-demo"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	taskRec, err := p.Records().Create("task", values.Map{
		"title":      "Wire Start Pipeline from outline",
		"project":    proj.Ref(),
		"workStatus": "todo",
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	out := steps["pipeline.start"](rs, values.Args{
		"config": values.Ref{Kind: "pipeline.config", ID: "ofam-mtm-next"},
		"tasks":  []any{taskRec.Ref()},
	})
	if out.Err() != nil {
		t.Fatalf("pipeline.start from task: %v", out.Err())
	}
	runs, err := p.reader.Query(values.QuerySpec{Kind: pipeline.KindRun})
	if err != nil || runs.Len() != 1 {
		t.Fatalf("expected 1 run, got len=%d err=%v", runs.Len(), err)
	}
	run, _ := runs.First()
	if got := run.Title(); !strings.Contains(got, "Wire Start Pipeline from outline") {
		t.Errorf("run title = %q, want task title", got)
	}
	if gotProj, ok := run.Field("project").AsRef(); !ok || gotProj != proj.Ref() {
		t.Errorf("run project = %v (%v), want %v", gotProj, ok, proj.Ref())
	}
	if gotRepo := run.Field("repoPath").DisplayText(); gotRepo != "/tmp/mtm-demo" {
		t.Errorf("run repoPath = %q, want /tmp/mtm-demo", gotRepo)
	}

	// Verify Work and Outline pages expose the Start Pipeline button in richHeader actions.
	for _, pageID := range []string{"work", "outline"} {
		opened, err := p.ui.Open(values.Route{View: pageID})
		if err != nil {
			t.Fatalf("open %s: %v", pageID, err)
		}
		synced, err := opened.SyncCollections()
		if err != nil {
			t.Fatalf("sync %s: %v", pageID, err)
		}
		tree := p.ui.Project(p.ui.Mount(synced).WithSize(values.Size{Width: 140, Height: 36}))
		found := false
		for _, a := range tree.ActionsAt(tree.Root().ID) {
			if a.Label == "Start Pipeline" && a.Command.Verb == "pipeline.start" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("page %q missing Start Pipeline header action", pageID)
		}
	}
}

func TestRefinerResolvesAgentProfileRefToHarness(t *testing.T) {
	p := newPipelineWorkspaceTestProto(t)
	steps := p.globalSteps()
	rs := values.NewRunState(values.Screen{}, nil)
	if next := steps["pipeline.presets.seed"](rs, values.Args{}); next.Err() != nil {
		t.Fatalf("seed presets: %v", next.Err())
	}

	harness, profRef, title := p.resolveAgentHarness("agent.profile:idea-refiner")
	if harness != "claude-fable" {
		t.Fatalf("resolveAgentHarness(agent.profile:idea-refiner) harness = %q, want claude-fable", harness)
	}
	if profRef != (values.Ref{Kind: "agent.profile", ID: "idea-refiner"}) {
		t.Fatalf("resolveAgentHarness profileRef = %v, want agent.profile:idea-refiner", profRef)
	}
	if title != "Idea Refiner" {
		t.Fatalf("resolveAgentHarness title = %q, want Idea Refiner", title)
	}

	if h, _, _ := p.resolveAgentHarness("harness:codex-sol"); h != "codex-sol" {
		t.Fatalf("resolveAgentHarness(harness:codex-sol) = %q, want codex-sol", h)
	}
	if h, _, _ := p.resolveAgentHarness("claude-opus"); h != "claude-opus" {
		t.Fatalf("resolveAgentHarness(claude-opus) = %q, want claude-opus", h)
	}
}

func TestPipelineWorkspaceScopedRunsAndActors(t *testing.T) {
	p := newPipelineWorkspaceTestProto(t)
	create := func(kind string, fields values.Map) values.Record {
		t.Helper()
		rec, err := p.Records().Create(kind, fields)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	task := create("task", values.Map{"title": "Target task"})
	project := create("project", values.Map{"title": "Target project"})
	agent := create("agent.profile", values.Map{"name": "Workspace Engineer"})
	lane := create("lane", values.Map{"title": "Implementation lane"})
	pane := create("pane", values.Map{"title": "Worker", "runStatus": "running"})
	run, err := p.pipeline.StartRun(pipeline.RunSpec{Title: "Scoped run", TaskRefs: []values.Ref{task.Ref()}, ProjectRef: project.Ref(), Stages: []pipeline.StageSpec{{Slug: "build", Title: "Build", Executor: pipeline.ExecutorAgent, DefaultAgent: agent.Ref().String()}}})
	if err != nil {
		t.Fatal(err)
	}
	step, _ := run.CurrentStep()
	if _, err := p.pipeline.AttachStep(step.Ref(), values.Map{"pane": pane.Ref(), "lane": lane.Ref()}); err != nil {
		t.Fatal(err)
	}
	doc := create("document", values.Map{"title": "Run design"})
	if _, err := p.Records().RelateEdge(run.Ref(), "document", doc.Ref(), ""); err != nil {
		t.Fatal(err)
	}
	for _, params := range []values.Map{{"task": task.Ref()}, {"project": project.Ref()}, {"task": task.Ref(), "project": project.Ref()}, {"task": task.Ref().String()}, {"project": project.Ref().String()}, {"task": task.Ref().ID}, {"project": project.Ref().ID}} {
		rows, err := p.projectPipelineScreen(values.Route{Params: params}, values.Record{})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range rows.Items() {
			if row.Field("itemKind").DisplayText() != "run" {
				continue
			}
			found = true
			for _, want := range []string{"Workspace Engineer", "Pane: Running", "Implementation lane", "1 documents"} {
				if !strings.Contains(row.Field("meta").DisplayText(), want) {
					t.Errorf("meta %q missing %q", row.Field("meta").DisplayText(), want)
				}
			}
			command, ok := row.Raw()["action"].(values.Command)
			if !ok || command.Args.String("view", "") != "pipeline_run" {
				t.Errorf("wrong detail action: %#v", row.Raw()["action"])
			}
			assertNoRawRefLeaks(t, "run actors", row)
		}
		if !found {
			t.Fatal("missing scoped run")
		}
	}
	for _, key := range []string{"task", "project"} {
		for _, value := range []any{values.Ref{Kind: key, ID: "unrelated"}, key + ":unrelated", "unrelated"} {
			if got := p.workspaceRuns(values.Route{Params: values.Map{key: value}}); len(got) != 0 {
				t.Errorf("%s filter %v included unrelated run", key, value)
			}
		}
	}
	for _, target := range []values.Ref{run.Ref(), lane.Ref(), pane.Ref()} {
		q := create("decision", values.Map{"prompt": "Related decision", "status": "open"})
		if _, err := p.Records().RelateEdge(q.Ref(), target.Kind, target, ""); err != nil {
			t.Fatal(err)
		}
	}
	create("decision", values.Map{"prompt": "Unrelated decision", "status": "open"})
	// The owner's own questions never wait on the owner.
	owned := create("question", values.Map{"prompt": "Owner question", "status": "open"})
	if _, err := p.Records().RelateEdge(owned.Ref(), run.Ref().Kind, run.Ref(), ""); err != nil {
		t.Fatal(err)
	}
	if got := p.workspaceDecisions(p.loadPipelineRuns()); len(got) != 3 {
		t.Fatalf("got %d scoped decisions, want 3", len(got))
	}
}
