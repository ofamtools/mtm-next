package values

import (
	"fmt"
	"slices"
	"strings"
)

// WithOutline projects this collection through the configured hierarchy.
func (n Nav) WithOutline(config OutlineConfig) Nav {
	outline := NewOutline(n.items, config.Parent, config.Order)
	outline.statusField = config.Status
	n.outline = &outline
	return n.rebuild()
}

// Outline returns the hierarchy corresponding to the current filter.
func (n Nav) Outline() (Outline, bool) {
	if n.outline == nil {
		return Outline{}, false
	}
	if !n.filter.Active() && n.SortField() == "" {
		return *n.outline, true
	}
	outline := *n.outline
	outline.preserveOrder = n.SortField() != ""
	return outline.WithRecords(n.projectItems(n.items, true)), true
}

func (n Nav) changeOutline(change func(Outline, Ref) Outline) Nav {
	n.viewportIntent = nil
	selected, _ := n.Selected()
	next := change(*n.outline, selected.Ref())
	n.outline = &next
	n = n.rebuild()
	visible := n.visible.Items()
	for ref := selected.Ref(); !ref.IsZero(); ref = next.Parent(ref) {
		if slices.ContainsFunc(visible, func(rec Record) bool { return rec.Ref() == ref }) {
			return n.restoreSelection(ref)
		}
	}
	return n
}

func cycleChoice(options []string, current string, args Args) string {
	index := slices.Index(options, current)
	if index < 0 {
		return options[0]
	}
	size := len(options)
	direction := args.Int("dir", 1) % size
	return options[(index+direction+size)%size]
}

func (r Region) viewCapabilities() []Capability {
	var caps []Capability
	if len(r.viewKeys) > 1 || len(r.viewStyles) > 1 {
		caps = append(caps, Capability{Name: "view.cycle", Hint: "cycle view", Owner: r.Ref(), Apply: r.cycleView})
	}
	if len(r.viewStyles) > 1 {
		caps = append(caps, Capability{Name: "style.cycle", Hint: "cycle style", Owner: r.Ref(), Apply: r.cycleStyle})
	}
	return caps
}

func (r Region) cycleView(rs RunState, args Args) RunState {
	if len(r.viewKeys) < 2 {
		return r.cycleStyleWithLabel(rs, args, "View")
	}
	next := cycleChoice(r.viewKeys, r.viewKey, args)
	screen := rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
		cur.viewKey = next
		return cur
	})
	return rs.WithScreen(screen.Notify(Toast{Message: "View: " + next, Tone: "info"}))
}

func (r Region) cycleStyle(rs RunState, args Args) RunState {
	return r.cycleStyleWithLabel(rs, args, "Style")
}

func (r Region) cycleStyleWithLabel(rs RunState, args Args, label string) RunState {
	next := cycleChoice(r.viewStyles, r.viewStyle, args)
	screen := rs.Screen()
	if r.viewStyleSetting != "" {
		page, _ := screen.Top().Page().FocusedLeaf()
		if reader := page.Reader(); reader != nil {
			ref := Ref{Kind: "setting", ID: r.viewStyleSetting}
			rec, err := reader.Load(ref)
			if err != nil {
				return rs.Fail(err)
			}
			saved, err := rec.Set("value", next)
			if err != nil {
				return rs.Fail(err)
			}
			screen = screen.RefreshRecord(ref, saved)
		}
	}
	screen = screen.UpdateRegion(r.ID(), func(cur Region) Region {
		cur.viewStyle = next
		return cur
	})
	return rs.WithScreen(screen.Notify(Toast{Message: label + ": " + next, Tone: "info"}))
}

