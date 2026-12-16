package values

import (
	"fmt"
	"slices"
	"strings"
)

func (r Region) selectionCapabilities() []Capability {
	if r.onCommit != nil {
		caps := []Capability{
			{Name: "list.commitSelection", Hint: "save selection", Owner: r.Ref(), Apply: r.commitSelection},
			r.collectionCapability("list.toggleSelection", "toggle selection", Region.toggleSelection),
			r.collectionCapability("list.setSelection", "select options", Region.setSelection),
		}
		if Args(r.viewParams).Bool("autoFilter", false) {
			caps = append(caps, r.collectionCapability("picker.search", "filter options", Region.searchOptions))
			if r.input != nil && r.input.inheritKeyMode {
				caps = append(caps, r.input.scopedEditingCapabilities(r.Ref())...)
			}
		}
		return caps
	}
	if rec, ok := r.Selected(); ok && r.onSelect != nil {
		return []Capability{r.collectionCapability("picker.search", "filter options", Region.searchPicker), {
			Name: "list.accept", Hint: "select", Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				if _, groupRow := GroupRowLabel(rec); groupRow {
					if action, hasAction := rec.RouteAction(); hasAction {
						action.Owner = r.Ref()
						return rs.Invoke(action)
					}
				}
				return r.onSelect(rs, rec)
			},
		}}
	}
	return []Capability{r.collectionCapability("picker.search", "filter options", Region.searchPicker)}
}

func (r Region) searchPicker(args Args) Region {
	r = r.OpenFilter()
	return r.UpdateInput(func(input TextInput) TextInput { return input.Insert(args.String("text", "")) })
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
	return r.onCommit(rs, selected, r.nav.Filter().Query)
}

func (r Region) searchOptions(args Args) Region {
	editor := NewTextInput(r.ID()+"/option-filter", "/", r.nav.Filter().Query, "insert", nil, nil)
	if r.input != nil && r.input.inheritKeyMode {
		editor = *r.input
	}
	editor.inheritKeyMode = true
	editor.onEdit = Region.applyOptionFilter
	switch args.String("action", "type") {
	case "clear":
		editor = editor.Clear()
	case "backspace":
		editor = editor.Backspace()
	default:
		editor = editor.Insert(args.String("text", ""))
	}
	return r.WithInput(editor).applyOptionFilter(editor.Value())
}

func (r Region) applyOptionFilter(query string) Region {
	r.nav = r.nav.filterOptions(query)
	return r
}

func (n Nav) filterOptions(search string) Nav {
	n = n.WithFilter(FilterSpec{Query: search, Field: "title", Mode: MatchSubstring})
	items := n.VisibleItems().Items()
	term := strings.ToLower(strings.TrimSpace(search))
	index := slices.IndexFunc(items, func(item Record) bool { return strings.EqualFold(item.Title(), term) })
	if index < 0 {
		index = slices.IndexFunc(items, func(item Record) bool { return strings.HasPrefix(strings.ToLower(item.Title()), term) })
	}
	n.window.Cursor = max(0, index)
	return n.normalizeWindow()
}

// OpenMultiPicker opens the multi-select page view over items (title, value and
// selected each) and hands commit the checked rows and the typed filter.
func OpenMultiPicker(rs RunState, view, title string, items []Map, search string, commit func(RunState, []Record, string) RunState) RunState {
	loader := rs.Screen().Top().Page().Loader()
	if loader == nil {
		return rs.Fail(fmt.Errorf("option picker requires a page loader"))
	}
	picker, err := loader.Open(Route{View: view, Params: Map{"title": title, "items": items}})
	if err != nil {
		return rs.Fail(err)
	}
	picker = picker.UpdateRegion(picker.FocusID(), func(region Region) Region {
		region.onCommit = commit
		if search != "" {
			region.nav = region.nav.filterOptions(search)
		}
		return region
	})
	return rs.WithScreen(rs.Screen().Push(picker))
}

type referenceOption struct {
	ref   Ref
	label string
}

func referenceOptions(reader GraphReader, kind string) ([]referenceOption, error) {
	set, err := reader.Query(QuerySpec{Kind: kind, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	out := make([]referenceOption, 0, set.Len())
	for _, record := range set.Items() {
		out = append(out, referenceOption{ref: record.Ref(), label: record.Title()})
	}
	return out, nil
}

func (r Region) pickFieldOptions(rs RunState, rec Record, field Field, view string, multi bool) RunState {
	page := rs.Screen().Top().Page()
	choices := field.PossibleValues()
	current := field.DisplayText()
	var selected []string
	if multi {
		selected = fieldSelection(field)
		if field.RefKind != "" {
			refs, err := referenceOptions(page.Reader(), field.RefKind)
			if err != nil {
				return rs.Fail(err)
			}
			for _, option := range refs {
				value := field.RefText(option.ref)
				choices = append(choices, ChoiceOption{Value: value, Label: option.label})
			}
		}
		for _, value := range selected {
			choices = append(choices, ChoiceOption{Value: value, Label: value})
		}
		return OpenMultiPicker(rs, view, field.Label, optionRows(choices, selected), "",
			func(state RunState, picked []Record, _ string) RunState {
				return r.saveField(state, rec, field.Name, selectionValues(picked, selected), true)
			})
	}
	items := optionRows(choices, nil)
	if field.Kind == FieldText {
		items = append(items, Map{"title": "Custom value…", "custom": true})
	}
	picker, err := page.Loader().Open(Route{View: view, Params: Map{"title": field.Label, "items": items}})
	if err != nil {
		return rs.Fail(err)
	}
	picker = picker.UpdateRegion(picker.FocusID(), func(region Region) Region {
		for _, option := range region.Nav().Items().Items() {
			if option.Field("value").Value == current {
				region.nav = region.nav.restoreSelection(option.Ref())
				break
			}
		}
		return region.WithSelection(func(state RunState, picked Record) RunState {
			if custom, _ := picked.Field("custom").AsBool(); custom {
				return r.editFieldText(state.WithScreen(state.Screen().Pop()), rec, field)
			}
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
	if field.RefKind == "" {
		return stringList(field.Value)
	}
	var items []any
	switch value := field.Value.(type) {
	case []any:
		items = value
	case []string:
		for _, item := range value {
			items = append(items, item)
		}
	}
	selected := make([]string, 0, len(items))
	for _, item := range items {
		option := field
		option.Value = item
		if ref, ok := option.AsRef(); ok {
			selected = append(selected, field.RefText(ref))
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

// setSelection toggles the visible subset, or clears every option. Filtering
// never drops selections outside the currently visible subset.
func (r Region) setSelection(args Args) Region {
	items := r.nav.VisibleItems().Items()
	selected := true
	if args.String("action", "toggle") == "clear" {
		items, selected = r.nav.Items().Items(), false
	} else {
		for _, item := range items {
			if checked, _ := item.Field("selected").AsBool(); !checked {
				selected = false
				break
			}
		}
		selected = !selected
	}
	for _, item := range items {
		fields := item.Raw()
		fields["selected"] = selected
		r.nav = r.nav.refreshRecord(item.Ref(), NewRecord(item.Ref(), item.Schema(), fields, nil, nil))
	}
	return r
}
