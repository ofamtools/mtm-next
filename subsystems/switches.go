package subsystems

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

type viewSwitch struct {
	kind, id, label, group, description string
	on                                  bool
}

func (s viewSwitch) record(onLabel, offLabel string) values.Record {
	state, tone, titleState := "[OFF]", "switch.off", offLabel
	if s.on {
		state, tone, titleState = "[ON]", "switch.on", onLabel
	}
	return values.NewRecord(values.Ref{Kind: "choice", ID: s.kind + ":" + s.id}, values.Schema{}, values.Map{
		"title": titleState + " · " + s.label, "label": s.label, "state": state, "stateTone": tone,
		"description": s.description, "group": s.group, "switchType": s.kind, "value": s.id,
	}, nil, nil)
}

func switchRegion(rs values.RunState, args values.Args) (values.RunState, values.Page, values.Region) {
	screen := rs.Screen()
	page, region := screen.Top().Page().FocusedLeaf()
	id := args.String("region", region.ID())
	if id != region.ID() {
		screen = screen.FocusRegion(id)
		page, region = screen.Top().Page().FocusedLeaf()
	}
	if id == "" || region.ID() != id {
		return rs.Fail(fmt.Errorf("switches require a focused region")), page, region
	}
	return rs.WithScreen(screen), page, region
}

func (p *Prototype) stepViewSwitches(rs values.RunState, args values.Args) values.RunState {
	rs, page, region := switchRegion(rs, args)
	if rs.Err() != nil {
		return rs
	}
	rs, region = refreshSwitchPresets(rs, page, region)
	entries, err := p.viewSwitches(page, region)
	if err != nil {
		return rs.Fail(err)
	}
	title, onLabel, offLabel := "Switches", "[ON]", "[OFF]"
	if cfg, ok := region.PanesConfig(); ok && cfg.Switches.Title != "" {
		title, onLabel, offLabel = cfg.Switches.Title, cfg.Switches.OnLabel, cfg.Switches.OffLabel
	}
	rows := make([]values.Record, len(entries))
	for i, entry := range entries {
		rows[i] = entry.record(onLabel, offLabel)
	}
	rs = p.openRecordPicker(rs, "modal.picker", values.Map{
		"title": title, "items": rows, "mode": "view-switches",
	}, func(next values.RunState, picked values.Record) values.RunState {
		toggled := next.WithScreen(next.Screen().Pop()).Invoke(values.Command{Verb: "view.toggleSwitch", Args: values.Args{
			"region": region.ID(), "type": picked.Field("switchType").Value, "id": picked.Field("value").Value, "reopen": true,
		}})
		if toggled.Err() != nil {
			return toggled.WithScreen(next.Screen())
		}
		return toggled
	})
	if rs.Err() != nil {
		return rs
	}
	selected := args.String("selected", "")
	if index := slices.IndexFunc(rows, func(row values.Record) bool { return row.Ref().ID == selected }); index > 0 {
		return rs.Invoke(values.Command{Verb: "list.down", Args: values.Args{"count": index}})
	}
	return rs
}

func refreshSwitchPresets(rs values.RunState, page values.Page, region values.Region) (values.RunState, values.Region) {
	if region.NounKind() != "list" || len(region.Nav().CollectionKinds()) == 0 && region.IsPicker() {
		return rs, region
	}
	defaults, _ := page.Route().Params["presetDefaults"].(values.Map)
	region = region.WithQuerySwitchPresets(page.Reader(), page.Settings(), defaults)
	return rs.WithScreen(rs.Screen().UpdateRegion(region.ID(), func(values.Region) values.Region { return region })), region
}

func (p *Prototype) viewSwitches(page values.Page, region values.Region) ([]viewSwitch, error) {
	var result, extras []viewSwitch
	var presetGroup string
	if cfg, ok := region.PanesConfig(); ok && cfg.Switches.Title != "" {
		rows, err := p.panesSwitchRows(region, cfg)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.kind == "setting" {
				result = append(result, row)
			} else {
				extras = append(extras, row)
			}
		}
		presetGroup = cfg.Switches.PresetsGroup
	}
	seen := make(map[string]bool)
	for _, entry := range result {
		seen[entry.id] = true
	}
	active := region.ActivePresets()
	for _, preset := range region.Nav().QueryPresets() {
		group := presetGroup
		if group == "" {
			group = preset.Group
		}
		if group == "" {
			group = "Presets"
		}
		result = append(result, viewSwitch{"preset", preset.ID, preset.Title, group, preset.Description, slices.Contains(active, preset.ID)})
	}
	result = append(result, extras...)
	set, err := p.config.Query(values.QuerySpec{Kind: "setting"})
	if err != nil {
		return nil, err
	}
	contexts := switchContexts(page, region)
	for _, setting := range set.Items() {
		meta := values.Args(setting.Raw())
		id, label := setting.Ref().ID, meta.String("switchLabel", "")
		if seen[id] || label == "" || !slices.ContainsFunc(meta.Strings("switchContexts"), func(key string) bool { return contexts[key] }) {
			continue
		}
		if on, boolean := setting.Field("value").AsBool(); boolean {
			result = append(result, newSettingSwitch(setting, label, meta.String("switchGroup", "View"), on))
		} else if options := setting.Field("value").PossibleValues(); len(options) > 0 {
			label += " · " + setting.Field("value").DisplayText()
			result = append(result, newSettingSwitch(setting, label, meta.String("switchGroup", "View"), true))
		}
	}
	return append(result, collectionSwitches(page, region)...), nil
}

