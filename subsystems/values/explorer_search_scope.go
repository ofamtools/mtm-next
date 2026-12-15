package values

import "strings"

// SourceKind returns the collection's configured noun, including an empty
// collection whose route supplies its query kind.
func (r Region) SourceKind(route Route) string {
	if r.source.Kind != "" {
		return r.source.Kind
	}
	return Args(route.Params).String("kind", "")
}

// AdoptRegionPage replaces the page containing region id with next, the same
// authored page opened on another route. Focus, inputs, cursors and scrolls
// carry over by authored region name, because route parameters are part of a
// region's identity. When next is a shell still waiting for its data, rows
// already on screen stay until the load lands.
func (s Screen) AdoptRegionPage(id string, next Page) Screen {
	return s.updateContainingPage(id, func(prior Page) Page { return prior.handOver(next) })
}

func (p Page) handOver(next Page) Page {
	rekey := func(id string) string { return next.route.Key() + strings.TrimPrefix(id, p.route.Key()) }
	next = next.patchRuntime(p.properties)
	next.tabSubject, next.tabTitle, next.tabID = p.tabSubject, p.tabTitle, p.tabID
	if len(p.tabViews) > 0 {
		next.tabViews = p.tabViews
	}
	for _, old := range p.regions {
		next = next.UpdateRegion(rekey(old.ID()), func(fresh Region) Region {
			out := old.refresh(fresh)
			if fresh.loading && !old.nav.Items().Empty() {
				out.nav = old.nav
				out.loading, out.loadingLabel = false, ""
			}
			return out
		})
	}
	return next.Focus(rekey(p.focusID))
}
