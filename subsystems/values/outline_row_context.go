package values

// RowContext is the position of one visible outline row, exposed to `when`
// guards as the `row` object next to the record's own properties:
//
//	row.depth      1 for a root row (or the zoomed row), +1 per level
//	row.leaf       true when the row has no children
//	row.folded     true when the row's children are folded away
//	row.parentKind the parent row's kind, "" at a root
//
// Depth counts from the outline focus, so a zoomed subtree's top row is 1.
func (o Outline) RowContext(rec Record) map[string]any {
	ref := rec.Ref()
	parentKind := ""
	if parent := o.Parent(ref); !parent.IsZero() {
		parentKind = parent.Kind
	}
	style, _, _ := o.Row(rec)
	_, drawer := o.drawers.owners[ref]
	return map[string]any{
		"drawer": drawer, "badge": style.Badge, "tone": style.Tone, "fields": style.Fields,
		"depth":      o.Depth(ref) + 1,
		"leaf":       !o.HasChildren(ref),
		"folded":     o.Folded(ref),
		"parentKind": parentKind,
	}
}

// GuardEnv is the environment every row `when` guard reads: the record's
// properties plus, when row is not nil, the reserved `row` object.
func GuardEnv(rec Record, row map[string]any) map[string]any {
	env := map[string]any(rec.Raw())
	if row != nil {
		env["row"] = row
	}
	return env
}
