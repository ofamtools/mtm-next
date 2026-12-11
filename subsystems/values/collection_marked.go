package values

// markedCapability reads the rows an action applies to: the marked rows, or
// the focused row when none are marked. With descendants (or the setting
// descendantsSetting names), each row brings every row below it in the
// outline. Rows come in outline order, each once.
func (r Region) markedCapability() Capability {
	return Capability{Name: "collection.marked", Hint: "read marked rows", Owner: r.Ref(), Apply: r.marked}
}

func (r Region) marked(rs RunState, args Args) RunState {
	refs := r.nav.CheckedRefs()
	if len(refs) == 0 {
		if rec, ok := r.Selected(); ok && !rec.Ref().IsZero() {
			refs = []Ref{rec.Ref()}
		}
	}
	descendants := args.Bool("descendants", false)
	if key := args.String("descendantsSetting", ""); key != "" {
		if settings := rs.Screen().Top().Page().Settings(); settings != nil {
			descendants = settings.Bool(key, descendants)
		}
	}
	return rs.WithValue("", r.nav.outlineOrder(refs, descendants))
}

// outlineOrder arranges refs in full outline order (folds and focus aside),
// adding every descendant of each ref when descendants is set.
func (n Nav) outlineOrder(refs []Ref, descendants bool) []Ref {
	if n.outline == nil || len(refs) == 0 {
		return refs
	}
	marked := make(map[Ref]bool, len(refs))
	for _, ref := range refs {
		marked[ref] = true
	}
	o := *n.outline
	var out []Ref
	var visit func(children []Ref, inherited bool)
	visit = func(children []Ref, inherited bool) {
		for _, ref := range children {
			take := marked[ref] || (descendants && inherited)
			if take {
				out = append(out, ref)
			}
			visit(o.children[ref], take && descendants)
		}
	}
	visit(o.children[Ref{}], false)
	return out
}
