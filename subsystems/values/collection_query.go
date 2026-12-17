package values

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// SortRule describes one level of stable sort priority.
type SortRule struct {
	Field string `json:"field"`
	Desc  bool   `json:"desc,omitempty"`
}

func (n Nav) SortRules() []SortRule    { return slices.Clone(n.sortRules) }
func (n Nav) GroupFields() []string    { return slices.Clone(n.groupFields) }
func (n Nav) HiddenColumns() []string  { return slices.Clone(n.hiddenColumns) }
func (n Nav) ShownColumns() []string   { return slices.Clone(n.shownColumns) }
func (n Nav) HiddenSections() []string { return slices.Clone(n.hiddenSections) }

func (n Nav) groupItems(items RecordSet, label string, fields []string) []Group {
	return groupItems(items, label, fields, time.Now())
}

func groupItems(items RecordSet, label string, fields []string, now time.Time) []Group {
	if len(fields) == 0 {
		return []Group{NewGroup(label, items)}
	}
	var out []Group
	for _, group := range items.groupBy(fields[0], now) {
		name := group.Label
		if label != "" {
			name = label + " / " + name
		}
		if len(fields) == 1 {
			group.Label = name
			out = append(out, group)
			continue
		}
		out = append(out, groupItems(group.Items, name, fields[1:], now)...)
	}
	return out
}

func (n Nav) withSectionDepth(depth int) Nav {
	selected, _ := n.Selected()
	n.sectionDepth = max(0, min(depth, n.sectionLimit))
	n.sectionPages = nil
	return n.rebuild().restoreSelection(selected.Ref())
}

func (n Nav) HasSections() bool       { return n.sections }
func (n Nav) SectionDepth() int       { return n.sectionDepth }
func (n Nav) SectionLimit() int       { return n.sectionLimit }
func (n Nav) LeadingItems() RecordSet { return n.leading }

func (n Nav) withSectionPage(section string, by int, hasValue bool, value int) Nav {
	if !n.sections || n.sectionLimit <= 0 || n.sectionDepth <= 0 {
		return n
	}
	total := n.sectionTotal(section)
	if total <= n.sectionDepth {
		return n
	}
	maxPage := (total - 1) / n.sectionDepth
	cur := max(0, min(n.sectionPages[section], maxPage))
	target := cur + by
	if hasValue {
		target = value
	}
	target = max(0, min(target, maxPage))
	if target == cur {
		return n
	}
	selected, _ := n.Selected()
	pages := maps.Clone(n.sectionPages)
	if pages == nil {
		pages = make(map[string]int)
	}
	if target == 0 {
		delete(pages, section)
	} else {
		pages[section] = target
	}
	n.sectionPages = pages
	n = n.rebuild()
	return n.restoreAfterSectionPage(selected, section)
}

func (n Nav) sectionTotal(section string) int {
	for _, group := range n.visibleGroups {
		if group.Section() == section {
			return group.Total()
		}
	}
	return 0
}

func (n Nav) restoreAfterSectionPage(selected Record, section string) Nav {
	if !selected.Ref().IsZero() {
		for i, rec := range n.visible.Items() {
			if rec.Ref() == selected.Ref() {
				n.window.Cursor = i
				return n.normalizeWindow()
			}
		}
		if pager, _ := selected.Field("sectionPager").AsBool(); pager {
			for i, rec := range n.visible.Items() {
				if isPager, _ := rec.Field("sectionPager").AsBool(); isPager && rec.Field("section").DisplayText() == section {
					n.window.Cursor = i
					return n.normalizeWindow()
				}
			}
		}
	}
	return n.normalizeWindow()
}

// SectionOptions includes configured sections even when they are empty or hidden.
func (n Nav) SectionOptions() []ChoiceOption {
	var options []ChoiceOption
	for _, group := range n.groupSources {
		options = append(options, ChoiceOption{Value: group.Label, Label: group.Label, Tone: group.tone})
	}
	return options
}

