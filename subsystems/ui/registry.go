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
	"sync"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// ViewRegistry maps adapter keys ("show", "table", ...) to ViewAdapters.
type ViewRegistry struct {
	mu           sync.RWMutex
	adapters     map[string]registeredView
	decorators   *DecoratorRegistry
	diagnostics  map[string]DiagnosticProvider
	revision     uint64
	compositions map[string]*composition
	compOrder    []string
}

type registeredView struct {
	adapter ViewAdapter
	build   viewBuilder
}

type viewBuilder func(values.ViewInput) (ochazukeui.ViewNode, error)

// NewViewRegistry returns a registry holding every built-in adapter.
func NewViewRegistry(decorators *DecoratorRegistry) *ViewRegistry {
	if decorators == nil {
		decorators = NewDecoratorRegistry()
	}
	r := &ViewRegistry{adapters: map[string]registeredView{}, decorators: decorators, compositions: map[string]*composition{}}
	r.registerBuiltins()
	return r
}

// Register adds or replaces an adapter under its Key.
func (r *ViewRegistry) Register(a ViewAdapter) { r.register(a, finalizeView(a.Build)) }

func (r *ViewRegistry) register(a ViewAdapter, build viewBuilder) {
	r.mu.Lock()
	r.adapters[a.Key()] = registeredView{adapter: a, build: build}
	r.revision++
	r.mu.Unlock()
}

// Lookup returns the adapter registered under key.
func (r *ViewRegistry) Lookup(key string) (ViewAdapter, bool) {
	r.mu.RLock()
	a, ok := r.adapters[key]
	if !ok && strings.HasPrefix(key, "show.") {
		a, ok = r.adapters["show"]
	}
	r.mu.RUnlock()
	return a.adapter, ok
}

// Revision returns the current registry mutation counter.
func (r *ViewRegistry) Revision() uint64 {
	r.mu.RLock()
	rev := r.revision
	r.mu.RUnlock()
	return rev
}

// Keys lists every registered adapter key, sorted.
func (r *ViewRegistry) Keys() []string {
	r.mu.RLock()
	keys := make([]string, 0, len(r.adapters))
	for k := range r.adapters {
		keys = append(keys, k)
	}
	r.mu.RUnlock()
	sort.Strings(keys)
	return keys
}

// Decorators returns the row decorator registry the adapters use.
func (r *ViewRegistry) Decorators() *DecoratorRegistry { return r.decorators }

func (r *ViewRegistry) registerBuiltins() {
	register := func(key string, build func(values.ViewInput) (ochazukeui.ViewNode, error)) {
		r.Register(AdapterFunc{Name: key, Fn: build})
	}
	register("spotlight-composer", buildSpotlightComposer)
	// Composition presents its authored nodes and delegates adapter leaves to the registry.
	composed := AdapterFunc{Name: "composition", Fn: r.buildComposition, prepare: r.prepareComposition, projectionState: r.compositionProjectionState}
	r.register(composed, composed.Build)
	r.Register(AdapterFunc{Name: "show", Fn: r.buildShow, prepare: prepareShow, Traits: values.DefaultViewTraits("show")})
	r.registerStoredPage()
	register("record-markdown", buildRecordMarkdown)
	register("record-header", buildRecordHeader)
	register("edit", buildEdit)
	r.registerTableViews()
	r.Register(AdapterFunc{Name: "swatch-grid", Fn: buildSwatchGrid, prepare: r.prepareSwatchCaption, Traits: values.DefaultViewTraits("swatch-grid")})
	register("collection-count", buildCollectionCount)
	r.Register(AdapterFunc{Name: "tree", Fn: r.buildTree, prepare: prepareOutlineGutters})
	r.Register(AdapterFunc{Name: "rich", Fn: r.buildRich, prepare: r.prepareRich})
	register("grouped", r.buildGrouped)
	register("tabs", buildTabs)
	r.Register(AdapterFunc{Name: "chips", Fn: r.buildChips, ReadsGraph: true})
	register("picker", buildPicker)
	r.Register(AdapterFunc{Name: "query-editor", Fn: buildQueryEditor, Traits: values.DefaultViewTraits("query-editor")})
	register("sections", buildSections)
	register("markdown", buildMarkdown)
	register("screen", buildScreen)
	register("confirm", buildConfirm)
	register("help", buildHelp)
	register("inspect", buildInspect)
	register("code", buildCode)
	register("diff", buildDiff)
	r.Register(AdapterFunc{Name: "composer", Fn: buildComposer, textEditor: newPrimitiveEditor})
	register("toast", buildToast)
	register("theme-samples", r.buildThemeSamples)
	r.Register(AdapterFunc{Name: "relation-graph", Fn: BuildRelationGraph, prepare: prepareRelationGraph, projectionState: regionRelationGraphState, Traits: values.DefaultViewTraits("relation-graph")})
	r.Register(AdapterFunc{Name: "dot-rows", Fn: buildDotRows, prepare: prepareDotRows, projectionState: regionDotFocusState, Traits: values.DefaultViewTraits("dot-rows")})
	r.Register(AdapterFunc{Name: "record-inspector", Fn: buildRecordInspector, prepare: prepareRecordInspector})
	r.Register(AdapterFunc{Name: "paint", Fn: buildPaint, Traits: values.DefaultViewTraits("paint")})
	r.Register(AdapterFunc{Name: "cards", Fn: r.buildCards, ReadsGraph: true, Traits: values.DefaultViewTraits("cards")})
	r.Register(AdapterFunc{Name: "approval-queue", Fn: r.buildApprovalQueue, prepare: prepareApprovalQueue})
	r.Register(AdapterFunc{Name: "approval-detail", Fn: buildApprovalDetail, prepare: prepareApprovalDetail})
	register("studio-preview", buildStudioPreview)
	register("layout-canvas", r.buildLayoutCanvas)
	r.registerPrimitives()
	r.registerPipelineMockupViews()
	r.registerTextPrimitives()
	r.Register(AdapterFunc{Name: "quick-add", Fn: buildQuickAdd, textEditor: newPrimitiveEditor})
	r.registerFieldWidgets()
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
			if !group.Items.Empty() {
				start++
			}
			continue
		}
		if in.Nav.HasGroupHeadingRow(group) {
			// The group's own heading row stands in for a drawn heading.
			start += 1 + group.Items.Len()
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
	return addPageFacts(node, facts, label)
}

