package values

import (
	"fmt"
	"slices"
	"time"
)

// QueryOption is an immutable projection of a configuration control.
type QueryOption struct {
	Label      string
	Tone       string
	Checked    bool
	InputLabel string
	action     string
	value      string
}

const (
	queryTextSlot      = 2
	queryTransformSlot = 3
)

type QueryConfigRow struct {
	Field   string
	Options []QueryOption
}

// PerRow returns the visual option column count for this rule row.
func (r QueryConfigRow) PerRow() int {
	if len(r.Options) == 5 {
		return 5
	}
	return 4
}

func (d QueryDraft) Configuration() []QueryConfigRow {
	out := make([]QueryConfigRow, d.configCount())
	for i := range out {
		if d.mode == QueryShow {
			out[i].Field = fmt.Sprintf("%d visible · %d hidden", d.VisibleCount(), len(d.hidden))
			out[i].Options = []QueryOption{{Label: "Show All", action: "show-all"}, {Label: "Hide All", action: "hide-all"}, {Label: "Only Selected", action: "only-selected"}}
			continue
		}
		switch d.mode {
		case QuerySort:
			rule := d.sort[i]
			direction := "▲ asc"
			if rule.Desc {
				direction = "▼ desc"
			}
			out[i] = QueryConfigRow{Field: fmt.Sprintf("%d. %s", i+1, rule.Field), Options: []QueryOption{{Label: direction, action: "direction"}, {Label: "↑", action: "raise"}, {Label: "↓", action: "lower"}}}
		case QueryGroup:
			if i < len(d.groups) {
				_, field := ParseGroupExpr(d.groups[i])
				out[i] = QueryConfigRow{Field: fmt.Sprintf("%d. %s", i+1, field), Options: d.groupOptions(i)}
			} else {
				out[i] = QueryConfigRow{
					Field: "Display",
					Options: []QueryOption{
						{Label: "Collapse", action: "groupCollapsed", Checked: d.groupCollapsed},
					},
				}
			}
		default:
			out[i] = QueryConfigRow{Field: d.rules[i].Field, Options: d.filterOptions(i)}
		}
	}
	return out
}

func (d QueryDraft) refreshOptionCache() QueryDraft {
	if len(d.rules) == 0 {
		d.optionCache = nil
		return d
	}
	cache := make(map[string][]QueryOption, len(d.rules))
	for i, rule := range d.rules {
		cache[rule.Field] = d.computeFilterOptions(i)
	}
	d.optionCache = cache
	return d
}

func (d QueryDraft) filterOptions(index int) []QueryOption {
	rule := d.rules[index]
	if cached, ok := d.optionCache[rule.Field]; ok {
		return slices.Clone(cached)
	}
	return d.computeFilterOptions(index)
}

