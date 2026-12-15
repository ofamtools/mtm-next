package values

import (
	"fmt"
	"slices"
)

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
		return absentSelection(rs, args, ref, id)
	}
	nav := selectInNav(region.Nav(), ref)
	if selected, _ := nav.Selected(); selected.Ref() != ref {
		return absentSelection(rs, args, ref, id)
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
	focusEditor := args.Bool("focusEditor", false)
	selected := true
	if focusEditor {
		fresh, selected = fresh.focusEditorFollower(region, ref)
	}
	if focusEditor || args.Bool("allowAbsent", false) {
		rs = rs.WithValue("", selected)
	}
	return rs.WithScreen(rs.Screen().updateContainingPage(id, func(Page) Page { return fresh }))
}

func absentSelection(rs RunState, args Args, ref Ref, id string) RunState {
	if args.Bool("allowAbsent", false) {
		return rs.WithValue("", false)
	}
	return rs.Fail(fmt.Errorf("page.selectRecord: %s is absent from %s", ref, id))
}

func (p Page) focusEditorFollower(controller Region, ref Ref) (Page, bool) {
	for _, follower := range p.Regions() {
		if follower.Follows() != controller.ID() || !follower.Focusable() {
			continue
		}
		next := p.Focus(follower.ID())
		_, leaf := next.FocusedLeaf()
		selected, _ := leaf.Selected()
		if selected.Ref() == ref && slices.ContainsFunc(leaf.Capabilities(), func(c Capability) bool {
			return c.Name == "form.editField"
		}) {
			return next, true
		}
	}
	return p, false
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
