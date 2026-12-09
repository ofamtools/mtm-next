// Package ui is the clean-room ui subsystem: it opens Page aggregates from
// routes, mounts them on a Screen and projects a Screen into a ViewTree of
// real ochazuke ViewNodes through two registries of plain adapters (views and
// row decorators). Every adapter is one entry in a registry; callers add their
// own with Register and they take the same path as the built-in ones.
package ui

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// ViewAdapter builds one ochazuke ViewNode tree from a ViewInput.
type ViewAdapter interface {
	Key() string
	Build(in values.ViewInput) (ochazukeui.ViewNode, error)
}

// AdapterFunc adapts a plain function into a ViewAdapter.
type AdapterFunc struct {
	Name string
	Fn   func(in values.ViewInput) (ochazukeui.ViewNode, error)
}

func (a AdapterFunc) Key() string { return a.Name }

func (a AdapterFunc) Build(in values.ViewInput) (ochazukeui.ViewNode, error) { return a.Fn(in) }

// ViewRegistry maps adapter keys ("show", "table", ...) to ViewAdapters.
type ViewRegistry struct {
	adapters   map[string]ViewAdapter
	decorators *DecoratorRegistry
}

// NewViewRegistry returns a registry holding every built-in adapter.
func NewViewRegistry(decorators *DecoratorRegistry) *ViewRegistry {
	if decorators == nil {
		decorators = NewDecoratorRegistry()
	}
	r := &ViewRegistry{adapters: map[string]ViewAdapter{}, decorators: decorators}
	for key, fn := range r.builtins() {
		r.Register(AdapterFunc{Name: key, Fn: fn})
	}
	return r
}

// Register adds or replaces an adapter under its Key.
func (r *ViewRegistry) Register(a ViewAdapter) { r.adapters[a.Key()] = a }

// Lookup returns the adapter registered under key.
func (r *ViewRegistry) Lookup(key string) (ViewAdapter, bool) {
	a, ok := r.adapters[key]
	return a, ok
}

