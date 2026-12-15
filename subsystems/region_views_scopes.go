package subsystems

import (
	"cmp"
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerRegionViewScopeSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["view.pick"] = p.stepPickRegionView
	steps["scope.pick"] = p.stepPickRegionScope
	steps["scope.follow"] = p.stepFollowRegionScope
}

func (p *Prototype) stepPickRegionView(rs values.RunState, _ values.Args) values.RunState {
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	views := region.AvailableViews()
	if len(views) < 2 {
		return rs
	}
	rows := make([]values.Record, 0, len(views))
	for _, key := range views {
		info := region.ViewDescription(key)
		rows = append(rows, regionPickerChoice(key, info.Title, info.Description, key == region.ViewKey()))
	}
	return p.pickRegionOption(rs, region, "Region view", rows, values.Region.SetViewKey)
}

func (p *Prototype) stepPickRegionScope(rs values.RunState, _ values.Args) values.RunState {
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	scopes := region.AvailableScopes()
	if len(scopes) < 2 {
		return rs
	}
	rows := make([]values.Record, 0, len(scopes))
	for _, scope := range scopes {
		label := cmp.Or(scope.Label, scope.ID)
		count := len(region.ScopeTargets(scope.ID))
		description := fmt.Sprintf("%s (%d)", label, count)
		if scope.Description != "" {
			description += " · " + scope.Description
		}
		rows = append(rows, regionPickerChoice(scope.ID, label, description, scope.ID == region.ScopeID()))
	}
	return p.pickRegionOption(rs, region, "Navigation scope", rows, values.Region.SetScope)
}

func regionPickerChoice(id, label, description string, current bool) values.Record {
	if description == "" {
		description = " "
	}
	fields := values.Map{"title": label, "description": description}
	if current {
		fields["badge"] = "current"
	}
	return values.NewRecord(values.Ref{Kind: "choice", ID: id}, values.Schema{}, fields, nil, nil)
}

func (p *Prototype) pickRegionOption(rs values.RunState, origin values.Region, title string, rows []values.Record, apply func(values.Region, string) values.Region) values.RunState {
	params := values.Map{"title": title, "items": values.NewRecordSet(rows, nil)}
	return p.openRecordPicker(rs, "modal.picker", params, func(state values.RunState, picked values.Record) values.RunState {
		screen := state.Screen().Pop().UpdateRegion(origin.ID(), func(region values.Region) values.Region {
			return apply(region, picked.Ref().ID)
		})
		refreshed, err := screen.RefreshTop()
		return state.WithScreen(refreshed).Fail(err)
	})
}

func (p *Prototype) stepFollowRegionScope(rs values.RunState, _ values.Args) values.RunState {
	screen := rs.Screen()
	_, region := screen.Top().Page().FocusedLeaf()
	target, ok := region.ActiveScopeTarget()
	if !ok || !target.Followable() {
		return rs
	}
	switch target.Kind {
	case "record":
		verb := "route.open"
		if screen.Top().Z() > 0 {
			verb = "route.push"
		}
		return rs.Invoke(values.Command{Verb: verb, Args: values.Args{"ref": target.TargetRef}})
	case "anchor":
		return p.followPageAnchor(rs, target.Target)
	case "url", "file":
		return rs.Invoke(values.Command{Verb: "filesystem.handleFile", Args: values.Args{"uri": target.Target}})
	default:
		return rs.WithScreen(screen.UpdateRegion(region.ID(), func(region values.Region) values.Region {
			return region.SetScope(region.DefaultScopeID())
		}))
	}
}
