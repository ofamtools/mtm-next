package values

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// PickReference offers a type first for unrestricted references and drills into
// the chosen type's records. Only the chosen type is queried. Cancelling leaves
// the owner untouched. The result is a typed Ref, or nil for an explicit clear.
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
	choose := func(state RunState, picked Record) RunState {
		return apply(state.WithScreen(state.Screen().Pop()), picked.Field("value").Value)
	}
	level := referenceTypeLevel(reader, view, label, choose)
	if kind != "" {
		typed, err := referenceLevel(reader, view, label, kind, choose)
		if err != nil {
			return rs.Fail(err)
		}
		typed.Crumb = label
		level = typed
	}
	return rs.OpenNested(rs.Screen().Top().Page().Loader(), level)
}

// referenceTypeLevel lists every record type, then a row that clears.
func referenceTypeLevel(reader GraphReader, view, label string, choose func(RunState, Record) RunState) NestedLevel {
	var rows []Map
	for _, k := range pickerKnownKinds(reader) {
		schema, _ := reader.Schema(k)
		human := HumanizeLabel(k)
		rows = append(rows, Map{"title": cmp.Or(schema.Plural, human), "description": cmp.Or(schema.Title, human), "type": k})
	}
	rows = append(rows, Map{"title": "Clear " + label, "description": "Remove reference"})
	return NestedLevel{
		Crumb:       label,
		Route:       Route{View: view, Params: Map{"title": label, "items": rows}},
		HasChildren: func(row Record) bool { return row.Field("type").DisplayText() != "" },
		Children: func(row Record) (NestedLevel, error) {
			return referenceLevel(reader, view, label, row.Field("type").DisplayText(), choose)
		},
		Choose: choose,
	}
}

// referenceLevel lists the records of kind, then a row that clears.
func referenceLevel(reader GraphReader, view, label, kind string, choose func(RunState, Record) RunState) (NestedLevel, error) {
	options, err := pickerReferenceOptions(reader, kind)
	if err != nil {
		return NestedLevel{}, err
	}
	schema, _ := reader.Schema(kind)
	kindLabel := cmp.Or(schema.Title, HumanizeLabel(kind))
	rows := make([]Map, 0, len(options)+1)
	for _, option := range options {
		rows = append(rows, Map{"title": option.label, "description": cmp.Or(option.description, kindLabel), "value": option.ref})
	}
	rows = append(rows, Map{"title": "Clear " + label, "description": "Remove reference"})
	return NestedLevel{Crumb: kindLabel, Route: Route{View: view, Params: Map{"title": label, "items": rows}}, Choose: choose}, nil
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