// Keys lists every registered adapter key, sorted.
func (r *ViewRegistry) Keys() []string {
	keys := make([]string, 0, len(r.adapters))
	for k := range r.adapters {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Decorators returns the row decorator registry the adapters use.
func (r *ViewRegistry) Decorators() *DecoratorRegistry { return r.decorators }

// Build runs the adapter registered under key.
func (r *ViewRegistry) Build(key string, in values.ViewInput) (ochazukeui.ViewNode, error) {
	a, ok := r.adapters[key]
	if !ok {
		return ochazukeui.ViewNode{}, fmt.Errorf("ui: no view adapter %q", key)
	}
	node, err := a.Build(in)
	if err == nil && node.Kind == ochazukeui.KindTree {
		if in.Input != nil {
			node = withTreeInput(node, *in.Input)
		}
		node = markTreeSelectionGutter(node, in)
	}
	return node, err
}

type buildFn = func(in values.ViewInput) (ochazukeui.ViewNode, error)

func (r *ViewRegistry) builtins() map[string]buildFn {
	return map[string]buildFn{
		"show":            buildShow,
		"stored_page":     buildStoredPage,
		"record-markdown": buildRecordMarkdown,
		"edit":            buildEdit,
		"object_editor":   buildObjectEditor,
		"list_editor":     buildListEditor,
		"table":           r.buildTable,
		"tree":            r.buildTree,
		"grouped":         r.buildGrouped,
		"tabs":            buildTabs,
		"chips":           buildChips,
		"picker":          buildPicker,
		"query-editor":    buildQueryEditor,
		"sections":        buildSections,
		"markdown":        buildMarkdown,
		"rich":            r.buildRich,
		"cards":           r.buildCards,
		"screen":          buildScreen,
		"confirm":         buildConfirm,
		"help":            buildHelp,
		"inspect":         buildInspect,
		"code":            buildCode,
		"diff":            buildDiff,
		"composer":        buildComposer,
		"toast":           buildToast,
		"theme-samples":   r.buildThemeSamples,
	}
}

// ---- shared input helpers ---------------------------------------------------

func nodeID(in values.ViewInput, key string) string {
	if id, ok := in.Params["id"].(string); ok && id != "" {
		return id
	}
	if in.Record != nil {
		return key + ":" + in.Record.Ref().String()
	}
	return key
}

func param(in values.ViewInput, name, fallback string) string {
	if s, ok := in.Params[name].(string); ok && s != "" {
		return s
	}
	return fallback
}

// inputSet returns the collection a collection adapter draws.
func inputSet(in values.ViewInput) values.RecordSet {
	switch {
	case in.Nav != nil:
		return in.Nav.VisibleItems()
	case in.Set != nil:
		return *in.Set
	case in.Record != nil:
		return values.NewRecordSet([]values.Record{*in.Record}, nil)
	}
	return values.NewRecordSet(nil, nil)
}

// viewportSet returns only the rows a collection adapter has to draw, and
// the cursor's index among them: the Nav's viewport when a Nav is given
// (rows scrolled out of sight are never built), else the whole input set.
func viewportSet(in values.ViewInput) (values.RecordSet, int) {
	if in.Nav != nil {
		return in.Nav.ViewportItems()
	}
	return inputSet(in), 0
}

func viewportOffset(in values.ViewInput) int {
	if in.Nav == nil || in.Nav.Window().Height <= 0 {
		return 0
	}
	return in.Nav.Window().Offset
}

func collectionHeadings(in values.ViewInput, offset, count int) map[int]string {
	if in.Nav == nil || count == 0 {
		return nil
	}
	var headings map[int]string
	start := 0
	for _, group := range in.Nav.Groups() {
		if !in.Nav.GroupExpanded(group.Label) {
			continue
		}
		end := start + group.Items.Len()
		if end > max(start, offset) && start < offset+count {
			if headings == nil {
				headings = map[int]string{}
			}
			headings[max(start-offset, 0)] = group.Label
		}
		start = end
	}
	return headings
}

func searchMatch(in values.ViewInput, index int) bool {
	return in.Nav != nil && in.Nav.Matches(index)
}

// pageFacts returns the pagination facts of the collection in draws and
// its one-line page label ("Page 1/20 · 1,000 total"); nil and "" when
// the collection is not paged.
func pageFacts(in values.ViewInput) (map[string]any, string) {
	var set values.RecordSet
	switch {
	case in.Nav != nil:
		set = in.Nav.Items()
	case in.Set != nil:
		set = *in.Set
	}
	if !set.IsPaged() {
		return nil, ""
	}
	facts := map[string]any{
		"paged": true, "pageNumber": set.PageNumber(), "pageSize": set.PageSize(),
		"totalPages": set.TotalPages(), "totalItems": set.TotalItems(),
		"hasNext": set.HasNext(), "hasPrev": set.HasPrev(),
	}
	label := fmt.Sprintf("Page %d/%d · %s total", set.PageNumber(), max(set.TotalPages(), 1), values.FormatCount(set.TotalItems()))
	return facts, label
}

// NodeBuilder adds properties and facts to a view node, allocating their
// maps on demand.
type NodeBuilder struct {
	node ochazukeui.ViewNode
}

func newNodeBuilder(node ochazukeui.ViewNode) NodeBuilder { return NodeBuilder{node: node} }

// WithProp adds a property.
func (b NodeBuilder) WithProp(key string, v any) NodeBuilder {
	if b.node.Props == nil {
		b.node.Props = map[string]any{}
	}
	b.node.Props[key] = v
	return b
}

// WithFact adds a fact.
func (b NodeBuilder) WithFact(key string, v any) NodeBuilder {
	if b.node.Facts == nil {
		b.node.Facts = map[string]any{}
	}
	b.node.Facts[key] = v
	return b
}

// WithFacts adds a set of facts.
func (b NodeBuilder) WithFacts(facts map[string]any) NodeBuilder {
	for k, v := range facts {
		b = b.WithFact(k, v)
	}
	return b
}

// Node returns the assembled view node.
func (b NodeBuilder) Node() ochazukeui.ViewNode { return b.node }

// withPageFacts adds the pagination facts, subtitle and badge to node.
func withPageFacts(node ochazukeui.ViewNode, in values.ViewInput) ochazukeui.ViewNode {
	facts, label := pageFacts(in)
	if facts == nil {
		return node
	}
	node = newNodeBuilder(node).WithFacts(facts).WithProp("subtitle", label).Node()
	node.Badges = append(node.Badges, ochazukeui.Badge{Text: label, Tone: "muted"})
	return node
}

func inputRecord(in values.ViewInput) (values.Record, error) {
	if in.Record != nil {
		return *in.Record, nil
	}
	if in.Nav != nil {
		if rec, ok := in.Nav.Selected(); ok {
			return rec, nil
		}
	}
	return values.Record{}, fmt.Errorf("ui: view needs a record")
}

func cursor(in values.ViewInput) int {
	if in.Nav != nil {
		return in.Nav.Window().Cursor
	}
	return 0
}

func coreRef(r values.Ref) *core.Ref { return &core.Ref{Kind: r.Kind, ID: r.ID} }

func textNode(id, text, tone string) ochazukeui.ViewNode {
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindText, Tone: tone, Props: map[string]any{"text": text}}
}

func fieldLabel(f values.Field) string {
	if f.Label != "" {
		return f.Label
	}
	return f.Name
}

func fieldNames(fields []values.Field) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.Name
	}
	return out
}

