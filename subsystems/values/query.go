package values

import (
	"slices"
	"strings"
	"unicode"
)

// QueryMode selects the part of a collection query being edited.
type QueryMode string

const (
	QueryFilter QueryMode = "f"
	QuerySort   QueryMode = "s"
	QueryGroup  QueryMode = "g"
	QueryShow   QueryMode = "v"
)

type QueryZone int

const (
	QueryInput QueryZone = iota
	QueryBadges
	QueryConfig
)

// QueryDraft holds a detached, editable collection query and its focus.
type QueryDraft struct {
	mode                  QueryMode
	showInputBar          bool
	zone                  QueryZone
	terms                 string
	termInput             TextInput
	patternInput          TextInput
	actionHint            string
	skipColon             bool
	badgeCols             int
	badge                 int
	row                   int
	slot                  int
	editingPattern        bool
	source                RecordSet
	base                  FilterSpec
	fields                []Field
	visibility            []ChoiceOption
	defaultCols           []string
	resetFilter           bool
	defaultRules          []FilterRule
	defaultSort           []SortRule
	defaultGroups         []string
	defaultGroupCollapsed bool
	sections              bool
	rules                 []FilterRule
	sort                  []SortRule
	groups                []string
	groupCollapsed        bool
	hidden                []string
	shown                 []string
	optionCache           map[string][]QueryOption
	archiveCounts         map[string]int

	editPresetLinks bool
	linkedPresetIDs []string
	sharePresets    bool
	presetIDs       []string
	presetSelection bool

	groupConfigAfterBadges bool
}

func (n Nav) QueryDraft(mode QueryMode, defaults []string, showInputBar bool) (QueryDraft, error) {
	source, fields, err := n.queryDraftSource()
	if err != nil {
		return QueryDraft{}, err
	}
	fields = n.queryDraftFields(fields)
	d := QueryDraft{mode: mode, showInputBar: showInputBar, badgeCols: 4, source: source, base: n.filter.WithRules(nil), fields: fields,
		rules: n.Filter().Rules(), sort: n.SortRules(), groups: n.GroupFields(), groupCollapsed: n.GroupCollapsed(),
		defaultRules: n.withLinkedRules(n.defaultRules, n.defaultPresets), defaultSort: n.defaultSort, defaultGroups: n.defaultGroups, defaultGroupCollapsed: n.defaultGroupCollapsed, editPresetLinks: true}
	for _, link := range n.presetLinks {
		if slices.Contains(n.activePresets, link.id) && !slices.ContainsFunc(n.filter.rules, func(rule FilterRule) bool { return rule.Field == link.rule.Field }) {
			d.linkedPresetIDs = append(d.linkedPresetIDs, link.id)
		}
	}
	if n.collectionQuery != nil && source.TotalItems() > source.Len() {
		active, err := n.collectionQuery.load((FilterSpec{}).WithRules([]FilterRule{EqualRule("archiveStatus", "active")}), nil, NewPagination(1, 1))
		if err != nil {
			return QueryDraft{}, err
		}
		d.archiveCounts = map[string]int{"active": active.TotalItems(), "archived": source.TotalItems() - active.TotalItems()}
	}
	if !validQueryMode(d.mode) {
		d.mode = QueryFilter
	}
	if n.HasSections() {
		d.visibility = n.SectionOptions()
		d.sections = len(d.visibility) > 0
		d.hidden = n.HiddenSections()
	} else {
		if len(defaults) == 0 {
			defaults = n.TableColumns()
			if len(defaults) == 0 {
				defaults = fieldNames(fields)
			}
		}
		d.defaultCols = slices.Clone(defaults)
		for _, name := range mergeColumns(defaults, d.fields, n.shownColumns) {
			d.visibility = append(d.visibility, ChoiceOption{Value: name, Label: name})
			if !n.isColumnVisible(name, defaults) {
				d.hidden = append(d.hidden, name)
			}
		}
	}
	return d.commitMode().refreshOptionCache(), nil
}

