package values

import (
	"slices"
	"strings"
)

// SortRule describes one level of stable sort priority.
type SortRule struct {
	Field string `json:"field"`
	Desc  bool   `json:"desc,omitempty"`
}

func (n Nav) SortRules() []SortRule    { return slices.Clone(n.sortRules) }
func (n Nav) GroupFields() []string    { return slices.Clone(n.groupFields) }
func (n Nav) HiddenColumns() []string  { return slices.Clone(n.hiddenColumns) }
func (n Nav) HiddenSections() []string { return slices.Clone(n.hiddenSections) }

func (n Nav) groupItems(items RecordSet, label string, fields []string) []Group {
	if len(fields) == 0 {
		return []Group{NewGroup(label, items)}
	}
	var out []Group
	for _, group := range items.GroupBy(fields[0]) {
		name := group.Label
		if label != "" {
			name = label + " / " + name
		}
		out = append(out, n.groupItems(group.Items, name, fields[1:])...)
	}
	return out
}

func (n Nav) withSectionDepth(depth int) Nav {
	selected, _ := n.Selected()
	n.sectionDepth = max(0, min(depth, n.sectionLimit))
	return n.rebuild().restoreSelection(selected.Ref())
}

func (n Nav) SectionDepth() int       { return n.sectionDepth }
func (n Nav) SectionLimit() int       { return n.sectionLimit }
func (n Nav) LeadingItems() RecordSet { return n.leading }

// SectionOptions includes configured sections even when they are empty or hidden.
func (n Nav) SectionOptions() []ChoiceOption {
	var options []ChoiceOption
	for _, group := range n.groupSources {
		options = append(options, ChoiceOption{Value: group.Label, Label: group.Label, Tone: group.tone})
	}
	return options
}

func (n Nav) sectionGroups(group Group) []Group {
	if slices.Contains(n.hiddenSections, group.Label) {
		return nil
	}
	items := group.Items.WithFields(n.items.AllFields())
	total := 0
	if n.sections {
		items = items.Filter(n.filter)
		total = items.Len()
		if n.sectionLimit > 0 {
			items = items.window(0, n.sectionDepth)
		}
	}
	items = n.projectItems(items, !n.sections)
	groups := n.groupItems(items, group.Label, n.groupFields)
	if len(groups) == 0 && n.sections {
		groups = []Group{NewGroup(group.Label, items)}
	}
	for i := range groups {
		groups[i].total = total
		groups[i].tone = group.tone
		groups[i].section = group.Label
	}
	return groups
}

func (n Nav) WithQuery(d QueryDraft) Nav {
	sameOrder := slices.Equal(n.groupFields, d.groups) && slices.Equal(n.sortRules, d.sort)
	ordered := len(d.groups) > 0 || len(d.sort) > 0
	filter := n.filter.WithRules(d.rules)
	hidden := n.hiddenColumns
	if d.sections {
		hidden = n.hiddenSections
	}
	if sameOrder && n.queryOrder == ordered && filter.equivalent(n.filter) && slices.Equal(hidden, d.hidden) {
		return n
	}
	n.groupFields = slices.Clone(d.groups)
	n.sortRules = slices.Clone(d.sort)
	reload := !sameOrder || ordered != n.queryOrder
	n.queryOrder = ordered
	if d.sections {
		n.hiddenSections = slices.Clone(d.hidden)
	} else {
		n.hiddenColumns = slices.Clone(d.hidden)
	}
	return n.withFilter(filter, reload)
}

func (n Nav) pageOrder() []SortRule {
	order := make([]SortRule, 0, len(n.groupFields)+len(n.sortRules))
	for _, field := range n.groupFields {
		if index := slices.IndexFunc(n.sortRules, func(rule SortRule) bool { return rule.Field == field }); index >= 0 {
			order = append(order, n.sortRules[index])
		} else {
			order = append(order, SortRule{Field: field})
		}
	}
	return append(order, n.sortRules...)
}

func (n Nav) GroupField() string {
	if len(n.groupFields) == 0 {
		return ""
	}
	return n.groupFields[0]
}

func (n Nav) SortField() string {
	if len(n.sortRules) == 0 {
		return ""
	}
	return n.sortRules[0].Field
}

func (n Nav) SortDesc() bool { return len(n.sortRules) > 0 && n.sortRules[0].Desc }

func (n Nav) SortBy(field string, desc bool) Nav {
	n.viewportIntent = nil
	selected, _ := n.Selected()
	n.sortRules = nil
	if field = strings.TrimSpace(field); field != "" {
		n.sortRules = []SortRule{{Field: field, Desc: desc}}
	}
	return n.rebuildOrder().restoreSelection(selected.Ref())
}

func (n Nav) rebuildOrder() Nav {
	if n.queryOrder {
		n.queryOrder = len(n.groupFields) > 0 || len(n.sortRules) > 0
		return n.withFilter(n.filter, true)
	}
	return n.rebuild()
}