func recordFacts(rec values.Record, extra values.Map) map[string]any {
	facts := map[string]any{"nounKind": rec.Kind(), "fields": len(rec.Fields())}
	for k, v := range extra {
		facts[k] = v
	}
	return facts
}

// ---- record adapters: show / edit / inspect / screen / markdown -------------

// paramTypes maps a Field kind to the form parameter type that edits it.
var paramTypes = map[values.FieldKind]core.ParamType{
	values.FieldText:   core.ParamString,
	values.FieldChoice: core.ParamString,
	values.FieldBool:   core.ParamBool,
	values.FieldRef:    core.ParamRef,
	values.FieldNumber: core.ParamFloat,
	values.FieldTime:   core.ParamString,
	values.FieldList:   core.ParamList,
	values.FieldMulti:  core.ParamList,
	values.FieldObject: core.ParamObject,
}

func paramSpec(f values.Field) core.ParamSpec {
	t, ok := paramTypes[f.Kind]
	if !ok {
		t = core.ParamString
	}
	spec := core.ParamSpec{Name: f.Name, Type: t}
	for _, ch := range f.Choices {
		spec.Enum = append(spec.Enum, ch.Value)
	}
	if f.RefKind != "" {
		spec.RefKinds = []string{f.RefKind}
	}
	return spec
}

func buildEdit(in values.ViewInput) (ochazukeui.ViewNode, error) {
	rec, err := inputRecord(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	fields := rec.Fields()
	specs := make([]core.ParamSpec, 0, len(fields))
	vals := make(map[string]any, len(fields))
	labels := make(map[string]string, len(fields))
	maxLabelW := 0
	for _, f := range fields {
		lbl := humanizeLabel(fieldLabel(f))
		labels[f.Name] = lbl
		maxLabelW = max(maxLabelW, len([]rune(lbl)))
	}
	params := values.Args(in.Params)
	compact := params.Bool("compactCollections", true)
	width := params.Int("width", 0)
	for _, f := range fields {
		spec := paramSpec(f)
		value := f.Value
		switch f.Kind {
		case values.FieldMulti, values.FieldList, values.FieldObject:
			if compact {
				spec.Type, spec.Enum = core.ParamString, nil
				value = f.DisplayText()
			}
		case values.FieldChoice:
			formatted := make([]string, len(spec.Enum))
			for i, opt := range spec.Enum {
				formatted[i] = formatEditChoice(opt)
			}
			if shouldUseCompactEditPicker(formatted, width, maxLabelW) {
				count := len(formatted)
				spec.Type, spec.Enum = core.ParamString, nil
				display := formatEditChoice(f.DisplayText())
				if display == "" {
					display = "—"
				}
				value = fmt.Sprintf("%s ▾  (Enter to pick from %d)", display, count)
			} else {
				spec.Enum = formatted
				if s, ok := value.(string); ok {
					value = formatEditChoice(s)
				}
			}
		case values.FieldTime:
			if t, ok := value.(time.Time); ok {
				value = t.Format("2006-01-02 15:04")
			} else {
				value = formatShowValue(f, f.DisplayText())
			}
		case values.FieldText:
			// Choices on text fields are suggestions for the picker.
			spec.Enum = nil
			if s, ok := value.(string); ok {
				value = formatShowValue(f, s)
			}
		}
		if spec.Type != core.ParamBool && len(spec.Enum) == 0 && isEmptyEditValue(value) {
			spec.Description = "—"
		}
		specs = append(specs, spec)
		vals[f.Name] = value
	}
	id := nodeID(in, "edit")
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindForm, Ref: coreRef(rec.Ref()), Title: "Edit " + rec.Title(),
		Focusable: true, Facts: recordFacts(rec, nil),
		Props: map[string]any{"fields": specs, "values": vals, "labels": labels, "active": params.Int("active", 0), "editing": false, "submitLabel": editSubmitLabel(width)},
	}, nil
}

