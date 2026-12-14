package ui

import (
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func (p RegionProjector) viewSwitcherDropdown(node ochazukeui.ViewNode, region values.Region) ochazukeui.ViewNode {
	settings := p.projector.activeSettings(p.output)
	enabled := settings.showViewSwitcherDropdown
	if pageSettings := p.page.Settings(); pageSettings != nil && !sameSettingsReader(pageSettings, settings.source) {
		enabled = pageSettings.Bool("ui.showViewSwitcherDropdown", true)
	}
	return withViewSwitcherDropdown(node, region, enabled)
}

func withViewSwitcherDropdown(node ochazukeui.ViewNode, region values.Region, enabled bool) ochazukeui.ViewNode {
	views := region.AvailableViews()
	if !enabled || len(views) < 2 {
		return node
	}
	key := region.ViewKey()
	if key == "" {
		key = views[0]
	}
	info := region.ViewDescription(key)
	node.Badges = append(slices.Clone(node.Badges), ochazukeui.Badge{Text: "▾ " + info.Label + " · gV", Tone: "accent"})
	node.Actions = append(slices.Clone(node.Actions), ochazukeui.ActionHint{Label: "▾ " + info.Label, Key: "g V", Command: "view.pick"})
	node.Props = maps.Clone(node.Props)
	if node.Props == nil {
		node.Props = map[string]any{}
	}
	node.Props["viewSwitcherDropdown"] = true
	node.Props["currentView"] = key
	node.Props["currentViewLabel"] = info.Label
	node.Props["availableViews"] = views
	return node
}
