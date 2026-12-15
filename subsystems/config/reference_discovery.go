package config

import (
	"encoding/json"
	"reflect"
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
	previous := make(map[string]map[string]values.Map)
	for _, table := range s.tables {
		if table.discovered != nil {
			previous[table.Kind()] = table.discovered
		}
		table.discovered = nil
	}
	defer func() {
		for kind, table := range s.tables {
			if !reflect.DeepEqual(previous[kind], table.discovered) {
				table.revision++
			}
		}
	}()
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
			values.WalkReferences(raw, schemas[kind], nil, func(_ string, field values.Field, ref values.Ref, siblings values.Map) {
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