func humanizedColumnHeaders(cols []string) []string {
	headers := make([]string, len(cols))
	for i, c := range cols {
		headers[i] = humanizeLabel(c)
	}
	return headers
}

func buildInspect(in values.ViewInput) (ochazukeui.ViewNode, error) {
	rec, err := inputRecord(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	fields := rec.Fields()
	kids := make([]ochazukeui.TreeNode, 0, len(fields))
	for _, f := range fields {
		kids = append(kids, ochazukeui.TreeNode{
			Label: f.Name + " = " + f.DisplayText(), Badge: string(f.Kind), Tone: f.Tone,
			Fields: map[string]any{"name": f.Name, "kind": string(f.Kind), "value": f.Value},
		})
	}
	open := true
	root := ochazukeui.TreeNode{Label: rec.Ref().String(), Tone: "accent", Expanded: &open, Children: kids}
	id := nodeID(in, "inspect")
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTree, Ref: coreRef(rec.Ref()), Title: "Inspect " + rec.Title(),
		Focusable: true, Filter: &ochazukeui.FilterSpec{ID: id, Prefix: "inspect "},
		Facts: recordFacts(rec, nil), Props: map[string]any{"nodes": []ochazukeui.TreeNode{root}},
	}, nil
}

func buildScreen(in values.ViewInput) (ochazukeui.ViewNode, error) {
	paneID := param(in, "paneID", "")
	title := "Terminal"
	if rec, err := inputRecord(in); err == nil {
		title = rec.Title()
		if paneID == "" {
			paneID = rec.Ref().ID
		}
	}
	if paneID == "" {
		return ochazukeui.ViewNode{}, fmt.Errorf("ui: screen view needs a pane")
	}
	lines, cursor, badges := terminalContents(in)
	tone := ""
	if in.Terminal == nil || (!in.Terminal.Running() && !in.Terminal.HasContent()) {
		tone = "muted"
	}
	if !values.Args(in.Params).Bool("terminalBadges", true) {
		badges = nil
	}
	return ochazukeui.ViewNode{
		ID: nodeID(in, "screen"), Kind: ochazukeui.KindTerminal, Title: title, Focusable: true,
		Scope: "pane", Ref: &core.Ref{Kind: "pane", ID: paneID}, Tone: tone, Box: layout.Constraints{Flex: 1},
		Facts: map[string]any{"nounKind": "pane", "paneID": paneID, "terminalInput": in.TerminalInput},
		Props: map[string]any{"paneID": paneID, "lines": lines, "cursor": cursor, "panelBadges": badges},
	}, nil
}

func buildMarkdown(in values.ViewInput) (ochazukeui.ViewNode, error) {
	text := param(in, "markdown", "")
	var ref *core.Ref
	rec, recErr := inputRecord(in)
	if recErr == nil {
		ref = coreRef(rec.Ref())
		if text == "" {
			text = rec.Field(param(in, "field", "body")).DisplayText()
		}
	}
	id := nodeID(in, "markdown")
	child := ochazukeui.ViewNode{ID: id + "/body", Kind: ochazukeui.KindMarkdown, Props: map[string]any{"markdown": text}}
	if recErr != nil && strings.TrimSpace(text) == "" {
		child = textNode(id+"/empty", param(in, "emptyText", "No file or document selected — open Files (6) or choose a record to preview"), "muted")
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Ref: ref, Focusable: true,
		Traits: []string{"scroll"}, Props: map[string]any{"offset": values.Args(in.Params).Int("scroll", 0)},
		Children: []ochazukeui.ViewNode{child},
	}, nil
}

// ---- collection adapters: table / tree / grouped / tabs / chips / picker ----

func schemaDefaultColumns(set values.RecordSet, in values.ViewInput) []string {
	if first, ok := set.First(); ok && len(first.Schema().DefaultColumns) > 0 {
		return slices.Clone(first.Schema().DefaultColumns)
	}
	if schema, ok := in.Params["schema"].(values.Schema); ok && len(schema.DefaultColumns) > 0 {
		return slices.Clone(schema.DefaultColumns)
	}
	return nil
}

func tableColumns(set values.RecordSet, in values.ViewInput) []string {
	if cols := schemaDefaultColumns(set, in); len(cols) > 0 {
		return cols
	}
	return fieldNames(set.AllFields())
}

