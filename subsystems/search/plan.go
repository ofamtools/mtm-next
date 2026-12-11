package search

import (
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// QueryPlan captures how a query's fetched candidates are refined and paged.
type QueryPlan struct {
	spec   values.QuerySpec
	fields []string
	engine engine
}

func newPlan(spec values.QuerySpec, e engine) QueryPlan {
	spec = copySpec(spec)
	return QueryPlan{spec: spec, fields: slices.Sorted(maps.Keys(spec.Where)), engine: e}
}

// Spec returns a copy of the query descriptor. Where entries are copied as
// values, with their comparison semantics supplied by RecordSet.Where.
func (p QueryPlan) Spec() values.QuerySpec { return copySpec(p.spec) }

// IsPaged reports whether the query asks for a page.
func (p QueryPlan) IsPaged() bool { return p.spec.Page != nil }

// Page returns the requested page, or the default pagination value when unpaged.
func (p QueryPlan) Page() values.Pagination {
	if p.IsPaged() {
		return *p.spec.Page
	}
	return values.Pagination{}
}

// CanStorePage reports whether pagination can precede all in-memory steps.
func (p QueryPlan) CanStorePage() bool {
	return !p.IsTextSearch() && len(p.spec.Sort) == 0 && len(p.fields) == 0 && len(p.spec.Hops) == 0 && (p.spec.Filter == nil || !p.spec.Filter.Active() || p.storeActiveOnly())
}

// IncludesArchived reports whether the query requests archived records.
func (p QueryPlan) IncludesArchived() bool {
	return p.spec.IncludeArchived || p.hasField("archiveStatus") || p.hasField("archivedAt") ||
		(p.spec.Filter != nil && !p.storeActiveOnly() && (p.spec.Filter.ReferencesField("archiveStatus") || p.spec.Filter.ReferencesField("archivedAt")))
}

func (p QueryPlan) storeActiveOnly() bool {
	return !p.spec.IncludeArchived && !p.IsTextSearch() && p.spec.Filter != nil && p.spec.Filter.OnlyEqualRule("archiveStatus", "active")
}

// IsTextSearch reports whether the store needs to search query text.
func (p QueryPlan) IsTextSearch() bool { return p.spec.Query != "" }

// Refine applies Where and any needed sort, caps the result when limit is
// positive, then follows Hops. The caller fetches the text search candidates.
func (p QueryPlan) Refine(set values.RecordSet, alreadySorted bool, limit int) values.RecordSet {
	return p.engine.refine(p.spec, p.fields, set, alreadySorted, limit)
}

// CutPage returns a copy of items restricted to the requested page.
func (p QueryPlan) CutPage(items []values.Record) []values.Record {
	return p.engine.cutPage(items, p.spec.Page)
}

func (p QueryPlan) hasField(name string) bool {
	_, ok := p.spec.Where[name]
	return ok
}

func copySpec(spec values.QuerySpec) values.QuerySpec {
	spec.Where = maps.Clone(spec.Where)
	spec.Sort = slices.Clone(spec.Sort)
	spec.Hops = slices.Clone(spec.Hops)
	if spec.Filter != nil {
		filter := *spec.Filter
		spec.Filter = &filter
	}
	if spec.Page != nil {
		page := *spec.Page
		spec.Page = &page
	}
	return spec
}