func switchContexts(page values.Page, region values.Region) map[string]bool {
	contexts := map[string]bool{
		"*": true, "page:" + page.Route().View: true, "view:" + region.ViewKey(): true,
		"mode:" + region.LocalMode(): true, "noun:" + region.NounKind(): true,
		"region:" + region.ID(): true,
	}
	traits := region.ActiveViewTraits()
	for _, view := range traits.LeafViews {
		contexts["view:"+view] = true
	}
	for _, trait := range traits.Traits {
		contexts["trait:"+string(trait)] = true
	}
	for _, mode := range region.BaseModes() {
		contexts["mode:"+mode] = true
	}
	for _, kind := range region.Nav().CollectionKinds() {
		contexts["noun:"+kind] = true
	}
	if selected, ok := region.ActiveDetailRecord(); ok {
		contexts["noun:"+selected.Kind()] = true
	}
	return contexts
}

func collectionSwitches(page values.Page, region values.Region) []viewSwitch {
	if region.NounKind() != "list" || page.Reader() == nil {
		return nil
	}
	nav := region.Nav()
	seen := make(map[string]bool)
	var result []viewSwitch
	for _, kind := range nav.CollectionKinds() {
		schema, ok := page.Reader().Schema(kind)
		if !ok {
			continue
		}
		for _, field := range schema.Fields {
			choices := field.PossibleValues()
			if field.Kind == values.FieldBool && len(choices) == 0 {
				for _, v := range []bool{true, false} {
					value := strconv.FormatBool(v)
					choices = append(choices, values.ChoiceOption{Value: value, Label: value})
				}
			}
			for _, choice := range choices {
				id := field.Name + "=" + choice.Value
				if seen[id] {
					continue
				}
				seen[id] = true
				label := field.Label
				if label == "" {
					label = field.Name
				}
				option := choice.Label
				if option == "" {
					option = choice.Value
				}
				description := field.Description
				if description == "" {
					description = id
				}
				result = append(result, viewSwitch{"filter", id, label + " · " + option, "Properties", description,
					nav.QueryValueEnabled(field.Name, choice.Value)})
			}
		}
	}
	return result
}

func newSettingSwitch(setting values.Record, label, group string, on bool) viewSwitch {
	return viewSwitch{"setting", setting.Ref().ID, label, group, setting.Field("description").DisplayText(), on}
}

func (p *Prototype) stepViewToggleSwitch(rs values.RunState, args values.Args) values.RunState {
	rs, page, region := switchRegion(rs, args)
	if rs.Err() != nil {
		return rs
	}
	id, kind := args.String("id", ""), args.String("type", "setting")
	switch kind {
	case "preset":
		rs, region = refreshSwitchPresets(rs, page, region)
		rs = toggleQueryPreset(rs, region, id)
	case "filter":
		field, value, ok := strings.Cut(id, "=")
		if region.NounKind() != "list" || !ok || field == "" {
			return rs.Fail(fmt.Errorf("invalid collection filter %q", id))
		}
		rs = rs.WithScreen(rs.Screen().ToggleQueryValue(region.ID(), field, value))
	case "setting":
		rs = p.toggleSwitchSetting(rs, id)
	case "allExtras", "extra":
		rs = p.togglePanesExtra(rs, region, kind, id)
	default:
		return rs.Fail(fmt.Errorf("unknown switch type %q", kind))
	}
	if rs.Err() != nil || !args.Bool("reopen", false) {
		return rs
	}
	return rs.Invoke(values.Command{Verb: "view.switches", Args: values.Args{"region": region.ID(), "selected": kind + ":" + id}})
}

func (p *Prototype) toggleSwitchSetting(rs values.RunState, id string) values.RunState {
	rec, err := p.config.Load(values.Ref{Kind: "setting", ID: id})
	if err != nil {
		return rs.Fail(err)
	}
	field := rec.Field("value")
	var next any
	if current, ok := field.AsBool(); ok {
		next = !current
	} else if options := field.PossibleValues(); len(options) > 0 {
		index := slices.IndexFunc(options, func(option values.ChoiceOption) bool { return option.Value == field.DisplayText() })
		next = options[(index+1)%len(options)].Value
	} else {
		return rs.Fail(fmt.Errorf("setting %s has no switch values", id))
	}
	return saveSwitchSetting(rs, rec, next)
}

func saveSwitchSetting(rs values.RunState, rec values.Record, next any) values.RunState {
	if _, err := rec.Set("value", next); err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen()
	page, region := screen.Top().Page().FocusedLeaf()
	if page.Loader() == nil {
		return rs
	}
	screen, err := screen.ReloadRegionRoute(region.ID(), page.Route())
	return rs.WithScreen(screen).Fail(err)
}
