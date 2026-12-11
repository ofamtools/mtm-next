package subsystems

import (
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// withRefKinds drops a route's record when route.open names the kinds it
// accepts (refKinds) and the record is of another kind, so a page scoped by
// its route record opens unscoped from anywhere else.
func withRefKinds(route values.Route, a values.Args) values.Route {
	kinds := a.Strings("refKinds")
	if len(kinds) == 0 || route.Ref == nil || slices.Contains(kinds, route.Ref.Kind) {
		return route
	}
	route.Ref = nil
	return route
}

// replaceActiveTab opens route in place of the active tab (route.open with
// replaceTab), closing overlays, instead of opening another tab beside it.
func (p *Prototype) replaceActiveTab(rs values.RunState, route values.Route) values.RunState {
	page, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().ReplaceActiveTab(page))
}