func validQueryMode(mode QueryMode) bool {
	return mode == QueryFilter || mode == QuerySort || mode == QueryGroup || mode == QueryShow
}

func (d QueryDraft) Mode() QueryMode { return d.mode }
func (d QueryDraft) Zone() QueryZone { return d.zone }

// ActionHint describes the actions available while editing badge filter text.
func (d QueryDraft) ActionHint() string { return d.actionHint }

func (d QueryDraft) ShowInputBar() bool      { return d.showInputBar }
func (d QueryDraft) Filtering() bool         { return d.terms != "" }
func (d QueryDraft) Terms() string           { return d.terms }
func (d QueryDraft) BadgeIndex() int         { return d.badge }
func (d QueryDraft) ConfigIndex() (int, int) { return d.row, d.slot }
func (d QueryDraft) GroupCollapsed() bool    { return d.groupCollapsed }
func (d QueryDraft) EditingPattern() bool    { return d.editingPattern && d.PatternFocused() }

// ConfigBeforeBadges reports the visual order of the editor's two browse zones.
func (d QueryDraft) ConfigBeforeBadges() bool {
	return d.mode == QueryGroup && !d.groupConfigAfterBadges && d.configCount() > 0
}

func (d QueryDraft) PatternFocused() bool {
	return d.zone == QueryConfig && d.slot == queryTextSlot && d.canEditText()
}

func (d QueryDraft) canEditText() bool {
	switch d.mode {
	case QueryFilter:
		return d.fieldType(d.configField()) == "text"
	case QueryGroup:
		return d.row < len(d.groups)
	default:
		return false
	}
}

func (d QueryDraft) PatternText() string {
	if !d.PatternFocused() {
		return ""
	}
	if d.mode == QueryGroup {
		return d.groups[d.row]
	}
	return d.textPredicate().Value
}

// PatternPlaceholder returns the inline text control's operand hint.
func (d QueryDraft) PatternPlaceholder() string {
	if d.mode == QueryGroup {
		return "field or function(field)"
	}
	return d.textPredicate().operator().hint
}

func (d QueryDraft) startPattern() QueryDraft {
	if d.zone != QueryConfig || !d.canEditText() {
		return d
	}
	d.slot, d.editingPattern = queryTextSlot, true
	d.patternInput = TextInput{}
	if d.mode == QueryFilter {
		return d.withAlternatives([]PropertyPredicate{d.textPredicate().withOperand()})
	}
	return d
}

func (d QueryDraft) Count(mode QueryMode) int {
	switch mode {
	case QuerySort:
		return len(d.sort)
	case QueryGroup:
		return len(d.groups)
	case QueryShow:
		return len(d.hidden)
	default:
		return len(d.rules)
	}
}

func (d QueryDraft) Summary(mode QueryMode) string {
	var labels []string
	switch mode {
	case QueryFilter:
		for _, rule := range d.rules {
			var comparisons []string
			for _, p := range rule.Alternatives {
				p = p.normalizedOperator()
				if p.richOperator() {
					p.Field = rule.Field
					comparisons = append(comparisons, FormatFilterPredicate(p))
				}
			}
			if len(comparisons) == 0 {
				labels = append(labels, rule.Field)
			} else {
				labels = append(labels, strings.Join(comparisons, " OR "))
			}
		}
	case QuerySort:
		for _, rule := range d.sort {
			label := "↑ " + rule.Field
			if rule.Desc {
				label = "↓ " + rule.Field
			}
			labels = append(labels, label)
		}
	case QueryGroup:
		labels = slices.Clone(d.groups)
		if d.groupCollapsed {
			labels = append(labels, "collapsed")
		}
	case QueryShow:
		labels = d.hidden
	}
	return strings.Join(labels, ", ")
}

func (d QueryDraft) VisibleCount() int {
	visible := 0
	for _, choice := range d.visibility {
		if !slices.Contains(d.hidden, choice.Value) {
			visible++
		}
	}
	return visible
}

