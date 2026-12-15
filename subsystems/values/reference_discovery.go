package values

import (
	"slices"
	"strconv"
)

// WalkReferences visits typed references in the finite value tree described by
// schema. Paths name the exact property, including positions within lists.
func WalkReferences(raw Map, schema Schema, reader GraphReader, visit func(string, Field, Ref, Map)) {
	walkReferences(raw, schema.Fields, schema, reader, "", visit)
}

func walkReferences(raw Map, fields []Field, schema Schema, reader GraphReader, parent string, visit func(string, Field, Ref, Map)) {
	for _, field := range fields {
		value, exists := raw[field.Name]
		path := field.Name
		if field.Name == "" {
			value, exists, path = raw, true, parent
		} else if parent != "" {
			path = parent + "." + path
		}
		if !exists || value == nil {
			continue
		}
		resolved := ResolveItemField(field, schema, reader)
		switch list := value.(type) {
		case []any:
			for i, item := range list {
				walkReferenceItem(item, resolved, schema, reader, raw, referenceItemPath(path, i), visit)
			}
		case []string:
			for i, item := range list {
				walkReferenceItem(item, resolved, schema, reader, raw, referenceItemPath(path, i), visit)
			}
		case []Map:
			for i, item := range list {
				walkReferenceItem(item, resolved, schema, reader, raw, referenceItemPath(path, i), visit)
			}
		default:
			walkReferenceItem(value, resolved, schema, reader, raw, path, visit)
		}
	}
}

func walkReferenceItem(item any, field Field, schema Schema, reader GraphReader, siblings Map, path string, visit func(string, Field, Ref, Map)) {
	if field.RefKind != "" || field.Kind == FieldRef || field.ItemKind == FieldRef {
		field.Value = item
		if ref, ok := field.AsRef(); ok {
			visit(path, field, ref, siblings)
		}
	}
	if object, ok := item.(Map); ok {
		nested := field.ItemFields
		if _, variant, matched := MatchVariant(field.Variants, object); matched {
			nested = append(slices.Clone(nested), variant...)
		}
		if len(nested) > 0 {
			walkReferences(object, nested, schema, reader, path, visit)
		}
	}
}

func referenceItemPath(path string, index int) string {
	return path + "[" + strconv.Itoa(index) + "]"
}
