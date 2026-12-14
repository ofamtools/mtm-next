package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
	"testing"
)

func TestQuickAddTypePill(t *testing.T) {
	for _, tt := range []struct {
		text        string
		auto        bool
		label, tone string
	}{
		{"https://example.com", true, "[link] (auto)", "info"},
		{"https://example.com", false, "[link]", "muted"},
		{"/link https://example.com", true, "[link]", "accent"},
	} {
		in := values.ViewInput{Params: values.Map{"value": tt.text, "defaultKind": "link", "autoDetect": tt.auto}, Route: &values.Route{Params: values.Map{"knownKinds": []string{"link", "note"}, "scope": "task:one"}}}
		node, err := buildQuickAdd(in)
		if err != nil {
			t.Fatal(err)
		}
		pill := node.Children[0].Children[0]
		if pill.Props["text"] != tt.label || pill.Tone != tt.tone {
			t.Fatalf("%q: %+v", tt.text, pill)
		}
		if scope := node.Children[0].Children[1].Props["text"]; scope != "task:one" {
			t.Fatal(scope)
		}
	}
}

func TestQuickAddLinkPageActions(t *testing.T) {
	g := newFakeGraph()
	g.schemas["link"] = values.Schema{Kind: "link", Title: "Link", Plural: "Links", Fields: []values.Field{{Name: "title"}, {Name: "url"}}}
	g.add("link", "one", values.Map{"title": "Example", "url": "https://example.com"})
	u := New(g, nil)
	page, err := u.Open(values.Route{View: "links"})
	if err != nil {
		t.Fatal(err)
	}
	tree := u.Project(u.Mount(page))
	found := map[string]bool{}
	var visit func(ui.ViewNode)
	visit = func(node ui.ViewNode) {
		for _, a := range node.Actions {
			if a.Command == "link.open" || a.Command == "link.yank" {
				ref, ok := values.Args(a.Args).Ref("ref")
				if !ok || ref.ID != "one" {
					t.Fatalf("action ref: %+v", a)
				}
				found[a.Command] = true
			}
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	visit(tree.Root())
	if !found["link.open"] || !found["link.yank"] {
		t.Fatalf("missing actions: %v", found)
	}
}
