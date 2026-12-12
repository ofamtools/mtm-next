package values

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// ContainerKind returns "list", "object", or "" for non-container fields.
func (f Field) ContainerKind() string {
	switch f.Kind {
	case FieldList:
		return "list"
	case FieldObject:
		return "object"
	}
	switch f.Value.(type) {
	case []any, []string, []Map:
		return "list"
	case Map:
		return "object"
	}
	return ""
}

// IsContainer reports whether the field represents a navigable list or object container.
func (f Field) IsContainer() bool {
	return f.ContainerKind() != ""
}

// ContainerCount returns the number of items in a list or keys in an object.
func (f Field) ContainerCount() int {
	switch v := f.Value.(type) {
	case []any:
		return len(v)
	case []string:
		return len(v)
	case []Map:
		return len(v)
	case Map:
		return len(v)
	default:
		return 0
	}
}

// ContainerBadge formats the compact container count badge shown in Show surfaces.
func (f Field) ContainerBadge() string {
	count := f.ContainerCount()
	switch f.ContainerKind() {
	case "list":
		if count == 1 {
			return "[1 item] ▸"
		}
		return fmt.Sprintf("[%d items] ▸", count)
	case "object":
		if count == 1 {
			return "{1 key} ▸"
		}
		return fmt.Sprintf("{%d keys} ▸", count)
	default:
		return ""
	}
}

// ResolveItemField resolves any ItemSchemaRef on f against rootSchema and reader
// one level at a time, preserving explicit overrides on f.
func ResolveItemField(f Field, rootSchema Schema, reader GraphReader) Field {
	if f.ItemSchemaRef == "" {
		return f
	}
	resolved, ok := lookupSchemaRef(f.ItemSchemaRef, rootSchema, reader, nil)
	if !ok {
		return f
	}
	out := f
	if out.ItemKind == "" && resolved.ItemKind != "" {
		out.ItemKind = resolved.ItemKind
	}
	if len(out.ItemFields) == 0 && len(resolved.ItemFields) > 0 {
		out.ItemFields = slices.Clone(resolved.ItemFields)
	}
	if len(out.Variants) == 0 && len(resolved.Variants) > 0 {
		out.Variants = cloneVariants(resolved.Variants)
	}
	if len(out.KeyChoices) == 0 && len(resolved.KeyChoices) > 0 {
		out.KeyChoices = slices.Clone(resolved.KeyChoices)
	}
	if out.KeyChoicesFrom == "" && resolved.KeyChoicesFrom != "" {
		out.KeyChoicesFrom = resolved.KeyChoicesFrom
	}
	if out.RefKind == "" && resolved.RefKind != "" {
		out.RefKind = resolved.RefKind
	}
	if len(out.Choices) == 0 && len(resolved.Choices) > 0 {
		out.Choices = slices.Clone(resolved.Choices)
	}
	if out.ItemKind == "" && (len(out.ItemFields) > 0 || len(out.Variants) > 0) {
		out.ItemKind = FieldObject
	}
	return out
}

func lookupSchemaRef(ref string, rootSchema Schema, reader GraphReader, seen map[string]bool) (Field, bool) {
	if ref == "" {
		return Field{}, false
	}
	if seen[ref] {
		return Field{}, false
	}
	if seen == nil {
		seen = map[string]bool{}
	}
	seen[ref] = true

	if resolved, ok := lookupSchemaRefInSchema(ref, rootSchema); ok {
		if resolved.ItemSchemaRef != "" && resolved.ItemSchemaRef != ref {
			if chained, ok := lookupSchemaRef(resolved.ItemSchemaRef, rootSchema, reader, seen); ok {
				return mergeFieldDescriptor(resolved, chained), true
			}
		}
		return resolved, true
	}
	if reader != nil {
		if kind, defName, hasDot := strings.Cut(ref, "."); hasDot && kind != "" {
			if target, ok := reader.Schema(kind); ok {
				if resolved, ok := lookupSchemaRefInSchema(ref, target); ok {
					return resolved, true
				}
				if resolved, ok := lookupSchemaRefInSchema(defName, target); ok {
					return resolved, true
				}
			}
		}
		if target, ok := reader.Schema(ref); ok {
			return Field{Kind: FieldObject, ItemKind: FieldObject, ItemFields: slices.Clone(target.Fields)}, true
		}
	}
	return Field{}, false
}

