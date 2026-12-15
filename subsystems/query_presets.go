package subsystems

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func queryPresetRegion(rs values.RunState) (values.Region, error) {
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	if region.ID() == "" || region.NounKind() != "list" || region.IsPicker() {
		return values.Region{}, fmt.Errorf("query presets require a focused collection")
	}
	return region, nil
}

// Refresh also sees a preset just created from this collection.
func refreshQueryPresets(rs values.RunState, region values.Region) (values.RunState, values.Region) {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	defaults, _ := page.Route().Params["presetDefaults"].(values.Map)
	current := region.WithCollectionPresets(page.Reader(), page.Settings(), nil, defaults)
	return rs.WithScreen(rs.Screen().UpdateRegion(region.ID(), func(values.Region) values.Region { return current })), current
}

func (p *Prototype) stepQueryPresets(rs values.RunState, _ values.Args) values.RunState {
	region, err := queryPresetRegion(rs)
	if err != nil {
		return rs.Fail(err)
	}
	rs, region = refreshQueryPresets(rs, region)
	presets := region.Nav().QueryPresets()
	active := region.ActivePresets()
	items := make([]values.Map, 0, len(presets))
	for _, preset := range presets {
		items = append(items, values.Map{
			"id": preset.ID, "title": preset.Title, "value": preset.ID,
			"description": preset.Description, "group": preset.Group,
			"selected": slices.Contains(active, preset.ID),
		})
	}
	target := region.ID()
	rs = values.OpenMultiPicker(rs, "multi_picker", "Filter presets", items, "",
		func(next values.RunState, picked []values.Record, _ string) values.RunState {
			ids := make(map[string]bool, len(picked))
			for _, item := range picked {
				ids[item.Field("value").DisplayText()] = true
			}
			selected := slices.DeleteFunc(slices.Clone(presets), func(preset values.QueryPreset) bool { return !ids[preset.ID] })
			screen := next.Screen().Pop().ApplyQueryPresets(target, selected)
			return next.WithScreen(screen)
		})
	if rs.Err() != nil {
		return rs
	}
	return rs.Invoke(values.Command{Verb: "list.setMode", Args: values.Args{"mode": "multi-select-browse"}})
}

func (p *Prototype) stepToggleQueryPreset(rs values.RunState, args values.Args) values.RunState {
	region, err := queryPresetRegion(rs)
	if err != nil {
		return rs.Fail(err)
	}
	rs, region = refreshQueryPresets(rs, region)
	return toggleQueryPreset(rs, region, args.String("id", ""))
}

func toggleQueryPreset(rs values.RunState, region values.Region, id string) values.RunState {
	presets := region.Nav().QueryPresets()
	if !slices.ContainsFunc(presets, func(preset values.QueryPreset) bool { return preset.ID == id }) {
		return rs.Fail(fmt.Errorf("query preset %q does not match this collection", id))
	}
	active := region.ActivePresets()
	enabled := slices.Contains(active, id)
	selected := slices.DeleteFunc(presets, func(preset values.QueryPreset) bool {
		if preset.ID == id {
			return enabled
		}
		return !slices.Contains(active, preset.ID)
	})
	return rs.WithScreen(rs.Screen().ApplyQueryPresets(region.ID(), selected))
}

func (p *Prototype) stepSaveQueryPreset(rs values.RunState, args values.Args) values.RunState {
	region, err := queryPresetRegion(rs)
	if err != nil {
		return rs.Fail(err)
	}
	title := strings.TrimSpace(args.String("title", ""))
	if title == "" {
		return rs.Invoke(values.Command{Verb: "input.open", Args: values.Args{
			"label": "Filter preset name", "submitVerb": "query.preset.save", "submitField": "title", "skipBlank": true,
		}})
	}
	kinds := region.Nav().CollectionKinds()
	if len(kinds) == 0 {
		kinds = []string{"*"}
	}
	return rs.Invoke(values.Command{Verb: "records.create", Args: values.Args{
		"kind": "preset", "fields": values.Map{"title": title, "presetKind": "query", "kinds": kinds, "rules": region.Nav().QueryPresetRules()},
	}})
}
