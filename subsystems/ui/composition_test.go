package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestCompositionScopeShellAndSelection(t *testing.T) {
	g := newFakeGraph()
	u := New(g, nil)
	route := values.Route{View: "task-summary"}
	source := values.Map{"from": "record", "withoutRef": values.Map{"from": "query", "kind": "task"}}
	g.add("template", "record.table", values.Map{"root": values.Map{"leaf": values.Map{"viewKey": "table"}}})
	g.add("view.scope", "tasks", values.Map{"source": source})
	g.add("view", "record.summary", values.Map{"templateRef": "label", "variants": []any{
		values.Map{"forKind": "lane", "templateRef": "lane"},
		values.Map{"forKind": "task", "when": `status == "open"`, "templateRef": "open"},
	}})
	for id, label := range map[string]string{"label": "{{title}}", "lane": "Lane {{title}}", "open": "Open {{title}}"} {
		g.add("template", id, values.Map{"root": values.Map{"leaf": label}})
	}
	page, err := u.Open(route)
	if err != nil {
		t.Fatal(err)
	}
	if got := page.Regions()[0].Nav().VisibleItems().Len(); got != 2 {
		t.Fatalf("withoutRef returned %d tasks", got)
	}
	tree := u.Project(u.Mount(page))
	table := false
	for _, node := range tree.Nodes() {
		if node.Kind == "table" && node.ID == values.RegionViewID(0, page.Regions()[0].ID()) {
			table = true
		}
	}
	if !table {
		t.Fatalf("missing native table: %v", tree.Warnings())
	}
	if !strings.Contains(jsonOf(t, tree.Root()), "Open Write ui") {
		t.Fatalf("follower did not project variant: %v", tree.Warnings())
	}
	for _, test := range []struct{ kind, id, want string }{{"task", "t2", "Test ui"}, {"lane", "l1", "Lane sub-ui"}} {
		route.Ref = &values.Ref{Kind: test.kind, ID: test.id}
		page, err = u.Open(route)
		if err != nil {
			t.Fatal(err)
		}
		if page.Record().Ref() != *route.Ref {
			t.Fatalf("source record missing for %v", route.Ref)
		}
		if !strings.Contains(jsonOf(t, u.Project(u.Mount(page)).Root()), test.want) {
			t.Fatalf("missing variant %q", test.want)
		}
	}
}

func TestCompositionRepeatUsesStableOccurrences(t *testing.T) {
	g := newFakeGraph()
	g.add("template", "list", values.Map{"root": values.Map{"repeat": "items", "body": values.Map{"split": []any{
		values.Map{"templateRef": "template:label"}, values.Map{"when": "starStatus", "body": values.Map{"leaf": "★"}},
	}}}})
	g.add("template", "label", values.Map{"root": values.Map{"stack": []any{values.Map{"leaf": "{{id}} {{title}}"}}}})
	rc := values.RegionConfig{TemplateRef: "list"}
	if err := (&PageAssembler{reader: g}).composeRegion(&rc); err != nil {
		t.Fatal(err)
	}
	refs := func(records ...values.Record) []string {
		set := values.NewRecordSet(records, nil)
		node, err := buildComposition(values.ViewInput{Set: &set, Params: rc.ViewParams})
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, child := range node.Children {
			ids = append(ids, child.ID)
			if got := len(child.Children); (got == 2) != strings.Contains(jsonOf(t, child), "t1 Write ui") {
				t.Fatalf("wrong condition: %v", child)
			}
		}
		return ids
	}
	a, b := load(t, g, "task", "t1"), load(t, g, "task", "t2")
	before, after := refs(a, b, a), refs(b, a, a)
	if len(before) != 3 || len(after) != 3 || before[0] == before[2] || before[0] != after[1] || before[1] != after[0] || before[2] != after[2] {
		t.Fatalf("unstable IDs: %v to %v", before, after)
	}
}

func TestCompositionRejectsBrokenReferences(t *testing.T) {
	g := newFakeGraph()
	g.add("template", "self", values.Map{"root": values.Map{"leaf": values.Map{"viewKey": "composition"}}})
	if _, err := New(g, nil).loader.OpenConfig(values.PageConfig{Regions: []values.RegionConfig{{TemplateRef: "self"}}}, values.Route{View: "example"}); err == nil || !strings.Contains(err.Error(), "recursive") {
		t.Fatalf("recursive widget: %v", err)
	}
	g.add("template", "a", values.Map{"root": values.Map{"repeat": "items", "body": values.Map{"templateRef": "b"}}})
	for _, test := range []struct{ to, want string }{{"missing", "template:missing"}, {"a", "cyclic"}} {
		g.add("template", "b", values.Map{"root": values.Map{"templateRef": test.to}})
		_, err := New(g, nil).loader.OpenConfig(values.PageConfig{Regions: []values.RegionConfig{{TemplateRef: "a"}}}, values.Route{View: "example"})
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("got %v, want %q", err, test.want)
		}
	}
}
