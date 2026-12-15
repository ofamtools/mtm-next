package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestExtractContextViewPurePreview(t *testing.T) {
	rows := []values.Record{
		values.NewRecord(values.Ref{Kind: "candidate", ID: "p"}, values.Schema{}, values.Map{"title": "Props · body", "key": "prop:body", "value": "text", "depth": 0}, nil, nil),
		values.NewRecord(values.Ref{Kind: "candidate", ID: "r"}, values.Schema{}, values.Map{"title": "Relations · message", "key": "rel", "value": values.Map{"body": "child"}, "depth": 0}, nil, nil),
		values.NewRecord(values.Ref{Kind: "candidate", ID: "c"}, values.Schema{}, values.Map{"title": "Props · child", "key": "rel/prop:body", "value": "nested", "depth": 1}, nil, nil),
	}
	set := values.NewRecordSet(rows, nil)
	node, err := buildExtractContext(values.ViewInput{Set: &set, Params: values.Map{"extractRequest": values.Map{"target": "note:one", "depth": 2, "tagContext": true}, "extractPreview": values.Map{"hydrated": true, "notes": []string{"A note"}}, "extractSelected": values.Map{"prop:body": true}}})
	if err != nil {
		t.Fatal(err)
	}
	tree, ok := node.Children[len(node.Children)-1].Props["nodes"].([]ochazukeui.TreeNode)
	if !ok || len(tree) != 2 || len(tree[1].Children) != 1 {
		t.Fatalf("candidate tree %+v", node)
	}
	if !strings.HasPrefix(tree[0].Label, "●") || !strings.HasPrefix(tree[1].Label, "○") {
		t.Fatal("selection not projected")
	}
	if len(node.Actions) != 7 || len(node.Children) != 6 {
		t.Fatal("actions, state, or notes missing")
	}
	if !strings.Contains(node.Children[0].Props["text"].(string), "Hydrated") {
		t.Fatal("missing hydration badge")
	}
}
