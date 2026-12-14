package subsystems

import (
	"fmt"
	"maps"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepRouteOpen(rs values.RunState, a values.Args) values.RunState {
	if len(a) == 0 || a.Bool("defaultAction", false) {
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		if record, ok := region.Selected(); ok {
			if action, ok := record.RouteAction(); ok {
				action.Owner = region.Ref()
				return rs.Invoke(action)
			}
			if a.Bool("defaultAction", false) {
				verb, err := p.config.DefaultAction(record, p.settings)
				if err != nil {
					return rs.Fail(err)
				}
				if verb != "" {
					return rs.Invoke(values.Command{Verb: verb, Args: values.Args{"subject": record}})
				}
			}
		}
	}
	named := a
	if a["page"] != nil {
		entry, err := p.readStepRecord(a, "page")
		if err != nil {
			return rs.Fail(err)
		}
		if entry.Kind() != "page" {
			return rs.Fail(fmt.Errorf("route.open: expected a page record, got %s", entry.Ref()))
		}
		cfg, err := values.DecodePageConfig(entry)
		if err != nil {
			return rs.Fail(err)
		}
		a = maps.Clone(a)
		delete(a, "page")
		if _, hasRef := a.Ref("ref"); cfg.OpenWith != "" && !hasRef {
			return rs.Invoke(values.Command{Verb: cfg.OpenWith, Args: a})
		}
		a["view"] = entry.Ref().ID
	}
	route, err := p.resolveRouteArg(rs, a)
	if err == nil {
		route, err = p.defaultPageRoute(withRefKinds(route, a), named)
	}
	if err != nil {
		return rs.Fail(err)
	}
	if a.Bool("replaceTab", false) {
		return p.replaceActiveTab(rs, route)
	}
	if a.Bool("toggle", false) && rs.Screen().ActiveRoute().Key() == route.Key() {
		return p.stepReturnToPreviousRoute(rs)
	}
	tabTarget := a.String("tabTarget", "")
	if tabTarget == "" {
		tabTarget = p.nestedRecordTabTarget(rs.Screen(), route, named)
	}
	if tabTarget == "" {
		if tab, exists := rs.Screen().TabForRoute(route); exists {
			return p.activateLiveTab(rs, rs.Screen(), tab, true)
		}
	}
	page, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	if tabTarget == "" {
		if rs, tabTarget = p.domainTabTarget(rs, page, named); rs.Err() != nil {
			return rs
		}
	}
	if origin := a.String("originFocus", ""); origin != "" {
		return rs.WithScreen(rs.Screen().OpenOriginTab(tabTarget, origin, page))
	}
	return rs.WithScreen(rs.Screen().OpenTargetTab(tabTarget, page))
}