func (r *ViewRegistry) buildTable(in values.ViewInput) (ochazukeui.ViewNode, error) {
	all := inputSet(in)
	set, selected := viewportSet(in)
	params := values.Args(in.Params)
	cols := params.Strings("columns")
	if in.Nav != nil {
		if len(cols) == 0 {
			if in.Nav.Items().Empty() {
				cols = schemaDefaultColumns(all, in)
			}
			if len(cols) == 0 {
				cols = in.Nav.TableColumns()
			}
		}
		cols = in.Nav.VisibleColumns(cols)
	} else if len(cols) == 0 {
		cols = tableColumns(all, in)
	}
	allCols := cols
	columnQuery := params.Bool("columnQuery", false)
	tableNav := in.Nav != nil && params.Bool("tableNavigation", true)
	mode := tableFocusMode(in, params)
	width := params.Int("width", 0)
	scroll := tableNav && params.String("table.overflow", "scroll") == "scroll"
	focus := -1
	if !scroll {
		cols, focus = fitNarrowTableColumns(cols, in, width, params.Bool("adaptiveNarrow", true), tableNav || columnQuery)
	} else if len(cols) > 0 {
		focus = min(in.Nav.FocusedColumn(), len(cols)-1)
	}
	multiSelect := params.Bool("multiSelect", false)
	showFlags := len(in.Decorators) > 0 && (multiSelect || r.anyRowDecorated(set, in.Decorators))
	decorators := in.Decorators
	if !showFlags {
		decorators = nil
	}
	headers := humanizedColumnHeaders(cols)
	props := map[string]any{}
	if in.Nav != nil && len(cols) > 0 && (columnQuery || tableNav && mode == values.TableFocusColumn) {
		marked := focus
		if mode == values.TableFocusRow {
			marked = -1
		}
		headers = tableColumnHeaders(*in.Nav, cols, marked)
	}
	leading := 0
	if showFlags {
		headers = append([]string{"flags"}, headers...)
		leading++
	}
	if multiSelect {
		headers = append([]string{""}, headers...)
		leading++
	}
	rows := make([]ochazukeui.TableRowSpec, 0, set.Len())
	refs := make([]string, 0, set.Len())
	refCache := make(map[values.Ref]resolvedRefCell)
	offset := viewportOffset(in)
	headings := collectionHeadings(in, offset, set.Len())
	selection := selected
	for i, rec := range set.Items() {
		if label, exists := headings[i]; exists {
			cells := []any{label}
			if showFlags {
				cells = append([]any{""}, cells...)
			}
			if multiSelect {
				cells = append([]any{""}, cells...)
			}
			rows = append(rows, ochazukeui.TableRowSpec{Cells: cells, Tone: "accent"})
			refs = append(refs, "")
			if i <= selected {
				selection++
			}
		}
		row := r.tableRow(rec, cols, decorators, refCache)
		if column := params.String("titleColumn", ""); column != "" {
			if index := slices.Index(cols, column); index >= 0 {
				if showFlags {
					index++
				}
				row.Cells[index] = rec.HumanTitle()
			}
		}
		if multiSelect {
			mark, markTone := "[ ]", "muted"
			if in.Nav != nil && in.Nav.IsChecked(rec.Ref()) {
				mark, markTone = "[x]", "accent"
			}
			row.Cells = append([]any{mark}, row.Cells...)
			row.CellTones = append([]string{markTone}, row.CellTones...)
		}
		if tableNav && mode == values.TableFocusColumn && focus >= 0 {
			row.CellTones[leading+focus] = "accent"
		}
		row.CellIcons = []string{rowCursorGlyph(in, i == selected)}
		if searchMatch(in, offset+i) {
			row.Tone = "match"
		}
		rows = append(rows, row)
		refs = append(refs, rec.Ref().String())
	}
	id := nodeID(in, "table")
	facts := map[string]any{"empty": all.Empty(), "rows": all.Len(), "cursor": cursor(in)}
	facts["columnCount"] = len(headers)
	props["columns"] = headers
	if tableNav {
		props["tableBadges"] = tableModeBadges(mode, 0, 0)
		facts["tableFocusMode"] = mode
	}
	if scroll {
		rows, focus = scrollTableColumns(*in.Nav, mode, headers, rows, refs, leading, width, focus, props, facts)
	} else if focus >= 0 {
		if tableNav && mode == values.TableFocusColumn && len(cols) != 0 && width > 0 {
			props["columns"] = tableColumnSpecs(headers, fittedTableWidths(headers, rows, width), leading, leading, 0, focus, mode)
		}
		focus += leading
	}
	if len(cols) > 0 && focus >= 0 && mode != values.TableFocusRow && (tableNav || columnQuery) {
		props["selectedCol"] = focus
	}
	if multiSelect && in.Nav != nil {
		facts["checkedCount"] = len(in.Nav.CheckedRefs())
	}
	if all.Empty() {
		fallback := "No records yet — press : or ; for actions"
		if in.Nav != nil && in.Nav.Filter().Active() {
			fallback = "No matching records — press / to adjust filter or g F to clear"
		}
		props["emptyText"] = param(in, "emptyText", fallback)
	}
	props["rows"], props["rowRefs"], props["selected"] = rows, refs, selection
	return withPageFacts(ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTable, Focusable: true,
		Traits: []string{"nav", "scroll", "filter", "select"},
		Filter: &ochazukeui.FilterSpec{ID: id, Fields: allCols},
		Facts:  facts,
		Props:  props,
	}, in), nil
}

