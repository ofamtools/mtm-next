package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestOutlineRichHeaderUsesConfiguredSchemaAndSubjects(t *testing.T) {
	g := newFakeGraph()
	root := values.Ref{Kind: "example", ID: "root"}
	child := values.Ref{Kind: "example", ID: "child"}
	g.schemas["example"] = values.Schema{Kind: "example", Icon: "◇"}
	g.add("example", "root", values.Map{"title": "Ancestor", "directory": "/inherited", "profile": "writer"})
	g.add("example", "child", values.Map{"title": "Scoped", "parent": root, "status": "active", "priority": "high"})
	g.add("note", "reply", values.Map{"title": "Agent reply", "readStatus": "unread"})
	g.edges[child] = []values.Ref{{Kind: "lane", ID: "l1"}, {Kind: "note", ID: "reply"}}
	set, _ := g.Query(values.QuerySpec{Kind: "example"})
	cfg := values.OutlineConfig{Parent: "parent", RichHeader: &values.OutlineHeaderConfig{
		Badges: []string{"status", "priority"}, Up: values.OutlineHeaderAction{Label: "← Up (h)", Command: "outline.focus.up"},
		Related: []values.OutlineHeaderRelated{{Kind: "lane", Status: "laneStatus", Glyphs: map[string]string{"running": "●"}, Tones: map[string]string{"running": "success"}}},
		Actions: []values.OutlineHeaderAction{
			{Label: "Directory", Fields: []string{"directory"}, Empty: "unset", Command: "route.push", Args: values.Map{"view": "show", "ref": "$ref"}},
			{Label: "Profile", Fields: []string{"profile", "fallback"}, Command: "route.push", Args: values.Map{"view": "show", "ref": "$ref"}},
			{Label: "Thread", RelatedKind: "note", UnreadField: "readStatus", UnreadValue: "unread", Command: "route.push"},
		},
	}}
	nav := values.NewNav("Examples", set).WithOutline(cfg).FocusOutline(child)
	outline, _ := nav.Outline()
	subject, _ := outline.HeaderSubject(root)
	node := projectOutlineHeader("header", outline, subject)
	var text strings.Builder
	var actions []ochazukeui.ActionHint
	for _, row := range node.Children {
		text.WriteString(row.Props["text"].(string))
		actions = append(actions, row.Actions...)
	}
	for _, want := range []string{"# ◇ Scoped", "active", "high", "← Up (h)", "Ancestor", "● sub-ui lane", "Directory: /inherited", "Profile: writer", "Thread (1) · 1 unread"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("header missing %q: %s", want, text.String())
		}
	}
	if actions[1].Args["ref"] != child {
		t.Fatalf("action targets %v, want scoped child", actions[1].Args)
	}
	if node.Ref == nil || node.Ref.ID != child.ID {
		t.Fatalf("header subject = %v", node.Ref)
	}
	full, _ := values.NewNav("Examples", set).WithOutline(cfg).Outline()
	selectedRoot, _ := full.HeaderSubject(child)
	if selectedRoot.Ref() != root {
		t.Fatalf("unscoped summary subject = %v", selectedRoot.Ref())
	}
}

