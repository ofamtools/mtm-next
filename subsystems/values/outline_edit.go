package values

import (
	"fmt"
	"maps"
	"slices"
)

// PlanInsert reserves a 1-based position and returns the existing rows that
// need new order values. A zero selection appends a root.
func (o Outline) PlanInsert(selected Ref, placement string) (parent Ref, order int, shifts []PropertyPatch) {
	switch placement {
	case "above", "below", "child":
	default:
		return Ref{}, 0, nil
	}
	var siblings []Ref
	var index int
	if selected.IsZero() {
		siblings = o.siblings[Ref{}]
		index = len(siblings)
	} else if _, exists := o.items[selected]; !exists {
		return Ref{}, 0, nil
	} else if placement == "child" {
		parent = selected
		siblings = o.siblings[parent]
		index = len(siblings)
	} else {
		parent = o.parents[selected]
		siblings = o.siblings[parent]
		index = slices.Index(siblings, selected)
		if placement == "below" {
			index++
		}
	}
	withSlot := slices.Insert(slices.Clone(siblings), index, Ref{})
	return parent, index + 1, o.changes(Ref{}, parent, withSlot)
}

func (r Region) statusProperty(rs RunState, args Args) RunState {
	field := args.String("field", r.nav.outline.statusField)
	if field == "" {
		rec, ok := r.Selected()
		field = args.String("fallback", "")
		if !ok || !rec.Field(field).IsChoice() {
			return rs.WithValue("", nil)
		}
	}
	return rs.WithValue("", field)
}

func (r Region) planInsert(rs RunState, args Args) RunState {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	anchor, _ := args.Ref("anchor")
	if _, supplied := args["anchor"]; !supplied {
		record, _ := r.Selected()
		anchor = record.Ref()
	}
	route := page.Route()
	source := r.source.ForRoute(route)
	kind, fields := insertionDefaults(source, route, args, anchor)
	if kind == "" {
		return rs.Fail(fmt.Errorf("collection.planInsert: specify the noun kind for this collection"))
	}
	outline, err := r.currentHierarchy(page.Reader(), QuerySpec{Kind: kind, IncludeArchived: source.IncludeArchived})
	if err != nil {
		return rs.Fail(err)
	}
	parent, order, shifts := outline.PlanInsert(anchor, args.String("placement", ""))
	if order == 0 {
		return rs.Fail(fmt.Errorf("collection.planInsert: invalid placement or missing anchor"))
	}
	if outline.parentField != "" {
		fields[outline.parentField] = parent
	}
	if outline.orderField != "" {
		fields[outline.orderField] = order
	}
	return rs.WithValue("", Map{"kind": kind, "fields": fields, "patches": shifts})
}

func insertionDefaults(source SourceConfig, route Route, args Args, anchor Ref) (string, Map) {
	kind := args.String("kind", Args(route.Params).String("kind", ""))
	fields := make(Map)
	if route.SetSpec != nil {
		kind = args.String("kind", route.SetSpec.Kind)
		maps.Copy(fields, route.SetSpec.Where)
	}
	if source.Kind != "" {
		kind = source.Kind
	}
	if !anchor.IsZero() {
		kind = anchor.Kind
	}
	for field, value := range source.Where {
		if _, exists := fields[field]; !exists {
			fields[field] = value
		}
	}
	fields["title"] = args.String("title", "")
	return kind, fields
}

// reveal opens ancestors and clears a subtree scope only when ref is outside it.
func (o Outline) reveal(ref Ref) Outline {
	if _, exists := o.items[ref]; !exists {
		return o
	}
	for ancestor := ref; !ancestor.IsZero(); ancestor = o.treeParent[ancestor] {
		if ancestor == o.focus {
			return o
		}
		if parent := o.treeParent[ancestor]; !parent.IsZero() && o.Folded(parent) {
			o = o.Fold(parent, "open")
		}
	}
	return o.Focus(Ref{})
}

func (n Nav) revealOutline(ref Ref) Nav {
	if n.outline == nil {
		return n
	}
	outline := n.outline.reveal(ref)
	n.outline = &outline
	return n.rebuild()
}