func (r *ViewRegistry) tableRow(rec values.Record, cols, decorators []string, refCache map[values.Ref]resolvedRefCell) ochazukeui.TableRowSpec {
	var row ochazukeui.TableRowSpec
	if len(decorators) > 0 {
		badges := r.decorators.Decorate(decorators, rec)
		row.Cells = append(row.Cells, badgeText(badges))
		row.CellTones = append(row.CellTones, badgeTone(badges))
	}
	for _, c := range cols {
		text, tone := tableCellValue(rec, rec.Field(c), refCache)
		row.Cells = append(row.Cells, text)
		row.CellTones = append(row.CellTones, tone)
	}
	return row
}

func (r *ViewRegistry) treeNode(in values.ViewInput, rec values.Record, index int) ochazukeui.TreeNode {
	fields := make(map[string]any)
	for _, f := range rec.Fields() {
		fields[f.Name] = f.Value
	}
	badges := r.decorators.Decorate(in.Decorators, rec)
	badges = append(badges, treeRowChips(in, rec, badges)...)
	node := ochazukeui.TreeNode{
		Label: rec.Title(), Icon: rec.Schema().Icon,
		Badges: badges, Fields: fields,
	}
	if scope, ok := in.Params["scopeRef"].(values.Ref); ok && rec.Ref() == scope {
		node.Badge = "current"
	}
	if searchMatch(in, index) {
		node.Tone = "match"
	}
	return node
}

func (r *ViewRegistry) treeView(in values.ViewInput, key string, nodes []ochazukeui.TreeNode, rows int) ochazukeui.ViewNode {
	id := nodeID(in, key)
	active, selected := cursor(in), cursor(in)
	if len(nodes) == 0 && rows == 0 && in.Input == nil {
		emptyText := param(in, "emptyText", "No items yet — press o to create one or : for commands")
		nodes = []ochazukeui.TreeNode{{Label: emptyText, Tone: "muted"}}
		active, selected = -1, -1
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTree, Focusable: true,
		Traits: []string{"nav", "scroll", "filter", "select"},
		Filter: &ochazukeui.FilterSpec{ID: id},
		Facts:  map[string]any{"empty": rows == 0, "rows": rows},
		Props:  map[string]any{"nodes": nodes, "active": active, "selected": selected},
	}
}

func (r *ViewRegistry) buildTree(in values.ViewInput) (ochazukeui.ViewNode, error) {
	if in.Nav != nil && in.Nav.GroupField() == "" {
		if outline, ok := in.Nav.Outline(); ok {
			set := in.Nav.VisibleItems()
			selected := cursor(in)
			if in.Input != nil {
				if preview, anchor, ok := in.Nav.OutlineInputPreview(*in.Input); ok {
					outline, set = preview, preview.Visible()
					if index := slices.IndexFunc(set.Items(), func(rec values.Record) bool { return rec.Ref() == anchor }); index >= 0 {
						selected = index
					}
				}
			}
			tree := outlineProjection{outline: outline, records: set.Items(), input: in, views: r}
			node := r.treeView(in, "tree", tree.nodes(0), set.Len())
			if set.Len() > 0 {
				node = newNodeBuilder(node).WithProp("active", selected).WithProp("selected", selected).Node()
			}
			return node, nil
		}
	}
	if in.Nav != nil && len(in.Nav.Groups()) > 0 {
		return r.buildGrouped(in)
	}
	set := inputSet(in)
	nodes := make([]ochazukeui.TreeNode, 0, set.Len())
	for i, rec := range set.Items() {
		nodes = append(nodes, r.treeNode(in, rec, i))
	}
	return r.treeView(in, "tree", nodes, set.Len()), nil
}

