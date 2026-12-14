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