func (r Region) outlineCapabilities() []Capability {
	return []Capability{
		r.collectionCapability("collection.fold", "fold outline", Region.foldOutline),
		r.collectionCapability("collection.focus", "focus subtree", Region.focusOutline),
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
	if !ok {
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
	return outline.WithRecords(rows), nil
}

func (r Region) foldOutline(args Args) Region {
	r.nav = r.nav.changeOutline(func(outline Outline, selected Ref) Outline {
		return outline.Fold(selected, args.String("action", "toggle"))
	})
	return r
}

func (r Region) focusOutline(args Args) Region {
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

func (n Nav) exceedsFacetScanCap() bool {
	if len(n.groupSources) > 0 {
		total := 0
		for _, group := range n.groupSources {
			total += group.Items.TotalItems()
			if total > queryFacetScanCap {
				return true
			}
		}
		return false
	}
	return n.items.TotalItems() > queryFacetScanCap ||
		(n.querySource != nil && n.querySource.TotalItems() > queryFacetScanCap)
}

func (n Nav) querySourceCapped() (RecordSet, error) {
	if n.exceedsFacetScanCap() {
		if n.querySource != nil {
			return n.querySource.Limit(queryFacetScanCap).WithFields(n.querySource.fields), nil
		}
		if len(n.groupSources) > 0 {
			var rows []Record
			var fields []Field
			for _, group := range n.groupSources {
				fields = append(fields, group.Items.fields...)
				remaining := queryFacetScanCap - len(rows)
				rows = append(rows, group.Items.items[:min(remaining, group.Items.Len())]...)
			}
			return NewRecordSet(rows, nil).WithFields(fields), nil
		}
		return n.items.Limit(queryFacetScanCap).WithFields(n.items.fields), nil
	}
	return n.FilterSource()
}

// FilterSource supplies all source rows for property discovery and value counts.
func (n Nav) FilterSource() (RecordSet, error) {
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
	context := n.filter.resolved(vocabulary).withoutField(field)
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
	fields := n.items.AllFields()
	if n.querySource != nil {
		fields = append(fields, n.querySource.AllFields()...)
	}
	return n.filter.PropertyPredicates(fields)
}

// ClearFilter clears text and property comparisons together.
func (n Nav) ClearFilter() Nav { return n.WithFilter(FilterSpec{}) }

func (r Region) filterByCapability() Capability {
	return Capability{Name: "collection.filterBy", Hint: "filter by property", Owner: r.Ref(), Apply: func(rs RunState, args Args) RunState {
		if field := args.String("field", ""); field != "" {
			predicate := PropertyPredicate{Field: field, Op: args.String("op", "eq"), Value: args.String("value", "")}
			return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(current Region) Region {
				current.nav = current.nav.WithFilter(current.nav.Filter().TogglePredicate(predicate))
				return current
			}))
		}
		source, err := r.nav.FilterSource()
		if err != nil {
			return rs.Fail(err)
		}
		return r.pickFilterProperty(rs, source, args.String("picker", ""))
	}}
}

func (r Region) pickFilterProperty(rs RunState, source RecordSet, picker string) RunState {
	fields := source.WithFields(append(source.AllFields(), r.nav.items.AllFields()...)).AllFields()
	slices.SortFunc(fields, func(a, b Field) int { return strings.Compare(a.Name, b.Name) })
	rows := make([]Record, 0, len(fields))
	for _, field := range fields {
		rows = append(rows, NewRecord(Ref{Kind: "field", ID: field.Name}, Schema{}, Map{
			"title": field.Name, "description": field.Label, "field": field.Name,
		}, nil, nil))
	}
	return r.pickCollectionValue(rs, picker, "Filter by property", rows, func(state RunState, picked Record) RunState {
		state = state.WithScreen(state.Screen().Pop())
		return r.pickFilterValue(state, picked.Field("field").DisplayText(), picker)
	})
}

func (r Region) pickFilterValue(rs RunState, field, picker string) RunState {
	source, err := r.nav.FilterValues(field)
	if err != nil {
		return rs.Fail(err)
	}
	options := source.PossibleValuesWithEmpty(field)
	empty := source.Filter(FilterSpec{}.WithPredicate(PropertyPredicate{Field: field, Op: "empty"})).Len()
	rows := make([]Record, 0, len(options)+2)
	add := func(op, value, label string, count int) {
		rows = append(rows, NewRecord(Ref{Kind: "field", ID: fmt.Sprintf("%s/%d", field, len(rows))}, Schema{}, Map{
			"title": label, "description": fmt.Sprintf("%d records", count), "field": field, "op": op, "value": value, "count": count,
		}, nil, nil))
	}
	add("empty", "", "(empty)", empty)
	add("nonempty", "", "(non-empty)", source.Len()-empty)
	for _, option := range options {
		if option.Value != "" {
			add("eq", option.Value, option.Label, option.Count)
		}
	}
	return r.pickCollectionValue(rs, picker, "Filter "+field, rows, func(state RunState, picked Record) RunState {
		predicate := PropertyPredicate{Field: field, Op: picked.Field("op").DisplayText(), Value: picked.Field("value").DisplayText()}
		screen := state.Screen().Pop().UpdateRegion(r.ID(), func(current Region) Region {
			current.nav = current.nav.WithFilter(current.nav.Filter().TogglePredicate(predicate))
			return current
		})
		return state.WithScreen(screen)
	})
}

// pickCollectionValue composes a configured page with ordinary records and a selection action.
func (r Region) pickCollectionValue(rs RunState, view, title string, rows []Record, choose func(RunState, Record) RunState) RunState {
	return r.pickCollectionValueWith(rs, view, Map{"title": title, "items": rows}, nil, choose)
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
	title := Map{"title": pickerTitleWithFilter(baseTitle, next)}
	page := screen.Top().Page().UpdateRegion(r.ID(), func(cur Region) Region {
		filter := cur.nav.Filter()
		if next {
			filter = filter.WithPredicate(pred)
		} else {
			filter = filter.RemovePredicate(pred)
		}
		cur.nav = cur.nav.WithFilter(filter)
		return cur.patchRuntime(title)
	})
	return rs.WithScreen(screen.withTop(page.patchRuntime(title)))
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