func lookupSchemaRefInSchema(ref string, schema Schema) (Field, bool) {
	if fields, ok := schema.Defs[ref]; ok {
		return unwrapSchemaDef(fields), true
	}
	if schema.Kind != "" {
		if short, cut := strings.CutPrefix(ref, schema.Kind+"."); cut {
			if fields, ok := schema.Defs[short]; ok {
				return unwrapSchemaDef(fields), true
			}
			if def, ok := schema.FieldDef(short); ok {
				return def, true
			}
		}
	}
	if def, ok := schema.FieldDef(ref); ok {
		return def, true
	}
	return Field{}, false
}

func unwrapSchemaDef(fields []Field) Field {
	if len(fields) == 1 && fields[0].Name == "" &&
		(len(fields[0].Variants) > 0 || len(fields[0].ItemFields) > 0 || fields[0].ItemKind != "" ||
			fields[0].ItemSchemaRef != "" || len(fields[0].KeyChoices) > 0 || fields[0].KeyChoicesFrom != "") {
		return fields[0]
	}
	return Field{Kind: FieldObject, ItemKind: FieldObject, ItemFields: slices.Clone(fields)}
}

func mergeFieldDescriptor(primary, fallback Field) Field {
	out := primary
	if out.ItemKind == "" {
		out.ItemKind = fallback.ItemKind
	}
	if len(out.ItemFields) == 0 {
		out.ItemFields = slices.Clone(fallback.ItemFields)
	}
	if len(out.Variants) == 0 {
		out.Variants = cloneVariants(fallback.Variants)
	}
	if len(out.KeyChoices) == 0 {
		out.KeyChoices = slices.Clone(fallback.KeyChoices)
	}
	if out.KeyChoicesFrom == "" {
		out.KeyChoicesFrom = fallback.KeyChoicesFrom
	}
	return out
}

func cloneVariants(variants map[string][]Field) map[string][]Field {
	if len(variants) == 0 {
		return nil
	}
	out := make(map[string][]Field, len(variants))
	for name, fields := range variants {
		out[name] = slices.Clone(fields)
	}
	return out
}

// MatchVariant selects the matching variant schema for raw from variants.
func MatchVariant(variants map[string][]Field, raw Map) (string, []Field, bool) {
	if len(variants) == 0 || len(raw) == 0 {
		return "", nil, false
	}
	for _, disc := range []string{"kind", "type", "variant"} {
		if name, ok := raw[disc].(string); ok && name != "" {
			if fields, exists := variants[name]; exists {
				return name, slices.Clone(fields), true
			}
		}
	}
	names := sortedVariantKeys(variants)
	for _, name := range names {
		if _, ok := raw[name]; ok {
			return name, slices.Clone(variants[name]), true
		}
	}
	bestName := ""
	bestScore := 0
	for _, name := range names {
		score := 0
		for _, f := range variants[name] {
			if _, ok := raw[f.Name]; ok {
				score++
			}
		}
		if score > bestScore {
			bestScore = score
			bestName = name
		}
	}
	if bestScore > 0 {
		return bestName, slices.Clone(variants[bestName]), true
	}
	return "", nil, false
}