func (d QueryDraft) Type(name string) string { return d.fieldType(name) }

func (d QueryDraft) fieldType(name string) string {
	for _, field := range d.fields {
		if field.Name == name {
			return queryFieldType(field)
		}
	}
	return ""
}

func queryFieldType(field Field) string {
	switch {
	case field.Kind == FieldBool || len(field.Choices) == 2:
		return "toggle"
	case field.IsChoice():
		return "choice"
	default:
		return "text"
	}
}

func queryTermsMatch(terms, name, label string) bool {
	if terms == "" {
		return true
	}
	for _, term := range strings.Split(terms, ",") {
		if term != "" {
			match := textMatcher(term, MatchFuzzy)
			if match(name) || match(label) {
				return true
			}
		}
	}
	return strings.Trim(terms, ",") == ""
}

func (d QueryDraft) Badges() []ChoiceOption {
	var out []ChoiceOption
	if d.mode == QueryShow {
		for _, choice := range d.visibility {
			if queryTermsMatch(d.terms, choice.Value, choice.Label) {
				out = append(out, choice)
			}
		}
		return out
	}
	for _, kind := range []string{"toggle", "choice", "text"} {
		start := len(out)
		for _, field := range d.fields {
			if queryFieldType(field) == kind && queryTermsMatch(d.terms, field.Name, field.Label) {
				label := field.Label
				if label == "" {
					label = field.Name
				}
				out = append(out, ChoiceOption{Value: field.Name, Label: label, Tone: field.Tone})
			}
		}
		slices.SortFunc(out[start:], func(a, b ChoiceOption) int {
			if order := strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)); order != 0 {
				return order
			}
			return strings.Compare(a.Value, b.Value)
		})
	}
	return out
}

func (d QueryDraft) Selected(name string) bool {
	switch d.mode {
	case QuerySort:
		return slices.ContainsFunc(d.sort, func(rule SortRule) bool { return rule.Field == name })
	case QueryGroup:
		return slices.ContainsFunc(d.groups, func(expr string) bool { return groupExprUsesField(expr, name) })
	case QueryShow:
		return !slices.Contains(d.hidden, name)
	default:
		return d.ruleIndex(name) >= 0
	}
}

func (d QueryDraft) ruleIndex(name string) int {
	return slices.IndexFunc(d.rules, func(rule FilterRule) bool { return rule.Field == name })
}

func (d QueryDraft) toggleBadge(name string) QueryDraft {
	switch d.mode {
	case QueryShow:
		d.hidden = toggleQueryItem(d.hidden, name)
	case QuerySort:
		index := slices.IndexFunc(d.sort, func(rule SortRule) bool { return rule.Field == name })
		if index < 0 {
			d.sort = append(slices.Clone(d.sort), SortRule{Field: name})
		} else {
			d.sort = slices.Delete(slices.Clone(d.sort), index, index+1)
		}
	case QueryGroup:
		d.groups = slices.Clone(d.groups)
		if d.Selected(name) {
			d.groups = slices.DeleteFunc(d.groups, func(expr string) bool { return groupExprUsesField(expr, name) })
		} else {
			fn := ""
			if d.isDateField(name) {
				fn = groupTransforms[0]
			}
			d.groups = append(d.groups, FormatGroupExpr(fn, name))
		}
	default:
		if index := d.ruleIndex(name); index >= 0 {
			d.rules = slices.Delete(slices.Clone(d.rules), index, index+1)
		} else {
			rule := FilterRule{Field: name}
			if d.fieldType(name) == "text" {
				rule.Alternatives = []PropertyPredicate{{Op: "pattern"}}
			}
			d.rules = append(slices.Clone(d.rules), rule)
		}
		d = d.refreshOptionCache()
	}
	d.editingPattern = false
	return d.clamp()
}

func toggleQueryItem[T comparable](items []T, item T) []T {
	copy := slices.Clone(items)
	if i := slices.Index(copy, item); i >= 0 {
		return slices.Delete(copy, i, i+1)
	}
	return append(copy, item)
}

