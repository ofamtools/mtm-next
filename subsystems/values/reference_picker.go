package values

import (
	"fmt"
	"slices"
	"strings"
)

// PickReference offers a type first for unrestricted references. Only the
// chosen type is queried. Cancelling either step leaves the owner untouched.
// The result is a typed Ref, or nil for an explicit clear.
func (r Region) PickReference(rs RunState, reader GraphReader, view, label, kind string, apply func(RunState, any) RunState) RunState {
	if view == "" {
		view = "modal.picker"
	}
	if label == "" {
		label = "Record"
	}
	if reader == nil {
		return rs.Fail(fmt.Errorf("reference picker requires a graph reader"))
	}
	var rows []Map
	if kind == "" {
		for _, k := range pickerKnownKinds(reader) {
			schema, _ := reader.Schema(k)
			title := schema.Plural
			if title == "" {
				title = HumanizeLabel(k)
			}
			desc := schema.Title
			if desc == "" {
				desc = HumanizeLabel(k)
			}
			rows = append(rows, Map{"title": title, "description": desc, "type": k})
		}
		rows = append(rows, Map{"title": "Clear " + label, "description": "Remove reference", "clear": true})
		return r.pickCollectionValueWith(rs, view, Map{"title": label + " · Choose a type", "items": rows}, nil, func(state RunState, picked Record) RunState {
			if clear, _ := picked.Field("clear").AsBool(); clear {
				return apply(state.WithScreen(state.Screen().Pop()), nil)
			}
			return r.PickReference(state.WithScreen(state.Screen().Pop()), reader, view, label, picked.Field("type").DisplayText(), apply)
		})
	}
	options, err := pickerReferenceOptions(reader, kind)
	if err != nil {
		return rs.Fail(err)
	}
	schema, _ := reader.Schema(kind)
	kindLabel := schema.Title
	if kindLabel == "" {
		kindLabel = HumanizeLabel(kind)
	}
	for _, option := range options {
		desc := option.description
		if desc == "" {
			desc = kindLabel
		}
		rows = append(rows, Map{"title": option.label, "description": desc, "value": option.ref})
	}
	rows = append(rows, Map{"title": "Clear " + label, "description": "Remove reference"})
	return r.pickCollectionValueWith(rs, view, Map{"title": label, "items": rows}, nil, func(state RunState, picked Record) RunState {
		return apply(state.WithScreen(state.Screen().Pop()), picked.Field("value").Value)
	})
}

type pickerRefOption struct {
	ref         Ref
	label       string
	description string
}

func pickerReferenceOptions(reader GraphReader, kind string) ([]pickerRefOption, error) {
	set, err := reader.Query(QuerySpec{Kind: kind, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	out := make([]pickerRefOption, 0, set.Len())
	for _, record := range set.Items() {
		out = append(out, pickerRefOption{
			ref:         record.Ref(),
			label:       record.HumanTitle(),
			description: strings.TrimSpace(record.Field("description").DisplayText()),
		})
	}
	return out, nil
}

func pickerKnownKinds(reader GraphReader) []string {
	if reader == nil {
		return nil
	}
	seen := map[string]bool{}
	var kinds []string
	add := func(kind string) {
		kind = strings.TrimSpace(kind)
		if kind == "" || seen[kind] {
			return
		}
		seen[kind] = true
		kinds = append(kinds, kind)
	}
	if sr, ok := reader.(schemaKindsReader); ok {
		for _, k := range sr.SchemaKinds() {
			add(k)
		}
	}
	if len(kinds) == 0 {
		if nouns, err := reader.Query(QuerySpec{Kind: "noun"}); err == nil {
			for _, noun := range nouns.Items() {
				add(noun.NamedKind())
			}
		}
	}
	slices.Sort(kinds)
	return kinds
}
