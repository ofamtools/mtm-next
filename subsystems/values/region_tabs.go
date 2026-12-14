package values

// WithFixedTab gives a declaratively assembled page its stable tab identity.
func (p Page) WithFixedTab(id, title string) Page {
	p.tabID, p.tabTitle = id, title
	return p
}

// HasFixedTabs reports whether this host contains declared tabs.
func (r Region) HasFixedTabs() bool {
	for _, page := range r.InnerTabs().pages {
		if page.tabID != "" {
			return true
		}
	}
	return false
}

// mergeFixedTabs preserves the active ID and runtime state across a reload,
// while taking the order, titles and routes from the current configuration.
func (r Region) mergeFixedTabs(fresh Region) Region {
	active, _ := r.InnerTabs().ActivePage()
	pages := fresh.InnerTabs().Pages()
	index := fresh.InnerTabs().Active()
	for i, page := range pages {
		if page.tabID == active.tabID && page.tabID != "" {
			index = i
		}
		for _, old := range r.InnerTabs().pages {
			if old.tabID != page.tabID || old.Route().Key() != page.Route().Key() {
				continue
			}
			if page.IsLoading() {
				pages[i] = old.WithFixedTab(page.tabID, page.tabTitle)
			} else {
				pages[i] = old.Hydrate(page).WithFixedTab(page.tabID, page.tabTitle)
			}
			break
		}
	}
	for _, old := range r.InnerTabs().pages {
		if old.tabID != "" {
			continue
		}
		if old.Route().Key() == active.Route().Key() {
			index = len(pages)
		}
		pages = append(pages, old)
	}
	return fresh.activateInnerTab(NewTabBar(pages, index))
}
