package viewtree

import (
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// Occurrence identifies one place a subject is drawn in a captured tree. The
// Ref says which subject it is; the node, its parent and its index among
// nodes of that name say which place, so one record drawn twice has two
// occurrences. Occurrences compare with ==.
type Occurrence struct {
	node   string
	parent string
	index  int
	ref    values.Ref
}

// Node returns the ID of the node the subject is drawn in.
func (o Occurrence) Node() string { return o.node }

// Parent returns the ID of the node around it ("" at the root).
func (o Occurrence) Parent() string { return o.parent }

// Ref returns the subject's record identity.
func (o Occurrence) Ref() values.Ref { return o.ref }

// IsZero reports whether the occurrence names no place.
func (o Occurrence) IsZero() bool { return o == Occurrence{} }

// Occurrences lists every place the tree draws a subject, in pre-order.
func (vt ViewTree) Occurrences() []Occurrence {
	var out []Occurrence
	vt.walkOccurrences(func(o Occurrence, _ ui.ViewNode) bool {
		out = append(out, o)
		return true
	})
	return out
}

// Resolve returns the node an occurrence of this tree names.
func (vt ViewTree) Resolve(want Occurrence) (ui.ViewNode, bool) {
	return vt.findOccurrence(func(o Occurrence) bool { return o == want })
}

// Focused returns the innermost occurrence around the focused node.
func (vt ViewTree) Focused() (Occurrence, bool) {
	var focused Occurrence
	vt.walkOccurrences(func(o Occurrence, n ui.ViewNode) bool {
		if n.ByID(vt.focusID) != nil {
			focused = o
		}
		return true
	})
	return focused, !focused.IsZero()
}

// OccurrenceAt returns the occurrence drawn in node.
func (vt ViewTree) OccurrenceAt(node string) (Occurrence, bool) {
	var found Occurrence
	_, ok := vt.findOccurrence(func(o Occurrence) bool {
		if o.node != node {
			return false
		}
		found = o
		return true
	})
	return found, ok
}

func (vt ViewTree) findOccurrence(match func(Occurrence) bool) (ui.ViewNode, bool) {
	var found ui.ViewNode
	ok := false
	vt.walkOccurrences(func(o Occurrence, n ui.ViewNode) bool {
		if match(o) {
			found, ok = n, true
		}
		return !ok
	})
	return found, ok
}

// walkOccurrences visits each subject's node until visit returns false.
func (vt ViewTree) walkOccurrences(visit func(Occurrence, ui.ViewNode) bool) {
	seen := map[[2]string]int{}
	var walk func(n ui.ViewNode, parent string) bool
	walk = func(n ui.ViewNode, parent string) bool {
		if n.Ref != nil {
			place := [2]string{n.ID, parent}
			o := Occurrence{node: n.ID, parent: parent, index: seen[place], ref: values.Ref{Kind: n.Ref.Kind, ID: n.Ref.ID}}
			seen[place]++
			if !visit(o, n) {
				return false
			}
		}
		for _, child := range n.Children {
			if !walk(child, n.ID) {
				return false
			}
		}
		return true
	}
	walk(vt.root, "")
}
