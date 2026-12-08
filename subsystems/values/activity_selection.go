package values

import (
	"fmt"
	"maps"
	"slices"
	"time"
)

func (r Region) activityCapabilities() []Capability {
	if r.nav.activity == nil {
		return nil
	}
	caps := []Capability{
		{Name: "collection.pickActivityLinks", Hint: "navigation links", Owner: r.Ref(), Apply: r.pickActivityLinks},
	}
	if len(r.nav.ActivityBadges()) > 0 {
		caps = append(caps, Capability{Name: "collection.toggleActivityType", Hint: "toggle feed type", Owner: r.Ref(), Apply: r.toggleActivityType})
	}
	return caps
}

func (r Region) toggleActivityType(rs RunState, args Args) RunState {
	a := r.nav.activity
	selected := slices.Clone(a.selected)
	id := args.String("type", "")
	if id == "" {
		index := args.Int("index", 1) - 1
		if index < 0 || index >= len(a.badges) {
			return rs
		}
		id = a.badges[index].id
	}
	if slices.Contains(selected, id) {
		selected = slices.DeleteFunc(selected, func(v string) bool { return v == id })
	} else {
		selected = append(selected, id)
	}
	rs = rs.WithScreen(rs.Screen().updateContainingPage(r.ID(), func(page Page) Page {
		if _, override := page.route.Params["activityTypes"]; override {
			page.route.Params = maps.Clone(page.route.Params)
			page.route.Params["activityTypes"] = slices.Clone(selected)
		}
		return page
	}))
	return r.saveActivitySelection(rs, a.config.TypesSetting, selected)
}

func (r Region) pickActivityLinks(rs RunState, args Args) RunState {
	a := r.nav.activity
	selected := activitySelection(rs.Screen().Top().Page().Reader(), a.config.LinksSetting, a.scope, a.config.DefaultLinks)
	var choices []ChoiceOption
	for _, item := range a.config.Leading {
		if item.SelectionKey != "" {
			choices = append(choices, ChoiceOption{Value: item.SelectionKey, Label: item.Title})
		}
	}
	return openMultiPicker(rs, args.String("picker", "multi_picker"), args.String("title", "Navigation links"), optionRows(choices, selected), "", func(state RunState, picked []Record, _ string) RunState {
		return r.saveActivitySelection(state.WithScreen(state.Screen().Pop()), a.config.LinksSetting, selectionValues(picked, selected))
	})
}

func (r Region) saveActivitySelection(rs RunState, key string, selected []string) RunState {
	rec, err := rs.Screen().Top().Page().Reader().Load(Ref{Kind: "setting", ID: key})
	if err != nil {
		return rs.Fail(err)
	}
	next := Map{}
	if prior, ok := rec.Field("value").Value.(Map); ok {
		maps.Copy(next, prior)
	}
	// Empty selection is a deliberate value, distinct from an absent preference.
	next[r.nav.activity.scope.String()] = append([]string{}, selected...)
	saved, err := rec.Set("value", next)
	if err != nil {
		return rs.Fail(err)
	}
	rs = rec.applyRecordChange(rs, saved, nil)
	screen, err := rs.Screen().RefreshTop()
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen)
}

func (r Region) readActivityRecord(rs RunState, rec Record) RunState {
	if r.nav.activity == nil || r.nav.activity.config.ReadField == "" {
		return rs
	}
	if _, exists := r.nav.activity.types[rec.Ref()]; !exists {
		return rs
	}
	saved, err := rec.Set(r.nav.activity.config.ReadField, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return rs.Fail(fmt.Errorf("mark activity read: %w", err))
	}
	return rec.applyRecordChange(rs, saved, nil)
}
