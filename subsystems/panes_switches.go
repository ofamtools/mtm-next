package subsystems

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// The Live Panes button and existing callers use the universal switch actions.
func (p *Prototype) stepPanesSwitches(rs values.RunState, args values.Args) values.RunState {
	return p.stepViewSwitches(rs, args)
}

func (p *Prototype) stepPanesToggleSwitch(rs values.RunState, args values.Args) values.RunState {
	return p.stepViewToggleSwitch(rs, args)
}

func (p *Prototype) panesSwitchRows(region values.Region, cfg values.PanesNavConfig) ([]viewSwitch, error) {
	var rows []viewSwitch
	for _, item := range cfg.Switches.Settings {
		rec, err := p.config.Load(values.Ref{Kind: "setting", ID: item.Key})
		if err != nil {
			return nil, err
		}
		on, _ := rec.Field("value").AsBool()
		rows = append(rows, newSettingSwitch(rec, item.Label, item.Group, on))
	}
	master, err := p.config.Load(values.Ref{Kind: "setting", ID: cfg.ShowExtrasSetting})
	if err != nil {
		return nil, err
	}
	rows = append(rows, viewSwitch{"allExtras", cfg.ShowExtrasSetting, cfg.Switches.AllExtrasLabel,
		cfg.Switches.ExtrasGroup, master.Field("description").DisplayText(), region.Nav().AllPaneExtras()})
	hidden, err := p.config.Load(values.Ref{Kind: "setting", ID: cfg.HiddenExtrasSetting})
	if err != nil {
		return nil, err
	}
	ids := values.Args{"v": hidden.Field("value").Value}.Strings("v")
	for _, extra := range cfg.Extras {
		label := strings.TrimSpace(extra.Glyph + " " + extra.Label)
		rows = append(rows, viewSwitch{"extra", extra.ID, label, cfg.Switches.ExtrasGroup,
			cfg.Switches.ExtraDescription, !slices.Contains(ids, extra.ID)})
	}
	return rows, nil
}

func (p *Prototype) togglePanesExtra(rs values.RunState, region values.Region, kind, id string) values.RunState {
	cfg, ok := region.PanesConfig()
	if !ok {
		return rs.Fail(fmt.Errorf("pane extras require a Live Panes collection"))
	}
	if kind == "allExtras" {
		rec, err := p.config.Load(values.Ref{Kind: "setting", ID: cfg.ShowExtrasSetting})
		if err != nil {
			return rs.Fail(err)
		}
		next := !region.Nav().AllPaneExtras()
		rs = saveSwitchSetting(rs, rec, next)
		if rs.Err() == nil {
			rs = rs.WithScreen(rs.Screen().UpdateRegion(region.ID(), func(r values.Region) values.Region { return r.WithAllPaneExtras(next) }))
		}
		return rs
	}
	rec, err := p.config.Load(values.Ref{Kind: "setting", ID: cfg.HiddenExtrasSetting})
	if err != nil {
		return rs.Fail(err)
	}
	ids := values.Args{"v": rec.Field("value").Value}.Strings("v")
	if slices.Contains(ids, id) {
		ids = slices.DeleteFunc(ids, func(value string) bool { return value == id })
	} else {
		ids = append(ids, id)
	}
	return saveSwitchSetting(rs, rec, ids)
}
