package values

import (
	"fmt"
	"slices"
	"strings"
)

// WithOutline projects this collection through the configured hierarchy.
func (n Nav) WithOutline(config OutlineConfig) Nav {
	config.Parents = slices.Clone(config.Parents)
	config.LevelConfigs = slices.Clone(config.LevelConfigs)
	return n.withOutlineRecords(Outline{config: config, foldAll: config.InitialCollapsed}).rebuild()
}

// A rooted tree must see the parent links before a filter drops any ancestors.
func (n Nav) rooted() bool { return n.outline != nil && n.outline.config.RootRef != nil }

// Apply the same scope to the source and its navigation after every reload.
func (n Nav) withOutlineRecords(outline Outline) Nav {
	outline.preserveOrder = n.collectionQuery != nil && n.SortField() != ""
	outline = outline.WithRecords(n.items)
	n.items, n.outline = outline.source, &outline
	return n
}

// Outline returns the hierarchy corresponding to the current filter.
func (n Nav) Outline() (Outline, bool) {
	if n.outline == nil {
		return Outline{}, false
	}
	if !n.effectiveFilter(n.filter).Active() && n.SortField() == "" {
		return *n.outline, true
	}
	outline := *n.outline
	outline.preserveOrder = n.SortField() != ""
	return outline.project(n.projectItems(n.items, true)).attachDrawers(), true
}

func (n Nav) changeOutline(change func(Outline, Ref) Outline) Nav {
	n.viewportIntent = nil
	selected, _ := n.Selected()
	prior := *n.outline
	next := change(prior, selected.Ref())
	parentOf := func(ref Ref) Ref {
		if _, present := next.items[ref]; present {
			return next.Parent(ref)
		}
		return prior.treeParent[ref] // The change closed the drawer that held it.
	}
	n.outline = &next
	n = n.rebuild()
	visible := n.visible.Items()
	for ref := selected.Ref(); !ref.IsZero(); ref = parentOf(ref) {
		if slices.ContainsFunc(visible, func(rec Record) bool { return rec.Ref() == ref }) {
			return n.restoreSelection(ref)
		}
	}
	return n
}

// FocusOutline zooms the outline on ref and selects it; a ref outside the
// outline leaves the collection as it is.
func (n Nav) FocusOutline(ref Ref) Nav {
	if n.outline == nil {
		return n
	}
	if _, present := n.outline.items[ref]; !present {
		return n
	}
	next := n.outline.Focus(ref)
	n.outline = &next
	return n.rebuild().restoreSelection(ref)
}

func (r Region) outlineCapabilities() []Capability {
	return []Capability{
		r.collectionCapability("collection.fold", "fold outline", Region.foldOutline),
		r.collectionCapability("collection.focus", "focus subtree", Region.focusOutline),
		r.collectionCapability("collection.toggleDrawer", "open or close the row's drawer", Region.toggleDrawer),
		{
			Name: "collection.planHierarchy", Hint: "plan hierarchy edit", Owner: r.Ref(),
			Apply: func(rs RunState, args Args) RunState {
				patches, err := r.hierarchyPatches(rs.Screen().Top().Page().Reader(), args.String("action", ""))
				return rs.WithValue("", patches).Fail(err)
			},
		},
		{Name: "collection.planInsert", Hint: "plan an insertion", Owner: r.Ref(), Apply: r.planInsert},
		{Name: "collection.planMove", Hint: "plan a hierarchy move", Owner: r.Ref(), Apply: r.planMove},
		{Name: "collection.openHierarchyInput", Hint: "edit a hierarchy title", Owner: r.Ref(), Apply: r.openHierarchyInput},
		{Name: "collection.keepViewport", Hint: "keep the collection in view", Owner: r.Ref(), Apply: r.keepViewport},
		{Name: "collection.statusProperty", Hint: "read the outline's status property", Owner: r.Ref(), Apply: r.statusProperty},
	}
}

func (r Region) hierarchyPatches(reader GraphReader, action string) ([]PropertyPatch, error) {
	record, ok := r.Selected()
	if !ok || r.nav.outline.InDrawer(record.Ref()) {
		return nil, nil
	}
	outline, err := r.currentHierarchy(reader, QuerySpec{Kind: record.Kind()})
	if err != nil {
		return nil, err
	}
	return outline.Plan(record.Ref(), action), nil
}

func (r Region) currentHierarchy(reader GraphReader, spec QuerySpec) (Outline, error) {
	outline := *r.nav.outline
	if reader == nil {
		return outline, nil
	}
	rows, err := reader.Query(spec)
	if err != nil {
		return Outline{}, err
	}
	// This query has no view sort. Plan edits in the saved sibling order.
	outline.preserveOrder = false
	return outline.WithRecords(rows), nil
}

func (r Region) foldOutline(args Args) Region {
	r.nav = r.nav.changeOutline(func(outline Outline, selected Ref) Outline {
		return outline.Fold(selected, args.String("action", "toggle"))
	})
	return r
}

