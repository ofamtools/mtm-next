package config

import (
	"encoding/json"
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// referenceDiscovery projects references into ordinary editable config records.
// Its declaration is exposed on the noun record, so extensions and users can
// choose the same mechanism and change its aggregate properties.
type referenceDiscovery struct {
	LabelField string              `json:"labelField,omitempty"`
	Properties []referenceProperty `json:"properties,omitempty"`
}

type referenceProperty struct {
	Name       string `json:"name"`
	SourceKind string `json:"sourceKind,omitempty"`
	Field      string `json:"field,omitempty"`
	Operation  string `json:"operation"`
	From       string `json:"from,omitempty"`
}

type referenceOccurrence struct {
	target   values.Ref
	source   values.Ref
	field    string
	siblings values.Map
}

// refreshDiscovered replaces the projected base layer after a config mutation.
// The caller holds the engine lock. Explicit rows remain above discovery and
// use the same writable record pipeline as every other config kind.
func (s *engine) refreshDiscovered() {
	for _, table := range s.tables {
		table.discovered = nil
	}
	nouns := s.tables["noun"]
	if nouns == nil {
		return
	}
	targets := map[string]referenceDiscovery{}
	schemas := map[string]values.Schema{}
	for _, kind := range s.kinds {
		table := s.tables[kind]
		schemas[kind] = table.Schema()
		if noun, ok := nouns.Merge(kind); ok {
			if raw, exists := noun["referenceDiscovery"]; exists && raw != nil {
				var discovery referenceDiscovery
				body, _ := json.Marshal(raw)
				if json.Unmarshal(body, &discovery) == nil {
					targets[kind] = discovery
				}
			}
		}
	}
	if len(targets) == 0 {
		return
	}
	// Collect against explicit source rows before publishing any derived rows;
	// projection must not feed itself or retain deleted source references.
	var occurrences []referenceOccurrence
	for _, kind := range s.kinds {
		table := s.tables[kind]
		for _, id := range table.IDs() {
			raw, _ := table.Merge(id)
			source := values.Ref{Kind: kind, ID: id}
			walkReferences(raw, schemas[kind].Fields, schemas[kind], func(field values.Field, ref values.Ref, siblings values.Map) {
				if _, wanted := targets[ref.Kind]; wanted {
					occurrences = append(occurrences, referenceOccurrence{target: ref, source: source, field: field.Name, siblings: siblings})
				}
			})
		}
	}
	for kind, declaration := range targets {
		table := s.tables[kind]
		rows := map[string]values.Map{}
		ensure := func(id string) values.Map {
			row, ok := rows[id]
			if !ok {
				row = values.Map{table.spec.IDField: id}
				if declaration.LabelField != "" {
					row[declaration.LabelField] = id
				}
				for _, property := range declaration.Properties {
					switch property.Operation {
					case "count":
						row[property.Name] = 0
					case "refs":
						row[property.Name] = []string{}
					}
				}
				rows[id] = row
			}
			return row
		}
		for _, id := range table.IDs() {
			ensure(id)
		}
		counted := map[string]map[values.Ref]bool{}
		for _, occurrence := range occurrences {
			if occurrence.target.Kind != kind {
				continue
			}
			row := ensure(occurrence.target.ID)
			for _, property := range declaration.Properties {
				if property.SourceKind != "" && property.SourceKind != occurrence.source.Kind {
					continue
				}
				if property.Field != "" && property.Field != occurrence.field {
					continue
				}
				switch property.Operation {
				case "count":
					key := occurrence.target.ID + "\x00" + property.Name
					if counted[key] == nil {
						counted[key] = map[values.Ref]bool{}
					}
					counted[key][occurrence.source] = true
					row[property.Name] = len(counted[key])
				case "refs":
					field, _ := table.Schema().FieldDef(property.Name)
					value := field.RefText(occurrence.source)
					prior, _ := row[property.Name].([]string)
					if !slices.Contains(prior, value) {
						row[property.Name] = append(prior, value)
					}
				case "copy":
					if _, assigned := row[property.Name]; !assigned {
						if value, exists := occurrence.siblings[property.From]; exists {
							row[property.Name] = value
						}
					}
				}
			}
		}
		table.discovered = rows
	}
}

// walkReferences follows the schema alongside the finite JSON value tree.
// Recursive item schemas are safe because each step consumes a child value.
func walkReferences(raw values.Map, fields []values.Field, schema values.Schema, visit func(values.Field, values.Ref, values.Map)) {
	for _, field := range fields {
		value, exists := raw[field.Name]
		if field.Name == "" {
			value, exists = raw, true
		}
		if !exists || value == nil {
			continue
		}
		if field.RefKind != "" {
			for _, item := range referenceItems(value) {
				candidate := field
				candidate.Value = item
				if ref, ok := candidate.AsRef(); ok {
					visit(field, ref, raw)
				}
			}
		}
		resolved := values.ResolveItemField(field, schema, nil)
		for _, item := range referenceItems(value) {
			object, ok := item.(map[string]any)
			if !ok {
				continue
			}
			nested := slices.Clone(resolved.ItemFields)
			if _, variant, matched := values.MatchVariant(resolved.Variants, object); matched {
				nested = append(nested, variant...)
			}
			if len(nested) > 0 {
				walkReferences(maps.Clone(object), nested, schema, visit)
			}
		}
	}
}

func referenceItems(value any) []any {
	switch list := value.(type) {
	case []any:
		return list
	case []string:
		items := make([]any, len(list))
		for i, item := range list {
			items[i] = item
		}
		return items
	default:
		return []any{value}
	}
}
