package values

import "maps"

// CollectionCreateKind returns the registered noun of the focused collection.
// Its source, rather than its visible rows, also identifies an empty collection.
func (p Page) CollectionCreateKind() string {
	page, region := p.FocusedLeaf()
	source := region.source.ForRoute(page.Route())
	return page.collectionCreateKind(region, source)
}

func (p Page) collectionCreateKind(region Region, source SourceConfig) string {
	if region.NounKind() != "list" || p.Reader() == nil {
		return ""
	}
	kind := source.Kind
	if kind == "" {
		switch {
		case region.nav.collectionQuery != nil:
			kind = region.nav.collectionQuery.base.Kind
		case source.From == SourceQuery && region.Follows() != "":
			parent, _ := p.RegionByID(region.Follows())
			noun, _ := parent.Selected()
			kind = noun.NamedKind()
		case source.From == SourceQuery:
			if route := p.Route(); route.SetSpec != nil {
				kind = route.SetSpec.Kind
			} else {
				kind = Args(route.Params).String("kind", "")
			}
		}
		if kind == "" {
			kind = source.ProjectedKind(p.Route())
		}
	}
	if kind != "" {
		if _, ok := p.Reader().Schema(kind); ok {
			return kind
		}
	}
	return ""
}

// CollectionCreateDraft applies the focused source's equality scope and draft
// defaults before explicit caller fields.
func (p Page) CollectionCreateDraft(fields Map) (string, Map) {
	page, region := p.FocusedLeaf()
	route := page.Route()
	source := region.source.ForRoute(route)
	kind := page.collectionCreateKind(region, source)
	if kind == "" {
		return "", nil
	}
	draft := make(Map)
	maps.Copy(draft, source.CreateFields)
	maps.Copy(draft, source.Where)
	if source.From == SourceQuery && region.Follows() == "" {
		if route.SetSpec != nil && (source.Kind == "" || route.SetSpec.Kind == kind) {
			maps.Copy(draft, route.SetSpec.Where)
		}
		if route.Ref != nil {
			if rule := source.RouteScope[route.Ref.Kind]; rule.Where != "" {
				draft[rule.Where] = *route.Ref
			}
		}
	}
	maps.Copy(draft, fields)
	return kind, draft
}
