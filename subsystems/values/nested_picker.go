package values

import (
	"cmp"
	"fmt"
	"strings"
)

const trailSeparator = " › "

// NestedLevel is one list of a nested picker. Its Route names the page whose
// focused region supplies the rows, columns and view, so any page definition
// can serve as a level. Rows with children open the next level; the others are
// leaves that Choose accepts.
type NestedLevel struct {
	Crumb       string
	Route       Route
	HasChildren func(Record) bool
	Children    func(Record) (NestedLevel, error)
	Choose      func(RunState, Record) RunState
}

// nestedPicker is trait "nested": the level a region shows and the region it
// was drilled from, kept whole so stepping back restores its cursor and filter.
type nestedPicker struct {
	level  NestedLevel
	parent *Region
}

// WithNested makes r the root level of a nested picker.
func (r Region) WithNested(level NestedLevel) Region {
	r.nested = &nestedPicker{level: level}
	return r.WithSelection(acceptNested)
}

// OpenNested pushes one modal that shows level and drills in place.
func (rs RunState) OpenNested(loader PageLoader, level NestedLevel) RunState {
	if loader == nil {
		return rs.Fail(fmt.Errorf("nested picker requires a page loader"))
	}
	page, err := loader.Open(level.Route)
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(region Region) Region { return region.WithNested(level) })
	return rs.WithScreen(rs.Screen().Push(page))
}

// acceptNested accepts a row: one with children drills in, a leaf is chosen.
func acceptNested(rs RunState, picked Record) RunState {
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	switch level := region.nested; {
	case level == nil:
		return rs
	case region.opensLevel(picked):
		return region.drillInto(rs, picked)
	case level.level.Choose != nil:
		return level.level.Choose(rs, picked)
	}
	return rs
}

func (r Region) opensLevel(rec Record) bool {
	return r.nested != nil && r.nested.level.HasChildren != nil && r.nested.level.HasChildren(rec)
}

func (r Region) canDrillDown() bool {
	rec, ok := r.Selected()
	return ok && r.listActive() && r.opensLevel(rec)
}

func (r Region) canStepBack() bool {
	return r.listActive() && r.nested != nil && r.nested.parent != nil
}

// listActive reports whether keys still act on the list: always, unless an
// input other than its filter is open and has to close first.
func (r Region) listActive() bool { return r.input == nil || r.input.IsCollectionQuery() }

// drillInto replaces the list with the level rec opens.
func (r Region) drillInto(rs RunState, rec Record) RunState {
	level, err := r.nested.level.Children(rec)
	if err != nil {
		return rs.Fail(err)
	}
	child, err := r.openLevel(rs.Screen().Top().Page().Loader(), level)
	if err != nil {
		return rs.Fail(err)
	}
	if r.input != nil && r.input.IsCollectionQuery() {
		r = r.AcceptFilter(r.input.Value())
	}
	child = child.WithNested(level)
	child.nested.parent = &r
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(Region) Region { return child }))
}

// openLevel reads level's page and gives its list this region's identity.
func (r Region) openLevel(loader PageLoader, level NestedLevel) (Region, error) {
	if loader == nil {
		return r, fmt.Errorf("nested picker requires a page loader")
	}
	page, err := loader.Open(level.Route)
	if err != nil {
		return r, err
	}
	region, ok := page.FocusedRegion()
	if !ok {
		return r, fmt.Errorf("nested picker: page %q has no list", level.Route.View)
	}
	region.id = r.id
	return region, nil
}

func (r Region) stepBack(args Args) Region {
	for range max(1, args.Int("count", 1)) {
		if !r.canStepBack() {
			break
		}
		r = *r.nested.parent
	}
	return r
}

// refreshNested reads the shown level again, or the root through fresh.
func (r Region) refreshNested(loader PageLoader, fresh Region) Region {
	if r.nested != nil && r.nested.parent != nil {
		level, err := r.openLevel(loader, r.nested.level)
		if err != nil {
			return r
		}
		fresh = level
	}
	next := r.refresh(fresh)
	next.nested = r.nested
	return next
}

// NestedTrail lists the crumbs from the root to the level shown.
func (r Region) NestedTrail() []string {
	if r.nested == nil {
		return nil
	}
	var trail []string
	if r.nested.parent != nil {
		trail = r.nested.parent.NestedTrail()
	}
	return append(trail, r.nested.level.Crumb)
}

func (r Region) nestedPath() string { return strings.Join(r.NestedTrail(), trailSeparator) }

// nestedFacts are the facts of traits "nested" and "trail".
func (r Region) nestedFacts() Map {
	typing, query := r.input != nil && r.input.IsCollectionQuery(), r.nav.queryText()
	if typing {
		query = r.input.Value()
	}
	return Map{
		"canDrillDown": r.canDrillDown(),
		"canStepBack":  r.canStepBack(),
		"trailDepth":   len(r.NestedTrail()) - 1,
		"trailPath":    r.nestedPath(),
		"typingFilter": typing,
		"queryEmpty":   query == "",
	}
}

func (r Region) nestedCapabilities() []Capability {
	var caps []Capability
	if r.canDrillDown() {
		caps = append(caps, Capability{Name: "picker.drill", Hint: "open", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			rec, _ := r.Selected()
			return r.drillInto(rs, rec)
		}})
	}
	if r.canStepBack() {
		caps = append(caps, r.collectionCapability("picker.back", "back", Region.stepBack))
	}
	return caps
}

// NounRecordLevels lists nouns at the root and drills into the chosen noun's
// records. A record opens next when it has children there, else Choose runs.
func NounRecordLevels(reader GraphReader, crumb string, kinds []string, includeArchived bool, records NestedLevel) NestedLevel {
	return NestedLevel{
		Crumb:       crumb,
		Route:       Route{View: "noun_picker", Params: Map{"items": nounRows(reader, kinds, includeArchived)}},
		HasChildren: func(Record) bool { return true },
		Children: func(noun Record) (NestedLevel, error) {
			level := records
			level.Crumb = noun.Field("plural").DisplayText()
			level.Route = Route{View: "record_picker", SetSpec: &QuerySpec{Kind: noun.Ref().ID, IncludeArchived: includeArchived}}
			return level, nil
		},
	}
}

// nounRows is one row per kind, in the order given. Rows carry only what
// the picker shows, so a filter never matches text inside a noun's schema.
func nounRows(reader GraphReader, kinds []string, includeArchived bool) RecordSet {
	rows := make([]Record, 0, len(kinds))
	for _, kind := range kinds {
		schema, _ := reader.Schema(kind)
		label := HumanizeLabel(kind)
		fields := Map{"id": kind, "title": cmp.Or(schema.Title, label), "plural": cmp.Or(schema.Plural, label)}
		spec := QuerySpec{Kind: kind, IncludeArchived: includeArchived, Page: NewPagination(1, 1)}
		if set, err := reader.Query(spec); err == nil {
			fields["count"] = set.TotalItems()
		}
		rows = append(rows, NewRecord(Ref{Kind: "noun", ID: kind}, Schema{}, fields, nil, nil))
	}
	return NewRecordSet(rows, nil)
}