func addPageFacts(node ochazukeui.ViewNode, facts map[string]any, label string) ochazukeui.ViewNode {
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
	facts := map[string]any{"nounKind": rec.Kind(), "fields": len(rec.Fields()), "hasVariants": rec.VariantCount() > 1}
	for k, v := range extra {
		facts[k] = v
	}
	return facts
}

// ---- record adapters: show / edit / inspect / screen / markdown -------------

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
		Props: map[string]any{"paneID": paneID, "lines": lines, "cursor": cursor, "panelBadges": badges,
			"nativeBg": !values.Args(in.Params).Bool("terminalThemeBg", false)},
	}, nil
}

func buildMarkdown(in values.ViewInput) (ochazukeui.ViewNode, error) {
	text := param(in, "markdown", "")
	var ref *core.Ref
	if rec, err := inputRecord(in); err == nil {
		ref = coreRef(rec.Ref())
		if text == "" {
			text = rec.Field(param(in, "field", "body")).DisplayText()
		}
	}
	id := nodeID(in, "markdown")
	params := values.Args(in.Params)
	scrollProps := map[string]any{"offset": params.Int("scroll", 0)}
	if params.Bool("plainText", false) && text != "" {
		text = fencedContent(text, "")
	}
	markdownProps := map[string]any{"markdown": text}
	if in.ScopeTarget != nil && in.ScopeTarget.Field == "" {
		markdownProps["highlightSpan"] = scopeSpan(*in.ScopeTarget)
	}
	if highlight := params.String("highlight", ""); highlight != "" {
		markdownProps["highlight"] = highlight
		markdownProps["highlightTone"] = params.String("highlightTone", "")
		if !params.Bool("markdownScrolled", false) {
			delete(scrollProps, "offset")
			scrollProps["scrollToHighlight"] = true
			if ref != nil {
				scrollProps["scrollKey"] = ref.Kind + ":" + ref.ID
			}
			if _, configured := params["highlightContextLines"]; configured {
				scrollProps["highlightContextLines"] = params.Int("highlightContextLines", 3)
			}
		}
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Ref: ref, Focusable: true,
		Traits: []string{"scroll"}, Props: scrollProps,
		Children: []ochazukeui.ViewNode{{ID: id + "/body", Kind: ochazukeui.KindMarkdown, Props: markdownProps}},
	}, nil
}

// ---- collection adapters: table / tree / grouped / tabs / chips / picker ----

