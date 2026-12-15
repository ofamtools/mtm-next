package values

import (
	"strings"
	"time"
)

// EffectFilterSettle asks the host to apply the current collection input after a pause.
const EffectFilterSettle = "filterSettle"

// WithFilterDelay enables delayed input for hosts that deliver settle events.
func (s Screen) WithFilterDelay(delay time.Duration) Screen {
	s.filterGate = s.filterGate.withDelay(delay)
	return s
}

func (n Nav) readsFilterSource() bool {
	if n.collectionQuery != nil || n.querySource != nil && n.querySource.query != nil && n.querySource.reader != nil {
		return true
	}
	for _, g := range n.groupSources {
		if g.Items.query != nil && g.Items.reader != nil {
			return true
		}
	}
	return false
}

// hasQuerySource includes mounted query controls and explicit query-enabled
// collections whose rows may already be in memory.
func (n Nav) hasQuerySource() bool {
	return n.collectionQuery != nil || n.querySource != nil || n.panes != nil || len(n.groupSources) > 0
}

// An extension can only narrow ordinary substring and subsequence matches.
// A regex or inline comparison can change meaning as characters are added.
func (n Nav) extendsEmptyFilter(next FilterSpec) bool {
	prev := n.filter
	if !n.emptyFilter || next.Mode == MatchRegex || strings.ContainsAny(next.Query, ":=") ||
		strings.TrimSpace(prev.Query) == "" || len(next.Query) <= len(prev.Query) || !strings.HasPrefix(next.Query, prev.Query) {
		return false
	}
	prev.Query = next.Query
	return prev.equivalent(next)
}

func (s Screen) editText(fn func(TextInput) TextInput) (Screen, Effect) {
	gate := s.filterGate
	var fx Effect
	s = s.UpdateFocusedRegion(func(r Region) Region {
		if r.query != nil {
			draft := r.query.updateTextEditor(fn)
			r.query = &draft
			return r
		}
		if r.input != nil && r.input.onEdit != nil {
			before := r.input.Value()
			return r.updateInput(fn, func(cur Region) Region {
				if cur.input.Value() != before {
					cur = cur.input.onEdit(cur, cur.input.Value())
				}
				return cur
			})
		}
		if gate.Delay() > 0 && r.input != nil && r.input.onChange.Verb != "" {
			before := r.input.Value()
			if r = r.UpdateInput(fn); r.input != nil && r.input.Value() != before {
				gate = gate.Arm(r.id, 0)
				fx = gate.Effect(r.id)
				fx.Kind = EffectFilterSettle
			}
			return r
		}
		if gate.Delay() <= 0 || r.input == nil || !r.input.IsCollectionQuery() ||
			r.nav.queryEdit == nil || r.nav.Searching() || !r.nav.readsFilterSource() {
			return r.UpdateInput(fn)
		}
		before := r.input.Value()
		return r.updateInput(fn, func(r Region) Region {
			if r.input.Value() == before {
				return r
			}
			if r.nav.extendsEmptyFilter(r.nav.draftFilter(r.input.Value())) {
				gate = gate.Disarm()
				return r.syncFilter()
			}
			gate = gate.Arm(r.id, 0)
			edit := *r.nav.queryEdit
			edit.token = gate.Token()
			r.nav.queryEdit = &edit
			fx = gate.Effect(r.id)
			fx.Kind = EffectFilterSettle
			return r
		})
	})
	s.filterGate = gate
	return s, fx
}

// SettleFilter ignores obsolete edits, including a closed or replaced input.
func (s Screen) SettleFilter(ev SettleEvent) Screen {
	if !s.filterGate.Matches(ev.RegionID, ev.Token) {
		return s
	}
	s.filterGate = s.filterGate.Disarm()
	return s.UpdateFocusedRegion(func(r Region) Region {
		if r.id != ev.RegionID || r.input == nil || !r.input.IsCollectionQuery() || r.nav.queryEdit == nil ||
			r.nav.queryEdit.token != ev.Token || r.nav.Searching() {
			return r
		}
		return r.syncFilter()
	})
}

// textChangedVerb runs the focused input's change action on its current text.
const textChangedVerb = "text.changed"

// SettleChange returns the command a paused edit owes its input. An edit that
// was superseded, submitted or left behind owes nothing.
func (s Screen) SettleChange(ev SettleEvent) (Screen, Command, bool) {
	if !ev.Filter || !s.filterGate.Matches(ev.RegionID, ev.Token) {
		return s, Command{}, false
	}
	_, region := s.Top().Page().FocusedLeaf()
	if region.ID() != ev.RegionID || region.input == nil || region.input.onChange.Verb == "" {
		return s, Command{}, false
	}
	s.filterGate = s.filterGate.Disarm()
	return s, Command{Verb: textChangedVerb}, true
}
