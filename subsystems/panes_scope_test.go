package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestRootTaskLiveOverviewAndScopedCollections(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	if _, ok := store.Registry().Get("artifact"); !ok {
		store.Registry().Register(data.NormalizeSchema(data.Schema{Kind: "artifact", Title: "Artifact"}))
	}
	if _, err := proto.Config().Create("noun", values.Map{
		"kind": "scope.output", "title": "Scope Output", "plural": "Scope Outputs",
		"fields": []any{map[string]any{"name": "title", "type": "string"}},
	}); err != nil {
		t.Fatal(err)
	}
	create := func(kind, title string, properties values.Map) values.Record {
		t.Helper()
		if properties == nil {
			properties = values.Map{}
		}
		properties["title"] = title
		return createPortalRecord(t, proto, kind, properties)
	}
	root := create("task", "Release", nil)
	child := create("task", "Ship fixes", values.Map{"parent": root.Ref()})
	lane := create("lane", "Ship lane", values.Map{"task": child.Ref()})
	pane := create("pane", "Ship pane", values.Map{"runStatus": "running"})
	if _, err := lane.Relate("claim", pane.Ref()); err != nil {
		t.Fatal(err)
	}
	sibling := create("pane", "Sibling pane", values.Map{"task": root.Ref(), "runStatus": "running"})
	subpane := create("pane", "Ship helper", values.Map{"parentPane": pane.Ref(), "runStatus": "running"})
	turn := create("turn", "Ship turn", values.Map{"pane": pane.Ref()})
	create("document", "Ship document", values.Map{"turn": turn.Ref()})
	create("ui.page", "Ship page", values.Map{"turn": turn.Ref()})
	create("artifact", "Ship artifact", values.Map{"turn": turn.Ref()})
	create("run", "Ship run", values.Map{"lane": lane.Ref()})
	create("context", "Ship link", values.Map{"pane": pane.Ref(), "contextKind": "url", "value": "https://example.test/ship"})
	create("context", "Sibling link", values.Map{"pane": sibling.Ref(), "contextKind": "url", "value": "https://example.test/sibling"})
	create("context", "Helper link", values.Map{"pane": subpane.Ref(), "contextKind": "url", "value": "https://example.test/helper"})
	create("context", "Unrelated link", values.Map{"contextKind": "url", "value": "https://example.test/unrelated"})
	extensionOutput := create("scope.output", "Extension output", nil)
	if _, err := extensionOutput.Relate("spawnedBy", turn.Ref()); err != nil {
		t.Fatal(err)
	}
	archived := create("document", "Archived ship document", values.Map{"turn": turn.Ref()})
	if _, err := archived.Archive(); err != nil {
		t.Fatal(err)
	}

	page, err := proto.UI().Open(root.Route("project-live"))
	if err != nil {
		t.Fatal(err)
	}
	if kinds := page.QueryKinds(); kinds != nil {
		t.Fatalf("overview with dynamic noun sections has fixed dependencies %v", kinds)
	}
	list := workspaceRegion(t, page, "sections")
	requireWorkspaceGroup(t, list, "Tasks", "Ship fixes")
	requireWorkspaceGroup(t, list, "Lanes", "Ship lane")
	requireWorkspaceGroup(t, list, "Turns", "Ship turn")
	requireWorkspaceGroup(t, list, "Pages", "Ship page")
	requireWorkspaceGroup(t, list, "Artifacts", "Ship artifact")
	requireWorkspaceGroup(t, list, "Runs", "Ship run")
	assertScopeTitles(t, workspaceGroupTitles(list, "Panes"), "Ship pane", "Sibling pane", "Ship helper")
	assertScopeTitles(t, workspaceGroupTitles(list, "Context"), "Ship link", "Sibling link", "Helper link")
	if titles := workspaceGroupTitles(list, "Documents"); !slices.Contains(titles, "Ship document") {
		t.Fatalf("Documents = %v, want Ship document", titles)
	}
	if !slices.ContainsFunc(list.Nav().VisibleItems().Items(), func(rec values.Record) bool { return rec.Ref() == extensionOutput.Ref() }) {
		t.Fatal("root overview is missing the related extension record")
	}

	for _, check := range []struct {
		kind     string
		scope    values.Ref
		children bool
		want     []string
	}{
		{kind: "context", scope: root.Ref(), want: []string{"Ship link", "Sibling link", "Helper link"}},
		{kind: "context", scope: pane.Ref(), want: []string{"Ship link", "Helper link"}},
		{kind: "document", scope: pane.Ref(), want: []string{"Ship document"}},
		{kind: "scope.output", scope: pane.Ref(), want: []string{"Extension output"}},
		{kind: "task", scope: root.Ref(), want: []string{"Release", "Ship fixes"}},
		{kind: "pane", scope: pane.Ref(), children: true, want: []string{"Ship helper"}},
	} {
		route := values.Route{View: "panes_collection", Params: values.Map{"kind": check.kind, "scopeRef": check.scope.String(), "children": check.children}}
		page, err := proto.UI().Open(route)
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"task", "lane", "pane", "turn", check.kind} {
			if kinds := page.QueryKinds(); !slices.Contains(kinds, kind) {
				t.Fatalf("%s depends on %v, missing %q", route.Key(), kinds, kind)
			}
		}
		var titles []string
		for _, rec := range workspaceRegion(t, page, "list").Nav().VisibleItems().Items() {
			titles = append(titles, rec.Title())
		}
		t.Run(route.Key(), func(t *testing.T) {
			assertScopeTitles(t, titles, check.want...)
		})
	}
}

func assertScopeTitles(t *testing.T, got []string, want ...string) {
	t.Helper()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("titles = %v, want %v", got, want)
	}
}
