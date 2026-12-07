package values

import "slices"

func (r Region) selectionCapabilities() []Capability {
	if r.onCommit != nil {
		caps := []Capability{{Name: "list.commitSelection", Hint: "save selection", Owner: r.Ref(), Apply: r.commitSelection}}
		if _, ok := r.Selected(); ok {
			caps = append(caps, r.collectionCapability("list.toggleSelection", "toggle selection", Region.toggleSelection))
		}
		return caps
	}
	if rec, ok := r.Selected(); ok && r.onSelect != nil {
		return []Capability{{
			Name: "list.accept", Hint: "select", Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState { return r.onSelect(rs, rec) },
		}}
	}
	return nil
}

func (r Region) toggleSelection(_ Args) Region {
	picked, ok := r.Selected()
	if !ok {
		return r
	}
	checked, _ := picked.Field("selected").AsBool()
	fields := picked.Raw()
	fields["selected"] = !checked
	r.nav = r.nav.refreshRecord(picked.Ref(), NewRecord(picked.Ref(), picked.Schema(), fields, nil, nil))
	return r
}

func (r Region) commitSelection(rs RunState, _ Args) RunState {
	var selected []Record
	for _, rec := range r.nav.Items().Items() {
		if checked, _ := rec.Field("selected").AsBool(); checked {
			selected = append(selected, rec)
		}
	}
	return r.onCommit(rs, selected)
}

func (r Region) pickFieldOptions(rs RunState, rec Record, field Field, view string, multi bool) RunState {
	page := rs.Screen().Top().Page()
	choices := field.PossibleValues()
	current := field.DisplayText()
	var selected []string
	if multi {
		selected = fieldSelection(field)
		if field.RefKind != "" {
			set, err := page.Reader().Query(QuerySpec{Kind: field.RefKind, IncludeArchived: true})
			if err != nil {
				return rs.Fail(err)
			}
			for _, option := range set.Items() {
				ref := option.Ref()
				value := ref.String()
				if slices.Contains(selected, ref.ID) {
					value = ref.ID
				}
				choices = append(choices, ChoiceOption{Value: value, Label: option.Title()})
			}
		}
		for _, value := range selected {
			choices = append(choices, ChoiceOption{Value: value, Label: value})
		}
	}
	items := optionRows(choices, selected)
	picker, err := page.Loader().Open(Route{View: view, Params: Map{"title": field.Label, "items": items}})
	if err != nil {
		return rs.Fail(err)
	}
	picker = picker.UpdateRegion(picker.FocusID(), func(region Region) Region {
		if multi {
			region.onCommit = func(state RunState, picked []Record) RunState {
				values := selectionValues(picked, selected)
				return r.saveField(state, rec, field.Name, values, true)
			}
			return region
		}
		for _, option := range region.Nav().Items().Items() {
			if option.Field("value").Value == current {
				region.nav = region.nav.restoreSelection(option.Ref())
				break
			}
		}
		return region.WithSelection(func(state RunState, picked Record) RunState {
			return r.saveField(state, rec, field.Name, picked.Field("value").Value, true)
		})
	})
	return rs.WithScreen(rs.Screen().Push(picker))
}

func optionRows(choices []ChoiceOption, selected []string) []Map {
	rows := make([]Map, 0, len(choices))
	seen := make(map[string]bool, len(choices))
	for _, choice := range choices {
		if seen[choice.Value] {
			continue
		}
		seen[choice.Value] = true
		label := choice.Label
		if label == "" {
			label = choice.Value
		}
		rows = append(rows, Map{"title": label, "value": choice.Value, "selected": slices.Contains(selected, choice.Value)})
	}
	return rows
}

func fieldSelection(field Field) []string {
	items, ok := field.Value.([]any)
	if !ok || field.RefKind == "" {
		return stringList(field.Value)
	}
	selected := make([]string, 0, len(items))
	for _, item := range items {
		switch value := item.(type) {
		case string:
			selected = append(selected, value)
		default:
			if ref, ok := (Args{"item": item}).Ref("item"); ok {
				selected = append(selected, ref.String())
			}
		}
	}
	return selected
}

func selectionValues(picked []Record, prior []string) []string {
	checked := make(map[string]bool, len(picked))
	for _, record := range picked {
		checked[record.Field("value").DisplayText()] = true
	}
	out := make([]string, 0, len(picked))
	for _, value := range prior {
		if checked[value] {
			out = append(out, value)
			delete(checked, value)
		}
	}
	for _, record := range picked {
		if value := record.Field("value").DisplayText(); checked[value] {
			out = append(out, value)
		}
	}
	return out
}