func (r Region) focusOutline(args Args) Region {
	if args.String("action", "") == "up" {
		previous := r.nav.outline.FocusRef()
		if previous.IsZero() {
			return r
		}
		r.nav = r.nav.changeOutline(func(outline Outline, _ Ref) Outline { return outline.FocusUp() }).restoreSelection(previous)
		return r
	}
	r.nav = r.nav.changeOutline(func(outline Outline, selected Ref) Outline {
		if args.Bool("exit", false) {
			selected = Ref{}
		}
		return outline.Focus(selected)
	})
	return r
}

func (r Region) inputCapability() Capability {
	return Capability{
		Name: "input.open", Hint: "edit inline", Owner: r.Ref(),
		Apply: r.openCommandInput,
	}
}

func (r Region) openCommandInput(rs RunState, args Args) RunState {
	if args.String("submitVerb", "") == "" || args.String("submitField", "") == "" {
		return rs.Fail(fmt.Errorf("input.open requires a submit verb and field"))
	}
	close := func(rs RunState) RunState {
		return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), Region.CloseInput))
	}
	input := newCommandTextInput(r.ID()+"/input", args, close).withInlinePlacement(args.String("inline", ""))
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region { return cur.WithInput(input) }))
}

const queryFacetScanCap = 250

// queryDraftSource snapshots the collection once when the editor opens.
func (n Nav) queryDraftSource() (RecordSet, []Field, error) {
	if n.collectionQuery != nil {
		partialGroups := slices.ContainsFunc(n.groupSources, func(group Group) bool {
			return group.Items.Len() < group.Items.TotalItems()
		})
		if partialGroups || n.rooted() || n.effectiveFilter(n.filter).withoutEmptyRules().Active() || n.items.Len() < n.items.TotalItems() {
			source, err := n.querySourceCapped()
			if err != nil {
				return RecordSet{}, nil, err
			}
			return source, slices.Concat(n.mountedFields, source.AllFields()), nil
		}
		return n.items.Limit(queryFacetScanCap), slices.Clone(n.mountedFields), nil
	}

	source := n.items
	switch {
	case n.panes != nil:
		source = n.panes.source
	case len(n.groupSources) > 0:
		source, err := n.querySourceCapped()
		if err != nil {
			return RecordSet{}, nil, err
		}
		return source, slices.Concat(n.items.fields, source.AllFields()), nil
	case n.querySource != nil:
		source = *n.querySource
	}
	if source.allItems != nil {
		source.items = source.allItems
	}
	source = source.Limit(queryFacetScanCap)
	fields := source.AllFields()
	if n.querySource != nil {
		fields = slices.Concat(n.items.AllFields(), fields)
	}
	return source, fields, nil
}

func (n Nav) querySourceCapped() (RecordSet, error) {
	if n.panes != nil {
		return n.panes.source.Limit(queryFacetScanCap), nil
	}
	if n.collectionQuery != nil {
		return n.collectionQuery.load(FilterSpec{}, nil, NewPagination(1, queryFacetScanCap))
	}
	total := 0
	for _, group := range n.groupSources {
		total += group.Items.TotalItems()
	}
	var rows []Record
	var fields []Field
	for _, group := range n.groupSources {
		set := group.Items
		fields = append(fields, set.fields...)
		if total <= queryFacetScanCap && set.Len() < set.TotalItems() {
			var err error
			set, err = set.Page(1, set.TotalItems())
			if err != nil {
				return RecordSet{}, err
			}
			fields = append(fields, set.fields...)
		}
		remaining := queryFacetScanCap - len(rows)
		rows = append(rows, set.items[:min(remaining, set.Len())]...)
	}
	return NewRecordSet(rows, nil).WithFields(fields), nil
}

func (n Nav) updateMountedFields() Nav {
	if n.collectionQuery != nil {
		n.mountedFields = n.items.AllFields()
	}
	return n
}

// FilterSource supplies all source rows for property discovery and value counts.
func (n Nav) FilterSource() (RecordSet, error) {
	if n.panes != nil {
		return n.panes.source, nil
	}
	if n.collectionQuery != nil {
		return n.collectionQuery.readFilterSource(FilterSpec{})
	}
	if len(n.groupSources) > 0 {
		groups := slices.Clone(n.groupSources)
		for i, group := range groups {
			all, err := group.Items.All()
			if err != nil {
				return RecordSet{}, err
			}
			groups[i] = NewGroup(group.Label, all)
		}
		return flattenGroups(groups), nil
	}
	if n.querySource != nil {
		return n.querySource.All()
	}
	return n.items.All()
}

