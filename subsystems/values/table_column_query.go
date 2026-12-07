package values

import (
	"slices"
	"strings"
)

// ColumnQueryEnabled reports whether this region exposes direct column controls.
func (r Region) ColumnQueryEnabled() bool {
	return r.ViewKey() == "table" && r.onSelect == nil && Args(r.viewParams).Bool("columnQuery", true)
}

func (r Region) columnQueryCapabilities() []Capability {
	caps := []Capability{
		{Name: "table.pickColumns", Hint: "choose visible columns", Owner: r.Ref(), Apply: r.pickColumns},
	}
	if len(r.nav.VisibleColumns(r.QueryColumns())) == 0 {
		return caps
	}
	return append(caps,
		r.collectionCapability("table.prevColumn", "previous column", func(cur Region, _ Args) Region { return cur.moveColumn(-1) }),
		r.collectionCapability("table.nextColumn", "next column", func(cur Region, _ Args) Region { return cur.moveColumn(1) }),
		Capability{Name: "table.cycleSort", Hint: "cycle column sort", Owner: r.Ref(), Apply: r.cycleColumnSort},
		Capability{Name: "table.pickFilter", Hint: "choose column filters", Owner: r.Ref(), Apply: r.pickColumnFilter},
		Capability{Name: "table.cycleFilter", Hint: "cycle column filter", Owner: r.Ref(), Apply: r.cycleColumnFilter},
		Capability{Name: "table.toggleGroup", Hint: "toggle column grouping", Owner: r.Ref(), Apply: r.toggleColumnGroup},
		Capability{Name: "table.clearColumn", Hint: "clear column query", Owner: r.Ref(), Apply: r.clearColumnQuery},
	)
}

func (r Region) moveColumn(delta int) Region {
	r.nav = r.nav.MoveColumn(delta, len(r.nav.VisibleColumns(r.QueryColumns())))
	return r
}

func (r Region) focusedColumn() string {
	columns := r.nav.VisibleColumns(r.QueryColumns())
	return columns[min(r.nav.FocusedColumn(), len(columns)-1)]
}

func (n Nav) tableQuery() QueryDraft {
	return QueryDraft{hidden: n.HiddenColumns(), sort: n.SortRules(), groups: n.GroupFields(), rules: n.filter.Rules()}
}

func (r Region) cycleColumnSort(rs RunState, _ Args) RunState {
	field := r.focusedColumn()
	draft := r.nav.tableQuery()
	index := slices.IndexFunc(draft.sort, func(rule SortRule) bool { return rule.Field == field })
	switch {
	case index < 0:
		draft.sort = append(draft.sort, SortRule{Field: field})
	case !draft.sort[index].Desc:
		draft.sort[index].Desc = true
	default:
		draft.sort = slices.Delete(draft.sort, index, index+1)
	}
	return rs.WithScreen(rs.Screen().applyCollectionQuery(r.ID(), draft))
}

func (r Region) toggleColumnGroup(rs RunState, _ Args) RunState {
	draft := r.nav.tableQuery()
	draft.groups = toggleQueryItem(draft.groups, r.focusedColumn())
	return rs.WithScreen(rs.Screen().applyCollectionQuery(r.ID(), draft))
}

func (r Region) clearColumnQuery(rs RunState, _ Args) RunState {
	field := r.focusedColumn()
	draft := r.nav.tableQuery()
	draft.sort = slices.DeleteFunc(draft.sort, func(rule SortRule) bool { return rule.Field == field })
	draft.groups = slices.DeleteFunc(draft.groups, func(group string) bool { return group == field })
	return r.applyColumnFilter(rs, draft, field, nil)
}

func (r Region) applyColumnFilter(rs RunState, draft QueryDraft, field string, predicates []PropertyPredicate) RunState {
	index := slices.IndexFunc(draft.rules, func(rule FilterRule) bool { return strings.EqualFold(rule.Field, field) })
	switch {
	case index >= 0 && len(predicates) == 0:
		if draft.rules[index].Or && index+1 < len(draft.rules) {
			draft.rules[index+1].Or = true
		}
		draft.rules = slices.Delete(draft.rules, index, index+1)
	case index >= 0:
		draft.rules[index].Alternatives = predicates
	case len(predicates) > 0:
		draft.rules = append(draft.rules, FilterRule{Field: field, Alternatives: predicates})
	}
	screen := rs.Screen().applyQuery(r.ID(), draft, func(nav Nav) Nav {
		filter := nav.filter.withoutField(field)
		if strings.EqualFold(filter.Field, field) {
			filter.Query, filter.Field = "", ""
		}
		return nav.withQuery(draft, filter)
	})
	return rs.WithScreen(screen)
}

func (r Region) pickColumns(rs RunState, args Args) RunState {
	columns := r.QueryColumns()
	visible := r.nav.VisibleColumns(columns)
	choices := make([]ChoiceOption, 0, len(columns))
	for _, column := range columns {
		choices = append(choices, ChoiceOption{Value: column})
	}
	return openMultiPicker(rs, args.String("page", ""), "Visible columns", optionRows(choices, visible), "",
		func(state RunState, selected []Record, _ string) RunState {
			checked := selectionValues(selected, nil)
			draft := r.nav.tableQuery()
			draft.hidden = slices.DeleteFunc(slices.Clone(columns), func(column string) bool { return slices.Contains(checked, column) })
			screen := state.Screen().Pop().applyQuery(r.ID(), draft, func(nav Nav) Nav {
				focus := nav.MoveColumn(0, len(visible)).FocusedColumn()
				if len(visible) > 0 {
					if index := slices.Index(checked, visible[focus]); index >= 0 {
						focus = index
					}
				}
				nav = nav.withQuery(draft, nav.filter)
				return nav.MoveColumn(focus-nav.FocusedColumn(), len(checked))
			})
			return state.WithScreen(screen)
		})
}