func (d QueryDraft) configField() string {
	switch d.mode {
	case QueryFilter:
		if d.row < len(d.rules) {
			return d.rules[d.row].Field
		}
	case QuerySort:
		if d.row < len(d.sort) {
			return d.sort[d.row].Field
		}
	case QueryGroup:
		if d.row < len(d.groups) {
			_, field := ParseGroupExpr(d.groups[d.row])
			return field
		}
	}
	return ""
}

func (d QueryDraft) configCount() int {
	switch d.mode {
	case QueryShow:
		return 1
	case QueryGroup:
		return len(d.groups) + 1
	default:
		return d.Count(d.mode)
	}
}

func (d QueryDraft) clamp() QueryDraft {
	d.badge = max(0, min(d.badge, len(d.Badges())-1))
	d.row = max(0, min(d.row, d.configCount()-1))
	d.slot = max(0, d.slot)
	if d.showInputBar && d.zone == QueryConfig && d.configCount() == 0 {
		d.zone = QueryBadges
		if len(d.Badges()) == 0 {
			d.zone = QueryInput
		}
	}
	if !d.PatternFocused() {
		d.editingPattern = false
	}
	return d
}

// TextEditor projects the same cursor state used by query editing actions.
func (d QueryDraft) TextEditor(id, label string, pattern bool) TextInput {
	editor, value := d.termInput, d.terms
	if pattern {
		editor, value = d.patternInput, d.PatternText()
	}
	if editor.Value() != value {
		editor = NewTextInput(id, label, value, "insert", nil, nil)
	}
	editor.id, editor.label, editor.mode = id, label, "insert"
	return editor
}

func (d QueryDraft) updateTextEditor(edit func(TextInput) TextInput) QueryDraft {
	if d.EditingPattern() {
		before := d.TextEditor("", "", true)
		d.patternInput = edit(before)
		if d.patternInput.Value() == before.Value() {
			return d
		}
		if d.mode == QueryGroup {
			return d.withGroupExpr(d.patternInput.Value())
		}
		p := d.textPredicate().withOperand()
		p.Value = d.patternInput.Value()
		return d.withAlternatives([]PropertyPredicate{p})
	}
	if d.zone != QueryInput {
		return d
	}
	before := d.TextEditor("", "", false)
	d.termInput = edit(before)
	d.terms = d.termInput.Value()
	if d.terms == before.Value() {
		return d
	}
	d.skipColon = false
	return d.clamp()
}

func (d QueryDraft) editText(text string, backspace bool) QueryDraft {
	if backspace {
		d.skipColon = false
		return d.updateTextEditor(TextInput.Backspace)
	}
	if d.EditingPattern() {
		return d.updateTextEditor(func(input TextInput) TextInput { return input.Insert(text) })
	}
	if d.zone != QueryInput {
		return d
	}
	editor := d.TextEditor("", "", false)
	for _, ch := range text {
		if unicode.IsSpace(ch) {
			continue
		}
		if !d.showInputBar {
			editor = editor.Insert(string(ch))
			continue
		}
		if d.skipColon {
			d.skipColon = false
			if ch == ':' {
				continue
			}
		}
		if ch == '#' {
			editor = editor.Clear().Insert("#")
			continue
		}
		mode := QueryMode(strings.ToLower(string(ch)))
		if strings.HasSuffix(editor.Value(), "#") && editor.Cursor() == len([]rune(editor.Value())) && validQueryMode(mode) {
			d.mode, d.badge, d.row, d.slot, d.skipColon = mode, 0, 0, 0, true
			editor = editor.Clear()
		} else {
			editor = editor.Insert(string(ch))
		}
	}
	d.termInput, d.terms = editor, editor.Value()
	d.editingPattern = false
	return d.clamp()
}

