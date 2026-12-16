package ui

import (
	"fmt"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

func (a *PageAssembler) withRegionTabs(region values.Region, cfg values.RegionConfig, shell bool) (values.Region, error) {
	if !cfg.InnerTabs || len(cfg.Tabs) == 0 {
		return region, nil
	}
	selected := cfg.DefaultTab
	if cfg.DefaultTabSetting != "" {
		selected = a.settings.String(cfg.DefaultTabSetting, selected)
	}
	index := slices.IndexFunc(cfg.Tabs, func(tab values.RegionTabConfig) bool { return tab.ID == selected })
	if index < 0 {
		index = max(0, slices.IndexFunc(cfg.Tabs, func(tab values.RegionTabConfig) bool { return tab.ID == cfg.DefaultTab }))
	}
	pages := make([]values.Page, 0, len(cfg.Tabs))
	ids := make(map[string]bool, len(cfg.Tabs))
	for _, tab := range cfg.Tabs {
		if tab.ID == "" || ids[tab.ID] {
			return region, fmt.Errorf("region %s: invalid or duplicate tab ID %q", cfg.ID, tab.ID)
		}
		ids[tab.ID] = true
		route := tab.Route
		if (tab.ScopeRef == nil || *tab.ScopeRef) && a.route.Ref != nil {
			route.Ref = a.route.Ref
		}
		pageConfig, err := a.loader.pageConfig(route)
		if err != nil {
			return region, fmt.Errorf("region %s tab %s: %w", cfg.ID, tab.ID, err)
		}
		page, err := a.loader.buildWithinTabs(pageConfig, pageConfig.ApplyRouteDefaultsWith(route, a.loader.settings), shell, a.tabAncestors)
		if err != nil {
			return region, fmt.Errorf("region %s tab %s: %w", cfg.ID, tab.ID, err)
		}
		pages = append(pages, page.WithFixedTab(tab.ID, tab.Title))
	}
	return region.WithInnerTabs(values.NewTabBar(pages, index)), nil
}
