package data

import (
	"encoding/json"
	"strings"

	"ofam.dev/ochazuke/core"
)

// RegistryFieldsSource names the source that presents schema properties as records.
const RegistryFieldsSource = "registry:fields"

func fieldDefinitionRecord(kind, noun, id string, spec FieldSpec) (Record, error) {
	body, err := json.Marshal(spec)
	if err != nil {
		return Record{}, err
	}
	fields := map[string]any{}
	if err := json.Unmarshal(body, &fields); err != nil {
		return Record{}, err
	}
	fields["shareableAsContext"] = spec.ShareableAsContext
	fields["key"] = id
	fields["declared"] = true
	fields["universal"] = noun == ""
	if noun != "" {
		fields["noun"] = core.Ref{Kind: "noun", ID: noun}
	}
	return Record{Kind: kind, ID: id, Fields: fields}, nil
}

// FieldDefinition loads a property by its fully qualified registry key.
func (r *Registry) FieldDefinition(kind, id string) (Record, error) {
	noun, name, found := strings.Cut(id, ".")
	if !found {
		return Record{}, ErrNotFound
	}
	if noun == "*" {
		for _, spec := range r.UniversalFields() {
			if spec.Name == name {
				return fieldDefinitionRecord(kind, "", id, spec)
			}
		}
		return Record{}, ErrNotFound
	}
	for at := strings.LastIndexByte(id, '.'); at >= 0; at = strings.LastIndexByte(id[:at], '.') {
		noun, name := id[:at], id[at+1:]
		if schema, ok := r.Get(noun); ok {
			for _, spec := range schema.Fields {
				if spec.Name == name {
					return fieldDefinitionRecord(kind, noun, id, spec)
				}
			}
		}
	}
	return Record{}, ErrNotFound
}

// FieldDefinitions enumerates universal and per-noun fields in registry order.
func (r *Registry) FieldDefinitions(kind string) ([]Record, error) {
	var rows []Record
	add := func(noun, prefix string, fields []FieldSpec) error {
		for _, spec := range fields {
			row, err := fieldDefinitionRecord(kind, noun, prefix+spec.Name, spec)
			if err != nil {
				return err
			}
			rows = append(rows, row)
		}
		return nil
	}
	if err := add("", "*.", r.UniversalFields()); err != nil {
		return nil, err
	}
	for _, schema := range r.List() {
		if err := add(schema.Kind, schema.Kind+".", schema.Fields); err != nil {
			return nil, err
		}
	}
	return rows, nil
}