func (d QueryDraft) switchMode(mode QueryMode) QueryDraft {
	if !validQueryMode(mode) || mode == d.mode {
		return d
	}
	d.mode, d.badge, d.row, d.slot, d.editingPattern = mode, 0, 0, 0, false
	return d.clamp()
}

func (d QueryDraft) enterFilter() QueryDraft {
	d.zone, d.skipColon, d.editingPattern = QueryInput, false, false
	return d
}

func (d QueryDraft) clearFilter() QueryDraft {
	d.terms, d.skipColon, d.termInput = "", false, TextInput{}
	return d.exitInput()
}

func (d QueryDraft) exitInput() QueryDraft {
	if d.zone != QueryInput {
		return d
	}
	d.zone, d.skipColon, d.editingPattern = QueryBadges, false, false
	if d.showInputBar && len(d.Badges()) == 0 && d.configCount() > 0 {
		d.zone = QueryConfig
	}
	return d.clamp()
}

func (d QueryDraft) moveZone(delta int) QueryDraft {
	if delta == 0 {
		return d
	}
	d.editingPattern = false
	switch {
	case !d.showInputBar && d.zone == QueryInput:
		return d.exitInput()
	case !d.showInputBar && d.zone == QueryConfig:
		d.zone = QueryBadges
	case delta > 0 && d.zone == QueryInput:
		if len(d.Badges()) > 0 {
			d.zone = QueryBadges
		} else if d.configCount() > 0 {
			d.zone = QueryConfig
		}
	case d.zone == QueryBadges && (!d.showInputBar || delta > 0 && d.configCount() > 0):
		d.zone, d.slot = QueryConfig, 0
		badges := d.Badges()
		if d.mode != QueryShow && d.badge < len(badges) {
			selected := badges[d.badge].Value
			for row := 0; row < d.configCount(); row++ {
				test := d
				test.row = row
				if test.configField() == selected {
					d.row = row
					break
				}
			}
		}
	case delta < 0 && d.zone == QueryConfig && len(d.Badges()) > 0:
		d.zone = QueryBadges
	case delta < 0 && d.showInputBar:
		d.zone = QueryInput
	}
	return d.clamp()
}

func (d QueryDraft) withAlternatives(alternatives []PropertyPredicate) QueryDraft {
	d.rules = slices.Clone(d.rules)
	d.rules[d.row].Alternatives = alternatives
	return d.refreshOptionCache()
}

func (d QueryDraft) toggleLogic() QueryDraft {
	if d.mode == QueryFilter && d.configField() != "" {
		d.rules = slices.Clone(d.rules)
		d.rules[d.row].Or = !d.rules[d.row].Or
		d = d.refreshOptionCache()
	}
	return d
}

func (d QueryDraft) move(delta int, axis string) QueryDraft {
	d.editingPattern = false
	switch d.zone {
	case QueryInput:
		if axis == "row" && delta > 0 {
			switch {
			case d.ConfigBeforeBadges():
				d = d.enterConfig(0, false)
			case len(d.Badges()) > 0:
				d.zone, d.badge = QueryBadges, 0
			case d.configCount() > 0:
				d = d.enterConfig(0, false)
			}
		}
	case QueryBadges:
		d = d.moveBadges(delta, axis)
	case QueryConfig:
		d = d.moveConfig(delta, axis)
	}
	d.editingPattern = false
	return d.clamp()
}

// QueryBadgeRow holds one visual row of badge indices within a field-type group.
type QueryBadgeRow struct {
	Group   string
	Indices []int
}

func (d QueryDraft) badgeColumns() int {
	if d.badgeCols > 0 {
		return d.badgeCols
	}
	return 4
}

// BadgeRows partitions badge indices into the visual rows rendered by the UI.
func (d QueryDraft) BadgeRows(cols int) []QueryBadgeRow {
	cols = max(1, cols)
	badges := d.Badges()
	var rows []QueryBadgeRow
	previous := ""
	var current []int
	flush := func() {
		if len(current) == 0 {
			return
		}
		rows = append(rows, QueryBadgeRow{Group: previous, Indices: current})
		current = nil
	}
	for i, badge := range badges {
		group := d.fieldType(badge.Value)
		if d.mode == QueryShow {
			group = ""
		}
		if group != previous {
			flush()
			previous = group
		}
		if len(current) == cols {
			flush()
		}
		current = append(current, i)
	}
	flush()
	return rows
}