func tableColumns(set values.RecordSet) []string {
	if first, ok := set.First(); ok && len(first.Schema().DefaultColumns) > 0 {
		return slices.Clone(first.Schema().DefaultColumns)
	}
	return fieldNames(set.AllFields())
}

type tableInput struct {
	viewport               values.RecordSet
	columns                []string
	headings               map[int]string
	matches, checked       []bool
	rows, selected, cursor int
	checkedCount           int
	pageFacts              map[string]any
	pageLabel              string
}

func tableInputs(in values.ViewInput) tableInput {
	all := inputSet(in)
	set, selected := viewportSet(in)
	params := values.Args(in.Params)
	cols := params.Strings("columns")
	if in.Nav != nil {
		if len(cols) == 0 {
			cols = in.Nav.TableColumns()
		}
		cols = in.Nav.VisibleColumns(cols)
	} else if len(cols) == 0 {
		cols = tableColumns(all)
	}
	offset := viewportOffset(in)
	table := tableInput{
		viewport: set, columns: cols, headings: collectionHeadings(in, offset, set.Len()),
		rows: all.Len(), selected: selected, cursor: cursor(in),
	}
	table.pageFacts, table.pageLabel = pageFacts(in)
	if in.Nav != nil {
		table.matches = make([]bool, set.Len())
		for i := range table.matches {
			table.matches[i] = searchMatch(in, offset+i)
		}
	}
	if in.Nav != nil && params.Bool("multiSelect", false) {
		table.checkedCount = len(in.Nav.CheckedRefs())
		table.checked = make([]bool, set.Len())
		for i := range table.checked {
			rec, _ := set.At(i)
			table.checked[i] = in.Nav.IsChecked(rec.Ref())
		}
	}
	return table
}

func (r *ViewRegistry) buildTable(in values.ViewInput) (ochazukeui.ViewNode, error) {
	display := timestampDisplayFromParams(in.Params)
	params := values.Args(in.Params)
	table := tableInputs(in)
	set, cols := table.viewport, table.columns
	multiSelect := params.Bool("multiSelect", false)
	hintKeys := hasPickerHints(set)
	hasDecorators := len(in.Decorators) > 0
	if !hasDecorators {
		all := set
		if in.Nav != nil {
			all = in.Nav.Items()
		}
		hasDecorators = all.HasVariants()
	}
	headers := cols
	props := map[string]any{}
	if hasDecorators {
		headers = append([]string{"flags"}, headers...)
	}
	if multiSelect {
		headers = append([]string{""}, headers...)
	}
	if hintKeys {
		headers = append([]string{"hint"}, headers...)
	}
	rows := make([]ochazukeui.TableRowSpec, 0, set.Len())
	refs := make([]string, 0, set.Len())
	themes := make([]string, 0, set.Len())
	selection := table.selected
	for i, rec := range set.Items() {
		if label, exists := table.headings[i]; exists {
			cells := []any{label}
			if hasDecorators {
				cells = append([]any{""}, cells...)
			}
			if multiSelect {
				cells = append([]any{""}, cells...)
			}
			if hintKeys {
				cells = append([]any{""}, cells...)
			}
			heading := ochazukeui.TableRowSpec{Cells: cells, Tone: "accent"}
			if spans := sectionHighlight(in.ScopeTarget, rec.Ref(), label); len(spans) > 0 {
				heading.CellSpans = make([][]ochazukeui.ToneSpan, len(cells))
				heading.CellSpans[len(cells)-1] = spans
			}
			rows = append(rows, heading)
			refs = append(refs, "")
			themes = append(themes, "")
			if i <= table.selected {
				selection++
			}
		}
		var row ochazukeui.TableRowSpec
		if label, isGroupRow := values.GroupRowLabel(rec); isGroupRow && in.Nav != nil {
			if group, found := in.Nav.GroupForLabel(label); found {
				row = collapsedTableRow(*in.Nav, group, cols, in.Params, hasDecorators)
			} else {
				row = r.tableRow(in, rec, cols, display, hasDecorators)
			}
		} else {
			row = r.tableRow(in, rec, cols, display, hasDecorators)
			if column := params.String("titleColumn", ""); column != "" {
				if index := slices.Index(cols, column); index >= 0 {
					if hasDecorators {
						index++
					}
					row.Cells[index] = singleLineCell(rec.HumanTitle())
				}
			}
			highlightTableRow(&row, in.ScopeTarget, rec, cols, hasDecorators)
		}
		if multiSelect {
			shiftCellSpans(&row)
			mark, markTone := "[ ]", "muted"
			if len(table.checked) != 0 && table.checked[i] {
				mark, markTone = "[x]", "accent"
			}
			row.Cells = append([]any{mark}, row.Cells...)
			row.CellTones = append([]string{markTone}, row.CellTones...)
		}
		if hintKeys {
			shiftCellSpans(&row)
			row.Cells = append([]any{pickerHintCell(pickerRowHint(rec))}, row.Cells...)
			row.CellTones = append([]string{"key"}, row.CellTones...)
		}
		if len(table.matches) != 0 && table.matches[i] {
			row.Tone = "match"
		}
		rows = append(rows, row)
		refs = append(refs, rec.Ref().String())
		themes = append(themes, recordThemeName(rec))
	}
	id := nodeID(in, "table")
	facts := map[string]any{"empty": table.rows == 0, "rows": table.rows, "cursor": table.cursor}
	if multiSelect && in.Nav != nil {
		facts["checkedCount"] = table.checkedCount
	}
	props["columns"], props["rows"], props["rowRefs"], props["selected"] = headers, rows, refs, selection
	props["rowThemes"] = themes
	return addPageFacts(ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTable, Focusable: true,
		Traits: []string{"nav", "scroll", "filter", "select"},
		Filter: &ochazukeui.FilterSpec{ID: id, Fields: cols},
		Facts:  facts,
		Props:  props,
	}, table.pageFacts, table.pageLabel), nil
}

