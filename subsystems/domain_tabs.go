package subsystems

import "ofam.dev/mtm-next/subsystems/values"

// domainTabTarget resolves where a route opened without a tab target lands.
// A page that declares a domain opens as an inner tab of that domain's host
// page: the active tab when it hosts the domain, else an open tab that does,
// else the domain's configured host page, opened once. A record opened
// by its default route (enter on a selection) with no domain stays in the
// focused region's tab host; a page the caller named (About, Approvals, Skill
// Runner) is app navigation and keeps its own top tab. An empty target means
// a top tab.
// The caller opts out with topTab, the owner with tabs.domainSubTabs.
func (p *Prototype) domainTabTarget(rs values.RunState, page values.Page, a values.Args) (values.RunState, string) {
	if a.Bool("topTab", false) || !p.settings.Bool("tabs.domainSubTabs", true) || page.DomainTabHostID() != "" {
		return rs, ""
	}
	screen := rs.Screen()
	if target := p.nestedRecordTabTarget(screen, page.Route(), a); target != "" {
		return rs, target
	}
	domain := page.Domain()
	if domain == "" {
		if a["page"] != nil || a.String("view", "") != "" {
			return rs, ""
		}
		return rs, screen.FocusedTabTarget()
	}
	hostsDomain := func(tab values.Page) bool { return tab.Domain() == domain && tab.DomainTabHostID() != "" }
	if active := screen.Top().Page(); hostsDomain(active) {
		return rs, active.DomainTabHostID()
	}
	for _, tab := range screen.Tabs().Pages() {
		if hostsDomain(tab) {
			return p.activateLiveTab(rs, screen, tab, true), tab.DomainTabHostID()
		}
	}
	view := p.domainHostView(domain)
	if view == "" {
		return rs, ""
	}
	route, err := p.config.DefaultPageRoute(values.Route{View: view}, p.settings)
	if err != nil {
		return rs.Fail(err), ""
	}
	host, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err), ""
	}
	if host.DomainTabHostID() == "" {
		return rs, ""
	}
	target := host.DomainTabHostID()
	return rs.WithScreen(screen.OpenTab(host.WithoutTabPreview(target))), target
}

// nestedRecordTabTarget keeps record links inside the active domain even when
// the destination is also open elsewhere.
func (p *Prototype) nestedRecordTabTarget(screen values.Screen, route values.Route, args values.Args) string {
	if route.Ref == nil || args["page"] != nil || args.String("view", "") != "" ||
		args.Bool("topTab", false) || !p.settings.Bool("tabs.domainSubTabs", true) {
		return ""
	}
	active := screen.Top().Page()
	leaf, _ := active.FocusedLeaf()
	if leaf.ID() != active.ID() && leaf.Domain() != "" && leaf.Domain() == active.Domain() {
		return active.DomainTabHostID()
	}
	return ""
}

// domainHostView reads the domain's default host page from tabs.domainHosts.
func (p *Prototype) domainHostView(domain string) string {
	rec, err := p.config.Load(values.Ref{Kind: "setting", ID: "tabs.domainHosts"})
	if err != nil {
		return ""
	}
	hosts, _ := argumentMap(rec.Field("value").Value)
	if hosts == nil {
		hosts, _ = rec.Field("value").Value.(map[string]any)
	}
	return values.Args(hosts).String(domain, "")
}

// defaultPageRoute applies the configured default alternate (such as
// pages.preferClassic) to a route the caller named by view. A caller that
// picked one exact page definition keeps it.
func (p *Prototype) defaultPageRoute(route values.Route, a values.Args) (values.Route, error) {
	if a["page"] != nil || a.Bool("exactPage", false) {
		return route, nil
	}
	return p.config.DefaultPageRoute(route, p.settings)
}