func badgeRowPosition(rows []QueryBadgeRow, index int) (row, col int, ok bool) {
	for r, rowData := range rows {
		if c := slices.Index(rowData.Indices, index); c >= 0 {
			return r, c, true
		}
	}
	return 0, 0, false
}

func (d QueryDraft) moveBadges(delta int, axis string) QueryDraft {
	badges := d.Badges()
	if axis != "row" {
		if len(badges) > 0 {
			d.badge = max(0, min(d.badge+delta, len(badges)-1))
		}
		return d
	}
	rows := d.BadgeRows(d.badgeColumns())
	if len(rows) == 0 {
		if delta > 0 && d.configCount() > 0 && !d.ConfigBeforeBadges() {
			return d.enterConfig(0, false)
		}
		if delta < 0 && d.ConfigBeforeBadges() {
			return d.enterConfig(0, true)
		}
		if delta < 0 && d.showInputBar {
			d.zone = QueryInput
		}
		return d
	}
	rowIdx, col, ok := badgeRowPosition(rows, d.badge)
	if !ok {
		rowIdx, col = 0, 0
	}
	if delta > 0 {
		if rowIdx+1 < len(rows) {
			next := rows[rowIdx+1].Indices
			d.badge = next[min(col, len(next)-1)]
		} else if d.configCount() > 0 && !d.ConfigBeforeBadges() {
			return d.enterConfig(col, false)
		}
		return d
	}
	if delta < 0 {
		if rowIdx > 0 {
			prev := rows[rowIdx-1].Indices
			d.badge = prev[min(col, len(prev)-1)]
		} else if d.ConfigBeforeBadges() {
			return d.enterConfig(col, true)
		} else if d.showInputBar {
			d.zone = QueryInput
		}
	}
	return d
}

func (d QueryDraft) enterConfig(col int, bottom bool) QueryDraft {
	configs := d.Configuration()
	d.zone, d.row, d.slot = QueryConfig, 0, 0
	if len(configs) == 0 {
		return d
	}
	if bottom {
		d.row = len(configs) - 1
	}
	config := configs[d.row]
	last := len(config.Options) - 1
	if last < 0 {
		return d
	}
	start := 0
	if bottom {
		start = (last / config.PerRow()) * config.PerRow()
	}
	d.slot = start + min(col, min(config.PerRow()-1, last-start))
	return d
}

func (d QueryDraft) moveConfig(delta int, axis string) QueryDraft {
	configs := d.Configuration()
	if len(configs) == 0 {
		if axis == "row" && delta < 0 {
			return d.enterBadges(0, true)
		}
		return d
	}
	opts := configs[d.row].Options
	if axis != "row" {
		if len(opts) > 0 {
			d.slot = max(0, min(d.slot+delta, len(opts)-1))
		}
		return d
	}
	perRow := configs[d.row].PerRow()
	slot := 0
	if len(opts) > 0 {
		slot = max(0, min(d.slot, len(opts)-1))
	}
	subRow := slot / perRow
	col := slot % perRow
	subRows := max(1, (len(opts)+perRow-1)/perRow)
	if delta > 0 {
		if subRow+1 < subRows {
			d.slot = min((subRow+1)*perRow+col, len(opts)-1)
		} else if d.row+1 < len(configs) {
			d.row++
			next := configs[d.row]
			if len(next.Options) == 0 {
				d.slot = 0
			} else {
				firstRowLen := min(next.PerRow(), len(next.Options))
				d.slot = max(0, min(col, firstRowLen-1))
			}
		} else if d.ConfigBeforeBadges() && len(d.Badges()) > 0 {
			return d.enterBadges(col, false)
		}
		return d
	}
	if delta < 0 {
		if subRow > 0 {
			d.slot = (subRow-1)*perRow + col
		} else if d.row > 0 {
			d.row--
			prev := configs[d.row]
			if len(prev.Options) == 0 {
				d.slot = 0
			} else {
				prevPerRow := prev.PerRow()
				prevLastRowStart := ((len(prev.Options) - 1) / prevPerRow) * prevPerRow
				d.slot = min(prevLastRowStart+col, len(prev.Options)-1)
			}
		} else if !d.ConfigBeforeBadges() {
			return d.enterBadges(col, true)
		} else if d.showInputBar || d.Filtering() {
			d.zone = QueryInput
		}
	}
	return d
}