func (r *ViewRegistry) tableRow(in values.ViewInput, rec values.Record, cols []string, display timestampDisplay, hasDecorators bool) ochazukeui.TableRowSpec {
	var row ochazukeui.TableRowSpec
	if hasDecorators {
		badges := r.decorators.project(in.Decorators, rec, in.Params)
		row.Cells = append(row.Cells, badgeText(badges))
		row.CellTones = append(row.CellTones, "text")
		var spans []ochazukeui.ToneSpan
		offset := 0
		for _, badge := range badges {
			end := offset + len([]rune(badge.Text))
			spans = append(spans, ochazukeui.ToneSpan{From: offset, To: end, Tone: badge.Tone})
			offset = end + 1
		}
		row.CellSpans = append(row.CellSpans, spans)
	}
	tones := mapArg(in.Params, "columnToneFields")
	for _, c := range cols {
		f := rec.Field(c)
		text := singleLineCell(display.field(f))
		tone := f.Tone
		if property := tones.String(c, ""); property != "" {
			tone = rec.Field(property).DisplayText()
			if tone != "" {
				for len(row.CellSpans) < len(row.Cells) {
					row.CellSpans = append(row.CellSpans, nil)
				}
				row.CellSpans = append(row.CellSpans, []ochazukeui.ToneSpan{{From: 0, Tone: tone}})
			}
		}
		row.Cells = append(row.Cells, text)
		row.CellTones = append(row.CellTones, tone)
	}
	return row
}

func (r *ViewRegistry) treeNode(in values.ViewInput, rec values.Record, index int, templateRef string) ochazukeui.TreeNode {
	fields := make(map[string]any)
	for _, f := range rec.Fields() {
		fields[f.Name] = f.Value
	}
	node := ochazukeui.TreeNode{
		Label: rec.Title(), Icon: rec.Schema().Icon,
		Badges: r.decorators.project(in.Decorators, rec, in.Params), Fields: fields,
	}
	if templateRef != "" {
		node.Icon, node.Label = "", r.templateLabel(in, rec, templateRef)
	}
	if hint := pickerRowHint(rec); hint != "" {
		node.Gutter, node.GutterTone = "["+hint+"]", "key"
	}
	if scope, ok := in.Params["scopeRef"].(values.Ref); ok && rec.Ref() == scope {
		node.Badge = "current"
	}
	if in.Nav != nil && values.Args(in.Params).Bool("multiSelect", false) && in.Nav.IsChecked(rec.Ref()) {
		node.Label = "● " + node.Label
	}
	if searchMatch(in, index) {
		node.Tone = "match"
	}
	highlightTreeRow(&node, in.ScopeTarget, rec)
	if len(node.LabelSpans) == 0 && values.Args(in.Params).Bool("renderMarkdown", true) {
		node.LabelRuns = inlineMarkdownRuns(node.Label)
	}
	return node
}

