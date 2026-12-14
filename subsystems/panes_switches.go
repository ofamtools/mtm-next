package subsystems

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// panesSwitchRegion resolves the captured rail after the picker has closed.
func panesSwitchRegion(rs values.RunState, args values.Args) (values.Region, values.PanesNavConfig, error) {
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	if id := args.String("region", ""); id != "" {
		if found, ok := rs.Screen().Top().Page().RegionByID(id); ok {
			region = found
		}
	}
	cfg, ok := region.PanesConfig()
	if !ok {
		return region, cfg, fmt.Errorf("switches require a Live Panes collection")
	}
	return region, cfg, nil
}

func (p *Prototype) stepPanesSwitches(rs values.RunState, args values.Args) values.RunState {
	region, cfg, err := panesSwitchRegion(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithScreen(rs.Screen().FocusRegion(region.ID()))
	rs, region = refreshQueryPresets(rs, region)
	rows, err := p.panesSwitchRows(region, cfg)
	if err != nil {
		return rs.Fail(err)
	}
	rs = p.openRecordPicker(rs, "modal.picker", values.Map{"title": cfg.Switches.Title, "items": rows}, func(next values.RunState, picked values.Record) values.RunState {
		return next.WithScreen(next.Screen().Pop()).Invoke(values.Command{Verb: "panes.toggleSwitch", Args: values.Args{
			"region": region.ID(), "type": picked.Field("switchType").Value, "id": picked.Field("value").Value, "reopen": true,
		}})
	})
	if rs.Err() != nil {
		return rs
	}
	if index := slices.IndexFunc(rows, func(row values.Record) bool { return row.Ref().ID == args.String("selected", "") }); index > 0 {
		rs = rs.Invoke(values.Command{Verb: "list.down", Args: values.Args{"count": index}})
	}
	return rs
}

func (p *Prototype) panesSwitchRows(region values.Region, cfg values.PanesNavConfig) ([]values.Record, error) {
	var rows []values.Record
	add := func(kind, id, label, group, description string, on bool) {
		badge := cfg.Switches.OffLabel
		if on {
			badge = cfg.Switches.OnLabel
		}
		rows = append(rows, values.NewRecord(values.Ref{Kind: "choice", ID: kind + ":" + id}, values.Schema{}, values.Map{
			"title": badge + " · " + label, "description": group + " · " + description,
			"group": group, "switchType": kind, "value": id,
		}, nil, nil))
	}
	for _, item := range cfg.Switches.Settings {
		rec, err := p.config.Load(values.Ref{Kind: "setting", ID: item.Key})
		if err != nil {
			return nil, err
		}
		add("setting", item.Key, item.Label, item.Group, rec.Field("description").DisplayText(), values.Args{"v": rec.Field("value").Value}.Bool("v", false))
	}
	active := region.ActivePresets()
	for _, preset := range region.Nav().QueryPresets() {
		add("preset", preset.ID, preset.Title, cfg.Switches.PresetsGroup, preset.Description, slices.Contains(active, preset.ID))
	}
	master, err := p.config.Load(values.Ref{Kind: "setting", ID: cfg.ShowExtrasSetting})
	if err != nil {
		return nil, err
	}
	add("allExtras", cfg.ShowExtrasSetting, cfg.Switches.AllExtrasLabel, cfg.Switches.ExtrasGroup, master.Field("description").DisplayText(), region.Nav().AllPaneExtras())
	hidden, err := p.config.Load(values.Ref{Kind: "setting", ID: cfg.HiddenExtrasSetting})
	if err != nil {
		return nil, err
	}
	ids := values.Args{"v": hidden.Field("value").Value}.Strings("v")
	for _, extra := range cfg.Extras {
		add("extra", extra.ID, strings.TrimSpace(extra.Glyph+" "+extra.Label), cfg.Switches.ExtrasGroup, cfg.Switches.ExtraDescription, !slices.Contains(ids, extra.ID))
	}
	return rows, nil
}

func (p *Prototype) stepPanesToggleSwitch(rs values.RunState, args values.Args) values.RunState {
	region, cfg, err := panesSwitchRegion(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithScreen(rs.Screen().FocusRegion(region.ID()))
	id, kind := args.String("id", ""), args.String("type", "setting")
	switch kind {
	case "preset":
		rs = p.stepToggleQueryPreset(rs, values.Args{"id": id})
	case "setting", "allExtras", "extra":
		key := id
		if kind == "extra" {
			key = cfg.HiddenExtrasSetting
		}
		if kind == "allExtras" {
			key = cfg.ShowExtrasSetting
		}
		rec, err := p.config.Load(values.Ref{Kind: "setting", ID: key})
		if err != nil {
			return rs.Fail(err)
		}
		var next any
		switch kind {
		case "extra":
			ids := values.Args{"v": rec.Field("value").Value}.Strings("v")
			if slices.Contains(ids, id) {
				ids = slices.DeleteFunc(ids, func(value string) bool { return value == id })
			} else {
				ids = append(ids, id)
			}
			if ids == nil {
				ids = []string{}
			}
			next = ids
		case "allExtras":
			next = !region.Nav().AllPaneExtras()
		default:
			current, ok := rec.Field("value").Value.(bool)
			if !ok {
				return rs.Fail(fmt.Errorf("setting %s is not boolean", key))
			}
			next = !current
		}
		if _, err = rec.Set("value", next); err != nil {
			return rs.Fail(err)
		}
		screen, err := rs.Screen().ReloadTop()
		rs = rs.WithScreen(screen).Fail(err)
		if err == nil && kind == "allExtras" {
			rs = rs.WithScreen(rs.Screen().UpdateRegion(region.ID(), func(r values.Region) values.Region { return r.WithAllPaneExtras(next.(bool)) }))
		}
	default:
		return rs.Fail(fmt.Errorf("unknown switch type %q", kind))
	}
	if rs.Err() != nil || !args.Bool("reopen", false) {
		return rs
	}
	return rs.Invoke(values.Command{Verb: "panes.switches", Args: values.Args{"region": region.ID(), "selected": kind + ":" + id}})
}
