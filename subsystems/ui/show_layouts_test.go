package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestShowDocumentAndTileGeometry(t *testing.T) {
	_, views, _, _ := setup(t)
	rec := values.NewRecord(values.Ref{Kind: "note", ID: "record"}, values.Schema{
		Kind: "note", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			values.Field{Name: "body", Kind: values.FieldText}.WithPresentation(values.Map{"role": "body", "format": "markdown"}),
			{Name: "star", Kind: values.FieldBool},
			{Name: "source", Kind: values.FieldText},
			{Name: "scope", Kind: values.FieldText},
			{Name: "related", Kind: values.FieldRef},
		},
	}, values.Map{
		"title": "A test record", "body": "# Document\n\nFull text for the document-first panel.",
		"star": true, "source": "session", "scope": "project",
	}, nil, nil)
	build := func(style string, width int) ochazukeui.ViewNode {
		t.Helper()
		node, err := views.Build("show", values.ViewInput{
			Record: &rec,
			Params: values.Map{"id": "show", "style": style, "width": width},
		})
		if err != nil {
			t.Fatal(err)
		}
		return node
	}

	dossier := build("", 80)
	if dossier.Facts["layout"] != "dossier" || dossier.Children[0].Tone != "heading" {
		t.Fatalf("default dossier is missing its heading: %v", dossier.Facts)
	}
	if metadata, ok := findNode(dossier, "show/metadata/0"); !ok || metadata.Kind != ochazukeui.KindHStack {
		t.Fatalf("missing wrapped metadata chips: %v", metadata)
	}
	if body, ok := findNode(dossier, "show/body/prose-value"); !ok || body.Kind != ochazukeui.KindMarkdown {
		t.Fatalf("missing Markdown body: %v", body)
	}
	if unset, ok := findNode(dossier, "show/unset/chips/0"); !ok || len(unset.Children) != 1 || unset.Children[0].Facts["field"] != "related" {
		t.Fatalf("missing editable unset property tray: %v", unset)
	}
	for _, size := range []struct{ width, cols int }{{70, 2}, {110, 3}} {
		grid := build("grid", size.width)
		row, ok := findNode(grid, "show/tiles/0")
		if !ok || row.Kind != ochazukeui.KindHStack || len(row.Children) != size.cols {
			t.Fatalf("width %d obtained %d tile columns", size.width, len(row.Children))
		}
		for _, tile := range row.Children {
			if tile.Kind != ochazukeui.KindVStack || len(tile.Children) != 2 || tile.Children[0].Tone != "muted" {
				t.Fatalf("tile must stack a muted label over its value: %v", tile)
			}
		}
	}
	strip := build("strip", 70)
	if strip.Children[0].Kind != ochazukeui.KindTable || strip.Children[1].Children[1].Kind != ochazukeui.KindMarkdown {
		t.Fatalf("strip must place property columns above full Markdown: %v", strip.Children)
	}
	frame := renderPlain(t, dossier, dossier.Props["focusTarget"].(string), 80, 18)
	if !strings.Contains(frame, "A test record") || !strings.Contains(frame, "Full text for the document-first panel.") {
		t.Fatalf("dossier lost its title or prose in the render:\n%s", frame)
	}
}
