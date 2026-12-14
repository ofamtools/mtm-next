package ui

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestDiagnosticsPreserveEditorFocusAndAuthoredParams(t *testing.T) {
	in := values.ViewInput{
		Params:      values.Map{"diagnostics": "authored value"},
		Diagnostics: []values.Diagnostic{{Summary: "✓ No conflicts", Tone: "success"}},
	}
	original := ochazukeui.ViewNode{ID: "editor", Kind: ochazukeui.KindForm, Ref: &core.Ref{Kind: "binding", ID: "sample"}, Focusable: true,
		Facts: map[string]any{"inlineInput": true, "mode": "insert"}, Props: map[string]any{"focusTarget": "editor/field", "active": 2}}
	wrapped := withDiagnostics(original, in)
	if wrapped.Ref != nil || wrapped.Focusable || wrapped.Props["active"] != nil || wrapped.Facts["mode"] != nil {
		t.Fatalf("layout wrapper duplicated editor ownership: %#v", wrapped)
	}
	if wrapped.Props["focusTarget"] != "editor/field" || wrapped.Facts["inlineInput"] != true {
		t.Fatalf("layout wrapper lost inline focus routing: %#v", wrapped)
	}
	child := wrapped.Children[len(wrapped.Children)-1]
	if child.ID != original.ID || child.Ref != original.Ref || !child.Focusable || child.Props["active"] != 2 {
		t.Fatalf("original editor changed: %#v", child)
	}
	if in.Params["diagnostics"] != "authored value" {
		t.Fatal("diagnostic projection replaced caller-authored params")
	}
}

func TestDiagnosticViewPlacementPreservesDocumentViewport(t *testing.T) {
	registry := NewViewRegistry(nil)
	registry.RegisterDiagnostic("test", func(values.Record) ([]Diagnostic, error) {
		return []Diagnostic{{Summary: "Ready", Tone: "success"}}, nil
	})
	rec := values.NewRecord(values.Ref{Kind: "sample", ID: "a"}, values.Schema{Kind: "sample"}, values.Map{}, nil, nil)
	for _, view := range []string{"edit", "show", "diff", "code"} {
		in := values.ViewInput{Record: &rec, Params: values.Map{
			"diagnostic": "test", "diagnosticViews": []string{"show", "edit"},
		}}
		registry.prepareDiagnostics(view, &in, nil)
		content := ochazukeui.ViewNode{ID: "content", Kind: ochazukeui.KindText, Props: map[string]any{"text": "Whole document"}}
		projected := withDiagnostics(content, in)
		if view == "diff" || view == "code" {
			if projected.ID != content.ID || len(projected.Children) != 0 {
				t.Fatalf("%s document lost viewport to property diagnostics: %#v", view, projected)
			}
		} else if len(projected.Children) != 2 {
			t.Fatalf("%s editor is missing compact diagnostics: %#v", view, projected)
		}
	}
}