func sortedVariantKeys(variants map[string][]Field) []string {
	names := make([]string, 0, len(variants))
	for name := range variants {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// DefaultValueForField returns a schema-guided initial value for f.
func DefaultValueForField(f Field) any {
	if f.Value != nil {
		return deepCopyValue(f.Value)
	}
	switch f.Kind {
	case FieldBool:
		return false
	case FieldNumber:
		return 0
	case FieldList, FieldMulti:
		return []any{}
	case FieldObject:
		if len(f.ItemFields) > 0 {
			return DefaultObjectForFields(f.ItemFields)
		}
		return Map{}
	case FieldChoice:
		if len(f.Choices) > 0 {
			return f.Choices[0].Value
		}
		return ""
	default:
		return ""
	}
}

// DefaultObjectForFields builds a new object map populated with schema defaults.
func DefaultObjectForFields(fields []Field) Map {
	out := make(Map, len(fields))
	for _, f := range fields {
		if f.Name == "" {
			continue
		}
		out[f.Name] = DefaultValueForField(f)
	}
	return out
}

// DefaultObjectForVariant builds a new discriminated object populated with defaults for variant name.
func DefaultObjectForVariant(name string, fields []Field) Map {
	out := make(Map, len(fields))
	for _, f := range fields {
		if f.Name == "" {
			continue
		}
		if f.Value != nil {
			out[f.Name] = deepCopyValue(f.Value)
			continue
		}
		if f.Name == "kind" || f.Name == "type" || f.Name == "variant" {
			out[f.Name] = name
			continue
		}
		out[f.Name] = DefaultValueForField(f)
	}
	return out
}

// ResolveKeyChoices returns suggested map keys for an object container from
// static KeyChoices and dynamic KeyChoicesFrom (e.g. "verb.params").
// Suggestions enrich pickers and defaults without ever restricting custom keys.
func ResolveKeyChoices(field Field, parentRaw Map, reader GraphReader) []ChoiceOption {
	var out []ChoiceOption
	seen := map[string]bool{}
	add := func(opt ChoiceOption) {
		if opt.Value == "" || seen[opt.Value] {
			return
		}
		seen[opt.Value] = true
		if opt.Label == "" {
			opt.Label = opt.Value
		}
		out = append(out, opt)
	}
	for _, opt := range field.KeyChoices {
		add(opt)
	}
	for _, opt := range resolveDynamicKeyChoices(field.KeyChoicesFrom, parentRaw, reader) {
		add(opt)
	}
	return out
}

func resolveDynamicKeyChoices(source string, parentRaw Map, reader GraphReader) []ChoiceOption {
	rawProp, ok := loadKeyChoicesProp(source, parentRaw, reader)
	if !ok {
		return nil
	}
	var out []ChoiceOption
	switch list := rawProp.(type) {
	case []any:
		for _, item := range list {
			switch entry := item.(type) {
			case Map:
				if name := Args(entry).String("name", ""); name != "" {
					out = append(out, ChoiceOption{Value: name, Label: name})
				}
			case string:
				if entry != "" {
					out = append(out, ChoiceOption{Value: entry, Label: entry})
				}
			}
		}
	case []string:
		for _, entry := range list {
			if entry != "" {
				out = append(out, ChoiceOption{Value: entry, Label: entry})
			}
		}
	case Map:
		keys := make([]string, 0, len(list))
		for k := range list {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, ChoiceOption{Value: k, Label: k})
		}
	}
	return out
}

func resolveParamFields(field Field, parentRaw Map, reader GraphReader) map[string]Field {
	rawProp, ok := loadKeyChoicesProp(field.KeyChoicesFrom, parentRaw, reader)
	if !ok {
		return nil
	}
	list, ok := rawProp.([]any)
	if !ok {
		return nil
	}
	out := make(map[string]Field, len(list))
	for _, item := range list {
		entry, ok := item.(Map)
		if !ok {
			continue
		}
		name := Args(entry).String("name", "")
		if name == "" {
			continue
		}
		f := Field{Name: name, Label: name, Kind: paramTypeToFieldKind(Args(entry).String("type", ""))}
		if enumVals := stringList(entry["enum"]); len(enumVals) > 0 {
			f.Kind = FieldChoice
			for _, v := range enumVals {
				f.Choices = append(f.Choices, ChoiceOption{Value: v, Label: v})
			}
		}
		if refKind := Args(entry).String("refKind", ""); refKind != "" {
			f.RefKind = refKind
		}
		out[name] = f
	}
	return out
}

func paramTypeToFieldKind(paramType string) FieldKind {
	switch strings.ToLower(strings.TrimSpace(paramType)) {
	case "bool", "boolean":
		return FieldBool
	case "int", "integer", "number", "float":
		return FieldNumber
	case "ref":
		return FieldRef
	case "list", "array":
		return FieldList
	case "object", "map":
		return FieldObject
	case "choice", "enum":
		return FieldChoice
	default:
		return FieldText
	}
}

func loadKeyChoicesProp(source string, parentRaw Map, reader GraphReader) (any, bool) {
	if source == "" || parentRaw == nil || reader == nil {
		return nil, false
	}
	sibling, prop, hasDot := strings.Cut(source, ".")
	if !hasDot || sibling == "" || prop == "" {
		return nil, false
	}
	rawSibling := parentRaw[sibling]
	ref, ok := resolveSiblingRef(sibling, rawSibling)
	if !ok {
		return nil, false
	}
	target, err := reader.Load(ref)
	if err != nil {
		return nil, false
	}
	val, exists := target.Raw()[prop]
	return val, exists
}

func resolveSiblingRef(defaultKind string, raw any) (Ref, bool) {
	switch v := raw.(type) {
	case Ref:
		return v, !v.IsZero()
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return Ref{}, false
		}
		if parsed, ok := ParseRef(trimmed); ok {
			return parsed, true
		}
		return Ref{Kind: defaultKind, ID: trimmed}, true
	case Map:
		ref := Ref{Kind: Args(v).String("kind", defaultKind), ID: Args(v).String("id", "")}
		return ref, ref.Kind != "" && ref.ID != ""
	default:
		return Ref{}, false
	}
}
