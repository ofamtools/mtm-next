package ui

import (
	"fmt"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// Diagnostic is a pure presentation value returned by a registered analyzer.
type Diagnostic = values.Diagnostic

// DiagnosticProvider analyzes an ordinary record using its graph reader.
type DiagnosticProvider func(values.Record) ([]Diagnostic, error)

// RegisterDiagnostic adds an analyzer used by the diagnostic view parameter.
func (u *UI) RegisterDiagnostic(name string, provider DiagnosticProvider) {
	u.projector.views.RegisterDiagnostic(name, provider)
}

// RegisterDiagnostic exposes an analyzer to any configured view or composition.
func (r *ViewRegistry) RegisterDiagnostic(name string, provider DiagnosticProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.diagnostics == nil {
		r.diagnostics = map[string]DiagnosticProvider{}
	}
	r.diagnostics[name] = provider
	r.revision++
}

func (r *ViewRegistry) prepareDiagnostics(view string, in *values.ViewInput, prep *viewPreparation) {
	args := values.Args(in.Params)
	if views := args.Strings("diagnosticViews"); len(views) > 0 && !slices.Contains(views, view) {
		return
	}
	name := args.String("diagnostic", "")
	if name == "" || !args.Bool("diagnosticsEnabled", true) {
		return
	}
	rec, err := inputRecord(*in)
	if err != nil || rec.Kind() != args.String("diagnosticKind", rec.Kind()) {
		return
	}
	if prep != nil {
		if draft, draftErr := prep.region.DraftRecord(); !draft.Ref().IsZero() && draft.Ref() == rec.Ref() {
			rec, err = draft, draftErr
		}
	}
	if err != nil {
		in.Diagnostics = []Diagnostic{{Summary: "Draft value is incomplete", Detail: err.Error(), Tone: "warning"}}
		return
	}
	r.mu.RLock()
	provider := r.diagnostics[name]
	r.mu.RUnlock()
	if provider == nil {
		return
	}
	diagnostics, err := provider(rec)
	if err != nil {
		diagnostics = []Diagnostic{{Summary: "Analysis unavailable", Detail: err.Error(), Tone: "warning"}}
	}
	in.Diagnostics = diagnostics
}

func withDiagnostics(node ochazukeui.ViewNode, in values.ViewInput) ochazukeui.ViewNode {
	diagnostics := in.Diagnostics
	if len(diagnostics) == 0 {
		return node
	}
	rows := make([]ochazukeui.ViewNode, 0, len(diagnostics)*2+1)
	for i, item := range diagnostics {
		id := fmt.Sprintf("%s/diagnostic/%d", node.ID, i)
		row := textNode(id, item.Summary, item.Tone)
		row.Facts = map[string]any{"diagnostic": true, "severity": item.Tone}
		rows = append(rows, row)
		if item.Detail != "" {
			rows = append(rows, textNode(id+"/detail", item.Detail, "muted"))
		}
	}
	rows = append(rows, node)
	target, _ := node.Props["focusTarget"].(string)
	if target == "" {
		target = node.ID
	}
	facts := map[string]any{}
	if node.Facts["inlineInput"] == true {
		facts["inlineInput"] = true
	}
	return ochazukeui.ViewNode{ID: node.ID + "/with-diagnostics", Kind: ochazukeui.KindVStack,
		Facts: facts, Props: map[string]any{"focusTarget": target},
		Box: layout.Constraints{Flex: 1}, Children: rows}
}
