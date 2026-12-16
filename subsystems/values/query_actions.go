package values

import (
	"fmt"
	"maps"
	"slices"
)

func (r Region) Query() (QueryDraft, bool) {
	if r.query == nil {
		return QueryDraft{}, false
	}
	return *r.query, true
}

// WithQueryActionHint attaches the active input's shortcuts to the query draft.
func (r Region) WithQueryActionHint(hint string) Region {
	if r.query != nil {
		draft := *r.query
		draft.actionHint = hint
		r.query = &draft
	}
	return r
}

func (r Region) openCollectionQuery(rs RunState, args Args) RunState {
	loader := rs.Screen().Top().Page().Loader()
	if loader == nil {
		return rs.Fail(fmt.Errorf("collection query requires a page loader"))
	}
	page, err := loader.Open(Route{View: args.String("page", "")})
	if err != nil {
		return rs.Fail(err)
	}
	settings := page.Settings()
	queryShowInputBar := settings != nil && settings.Bool("query.showInputBar", false)
	draft, err := r.nav.QueryDraft(QueryMode(args.String("mode", "")), r.DefaultColumns(), queryShowInputBar)
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(editor Region) Region {
		draft.badgeCols = max(1, Args(editor.viewParams).Int("badgeColumns", 4))
		draft.groupConfigAfterBadges = settings != nil && !settings.Bool("query.groupConfigBeforeBadges", true)
		editor.query = &draft
		editor.queryTarget = r.ID()
		return editor
	})
	return rs.WithScreen(rs.Screen().Push(page))
}

// DefaultColumns returns the columns that start visible before user visibility edits.
func (r Region) DefaultColumns() []string {
	if columns := Args(r.viewParams).Strings("columns"); len(columns) > 0 {
		return columns
	}
	if len(r.columns) > 0 {
		return r.Columns()
	}
	return r.nav.TableColumns()
}

// QueryColumns returns the full column universe: configured default columns first,
// followed by every remaining declared, universal, and extra property on the source.
func (r Region) QueryColumns() []string {
	_, fields, err := r.nav.queryDraftSource()
	if err != nil {
		fields = r.nav.mountedFields
	}
	return mergeColumns(r.DefaultColumns(), fields, r.nav.shownColumns)
}

func mergeColumns(defaults []string, fields []Field, extra []string) []string {
	out := make([]string, 0, len(defaults)+len(fields)+len(extra))
	seen := make(map[string]bool, len(defaults)+len(fields)+len(extra))
	add := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	for _, col := range defaults {
		add(col)
	}
	for _, field := range fields {
		add(field.Name)
	}
	for _, col := range extra {
		add(col)
	}
	return out
}

// TableColumns returns the collection's default data columns, without chrome.
func (n Nav) TableColumns() []string {
	source := n.items
	if n.querySource != nil {
		source = *n.querySource
	}
	if record, ok := source.First(); ok && len(record.Schema().DefaultColumns) > 0 {
		return slices.Clone(record.Schema().DefaultColumns)
	}
	if n.collectionQuery != nil {
		return fieldNames(n.mountedFields)
	}
	return fieldNames(source.AllFields())
}

func fieldNames(fields []Field) []string {
	columns := make([]string, len(fields))
	for i, field := range fields {
		columns[i] = field.Name
	}
	return columns
}

func (n Nav) isColumnVisible(column string, defaults []string) bool {
	if slices.Contains(defaults, column) {
		return !slices.Contains(n.hiddenColumns, column)
	}
	return slices.Contains(n.shownColumns, column)
}

// VisibleColumns returns the columns currently shown: default columns minus
// hiddenColumns, followed by any non-default columns enabled in shownColumns.
func (n Nav) VisibleColumns(defaults []string) []string {
	out := make([]string, 0, len(defaults)+len(n.shownColumns))
	seen := make(map[string]bool, len(defaults)+len(n.shownColumns))
	for _, column := range defaults {
		if seen[column] || slices.Contains(n.hiddenColumns, column) {
			continue
		}
		seen[column] = true
		out = append(out, column)
	}
	for _, column := range n.shownColumns {
		if seen[column] || slices.Contains(n.hiddenColumns, column) {
			continue
		}
		seen[column] = true
		out = append(out, column)
	}
	return out
}