// inputGroups returns the Nav's groups, or the set grouped by Params["groupBy"].
func inputGroups(in values.ViewInput) []values.Group {
	if in.Nav != nil {
		if groups := in.Nav.Groups(); len(groups) > 0 {
			return groups
		}
	}
	set := inputSet(in)
	if field := param(in, "groupBy", ""); field != "" {
		return set.GroupBy(field)
	}
	return []values.Group{values.NewGroup(param(in, "title", "Items"), set)}
}

func (r *ViewRegistry) groupNodes(in values.ViewInput, groups []values.Group) ([]ochazukeui.TreeNode, int, int) {
	nodes := make([]ochazukeui.TreeNode, 0, len(groups))
	total := 0
	active := cursor(in)
	selected := -1
	for _, g := range groups {
		open := in.Nav == nil || in.Nav.GroupExpanded(g.Label)
		head := ochazukeui.TreeNode{Label: g.Label, Tone: "accent", Expanded: &open, Badge: fmt.Sprint(g.Items.Len())}
		for _, rec := range g.Items.Items() {
			index := -1
			if open {
				index = total
				if index == active {
					selected = len(nodes) + total + 1
				}
				total++
			}
			head.Children = append(head.Children, r.treeNode(in, rec, index))
		}
		nodes = append(nodes, head)
	}
	return nodes, total, selected
}

func (r *ViewRegistry) buildGrouped(in values.ViewInput) (ochazukeui.ViewNode, error) {
	nodes, total, selected := r.groupNodes(in, inputGroups(in))
	n := r.treeView(in, "grouped", nodes, total)
	n.Props["selected"] = selected
	n.Filter.Group = &ochazukeui.GroupSpec{Placement: "heading"}
	return n, nil
}

func buildTabs(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "tabs")
	set := inputSet(in)
	kids := make([]ochazukeui.ViewNode, 0, set.Len())
	headings := collectionHeadings(in, 0, set.Len())
	for i, rec := range set.Items() {
		tid := fmt.Sprintf("%s/%d", id, i)
		var summary []ochazukeui.ViewNode
		if heading := headings[i]; heading != "" {
			summary = append(summary, textNode(tid+"/group", heading, "accent"))
		}
		tone := "muted"
		if searchMatch(in, i) {
			tone = "match"
		}
		summary = append(summary, textNode(tid+"/summary", rec.Ref().String(), tone))
		kids = append(kids, ochazukeui.ViewNode{
			ID: tid, Kind: ochazukeui.KindPanel, Title: rec.Title(), Ref: coreRef(rec.Ref()),
			Children: summary,
		})
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTabs, Focusable: true, Children: kids,
		Props: map[string]any{"active": cursor(in)},
	}, nil
}

func buildChips(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "chips")
	set := inputSet(in)
	var kids []ochazukeui.ViewNode
	if field := param(in, "field", ""); field != "" {
		for i, opt := range set.PossibleValues(field) {
			chip := textNode(fmt.Sprintf("%s/%d", id, i), opt.Label, opt.Tone)
			chip.Badges = []ochazukeui.Badge{{Text: fmt.Sprint(opt.Count), Tone: "muted"}}
			chip.Facts = map[string]any{"value": opt.Value}
			kids = append(kids, chip)
		}
	} else {
		for i, rec := range set.Items() {
			tone := rec.Field("tone").DisplayText()
			if tone == "" {
				tone = "accent"
			}
			label := rec.Title()
			if selected, _ := rec.Field("selected").AsBool(); selected {
				label = "✓ " + label
			}
			if in.Nav != nil && in.Nav.Window().Cursor == i {
				label = "▸ " + label
			}
			chip := textNode(fmt.Sprintf("%s/%d", id, i), label, tone)
			chip.Ref = coreRef(rec.Ref())
			kids = append(kids, chip)
		}
	}
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindHStack, Gap: 1, Children: kids}, nil
}

// ---- modal and message adapters ---------------------------------------------

func buildConfirm(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "confirm")
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindCard, Title: param(in, "title", "Confirm"), Focusable: true,
		Tone: param(in, "tone", "warning"), Border: true,
		Actions: []ochazukeui.ActionHint{
			{Label: param(in, "accept", "yes"), Key: "y", Command: param(in, "acceptCommand", "modal.accept")},
			{Label: param(in, "cancel", "no"), Key: "n", Command: param(in, "cancelCommand", "modal.cancel")},
		},
		Children: []ochazukeui.ViewNode{textNode(id+"/message", param(in, "message", "Are you sure?"), "")},
	}, nil
}

