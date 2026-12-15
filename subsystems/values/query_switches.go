package values

import "slices"

// QueryValueEnabled reports whether the current query checks an equality option.
func (n Nav) QueryValueEnabled(field, value string) bool {
	return hasQueryOption(n.Filter().rules, EqualRule(field, value))
}

// ToggleQueryValue toggles one equality option in the shared query editor state.
func (s Screen) ToggleQueryValue(target, field, value string) Screen {
	var enabled, resolved bool
	return s.applyQuery(target, func(nav Nav) Nav {
		current := nav.QueryValueEnabled(field, value)
		if !resolved {
			enabled, resolved = !current, true
		}
		if current == enabled {
			return nav
		}
		return nav.toggleQueryValue(field, value)
	})
}

func (n Nav) toggleQueryValue(field, value string) Nav {
	rules := n.filter.Rules()
	priorPresets := n.activePresets
	for _, link := range n.presetLinks {
		if link.rule.Field != field || !slices.Contains(n.activePresets, link.id) ||
			slices.ContainsFunc(rules, func(rule FilterRule) bool { return rule.Field == field }) {
			continue
		}
		// The editor exposes linked defaults as editable rules. Materialize
		// this one before modifying it, preserving the other active presets.
		rules = conjoinFilterRules(rules, []FilterRule{link.rule})
		n.activePresets = slices.DeleteFunc(slices.Clone(n.activePresets), func(id string) bool { return id == link.id })
		n.presetSelection = true
	}
	rules = toggleQueryOption(rules, EqualRule(field, value))
	n = n.withFilter(n.filter.WithRules(rules), !slices.Equal(priorPresets, n.activePresets))
	if n.queryEdit != nil {
		edit := *n.queryEdit
		edit.filter = edit.filter.WithRules(n.filter.rules)
		n.queryEdit = &edit
	}
	return n
}

func toggleQueryOption(rules []FilterRule, selected FilterRule) []FilterRule {
	remove := hasQueryOption(rules, selected)
	clauses := filterRuleClauses(rules)
	if len(clauses) == 0 {
		return []FilterRule{selected}
	}
	var result []FilterRule
	for _, clause := range clauses {
		edited := editQueryClause(clause, selected, remove)
		if len(edited) > 0 {
			edited[0].Or = len(result) > 0
			result = append(result, edited...)
		}
	}
	return result
}

func editQueryClause(clause []FilterRule, selected FilterRule, remove bool) []FilterRule {
	match := querySwitchOption(selected.Alternatives[0])
	found := false
	var result []FilterRule
	for _, rule := range clause {
		if rule.Field == selected.Field && len(rule.Alternatives) > 0 {
			if remove {
				rule.Alternatives = slices.DeleteFunc(slices.Clone(rule.Alternatives), match)
				if len(rule.Alternatives) == 0 {
					continue
				}
			} else if slices.ContainsFunc(rule.Alternatives, isEqualityOption) {
				rule.Alternatives = slices.Concat(rule.Alternatives, selected.Alternatives)
				found = true
			}
		}
		rule.Or = false
		result = append(result, rule)
	}
	if !remove && !found {
		result = append(result, selected)
	}
	return result
}

func hasQueryOption(rules []FilterRule, selected FilterRule) bool {
	match := querySwitchOption(selected.Alternatives[0])
	return slices.ContainsFunc(rules, func(rule FilterRule) bool {
		return rule.Field == selected.Field && slices.ContainsFunc(rule.Alternatives, match)
	})
}

func querySwitchOption(option PropertyPredicate) func(PropertyPredicate) bool {
	return func(p PropertyPredicate) bool { return p.Op == option.Op && p.Value == option.Value }
}

func isEqualityOption(p PropertyPredicate) bool { return p.Op == "eq" || p.Op == "empty" }