func (d QueryDraft) computeFilterOptions(index int) []QueryOption {
	rule := d.rules[index]
	logic := "AND"
	if rule.Or {
		logic = "OR"
	}
	if d.fieldType(rule.Field) == "text" {
		p := PropertyPredicate{Op: "pattern"}
		if len(rule.Alternatives) > 0 {
			p = rule.Alternatives[0]
		}
		label := p.Value
		if label == "" {
			label = p.operator().hint
		}
		patternActive := p.hasOperand() && p.Value != ""
		return []QueryOption{
			{Label: "(empty)", action: "empty", Checked: p.Op == "empty"},
			{Label: "(any)", action: "nonempty", Checked: p.Op == "nonempty"},
			{Label: label, InputLabel: "Pattern", action: "pattern", Checked: patternActive},
			{Label: p.operator().label, action: "match"},
			{Label: logic, action: "logic"},
		}
	}
	context := d.base.WithRules(d.rules).withoutField(rule.Field)
	set := d.source
	if context.Active() {
		match := context.matcher(d.fields...)
		set.items = slices.DeleteFunc(slices.Clone(set.items), func(rec Record) bool { return !match(rec) })
	}
	definition, _ := d.sourceField(rule.Field)
	options := d.source.withEmptyOption(rule.Field, d.source.possibleValues(rule.Field, definition.Choices))
	counts := make(map[string]int)
	for _, option := range set.withEmptyOption(rule.Field, set.possibleValues(rule.Field, definition.Choices)) {
		counts[option.Value] = option.Count
	}
	for i := range options {
		options[i].Count = counts[options[i].Value]
		if rule.Field == "archiveStatus" && !context.Active() && d.archiveCounts != nil {
			options[i].Count = d.archiveCounts[options[i].Value]
		}
	}
	if !slices.ContainsFunc(options, func(o ChoiceOption) bool { return o.Value == "" }) {
		options = append(options, ChoiceOption{Label: "(empty)"})
	}
	if definition.Kind == FieldBool {
		options = []ChoiceOption{{Value: "true", Label: "true"}, {Value: "false", Label: "false"}, {Label: "(empty)"}}
		for i, option := range options {
			match := d.choicePredicate(rule.Field, option.Value, true).matcher(time.Now())
			for _, record := range set.items {
				if match(record.Field(rule.Field)) {
					options[i].Count++
				}
			}
		}
	}
	var out []QueryOption
	for _, option := range options {
		p := d.choicePredicate(rule.Field, option.Value, false)
		label := option.Label
		if label == "" {
			label = option.Value
		}
		out = append(out, QueryOption{Label: fmt.Sprintf("%s %d", label, option.Count),
			Tone: option.Tone, action: "value", value: option.Value, Checked: slices.Contains(rule.Alternatives, p)})
	}
	return append(out, QueryOption{Label: logic, action: "logic"})
}

func (d QueryDraft) sourceField(name string) (Field, bool) {
	for _, field := range d.fields {
		if field.Name == name {
			return field, true
		}
	}
	return Field{}, false
}

func (d QueryDraft) choicePredicate(field, value string, includeField bool) PropertyPredicate {
	op := "eq"
	if value == "" {
		op = "empty"
		if definition, ok := d.sourceField(field); ok && definition.Kind == FieldBool {
			op = "unset"
		}
	}
	if !includeField {
		field = ""
	}
	return PropertyPredicate{Field: field, Op: op, Value: value}
}

func (d QueryDraft) selectConfigOption() QueryDraft {
	if d.configCount() == 0 {
		return d
	}
	options := d.Configuration()[d.row].Options
	option := options[min(d.slot, len(options)-1)]
	return d.configure(option.action, option.value)
}

func (d QueryDraft) configure(action, value string) QueryDraft {
	switch action {
	case "show-all", "hide-all", "only-selected":
		d.hidden = nil
		for _, option := range d.visibility {
			if action == "hide-all" || (action == "only-selected" && !d.keepVisibility(option)) {
				d.hidden = append(d.hidden, option.Value)
			}
		}
	case "logic":
		return d.toggleLogic()
	case "direction":
		if d.mode == QuerySort && d.row < len(d.sort) {
			d.sort = slices.Clone(d.sort)
			d.sort[d.row].Desc = !d.sort[d.row].Desc
		}
	case "raise", "lower":
		delta := -1
		if action == "lower" {
			delta = 1
		}
		return d.reorder(delta)
	case "empty", "nonempty":
		if d.mode != QueryFilter || d.fieldType(d.configField()) != "text" {
			return d
		}
		p := d.textPredicate()
		p.Value = ""
		if p.Op == action {
			p.Op = "pattern"
		} else {
			p.Op = action
		}
		d.editingPattern = false
		return d.withAlternatives([]PropertyPredicate{p})
	case "pattern", "enterPattern":
		return d.startPattern()
	case "groupTransform":
		return d.cycleGroupTransform()
	case "groupCollapsed":
		d.groupCollapsed = !d.groupCollapsed
		return d
	case "exitPattern":
		d.editingPattern = false
		return d
	case "match", "presence":
		if d.mode != QueryFilter || d.fieldType(d.configField()) != "text" {
			return d
		}
		p := d.textPredicate()
		if action == "match" {
			p = p.nextOperator()
		} else {
			switch p.Op {
			case "empty":
				p.Op = "nonempty"
			case "nonempty":
				p.Op = "pattern"
			default:
				p.Op = "empty"
			}
		}
		return d.withAlternatives([]PropertyPredicate{p})
	case "value":
		rule := d.rules[d.row]
		p := d.choicePredicate(rule.Field, value, false)
		alternatives := toggleQueryItem(rule.Alternatives, p)
		if d.fieldType(rule.Field) == "toggle" && !slices.Contains(rule.Alternatives, p) {
			alternatives = []PropertyPredicate{p}
		}
		return d.withAlternatives(alternatives)
	}
	return d
}

