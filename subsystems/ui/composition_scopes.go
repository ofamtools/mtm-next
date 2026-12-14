package ui

import (
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// contextScopes walks the mounted composition's active template definitions
// without building view nodes. Conditional and repeated parts use the same
// record inputs as the composition projection.
func (c *composition) contextScopes(in values.ViewInput, viewRef string) []values.Ref {
	var refs []values.Ref
	seen := make(map[values.Ref]bool)
	path := make(map[string]bool)
	var visit func(*part, values.ViewInput)
	visitTemplate := func(id string, scope values.ViewInput) {
		if path[id] || c.templates[id] == nil {
			return
		}
		ref := values.Ref{Kind: "template", ID: strings.TrimPrefix(id, "template:")}
		if !seen[ref] {
			refs = append(refs, ref)
			seen[ref] = true
		}
		path[id] = true
		visit(c.templates[id], scope)
		delete(path, id)
	}
	visit = func(p *part, scope values.ViewInput) {
		if p == nil {
			return
		}
		if p.TemplateRef != "" {
			visitTemplate(p.TemplateRef, scope)
			return
		}
		record, _ := inputRecord(scope)
		switch {
		case p.When != "" && !p.guard.Eval(record.Raw()):
			visit(p.Else, scope)
		case p.Repeat != "":
			for _, row := range repeatRows(scope, record, p.Repeat, p.All) {
				visit(p.Body, values.ViewInput{Record: &row})
			}
		case p.When != "":
			visit(p.Body, scope)
		default:
			for _, children := range [][]*part{p.Stack, p.Split} {
				for _, child := range children {
					visit(child, scope)
				}
			}
		}
	}
	record, _ := inputRecord(in)
	visitTemplate(c.activeTemplate(record), in)
	if viewRef != "" {
		refs = append(refs, values.Ref{Kind: "view", ID: strings.TrimPrefix(viewRef, "view:")})
	}
	return refs
}
