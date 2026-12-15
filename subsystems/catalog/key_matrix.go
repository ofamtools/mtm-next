package catalog

import (
	"cmp"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// KeyMatrix projects a supplied context without executing any binding.
// Conditional and shadowed declarations remain separate inspectable entries.
type KeyMatrix struct{ rules []values.BindingRule }

// NewKeyMatrix owns a copy of every declaration in the supplied context.
func NewKeyMatrix(rules []values.BindingRule) KeyMatrix {
	out := make([]values.BindingRule, len(rules))
	for i, rule := range rules {
		out[i] = cloneRule(rule)
	}
	return KeyMatrix{rules: out}
}

// Rules returns independent declarations, including unbinds and class rules.
func (m KeyMatrix) Rules() []values.BindingRule { return NewKeyMatrix(m.rules).rules }

// KeySlot is one stroke's exact declarations and distinct immediate children.
type KeySlot struct {
	Key      string
	Bound    []values.BindingRule
	Children []string
}

// Layer returns the exact and prefix claims one level after prefix.
func (m KeyMatrix) Layer(prefix []string) []KeySlot {
	byKey := map[string]*KeySlot{}
	for _, rule := range m.rules {
		if len(rule.Keys) <= len(prefix) || !slices.Equal(rule.Keys[:len(prefix)], prefix) {
			continue
		}
		key := rule.Keys[len(prefix)]
		slot := byKey[key]
		if slot == nil {
			slot = &KeySlot{Key: key}
			byKey[key] = slot
		}
		if len(rule.Keys) == len(prefix)+1 {
			slot.Bound = append(slot.Bound, cloneRule(rule))
			continue
		}
		child := rule.Keys[len(prefix)+1]
		if !slices.Contains(slot.Children, child) {
			slot.Children = append(slot.Children, child)
		}
	}
	out := make([]KeySlot, 0, len(byKey))
	for _, slot := range byKey {
		slices.Sort(slot.Children)
		out = append(out, *slot)
	}
	slices.SortFunc(out, func(a, b KeySlot) int { return cmp.Compare(a.Key, b.Key) })
	return out
}

// Alternatives retains every declared binding for an action in source order.
func (m KeyMatrix) Alternatives(verb string) []values.BindingRule {
	var out []values.BindingRule
	for _, rule := range m.rules {
		if rule.Verb == verb && !rule.Unbind {
			out = append(out, cloneRule(rule))
		}
	}
	return out
}

// Combos returns every declaration involving key at any chord position.
// A physical modifier or base key also matches modified and shifted strokes.
func (m KeyMatrix) Combos(key string, layout values.KeyboardSpec) []values.BindingRule {
	var out []values.BindingRule
	for _, rule := range m.rules {
		matched := false
		for _, stroke := range rule.Keys {
			matched = matched || stroke == key || slices.Contains(StrokeKeys(stroke, layout), key)
		}
		if matched {
			out = append(out, cloneRule(rule))
		}
	}
	return out
}

// StrokeKeys maps a stroke to physical caps using caller-owned layout data.
func StrokeKeys(stroke string, layout values.KeyboardSpec) []string {
	parts := strings.Split(stroke, "+")
	key := parts[len(parts)-1]
	modifiers := slices.Clone(parts[:len(parts)-1])
	if key == "" {
		key = "+"
		modifiers = modifiers[:max(0, len(modifiers)-1)]
	}
	for _, row := range layout.Rows {
		for _, cap := range row.Keys {
			if key == cap.Key {
				return append(modifiers, cap.Key)
			}
			if cap.ShiftedKey != "" && key == cap.ShiftedKey {
				if !slices.Contains(modifiers, "shift") {
					modifiers = append(modifiers, "shift")
				}
				return append(modifiers, cap.Key)
			}
		}
	}
	return append(modifiers, key)
}