func (n Nav) sectionGroups(group Group) []Group {
	if n.sections && slices.Contains(n.hiddenSections, group.Label) {
		return nil
	}
	if n.panes != nil {
		if group.section == "" {
			group.section = group.Label
		}
		group.total = group.Items.Len()
		return []Group{group}
	}
	items := group.Items.WithFields(n.items.AllFields())
	total, page := 0, 0
	if n.sections {
		if n.collectionQuery == nil {
			items = items.Filter(n.effectiveFilter(n.filter))
		}
		total = items.Len()
		if n.sectionLimit > 0 {
			if n.sectionDepth > 0 && total > 0 {
				maxPage := (total - 1) / n.sectionDepth
				page = max(0, min(n.sectionPages[group.Label], maxPage))
				start := page * n.sectionDepth
				end := min(start+n.sectionDepth, total)
				items = items.window(start, end)
			} else {
				items = items.window(0, 0)
			}
		}
	}
	items = n.projectItems(items, !n.sections)
	if n.keepFilterGroups && strings.TrimSpace(n.filter.Query) != "" && items.Empty() && total == 0 {
		return nil
	}
	groups := n.groupItems(items, group.Label, n.groupFields)
	if len(groups) == 0 && n.sections {
		groups = []Group{NewGroup(group.Label, items)}
	}
	for i := range groups {
		groups[i].total = total
		groups[i].page = page
		groups[i].tone = group.tone
		if groups[i].header.Ref().IsZero() {
			groups[i].header = group.header
		}
		groups[i].collapsed = group.collapsed
		groups[i].unread = group.unread
		groups[i].section = group.Label
		groups[i] = groups[i].leadWithHeader()
	}
	return groups
}

func (n Nav) WithQuery(d QueryDraft) Nav {
	base := n.filter
	if d.resetFilter {
		base = FilterSpec{}
	}
	return n.withQuery(d, base)
}

func (n Nav) withQuery(d QueryDraft, base FilterSpec) Nav {
	groups := slices.DeleteFunc(slices.Clone(d.groups), func(expr string) bool { return strings.TrimSpace(expr) == "" })
	sameOrder := slices.Equal(n.groupFields, groups) && slices.Equal(n.sortRules, d.sort)
	sameCollapse := n.groupCollapsed == d.groupCollapsed
	ordered := len(groups) > 0 || len(d.sort) > 0
	priorPresets := n.activePresets
	n, rules := n.applyPresetDraft(d)
	presetsChanged := !slices.Equal(priorPresets, n.activePresets)
	filter := base.WithRules(rules).withoutEmptyRules()
	var sameVisibility bool
	var nextHidden, nextShown []string
	if d.sections {
		sameVisibility = slices.Equal(n.hiddenSections, d.hidden)
	} else {
		nextHidden, nextShown = d.columnVisibilityDelta()
		sameVisibility = slices.Equal(n.hiddenColumns, nextHidden) && slices.Equal(n.shownColumns, nextShown)
	}
	if !presetsChanged && sameOrder && sameCollapse && n.queryOrder == ordered && filter.equivalent(n.filter) && sameVisibility {
		return n
	}
	n.groupFields = groups
	n.sortRules = slices.Clone(d.sort)
	if !sameCollapse {
		n.groupCollapsed = d.groupCollapsed
		n.collapsed = nil
	}
	reload := presetsChanged || !sameOrder || ordered != n.queryOrder
	n.queryOrder = ordered
	if d.sections {
		n.hiddenSections = slices.Clone(d.hidden)
	} else {
		n.hiddenColumns = nextHidden
		n.shownColumns = nextShown
	}
	return n.withFilter(filter, reload)
}

func (n Nav) pageOrder() []SortRule {
	order := make([]SortRule, 0, len(n.groupFields)+len(n.sortRules))
	grouped := make(map[string]bool, len(n.groupFields))
	for _, expr := range n.groupFields {
		_, field := ParseGroupExpr(expr)
		if grouped[field] {
			continue
		}
		grouped[field] = true
		if index := slices.IndexFunc(n.sortRules, func(rule SortRule) bool { return rule.Field == field }); index >= 0 {
			order = append(order, n.sortRules[index])
		} else {
			order = append(order, SortRule{Field: field})
		}
	}
	for _, rule := range n.sortRules {
		if !grouped[rule.Field] {
			order = append(order, rule)
		}
	}
	return order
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
	if n.panes != nil || n.collectionQuery != nil || n.queryOrder {
		n.queryOrder = len(n.groupFields) > 0 || len(n.sortRules) > 0
		return n.withFilter(n.filter, true)
	}
	return n.rebuild()
}