func (d QueryDraft) enterBadges(col int, bottom bool) QueryDraft {
	rows := d.BadgeRows(d.badgeColumns())
	d.zone = QueryBadges
	if len(rows) == 0 {
		if d.showInputBar {
			d.zone = QueryInput
		}
		return d
	}
	row := rows[0].Indices
	if bottom {
		row = rows[len(rows)-1].Indices
	}
	d.badge = row[min(max(0, col), len(row)-1)]
	return d
}

func (d QueryDraft) toggle() QueryDraft {
	switch d.zone {
	case QueryBadges:
		badges := d.Badges()
		if len(badges) > 0 {
			return d.toggleBadge(badges[d.badge].Value)
		}
	case QueryConfig:
		return d.selectConfigOption()
	}
	return d
}

func (d QueryDraft) commitMode() QueryDraft {
	d.zone, d.terms, d.badge, d.skipColon, d.editingPattern = QueryBadges, "", 0, false, false
	d.termInput = TextInput{}
	if d.showInputBar {
		d.zone = QueryInput
	}
	return d
}

func (d QueryDraft) resetMode() QueryDraft {
	switch d.mode {
	case QuerySort:
		d.sort = slices.Clone(d.defaultSort)
	case QueryGroup:
		d.groups = slices.Clone(d.defaultGroups)
		d.groupCollapsed = d.defaultGroupCollapsed
	case QueryShow:
		d.hidden = d.defaultHidden()
	default:
		d.base, d.resetFilter = FilterSpec{}, true
		d.rules = (FilterSpec{}).WithRules(d.defaultRules).rules
		d = d.refreshOptionCache()
	}
	d.row, d.slot, d.editingPattern = 0, 0, false
	return d.clamp()
}

func (d QueryDraft) resetAll() QueryDraft {
	d.base, d.resetFilter = FilterSpec{}, true
	d.rules = (FilterSpec{}).WithRules(d.defaultRules).rules
	d.sort = slices.Clone(d.defaultSort)
	d.groups = slices.Clone(d.defaultGroups)
	d.groupCollapsed = d.defaultGroupCollapsed
	d.hidden = d.defaultHidden()
	d.row, d.slot, d.editingPattern = 0, 0, false
	return d.refreshOptionCache().clamp()
}

func (d QueryDraft) defaultHidden() []string {
	if d.sections || len(d.defaultCols) == 0 {
		return nil
	}
	var hidden []string
	for _, choice := range d.visibility {
		if !slices.Contains(d.defaultCols, choice.Value) {
			hidden = append(hidden, choice.Value)
		}
	}
	return hidden
}

func (d QueryDraft) columnVisibilityDelta() (hidden, shown []string) {
	if len(d.defaultCols) == 0 && len(d.visibility) == 0 {
		return slices.Clone(d.hidden), slices.Clone(d.shown)
	}
	for _, col := range d.defaultCols {
		if slices.Contains(d.hidden, col) {
			hidden = append(hidden, col)
		}
	}
	for _, choice := range d.visibility {
		if !slices.Contains(d.defaultCols, choice.Value) && !slices.Contains(d.hidden, choice.Value) {
			shown = append(shown, choice.Value)
		}
	}
	return hidden, shown
}