func (d QueryDraft) textPredicate() PropertyPredicate {
	if d.row >= 0 && d.row < len(d.rules) && len(d.rules[d.row].Alternatives) > 0 {
		return d.rules[d.row].Alternatives[0]
	}
	return PropertyPredicate{Op: "pattern"}
}

func (d QueryDraft) keepVisibility(option ChoiceOption) bool {
	if d.terms != "" {
		return queryTermsMatch(d.terms, option.Value, option.Label)
	}
	badges := d.Badges()
	return len(badges) > 0 && badges[d.badge].Value == option.Value
}

func (d QueryDraft) reorder(delta int) QueryDraft {
	next := d.row + delta
	if next < 0 || next >= d.configCount() {
		return d
	}
	switch d.mode {
	case QuerySort:
		d.sort = slices.Clone(d.sort)
		d.sort[d.row], d.sort[next] = d.sort[next], d.sort[d.row]
	case QueryGroup:
		if d.row >= len(d.groups) || next >= len(d.groups) {
			return d
		}
		d.groups = slices.Clone(d.groups)
		d.groups[d.row], d.groups[next] = d.groups[next], d.groups[d.row]
	default:
		return d
	}
	d.row = next
	return d
}

func groupExprUsesField(expr, name string) bool {
	_, field := ParseGroupExpr(expr)
	return field == name
}

func (d QueryDraft) isDateField(name string) bool {
	field, found := d.sourceField(name)
	if !found {
		field.Name = name
	}
	return IsDateField(field)
}

func (d QueryDraft) groupOptions(row int) []QueryOption {
	expr := d.groups[row]
	fn, field := ParseGroupExpr(expr)
	label := expr
	if label == "" {
		label = "Expression"
	}
	out := []QueryOption{
		{Label: "↑", action: "raise"},
		{Label: "↓", action: "lower"},
		{Label: label, InputLabel: "Expression", action: "pattern"},
	}
	if d.isDateField(field) {
		if fn == "" {
			fn = "exact"
		}
		out = append(out, QueryOption{Label: fn, action: "groupTransform"})
	}
	return out
}

// GroupTransformAvailable reports whether the focused config row can cycle a transform.
func (d QueryDraft) GroupTransformAvailable() bool {
	return d.mode == QueryGroup && d.zone == QueryConfig && d.isDateField(d.configField())
}

// GroupTransformFocused reports whether the transform pill is focused.
func (d QueryDraft) GroupTransformFocused() bool {
	return d.slot == queryTransformSlot && d.GroupTransformAvailable()
}

// GroupCollapseFocused reports whether the Collapse toggle row is focused.
func (d QueryDraft) GroupCollapseFocused() bool {
	return d.mode == QueryGroup && d.zone == QueryConfig && d.row == len(d.groups)
}

func (d QueryDraft) cycleGroupTransform() QueryDraft {
	if !d.GroupTransformAvailable() {
		return d
	}
	fn, field := ParseGroupExpr(d.groups[d.row])
	if fn == "" {
		fn = "exact"
	}
	next := (slices.Index(groupTransforms[:], fn) + 1) % len(groupTransforms)
	return d.withGroupExpr(FormatGroupExpr(groupTransforms[next], field))
}

func (d QueryDraft) withGroupExpr(expr string) QueryDraft {
	d.groups = slices.Clone(d.groups)
	d.groups[d.row] = expr
	return d
}