func TestOutlineRichHeaderExpandsSliceRefAndRendersEmptyCollectionActions(t *testing.T) {
	g := newFakeGraph()
	idea := values.Ref{Kind: "concept", ID: "idea-1"}
	g.schemas["concept"] = values.Schema{Kind: "concept", Icon: "✦"}
	g.add("concept", "idea-1", values.Map{"title": "Rough Idea", "conceptStatus": "idea"})

	cfg := values.OutlineConfig{RichHeader: &values.OutlineHeaderConfig{
		Actions: []values.OutlineHeaderAction{
			{Label: "Seed Defaults", Command: "pipeline.presets.seed"},
			{Label: "Start Pipeline", Command: "pipeline.start"},
			{Label: "Refine Ideas", Command: "pipeline.ideas.refine", Args: values.Map{"ideas": []any{"$ref"}}},
			{Label: "Refine Strings", Command: "pipeline.ideas.refine", Args: values.Map{"ideas": []string{"$ref"}}},
		},
	}}

	// Populated list: "$ref" expands inside []any and []string slices.
	set, _ := g.Query(values.QuerySpec{Kind: "concept"})
	nav := values.NewNav("Ideas", set).WithOutline(cfg)
	outline, _ := nav.Outline()
	subject, ok := outline.HeaderSubject(idea)
	if !ok {
		t.Fatal("expected populated header subject")
	}
	node := projectOutlineHeader("ideas/outline-header", outline, subject)
	var gotActions []ochazukeui.ActionHint
	for _, row := range node.Children {
		gotActions = append(gotActions, row.Actions...)
	}
	if len(gotActions) != 4 {
		t.Fatalf("got %d actions, want 4", len(gotActions))
	}
	for _, idx := range []int{2, 3} {
		slice, ok := gotActions[idx].Args["ideas"].([]any)
		if !ok || len(slice) != 1 || slice[0] != idea {
			t.Fatalf("action[%d] ideas arg = %#v, want []any{%v}", idx, gotActions[idx].Args["ideas"], idea)
		}
	}

	// Empty list: collection-level actions without $ref still render and are reachable via ActionsAt.
	emptySet := values.NewRecordSet(nil, g)
	emptyRegion := values.NewRegion(values.RegionSpec{
		ID:    "catalog",
		Title: "Runs & Queues",
		Kind:  values.RegionList,
		Nav:   values.NewNav("Runs & Queues", emptySet).WithOutline(cfg),
	})
	page := values.NewPage(values.PageSpec{
		ID:      "pipelines",
		Title:   "Pipelines",
		Regions: []values.Region{emptyRegion},
	})
	u := New(g, nil)
	tree := u.Project(u.Mount(page).WithSize(values.Size{Width: 140, Height: 42}))
	if _, found := findNode(tree.Root(), values.LayerNodePrefix(0)+"catalog/outline-header"); !found {
		t.Fatal("empty list with collection-level richHeader actions did not project outline-header")
	}
	actions := tree.ActionsAt(tree.FocusID())
	labels := make([]string, 0, len(actions))
	for _, a := range actions {
		labels = append(labels, a.Label)
	}
	if len(labels) != 2 || labels[0] != "Seed Defaults" || labels[1] != "Start Pipeline" {
		t.Fatalf("ActionsAt(%q) = %v, want [Seed Defaults Start Pipeline]", tree.FocusID(), labels)
	}

	// Empty list where every action requires $ref produces no empty header bar.
	refOnlyCfg := values.OutlineConfig{RichHeader: &values.OutlineHeaderConfig{
		Actions: []values.OutlineHeaderAction{
			{Label: "Refine Ideas", Command: "pipeline.ideas.refine", Args: values.Map{"ideas": []any{"$ref"}}},
		},
	}}
	refOnlyRegion := values.NewRegion(values.RegionSpec{
		ID:    "ideas",
		Title: "Ideas",
		Kind:  values.RegionList,
		Nav:   values.NewNav("Ideas", emptySet).WithOutline(refOnlyCfg),
	})
	refOnlyPage := values.NewPage(values.PageSpec{
		ID:      "ideas",
		Title:   "Ideas",
		Regions: []values.Region{refOnlyRegion},
	})
	refOnlyTree := u.Project(u.Mount(refOnlyPage).WithSize(values.Size{Width: 140, Height: 42}))
	if _, found := findNode(refOnlyTree.Root(), values.LayerNodePrefix(0)+"ideas/outline-header"); found {
		t.Fatal("empty list with only $ref actions should not render outline-header")
	}
}

