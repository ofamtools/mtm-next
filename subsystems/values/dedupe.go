package values

import (
	"slices"
	"strconv"
	"strings"
)

const collapseDuplicatesSetting = "collection.collapseDuplicates"

func (s SourceConfig) DedupeEnabled(settings SettingsReader) bool {
	key := s.DedupeSetting
	if key == "" {
		key = collapseDuplicatesSetting
	}
	return s.DedupeBy != "" && (settings == nil || settings.Bool(key, true))
}

// CollapseDuplicates projects one representative per non-empty normalized key.
func (s SourceConfig) CollapseDuplicates(set RecordSet, settings SettingsReader) RecordSet {
	if !s.DedupeEnabled(settings) {
		return set
	}
	var rows []Record
	var groups [][]Map
	indices := map[string]int{}
	for _, record := range set.items {
		key := strings.ToLower(strings.TrimSpace(record.Field(s.DedupeBy).DisplayText()))
		index, exists := indices[key]
		if key == "" || !exists {
			index = len(rows)
			rows = append(rows, record)
			groups = append(groups, nil)
		}
		if key != "" {
			indices[key] = index
			groups[index] = append(groups[index], snapshotVariant(record))
		}
	}
	for i, members := range groups {
		if len(members) == 0 {
			continue
		}
		rows[i].raw = rows[i].Raw()
		rows[i].raw["variantCount"] = len(members)
		rows[i].raw["variants"] = members
		if len(members) > 1 {
			rows[i].raw["variantSources"] = strings.Join(variantSources(members), ", ")
		}
	}
	return set.furtherProjection(rows).WithFields(set.fields)
}

func snapshotVariant(record Record) Map {
	properties := record.Raw()
	for _, field := range record.Fields() {
		properties[field.Name] = field.Value
	}
	ref := record.Ref()
	for key, value := range (Map{"id": ref.ID, "kind": ref.Kind, "ref": ref, "title": record.HumanTitle()}) {
		if properties[key] == nil || properties[key] == "" {
			properties[key] = value
		}
	}
	return CopyJSONMap(properties)
}

func (s RecordSet) HasVariants() bool {
	return slices.ContainsFunc(s.items, func(record Record) bool { return record.VariantCount() > 1 })
}

func (r Record) VariantCount() int { return Args(r.raw).Int("variantCount", 0) }

func (r Record) Variants() []Map {
	switch members := r.raw["variants"].(type) {
	case []Map:
		return append([]Map(nil), members...)
	case []any:
		var out []Map
		for _, member := range members {
			if row, ok := member.(Map); ok {
				out = append(out, row)
			}
		}
		return out
	default:
		return nil
	}
}

func VariantLabel(member Map) string {
	return variantText(member, "harness", "section", "source", "origin", "provider", "id")
}

func VariantLocator(member Map) string {
	return variantText(member, "path", "definedIn", "executable", "description")
}

func variantText(member Map, keys ...string) string {
	for _, key := range keys {
		if text := (Field{Value: member[key]}).DisplayText(); text != "" {
			return text
		}
	}
	return ""
}

var variantSourceFields = []string{"harness", "section", "source", "origin", "provider", "path", "definedIn", "id"}

// VariantLabels chooses a single distinguishing property for the whole group.
func VariantLabels(members []Map) []string {
	key, _ := distinguishingVariantSource(members)
	labels := make([]string, len(members))
	for i, member := range members {
		labels[i] = variantText(member, key)
		if labels[i] == "" {
			labels[i] = VariantLabel(member)
		}
	}
	return labels
}

func variantSources(members []Map) []string {
	_, labels := distinguishingVariantSource(members)
	return labels
}

func distinguishingVariantSource(members []Map) (string, []string) {
	for _, key := range variantSourceFields {
		seen := map[string]bool{}
		var labels []string
		for _, member := range members {
			label := variantText(member, key)
			if !seen[label] {
				seen[label] = true
				if label != "" {
					labels = append(labels, label)
				}
			}
		}
		if len(seen) > 1 && len(labels) > 0 {
			return key, labels
		}
	}
	return "", nil
}

// VariantRecord reconstructs a source snapshot without loading it again.
func (r Record) VariantRecord(member Map, i int) Record {
	args := Args(member)
	ref, _ := args.Ref("ref")
	if ref.IsZero() {
		ref = Ref{Kind: args.String("kind", r.Kind()), ID: args.String("id", strconv.Itoa(i+1))}
	}
	schema := r.schema
	if ref.Kind != r.Kind() {
		schema = Schema{}
	}
	return NewRecord(ref, schema, member, nil, nil)
}