func helpHints(in values.ViewInput) []values.Hint {
	if hs, ok := in.Params["hints"].([]values.Hint); ok {
		return hs
	}
	return nil
}

func buildHelp(in values.ViewInput) (ochazukeui.ViewNode, error) {
	hints := helpHints(in)
	rows := make([]ochazukeui.TableRowSpec, 0, len(hints))
	for _, h := range hints {
		rows = append(rows, ochazukeui.TableRowSpec{Cells: []any{h.Key, h.Label, h.Target.String()}, CellTones: []string{"accent", "", "muted"}})
	}
	id := nodeID(in, "help")
	cols := []string{"key", "action", "owner"}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTable, Title: param(in, "title", "Keys"), Focusable: true,
		Traits: []string{"nav", "scroll", "filter"}, Filter: &ochazukeui.FilterSpec{ID: id, Fields: cols},
		Props: map[string]any{"columns": cols, "rows": rows},
	}, nil
}

func buildCode(in values.ViewInput) (ochazukeui.ViewNode, error) {
	src := param(in, "code", "")
	if rec, err := inputRecord(in); err == nil && src == "" {
		src = rec.Field(param(in, "field", "body")).DisplayText()
	}
	md := "```" + param(in, "language", "") + "\n" + src + "\n```"
	return ochazukeui.ViewNode{
		ID: nodeID(in, "code"), Kind: ochazukeui.KindMarkdown, Focusable: true, Traits: []string{"scroll"},
		Facts: map[string]any{"language": param(in, "language", "")}, Props: map[string]any{"markdown": md},
	}, nil
}

// diffTones maps a diff line's leading marker to its tone.
var diffTones = map[byte]string{'+': "success", '-': "error", '@': "accent", ' ': ""}

func buildDiff(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "diff")
	lines := splitLines(param(in, "diff", ""))
	kids := make([]ochazukeui.ViewNode, 0, len(lines))
	for i, line := range lines {
		tone := "muted"
		if len(line) > 0 {
			if t, ok := diffTones[line[0]]; ok {
				tone = t
			}
		}
		kids = append(kids, textNode(fmt.Sprintf("%s/%d", id, i), line, tone))
	}
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack, Focusable: true, Traits: []string{"scroll"}, Children: kids}, nil
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func buildComposer(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "composer")
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Title: param(in, "title", "Compose"),
		Children: []ochazukeui.ViewNode{
			{
				ID: id + "/input", Kind: ochazukeui.KindInput, Focusable: true,
				Props: map[string]any{"value": param(in, "value", ""), "placeholder": param(in, "placeholder", ""), "cursor": values.Args(in.Params).Int("cursor", len([]rune(param(in, "value", ""))))},
			},
			textNode(id+"/hint", param(in, "hint", "enter send · esc cancel"), "muted"),
		},
	}, nil
}

// toastTones maps a Toast tone to the theme tone it draws with.
var toastTones = map[string]string{"info": "info", "success": "success", "warning": "warning", "error": "error"}

var toastPrefixes = map[string]string{"info": "ℹ ", "success": "✓ ", "warning": "⚠ ", "error": "✖ "}

func toastTone(tone string) string {
	if t, ok := toastTones[tone]; ok {
		return t
	}
	return "info"
}

func buildToast(in values.ViewInput) (ochazukeui.ViewNode, error) {
	tone := toastTone(param(in, "tone", "info"))
	id := nodeID(in, "toast")
	text := toastPrefixes[tone] + param(in, "message", "")
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindText, Tone: tone,
		Box:   layout.Constraints{FixedH: 1},
		Facts: map[string]any{"toast": true, "tone": tone},
		Props: map[string]any{"text": text},
	}, nil
}

// collectionFilterChips presents the same predicate state for every collection adapter.
func collectionFilterChips(nav values.Nav, id string) []ochazukeui.ViewNode {
	var chips []string
	for _, predicate := range nav.FilterPredicates() {
		operator, value := "=", predicate.Value
		switch predicate.Op {
		case "neq":
			operator = "!="
		case "empty":
			value = "empty"
		case "nonempty":
			value = "non-empty"
		}
		chips = append(chips, "["+predicate.Field+operator+value+"]")
	}
	if len(chips) == 0 {
		return nil
	}
	node := textNode(id+"/filter-chips", strings.Join(chips, " "), "accent")
	node.Box = layout.Constraints{FixedH: 1}
	return []ochazukeui.ViewNode{node}
}
