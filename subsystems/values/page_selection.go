package values

import "fmt"

func (p Page) collectionKinds(rs RunState, args Args) RunState {
	region, ok := p.RegionByID(p.route.Key() + "/" + args.String("region", ""))
	if !ok {
		return rs.Fail(fmt.Errorf("page.collectionKinds: no region %q", args["region"]))
	}
	kinds := region.source.KindsForRoute(p.route)
	items := make([]Map, 0, len(kinds))
	for _, kind := range kinds {
		label := kind
		if reader := p.Reader(); reader != nil {
			if schema, ok := reader.Schema(kind); ok && schema.Title != "" {
				label = schema.Title
			}
		}
		items = append(items, Map{"id": kind, "kind": kind, "title": label})
	}
	return rs.WithValue("", items)
}

func (p Page) selectRecord(rs RunState, args Args) RunState {
	ref, ok := args.Ref("ref")
	if !ok {
		return rs.Fail(fmt.Errorf("page.selectRecord: expected a record ref"))
	}
	fresh := p
	if p.loader != nil && p.reader != nil && p.reader.Rev() != p.revision {
		var err error
		fresh, err = p.reload()
		if err != nil {
			return rs.Fail(err)
		}
	}
	id := p.route.Key() + "/" + args.String("region", "")
	region, ok := fresh.RegionByID(id)
	if !ok {
		return rs.Fail(fmt.Errorf("page.selectRecord: no region %q", args["region"]))
	}
	nav := region.Nav().restoreSelection(ref)
	if selected, _ := nav.Selected(); selected.Ref() != ref {
		nav = nav.ExpandGroups().ClearFilter().restoreSelection(ref)
	}
	if selected, _ := nav.Selected(); selected.Ref() != ref {
		return rs.Fail(fmt.Errorf("page.selectRecord: %s is absent from %s", ref, id))
	}
	fresh = fresh.UpdateRegion(id, func(cur Region) Region {
		cur.nav = nav
		return cur
	})
	if focus := args.String("focus", ""); focus != "" {
		fresh = fresh.Focus(p.route.Key() + "/" + focus)
	}
	return rs.WithScreen(rs.Screen().updateContainingPage(id, func(Page) Page { return fresh }))
}
