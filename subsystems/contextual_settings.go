package subsystems

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// stepContextSettings captures the same responder path used by ContextChain
// before route.push changes focus. The route carries the discovery results
// while the items source reads and groups the current records on each load.
func (p *Prototype) stepContextSettings(rs values.RunState, args values.Args) values.RunState {
	var items values.PrioritizedItems
	raw, err := json.Marshal(args)
	if err != nil {
		return rs.Fail(err)
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return rs.Fail(err)
	}

	screen := rs.Screen()
	active, _ := screen.Top().Page().FocusedLeaf()
	title := active.Title()
	if title == "" {
		title = active.Route().View
	}
	items.Label += title
	exact := make(map[string]struct{})
	prefixes := make(map[string]struct{})
	for _, key := range items.Exact {
		exact[key] = struct{}{}
	}
	for _, prefix := range items.Prefixes {
		prefixes[prefix] = struct{}{}
	}
	seenPages := make(map[string]bool)
	for _, responder := range screen.ResponderPath(nil) {
		addSettingDomain(prefixes, responder.NounKind())
		page, ok := responder.(values.Page)
		if !ok {
			continue
		}
		if err := p.contextPageSettings(page, exact, prefixes, seenPages); err != nil {
			return rs.Fail(err)
		}
	}
	items.Exact = slices.Sorted(maps.Keys(exact))
	items.Prefixes = slices.Sorted(maps.Keys(prefixes))
	return rs.WithValue("", items)
}

func (p *Prototype) contextPageSettings(page values.Page, exact, prefixes map[string]struct{}, seen map[string]bool) error {
	addSettingDomain(prefixes, page.Route().View)
	for _, region := range page.Regions() {
		addSettingDomain(prefixes, region.ViewKey())
		if view := region.PaneView(p.settings); view != "" {
			if err := p.contextPageConfigSettings(values.Route{View: view}, exact, prefixes, seen); err != nil {
				return err
			}
		}
		for _, mode := range region.BaseModes() {
			addSettingDomain(prefixes, mode)
		}
	}
	return p.contextPageConfigSettings(page.Route(), exact, prefixes, seen)
}

func (p *Prototype) contextPageConfigSettings(route values.Route, exact, prefixes map[string]struct{}, seen map[string]bool) error {
	if route.View == "" || seen[route.View] {
		return nil
	}
	seen[route.View] = true
	addSettingDomain(prefixes, route.View)
	cfg, found, err := p.ui.PageConfig(route)
	if err != nil || !found {
		return err
	}
	addSettingDomain(prefixes, cfg.ID)
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	var fields values.Map
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	collectSettingReferences(fields, exact)
	for _, region := range cfg.Regions {
		if panes := region.Source.Panes; panes != nil {
			for _, view := range panes.RecordViews(p.settings) {
				if err := p.contextPageConfigSettings(values.Route{View: view}, exact, prefixes, seen); err != nil {
					return err
				}
			}
		}
		if region.InnerTabs {
			for _, tab := range region.Tabs {
				if err := p.contextPageConfigSettings(tab.Route, exact, prefixes, seen); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func addSettingDomain(prefixes map[string]struct{}, domain string) {
	if domain != "" {
		prefixes[domain+"."] = struct{}{}
	}
}

// collectSettingReferences walks the page schema's setting-reference
// vocabulary, including nested sources and configurations in inactive variants.
func collectSettingReferences(node any, keys map[string]struct{}) {
	switch fields := node.(type) {
	case values.Map:
		for name, value := range fields {
			switch {
			case name == "setting" || strings.HasSuffix(name, "Setting"):
				addSettingReference(value, keys)
			case strings.HasSuffix(name, "Settings"):
				if entries, ok := value.(values.Map); ok {
					for _, key := range entries {
						addSettingReference(key, keys)
					}
				}
			default:
				collectSettingReferences(value, keys)
			}
		}
	case []any:
		for _, entry := range fields {
			collectSettingReferences(entry, keys)
		}
	}
}

func addSettingReference(value any, keys map[string]struct{}) {
	if key, ok := value.(string); ok && key != "" {
		keys[key] = struct{}{}
	}
}