type columnFilterOption struct {
	predicate PropertyPredicate
	label     string
}

func (o columnFilterOption) key() string { return o.predicate.Op + ":" + o.predicate.Value }

func (r Region) columnFilterOptions(reader GraphReader, column string) (Field, []columnFilterOption, error) {
	source, err := r.nav.querySourceCapped()
	if err != nil {
		return Field{}, nil, err
	}
	field := Field{Name: column}
	for _, definition := range source.AllFields() {
		if definition.Name == column {
			field = definition
			break
		}
	}
	choices := field.PossibleValues()
	switch {
	case field.RefKind != "" && reader != nil:
		refs, err := referenceOptions(reader, field.RefKind)
		if err != nil {
			return Field{}, nil, err
		}
		for _, ref := range refs {
			choices = append(choices, ChoiceOption{Value: ref.ref.ID, Label: ref.label})
		}
		for _, record := range source.Items() {
			value := record.Field(column)
			ref, ok := value.AsRef()
			if ok && ref.Kind == field.RefKind {
				choices = append(choices, ChoiceOption{Value: ref.ID})
			} else {
				choices = append(choices, ChoiceOption{Value: value.DisplayText()})
			}
		}
	case field.Kind == FieldBool:
		choices = []ChoiceOption{{Value: "true"}, {Value: "false"}}
	case len(choices) == 0:
		for _, record := range source.Items() {
			choices = append(choices, ChoiceOption{Value: record.Field(column).DisplayText()})
		}
	}
	options := []columnFilterOption{
		{predicate: PropertyPredicate{Op: "empty"}, label: "(empty)"},
		{predicate: PropertyPredicate{Op: "nonempty"}, label: "(any)"},
	}
	seen := make(map[string]bool, len(choices))
	for _, choice := range choices {
		if value := choice.Value; strings.TrimSpace(value) != "" && !seen[strings.ToLower(value)] {
			seen[strings.ToLower(value)] = true
			label := choice.Label
			if label == "" {
				label = value
			}
			options = append(options, columnFilterOption{predicate: PropertyPredicate{Op: "eq", Value: value}, label: label})
		}
	}
	return field, options, nil
}

func (r Region) activeColumnPredicates(field Field) []PropertyPredicate {
	var out []PropertyPredicate
	for _, predicate := range r.nav.filter.PropertyPredicates([]Field{field}) {
		if !strings.EqualFold(predicate.Field, field.Name) {
			continue
		}
		predicate.Field = ""
		if ref, ok := ParseRef(predicate.Value); predicate.Op == "eq" && ok && ref.Kind == field.RefKind {
			predicate.Value = ref.ID
		}
		out = append(out, predicate)
	}
	return out
}

func (r Region) pickColumnFilter(rs RunState, args Args) RunState {
	column := r.focusedColumn()
	field, options, err := r.columnFilterOptions(rs.Screen().Top().Page().Reader(), column)
	if err != nil {
		return rs.Fail(err)
	}
	var selected []string
	var search string
	predicates := r.activeColumnPredicates(field)
	for _, predicate := range predicates {
		switch predicate.Op {
		case "eq", "empty", "nonempty":
			index := slices.IndexFunc(options, func(option columnFilterOption) bool {
				return option.predicate.Op == predicate.Op && strings.EqualFold(option.predicate.Value, predicate.Value)
			})
			if index < 0 {
				index = len(options)
				options = append(options, columnFilterOption{predicate: predicate, label: predicate.Value})
			}
			selected = append(selected, options[index].key())
		case "pattern", "contains":
			if len(predicates) == 1 {
				search = predicate.Value
			}
		}
	}
	choices := make([]ChoiceOption, 0, len(options))
	byKey := make(map[string]PropertyPredicate, len(options))
	for _, option := range options {
		key := option.key()
		choices = append(choices, ChoiceOption{Value: key, Label: option.label})
		byKey[key] = option.predicate
	}
	return openMultiPicker(rs, args.String("page", ""), "Filter "+column, optionRows(choices, selected), search,
		func(state RunState, picked []Record, search string) RunState {
			var rules []PropertyPredicate
			for _, value := range selectionValues(picked, nil) {
				rules = append(rules, byKey[value])
			}
			if len(rules) == 0 && strings.TrimSpace(search) != "" {
				rules = []PropertyPredicate{{Op: "pattern", Value: search, Mode: MatchSubstring}}
			}
			return r.applyColumnFilter(state.WithScreen(state.Screen().Pop()), r.nav.tableQuery(), column, rules)
		})
}

func (r Region) cycleColumnFilter(rs RunState, _ Args) RunState {
	column := r.focusedColumn()
	field, options, err := r.columnFilterOptions(rs.Screen().Top().Page().Reader(), column)
	if err != nil {
		return rs.Fail(err)
	}
	options = slices.DeleteFunc(options, func(option columnFilterOption) bool { return option.predicate.Op == "nonempty" })
	predicates := r.activeColumnPredicates(field)
	index := -1
	if len(predicates) == 1 {
		index = slices.IndexFunc(options, func(option columnFilterOption) bool {
			return option.predicate.Op == predicates[0].Op && strings.EqualFold(option.predicate.Value, predicates[0].Value)
		})
	}
	var next []PropertyPredicate
	if index+1 < len(options) {
		next = []PropertyPredicate{options[index+1].predicate}
	}
	return r.applyColumnFilter(rs, r.nav.tableQuery(), column, next)
}
