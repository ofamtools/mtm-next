package subsystems

import (
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// LoadRegion executes an EffectRegionLoad request off the UI thread and returns
// the RegionLoadedEvent to deliver back into Prototype.Step.
func (p *Prototype) LoadRegion(req values.RegionLoadRequest, token uint64) values.RegionLoadedEvent {
	ev := values.RegionLoadedEvent{
		RouteKey:      req.RouteKey,
		RegionID:      req.RegionID,
		ChildRouteKey: req.ChildRoute.Key(),
		Token:         token,
		FollowKind:    req.FollowKind,
		Navigation:    req.Navigation,
		Ref:           req.TargetRef,
		Rev:           req.Rev,
		Targets:       slices.Clone(req.Targets),
	}
	if req.FollowKind == "page" {
		page, err := p.ui.Open(req.ChildRoute)
		if err != nil {
			ev.Err = err
			return ev
		}
		ev.Page = &page
		return ev
	}
	nav, err := req.Region.LoadCollection(req.TargetRef, req.Selected, req.PageRoute, p.reader, req.Targets, p.settings)
	if err != nil {
		ev.Err = err
		return ev
	}
	ev.Nav = nav
	return ev
}

func (p *Prototype) openPageForScreen(route values.Route) (values.Page, error) {
	if p.AsyncLoadEnabled() {
		return p.ui.OpenShell(route)
	}
	return p.ui.Open(route)
}

func (t *TurnCoordinator) refreshTop() error {
	if !t.proto.AsyncLoadEnabled() {
		fresh, err := t.screen.RefreshTop()
		if err != nil {
			return err
		}
		t.screen = fresh
		return nil
	}
	next, fx := t.screen.RefreshTopAsync()
	t.screen = next
	t.effects = append(t.effects, fx...)
	return nil
}

func (t *TurnCoordinator) syncCollections() error {
	if !t.proto.AsyncLoadEnabled() {
		next, err := t.screen.SyncCollections()
		if err != nil {
			return err
		}
		t.screen = next
		return nil
	}
	next, fx, err := t.screen.SyncCollectionsAsync()
	if err != nil {
		return err
	}
	t.screen = next
	t.effects = append(t.effects, fx...)
	return nil
}

func (t *TurnCoordinator) scheduleAsyncLoads() {
	if !t.proto.AsyncLoadEnabled() {
		return
	}
	next, fx := t.screen.ScheduleAsyncLoads()
	t.screen = next
	t.effects = append(t.effects, fx...)
}

func (t *TurnCoordinator) applyPageLoaded(ev values.PageLoadedEvent) bool {
	next, applied := t.screen.ApplyPageLoaded(ev)
	t.screen = next
	return applied
}

func (t *TurnCoordinator) applyRegionLoaded(ev values.RegionLoadedEvent) bool {
	next, applied := t.screen.ApplyRegionLoaded(ev)
	t.screen = next
	return applied
}