func (r Region) queryCapabilities() []Capability {
	caps := []Capability{
		r.collectionCapability("query.edit", "edit query", Region.editCollectionQuery),
		{Name: "query.apply", Hint: "apply query", Owner: r.Ref(), Apply: r.applyCollectionQuery},
	}
	if r.query.Filtering() {
		caps = append(caps, r.collectionCapability("query.clearFilter", "clear badge filter", func(r Region, _ Args) Region {
			return r.editCollectionQuery(Args{"action": "clearFilter"})
		}))
	}
	if r.query.Zone() == QueryInput || r.query.EditingPattern() {
		editor := r.query.TextEditor(r.ID()+"/input", "", r.query.EditingPattern())
		caps = append(caps, editor.scopedEditingCapabilities(r.Ref())...)
	}
	return caps
}

func (r Region) editCollectionQuery(args Args) Region {
	draft := *r.query
	if _, ok := r.viewParams["badgeColumns"]; ok {
		draft.badgeCols = max(1, Args(r.viewParams).Int("badgeColumns", 4))
	}
	delta := args.Int("by", 1)
	switch args.String("action", "") {
	case "type":
		draft = draft.editText(args.String("text", ""), false)
	case "backspace":
		draft = draft.editText("", true)
	case "focus":
		draft = draft.moveZone(delta)
	case "mode":
		draft = draft.switchMode(QueryMode(args.String("text", "")))
	case "enterFilter":
		draft = draft.enterFilter()
	case "exitInput":
		draft = draft.exitInput()
	case "clearFilter":
		draft = draft.clearFilter()
	case "move":
		draft = draft.move(delta, args.String("axis", ""))
	case "toggle":
		draft = draft.toggle()
	case "commit":
		draft = draft.commitMode()
	case "reset":
		draft = draft.resetMode()
	case "resetAll":
		draft = draft.resetAll()
	default:
		draft = draft.configure(args.String("action", ""), "")
	}
	r.query = &draft
	return r
}

func (r Region) applyCollectionQuery(rs RunState, _ Args) RunState {
	return rs.WithScreen(rs.Screen().Pop().applyCollectionQuery(r.queryTarget, *r.query))
}

func (d QueryDraft) modeSuffix() string {
	switch {
	case d.zone == QueryInput:
		return "-input"
	case d.EditingPattern():
		return "-pattern"
	case d.zone == QueryBadges:
		return "-badges"
	default:
		return "-config"
	}
}

// BindingFacts describes selection, navigation, query, and visual canvas state
// at the region's active focus.
func (r Region) BindingFacts() Map {
	out := r.Facts()
	if r.kind == RegionForm || r.HasViewTrait(ViewTraitDetails) || r.InContainer() {
		maps.Copy(out, r.ContainerFacts())
	}
	record, selected := r.ActiveDetailRecord()
	out["hasVariants"] = selected && record.VariantCount() > 1
	out["hasSelection"] = selected
	window := r.nav.Window()
	out["atTop"], out["atBottom"] = window.AtTop(), window.AtBottom()
	out["onCollapsedGroup"] = r.nav.OnCollapsedGroup()
	out["canCollapseGroup"] = r.nav.CanCollapseGroup()
	out["canToggleGroup"] = r.nav.CanToggleGroup()
	out["onGroupRow"] = r.nav.OnGroupRow()
	out["hasCollapsedGroups"] = r.nav.HasCollapsedGroups()
	if r.onSelect != nil || r.onCommit != nil {
		out["acceptsSelection"] = true
	}
	if r.query != nil {
		if r.query.Zone() == QueryInput || r.query.EditingPattern() {
			editor := r.query.TextEditor("", "", r.query.EditingPattern())
			out["queryTextAfterCursor"] = editor.Cursor() < editor.lineEndIndex()
		}
		out["queryTransformAvailable"] = r.query.GroupTransformAvailable()
		out["queryTransformFocused"] = r.query.GroupTransformFocused()
	}
	if canvas, ok := r.viewParams["canvas"].(LayoutCanvas); ok {
		out["canvasSplitting"] = canvas.InSplitPreview()
		out["canvasLeaves"] = len(canvas.LeafPaths())
	} else if splitting, ok := r.viewParams["canvasSplitting"].(bool); ok {
		out["canvasSplitting"] = splitting
	}
	if r.nested != nil {
		maps.Copy(out, r.nestedFacts())
	}
	return out
}