func (r *ViewRegistry) treeView(in values.ViewInput, key string, nodes []ochazukeui.TreeNode, rows int) ochazukeui.ViewNode {
	id := nodeID(in, key)
	props := map[string]any{"nodes": nodes, "active": cursor(in), "selected": cursor(in)}
	for _, look := range treeLookParams {
		if value, ok := in.Params[look]; ok {
			props[look] = value
		}
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTree, Focusable: true,
		Traits: []string{"nav", "scroll", "filter", "select"},
		Filter: &ochazukeui.FilterSpec{ID: id},
		Facts:  map[string]any{"empty": rows == 0, "rows": rows},
		Props:  props,
	}
}

// treeLookParams are the view params a tree hands to its node as the
// outline look: guides, their style, branch tones and glyphs, and blank rows.
var treeLookParams = []string{"guides", "guideStyle", "branchTones", "branchGlyphs", "gapTopLevel", "gapBranches"}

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
			return r.buildOutlineTree(in, outline, set, selected)
		}
	}
	if in.Nav != nil && len(in.Nav.Groups()) > 0 {
		return r.buildGrouped(in)
	}
	set := inputSet(in)
	nodes := make([]ochazukeui.TreeNode, 0, set.Len())
	for i, rec := range set.Items() {
		nodes = append(nodes, r.treeNode(in, rec, i, ""))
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
	total, visualRow := 0, 0
	active := cursor(in)
	selected := -1
	for _, g := range groups {
		open := in.Nav == nil || in.Nav.GroupExpanded(g.Label)
		label := g.Label
		badge := fmt.Sprint(g.Items.Len())
		if !open && in.Nav != nil {
			label = collapsedGroupLine(*in.Nav, g, in.Params)
			badge = ""
		}
		head := ochazukeui.TreeNode{Label: label, Tone: "accent", Expanded: &open, Badge: badge}
		if open {
			if first, ok := g.Items.First(); ok {
				head.LabelSpans = sectionHighlight(in.ScopeTarget, first.Ref(), g.Label)
			}
			if in.Nav != nil && in.Nav.HasGroupHeadingRow(g) {
				if total == active {
					selected = visualRow
				}
				total++
			}
			visualRow++
			for _, rec := range g.Items.Items() {
				if total == active {
					selected = visualRow
				}
				head.Children = append(head.Children, r.treeNode(in, rec, total, ""))
				total++
				visualRow++
			}
		} else {
			if !g.Items.Empty() {
				if total == active {
					selected = visualRow
				}
				total++
			}
			visualRow++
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
	md := fencedContent(src, param(in, "language", ""))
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
	return composeTextPrimitive(in, "composer", param(in, "hint", "enter send · esc cancel"), 3, nil), nil
}

// toastTones maps a Toast tone to the theme tone it draws with.
var toastTones = map[string]string{"info": "info", "success": "success", "warning": "warning", "error": "error"}

func toastTone(tone string) string {
	if t, ok := toastTones[tone]; ok {
		return t
	}
	return "info"
}

func buildToast(in values.ViewInput) (ochazukeui.ViewNode, error) {
	tone := toastTone(param(in, "tone", "info"))
	id := nodeID(in, "toast")
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindCard, Tone: tone, Border: true,
		Facts:    map[string]any{"toast": true, "tone": tone},
		Children: []ochazukeui.ViewNode{textNode(id+"/message", param(in, "message", ""), tone)},
	}, nil
}

// collectionFilterChips presents the same predicate state for every collection adapter.
func collectionFilterChips(nav values.Nav, id string, bare bool) []ochazukeui.ViewNode {
	var chips []string
	for _, predicate := range nav.FilterPredicates() {
		chips = append(chips, "["+values.FormatFilterPredicate(predicate)+"]")
	}
	if bare {
		if badge, ok := collectionPresetBadge(nav); ok {
			chips = append(chips, "["+badge.Text+"]")
		}
	}
	if len(chips) == 0 {
		return nil
	}
	node := textNode(id+"/filter-chips", strings.Join(chips, " "), "accent")
	node.Box = layout.Constraints{FixedH: 1}
	return []ochazukeui.ViewNode{node}
}

func collectionPresetBadge(nav values.Nav) (ochazukeui.Badge, bool) {
	count := len(nav.ActivePresets())
	if count == 0 {
		return ochazukeui.Badge{}, false
	}
	return ochazukeui.Badge{Text: fmt.Sprintf("Presets %d", count), Tone: "accent"}, true
}