func TestOutlineRichHeaderUnreadWhereMatchesReadAtAndAuthorKind(t *testing.T) {
	g := newFakeGraph()
	taskRef := values.Ref{Kind: "task", ID: "t1"}
	g.schemas["task"] = values.Schema{Kind: "task", Icon: "☐"}
	g.add("task", "t1", values.Map{"title": "Task"})
	g.add("note", "n-agent-unread", values.Map{"title": "Unread agent", "archiveStatus": "active", "authorKind": "agent"})
	g.add("note", "n-agent-read", values.Map{"title": "Read agent", "archiveStatus": "active", "authorKind": "agent", "readAt": "2026-12-15T10:00:00Z"})
	g.add("note", "n-owner", values.Map{"title": "Owner", "archiveStatus": "active", "authorKind": "owner"})
	g.edges[taskRef] = []values.Ref{
		{Kind: "note", ID: "n-agent-unread"},
		{Kind: "note", ID: "n-agent-read"},
		{Kind: "note", ID: "n-owner"},
	}

	set, _ := g.Query(values.QuerySpec{Kind: "task"})
	cfg := values.OutlineConfig{Parent: "parent", RichHeader: &values.OutlineHeaderConfig{
		Actions: []values.OutlineHeaderAction{{
			Label:       "Thread",
			RelatedKind: "note",
			UnreadWhere: []values.PropertyPredicate{
				{Field: "archiveStatus", Op: "eq", Value: "active"},
				{Field: "authorKind", Op: "eq", Value: "agent"},
				{Field: "readAt", Op: "empty"},
			},
			Command: "task.openThread",
		}},
	}}
	outline, _ := values.NewNav("Tasks", set).WithOutline(cfg).Outline()
	subject, _ := outline.HeaderSubject(taskRef)
	node := projectOutlineHeader("header", outline, subject)
	var text strings.Builder
	for _, row := range node.Children {
		text.WriteString(row.Props["text"].(string))
	}
	if !strings.Contains(text.String(), "Thread (3) · 1 unread") {
		t.Fatalf("header text = %q, want 'Thread (3) · 1 unread'", text.String())
	}
}

func TestOutlineRichHeaderRelatedDefaultsToSchemaStatusIcons(t *testing.T) {
	g := newFakeGraph()
	g.schemas["lane"] = values.Schema{Kind: "lane", Fields: []values.Field{{Name: "laneStatus", Kind: values.FieldChoice,
		Choices: []values.ChoiceOption{{Value: "running", Icon: "▶", Tone: "state.working"}}}}}
	g.schemas["pipeline.run"] = values.Schema{Kind: "pipeline.run", Fields: []values.Field{{Name: "runStatus", Kind: values.FieldChoice,
		Choices: []values.ChoiceOption{{Value: "paused", Icon: "⏸", Tone: "muted"}}}}}
	task := values.Ref{Kind: "example", ID: "task"}
	g.add("example", "task", values.Map{"title": "Task"})
	g.add("pipeline.run", "r1", values.Map{"title": "run one", "runStatus": "paused"})
	g.edges[task] = []values.Ref{{Kind: "lane", ID: "l1"}, {Kind: "pipeline.run", ID: "r1"}}
	set, _ := g.Query(values.QuerySpec{Kind: "example"})
	cfg := values.OutlineConfig{Parent: "parent", RichHeader: &values.OutlineHeaderConfig{Related: []values.OutlineHeaderRelated{
		{Kind: "lane", Status: "laneStatus"}, {Kind: "pipeline.run", Status: "runStatus"},
	}}}
	outline, _ := values.NewNav("Examples", set).WithOutline(cfg).Outline()
	subject, _ := outline.HeaderSubject(task)
	got := map[string]string{}
	for _, row := range projectOutlineHeader("header", outline, subject).Children {
		for _, run := range row.Props["runs"].([]ochazukeui.InlineRun) {
			if run.Kind == "link" {
				got[run.Label] = run.Tone
			}
		}
	}
	if got["▶ sub-ui lane"] != "state.working" || got["⏸ run one"] != "muted" {
		t.Fatalf("related runs = %v, want schema icons and tones", got)
	}
}
