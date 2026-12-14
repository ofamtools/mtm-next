package values

import "strings"

// ContextPath includes the owning subjects of the focused surfaces. It is
// used by context inspectors, which can explicitly invoke additional scopes.
func ContextPath(base []Capable) []Capable {
	path := make([]Capable, 0, len(base)+2)
	seen := make(map[Ref]bool, len(base))
	for _, responder := range base {
		seen[responder.Ref()] = true
	}
	add := func(responder Capable) {
		ref := responder.Ref()
		if !ref.IsZero() && !seen[ref] {
			path = append(path, responder)
			seen[ref] = true
		}
	}
	for _, responder := range base {
		switch subject := responder.(type) {
		case Page:
			add(subject.Record())
		case Region:
			for _, ref := range subject.contextScopeRefs() {
				if ref.ID != "" {
					add(ContextScope{ref: ref, mode: subject.LocalMode()})
				}
			}
		}
		path = append(path, responder)
	}
	return path
}

// ContextScope identifies a view or template definition already used by the
// focused surface. It carries no graph access in the projected context.
type ContextScope struct {
	ref  Ref
	mode string
}

func (s ContextScope) Ref() Ref                   { return s.ref }
func (s ContextScope) NounKind() string           { return s.ref.Kind }
func (s ContextScope) LocalMode() string          { return s.mode }
func (s ContextScope) Title() string              { return s.ref.ID }
func (s ContextScope) Capabilities() []Capability { return nil }

func (r Region) contextScopeRefs() []Ref {
	selected, hasSelection := r.Selected()
	var refs []Ref
	if r.contextScopes != nil {
		nav := r.Nav()
		in := ViewInput{Nav: &nav}
		if hasSelection {
			in.Record = &selected
		}
		refs = r.contextScopes(in)
	}
	if outline, ok := r.Nav().Outline(); ok && hasSelection {
		id := strings.TrimPrefix(outline.TemplateRef(outline.Depth(selected.Ref())), "template:")
		if id != "" {
			refs = append(refs, Ref{Kind: "template", ID: id})
		}
	}
	return refs
}