// FilterValues reads complementary predicates through the collection's query,
// so option counts use exactly the same candidate scope as selecting the field.
func (n Nav) FilterValues(field string) (RecordSet, error) {
	filter := n.effectiveFilter(n.filter)
	if n.collectionQuery != nil {
		return n.collectionQuery.readFilterSource(filter.resolved(n.items.AllFields()).withoutField(field))
	}
	if n.panes != nil {
		return n.panes.source.Filter(filter.withoutField(field)), nil
	}
	sources := []RecordSet{n.items}
	if n.querySource != nil {
		sources = []RecordSet{*n.querySource}
	}
	if len(n.groupSources) > 0 {
		sources = nil
		for _, group := range n.groupSources {
			sources = append(sources, group.Items)
		}
	}
	vocabulary := n.items.AllFields()
	for _, source := range sources {
		all, err := source.All()
		if err != nil {
			return RecordSet{}, err
		}
		vocabulary = append(vocabulary, all.AllFields()...)
	}
	context := filter.resolved(vocabulary).withoutField(field)
	var rows []Record
	var fields []Field
	seen := map[Ref]bool{}
	for _, source := range sources {
		for _, op := range []string{"empty", "nonempty"} {
			set, err := source.WithFields(vocabulary).FilterAll(context.WithPredicate(PropertyPredicate{Field: field, Op: op}))
			if err != nil {
				return RecordSet{}, err
			}
			fields = append(fields, set.AllFields()...)
			for _, record := range set.Items() {
				if !seen[record.Ref()] {
					rows = append(rows, record)
					seen[record.Ref()] = true
				}
			}
		}
	}
	return NewRecordSet(rows, nil).WithFields(fields), nil
}

// FilterPredicates returns the active structured and recognized inline predicates.
func (n Nav) FilterPredicates() []PropertyPredicate {
	return n.Filter().PropertyPredicates(n.filterFields())
}

// Only inline comparisons need a vocabulary to distinguish field:value
// from literal text. Structured rules already carry their field names.
func (n Nav) filterFields() []Field {
	if !n.filter.hasInlineTerms() {
		return nil
	}
	fields := n.items.fields
	if n.querySource != nil {
		fields = slices.Concat(fields, n.querySource.fields)
	}
	if !n.filter.needsFieldDiscovery(fields) {
		return fields
	}
	// The source may include extra properties absent from its schema.
	fields = n.items.AllFields()
	if n.querySource != nil {
		fields = append(fields, n.querySource.AllFields()...)
	}
	return fields
}

func (f FilterSpec) hasInlineTerms() bool {
	return strings.ContainsAny(f.Query, ":=") || slices.ContainsFunc(f.all, FilterSpec.hasInlineTerms)
}

func (f FilterSpec) needsFieldDiscovery(fields []Field) bool {
	for _, token := range queryTokens(f.Query) {
		if p, ok := inlinePredicate(token); ok && !slices.ContainsFunc(fields, func(field Field) bool { return strings.EqualFold(p.Field, field.Name) }) {
			return true
		}
	}
	return slices.ContainsFunc(f.all, func(part FilterSpec) bool { return part.needsFieldDiscovery(fields) })
}

func (r Region) pickCollectionValueWith(rs RunState, view string, params Map, customize func(Page) Page, choose func(RunState, Record) RunState) RunState {
	loader := rs.Screen().Top().Page().Loader()
	if loader == nil {
		return rs.Fail(fmt.Errorf("collection picker requires a page loader"))
	}
	page, err := loader.Open(Route{View: view, Params: params})
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(region Region) Region { return region.WithSelection(choose) })
	if customize != nil {
		page = customize(page)
	}
	return rs.WithScreen(rs.Screen().Push(page))
}

func (r Region) toggleFilterSetting(rs RunState, args Args) RunState {
	settingKey := args.String("setting", "")
	field := args.String("field", "")
	if field == "" {
		return rs.Fail(fmt.Errorf("collection.toggleFilterSetting requires a field"))
	}
	pred := PropertyPredicate{Field: field, Op: "neq", Value: "0"}
	next := !slices.Contains(r.nav.Filter().Predicates(), pred)

	reader := rs.Screen().Top().Page().Reader()
	screen := rs.Screen()
	if settingKey != "" && reader != nil {
		if rec, err := reader.Load(Ref{Kind: "setting", ID: settingKey}); err == nil {
			if saved, err := rec.Set("value", next); err == nil {
				screen = screen.refreshRecord(rec.Ref(), saved)
			}
		}
	}
	baseTitle := args.String("title", r.Title())
	nextTitle := pickerTitleWithFilter(baseTitle, next)
	page := screen.Top().Page().UpdateRegion(r.ID(), func(cur Region) Region {
		filter := cur.nav.filter
		if next {
			filter = filter.WithPredicate(pred)
		} else {
			filter = filter.RemovePredicate(pred)
		}
		cur.nav = cur.nav.WithFilter(filter)
		cur.title = nextTitle
		return cur
	})
	page.title = nextTitle
	return rs.WithScreen(screen.withTop(page))
}

func pickerTitleWithFilter(baseTitle string, enabled bool) string {
	state := "OFF"
	if enabled {
		state = "ON"
	}
	return fmt.Sprintf("%s [With panes: %s · f:toggle]", baseTitle, state)
}

func (r Region) adjustSectionPage(args Args) Region {
	section := args.String("section", "")
	if section == "" {
		if rec, ok := r.Selected(); ok {
			section = rec.Field("section").DisplayText()
		}
	}
	if section == "" {
		return r
	}
	_, hasValue := args["value"]
	r.nav = r.nav.withSectionPage(section, args.Int("by", 0), hasValue, args.Int("value", 0))
	return r
}
