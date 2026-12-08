package values

import "fmt"

// RegionSourceKinds identifies the kinds addressed by the region's source,
// including when its current collection has no selected records.
func (p Page) RegionSourceKinds(region Region) []string {
	for range p.regions {
		if region.source.Kind != "" {
			return []string{region.source.Kind}
		}
		if kinds := region.source.KindsForRoute(p.route); len(kinds) > 0 {
			return kinds
		}
		parent, ok := p.RegionByID(region.Follows())
		if !ok {
			break
		}
		region = parent
	}
	if p.route.SetSpec != nil && p.route.SetSpec.Kind != "" {
		return []string{p.route.SetSpec.Kind}
	}
	if kind := Args(p.route.Params).String("kind", ""); kind != "" {
		return []string{kind}
	}
	if p.route.Ref != nil && p.route.Ref.Kind != "" {
		return []string{p.route.Ref.Kind}
	}
	return nil
}

func (p Page) collectionKinds(rs RunState, args Args) RunState {
	region, ok := p.RegionByID(p.route.Key() + "/" + args.String("region", ""))
	if !ok {
		return rs.Fail(fmt.Errorf("page.collectionKinds: no region %q", args["region"]))
	}
	kinds := region.source.KindsForRoute(p.route)
	if len(kinds) == 0 && region.Follows() != "" {
		if parent, ok := p.RegionByID(region.Follows()); ok {
			kinds = parent.source.KindsForRoute(p.route)
		}
	}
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
	id := p.FocusID()
	if region := args.String("region", ""); region != "" {
		id = p.route.Key() + "/" + region
	}
	region, ok := fresh.RegionByID(id)
	if !ok {
		return rs.Fail(fmt.Errorf("page.selectRecord: no region %q", args["region"]))
	}
	var err error
	if fresh, region, ok, err = fresh.syncFollowedKind(region, ref); err != nil {
		return rs.Fail(err)
	} else if !ok {
		return rs.Fail(fmt.Errorf("page.selectRecord: %s is absent from %s", ref, id))
	}
	nav := selectInNav(region.Nav(), ref)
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
	fresh, err = fresh.SyncCollections()
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().updateContainingPage(id, func(Page) Page { return fresh }))
}

func (p Page) syncFollowedKind(region Region, ref Ref) (Page, Region, bool, error) {
	if region.Follows() == "" || region.source.From != SourceQuery || region.source.Kind != "" || ref.Kind == "" {
		return p, region, true, nil
	}
	parent, ok := p.RegionByID(region.Follows())
	if !ok {
		return p, region, true, nil
	}
	kindRef := Ref{Kind: "noun", ID: ref.Kind}
	if sel, ok := parent.Selected(); ok && sel.Ref() == kindRef {
		return p, region, true, nil
	}
	parentNav := selectInNav(parent.Nav(), kindRef)
	if sel, _ := parentNav.Selected(); sel.Ref() != kindRef {
		return p, region, false, nil
	}
	p = p.UpdateRegion(parent.ID(), func(cur Region) Region {
		cur.nav = parentNav
		return cur
	})
	synced, err := p.SyncCollections()
	if err != nil {
		return p, region, false, err
	}
	updated, _ := synced.RegionByID(region.ID())
	return synced, updated, true, nil
}

func selectInNav(nav Nav, ref Ref) Nav {
	nav = nav.revealOutline(ref).restoreSelection(ref)
	if selected, _ := nav.Selected(); selected.Ref() == ref {
		return nav
	}
	nav = nav.ExpandGroups().ClearFilter().revealOutline(ref).restoreSelection(ref)
	if selected, _ := nav.Selected(); selected.Ref() == ref {
		return nav
	}
	if nav.Items().IsPaged() && nav.Items().TotalPages() > 1 {
		if all, err := nav.Items().All(); err == nil {
			for idx, item := range all.Items() {
				if item.Ref() != ref {
					continue
				}
				size := max(1, nav.Items().PageSize())
				if paged, err := nav.GoToPage(idx/size+1, size); err == nil {
					return paged.restoreSelection(ref)
				}
				break
			}
		}
	}
	return nav
}
