package values

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

func (r Region) selectionCapabilities() []Capability {
	if r.onCommit != nil {
		caps := []Capability{
			{Name: "list.commitSelection", Hint: "save selection", Owner: r.Ref(), Apply: r.commitSelection},
			r.collectionCapability("list.toggleSelection", "toggle selection", Region.toggleSelection),
		}
		if Args(r.viewParams).Bool("autoFilter", false) {
			caps = append(caps, r.collectionCapability("picker.search", "filter options", Region.searchOptions))
		}
		return caps
	}
	var caps []Capability
	if rec, ok := r.Selected(); ok && r.onSelect != nil {
		caps = append(caps, Capability{
			Name: "list.accept", Hint: "select", Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState { return r.onSelect(rs, rec) },
		})
	}
	if r.LocalMode() == "picker-search" {
		caps = append(caps, r.collectionCapability("picker.search", "filter options", Region.searchOptions))
	}
	return caps
}

// EnablePickerSearch switches a single-select picker region into instant
// type-to-filter mode while inheriting browse (or its existing base mode).
func (r Region) EnablePickerSearch() Region {
	if r.baseMode == "" {
		if r.mode != "" && r.mode != "picker-search" {
			r.baseMode = r.mode
		} else {
			r.baseMode = "browse"
		}
	}
	r.mode = "picker-search"
	return r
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
	if term := strings.ToLower(strings.TrimSpace(r.nav.filter.Query)); term != "" {
		r.nav = r.nav.rankOptions(term).restoreSelection(picked.Ref())
	}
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
	query := r.nav.Filter().Query
	switch args.String("action", "type") {
	case "clear":
		query = ""
	case "backspace":
		_, size := utf8.DecodeLastRuneInString(query)
		query = query[:len(query)-size]
	default:
		query += args.String("text", "")
	}
	r.nav = r.nav.filterOptions(query)
	return r
}

func (n Nav) filterOptions(search string) Nav {
	n = n.WithFilter(FilterSpec{Query: search, Field: "", Mode: MatchSubstring})
	if term := strings.ToLower(strings.TrimSpace(search)); term != "" {
		n = n.rankOptions(term)
	}
	n.window.Cursor = 0
	n.window.Offset = 0
	return n.normalizeWindow()
}

func (n Nav) rankOptions(term string) Nav {
	if term == "" || len(n.visibleGroups) > 0 || n.outline != nil || n.visible.Len() <= 1 {
		return n
	}
	items := slices.Clone(n.visible.items)
	slices.SortStableFunc(items, func(a, b Record) int {
		return cmp.Compare(optionMatchRank(a, term), optionMatchRank(b, term))
	})
	n.visible.items = items
	return n
}

func optionMatchRank(item Record, term string) int {
	tier := 0
	if inContext, ok := item.Field("inContext").AsBool(); ok && !inContext {
		tier = 10
	}
	title := strings.ToLower(item.Title())
	verb := strings.ToLower(item.Field("verb").DisplayText())
	switch {
	case title == term || verb == term:
		return tier
	case strings.HasPrefix(title, term) || strings.HasPrefix(verb, term):
		return tier + 1
	default:
		return tier + 2
	}
}

func openMultiPicker(rs RunState, view, title string, items []Map, search string, commit func(RunState, []Record, string) RunState) RunState {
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
				value := option.ref.String()
				if slices.Contains(selected, option.ref.ID) {
					value = option.ref.ID
				}
				choices = append(choices, ChoiceOption{Value: value, Label: option.label})
			}
		}
		for _, value := range selected {
			choices = append(choices, ChoiceOption{Value: value, Label: value})
		}
		return openMultiPicker(rs, view, field.Label, optionRows(choices, selected), "",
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
