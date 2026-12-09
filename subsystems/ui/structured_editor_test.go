package ui

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestObjectAndListEditorAdaptersRegisteredAndRenderBadges(t *testing.T) {
	views := NewViewRegistry(nil)
	for _, key := range []string{"object_editor", "list_editor"} {
		if _, ok := views.Lookup(key); !ok {
			t.Fatalf("ViewRegistry missing adapter %q", key)
		}
	}

	objState := values.NewObjectEditorState("theme.scopePalettes", "Scope palettes", values.Map{
		"enabled": true,
		"nested":  values.Map{"a": "b"},
		"items":   []any{"x", "y"},
		"task":    "nord",
	})
	objRec := objState.ToRecord(values.Ref{Kind: "structured.editor", ID: "setting:theme.scopePalettes/value"})
	objNode, err := views.Build("object_editor", values.ViewInput{
		Record: &objRec,
		Params: values.Map{"active": 1, "focused": true},
	})
	if err != nil {
		t.Fatalf("build object_editor: %v", err)
	}
	if objNode.Kind != ochazukeui.KindVStack {
		t.Fatalf("object_editor kind = %q, want vstack", objNode.Kind)
	}
	if objNode.Facts["editorKind"] != "object" || objNode.Facts["entries"] != 4 {
		t.Fatalf("object_editor facts = %+v", objNode.Facts)
	}
	table := findNodeKind(objNode, ochazukeui.KindTable)
	if table == nil {
		t.Fatal("object_editor missing entries table")
	}
	cols, _ := table.Props["columns"].([]string)
	if !slices.Equal(cols, []string{"Key", "Type", "Value"}) {
		t.Fatalf("object_editor columns = %v, want [Key Type Value]", cols)
	}
	rows, _ := table.Props["rows"].([]ochazukeui.TableRowSpec)
	if len(rows) != 4 {
		t.Fatalf("object_editor rows = %d, want 4", len(rows))
	}
	// Row 0 is "enabled" (bool badge), Row 1 is "items" (list badge), Row 2 is "nested" (object badge), Row 3 is "task".
	if runs, ok := rows[0].Cells[2].([]ochazukeui.InlineRun); !ok || len(runs) == 0 || !strings.Contains(runs[0].Label, "true") {
		t.Fatalf("bool row cell = %#v, want bool pill badge", rows[0].Cells[2])
	}
	if runs, ok := rows[1].Cells[2].([]ochazukeui.InlineRun); !ok || len(runs) == 0 || !strings.Contains(runs[0].Label, "[2 items]") {
		t.Fatalf("list row cell = %#v, want list count badge", rows[1].Cells[2])
	}
	if runs, ok := rows[2].Cells[2].([]ochazukeui.InlineRun); !ok || len(runs) == 0 || !strings.Contains(runs[0].Label, "{1 key}") {
		t.Fatalf("nested object cell = %#v, want object summary badge", rows[2].Cells[2])
	}
	if rows[3].Cells[2] != "nord" {
		t.Fatalf("string row cell = %#v, want nord", rows[3].Cells[2])
	}

	// List editor renders ordered items and empty state cleanly.
	listState := values.NewListEditorState("scopes", "Scopes", []any{"global", true})
	listRec := listState.ToRecord(values.Ref{Kind: "structured.editor", ID: "setting:foo/scopes"})
	listNode, err := views.Build("list_editor", values.ViewInput{
		Record: &listRec,
		Params: values.Map{"active": 0, "focused": true},
	})
	if err != nil {
		t.Fatalf("build list_editor: %v", err)
	}
	listTable := findNodeKind(listNode, ochazukeui.KindTable)
	if listTable == nil {
		t.Fatal("list_editor missing entries table")
	}
	listCols, _ := listTable.Props["columns"].([]string)
	if !slices.Equal(listCols, []string{"#", "Type", "Value"}) {
		t.Fatalf("list_editor columns = %v, want [# Type Value]", listCols)
	}

	// Empty object shows helpful guidance without panicking.
	emptyRec := values.NewObjectEditorState("meta", "Meta", nil).ToRecord(values.Ref{Kind: "structured.editor", ID: "empty"})
	emptyNode, err := views.Build("object_editor", values.ViewInput{Record: &emptyRec})
	if err != nil {
		t.Fatalf("build empty object_editor: %v", err)
	}
	if emptyNode.Facts["empty"] != true {
		t.Fatalf("empty object_editor facts = %+v", emptyNode.Facts)
	}
}

func TestEmbeddedStructuredPagesOpenAndProject(t *testing.T) {
	g, _, loader, proj := setup(t)
	_ = g
	objRec := values.NewObjectEditorState("metadata", "Metadata", values.Map{"owner": "team"}).
		ToRecord(values.Ref{Kind: "structured.editor", ID: "task:t1/metadata"})
	page, err := loader.Open(values.Route{
		View:   "object_editor",
		Params: values.Map{"title": "Metadata", "items": []values.Record{objRec}},
	})
	if err != nil {
		t.Fatalf("open object_editor page: %v", err)
	}
	tree := proj.Project(loader.Mount(page))
	if len(tree.Warnings()) > 0 {
		t.Fatalf("object_editor warnings: %v", tree.Warnings())
	}

	paramRec := values.SynthesizeParamRecord("demo.cmd", []values.ParamSpec{
		{Name: "title", Type: "string", Required: true},
		{Name: "flag", Type: "bool"},
	}, nil)
	argsPage, err := loader.Open(values.Route{
		View:   "arguments",
		Params: values.Map{"title": "Arguments · demo.cmd", "items": []values.Record{paramRec}},
	})
	if err != nil {
		t.Fatalf("open arguments page: %v", err)
	}
	argsTree := proj.Project(loader.Mount(argsPage))
	if len(argsTree.Warnings()) > 0 {
		t.Fatalf("arguments warnings: %v", argsTree.Warnings())
	}
	if findNodeKind(argsTree.Root(), ochazukeui.KindForm) == nil {
		t.Fatal("arguments page did not project a KindForm node")
	}
}

func findNodeKind(node ochazukeui.ViewNode, kind string) *ochazukeui.ViewNode {
	if node.Kind == kind {
		return &node
	}
	for i := range node.Children {
		if found := findNodeKind(node.Children[i], kind); found != nil {
			return found
		}
	}
	return nil
}
