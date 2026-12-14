package data

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"ofam.dev/ochazuke/core"
)

const shareableFieldsProperty = "shareableFields"

// RecordRef is a record reference for adapters that use the data package.
type RecordRef = core.Ref

var defaultContextSchemas = sync.OnceValue(DefaultSchemas)

func defaultContextSchema(kind string) Schema {
	schema, _ := defaultContextSchemas().Get(kind)
	return schema
}

// ContextSchema reads schema-level choices, including local field-record edits.
func (s *Store) ContextSchema(kind string) Schema {
	schema, _ := s.Registry().Get(kind)
	meta, _ := s.Registry().Get("field")
	if meta.RecordSource != RegistryFieldsSource {
		return schema
	}
	rows, err := s.Query(Query{Kind: meta.Kind, IncludeArchived: true})
	if err != nil || len(rows.Items) == 0 {
		return schema
	}
	overrides := map[string]bool{}
	for _, row := range rows.Items {
		if value, ok := row.Local["shareableAsContext"].(bool); ok {
			overrides[row.ID] = value
		}
	}
	schema.Fields = schema.AllFields()
	for i := range schema.Fields {
		field := &schema.Fields[i]
		if value, ok := overrides[PropertyKey(kind, field.Name)]; ok {
			field.ShareableAsContext = value
		}
	}
	return schema
}

// FormatShareableContextMarkdown formats a record with the store's schema and
// live workspace properties.
func (s *Store) FormatShareableContextMarkdown(rec Record) string {
	schema := s.ContextSchema(rec.Kind)
	return FormatShareableContextMarkdown(schema, s.contextRecord(schema, rec))
}

func (s *Store) contextRecord(schema Schema, rec Record) Record {
	for _, status := range WorkspaceStatuses {
		if !IsFieldShareableAsContext(schema, rec, status.Field) {
			continue
		}
		statuses, err := s.WorkspaceStatusValues(rec.Ref())
		if err != nil {
			return rec
		}
		local := make(map[string]any, len(rec.Local)+len(statuses))
		maps.Copy(local, rec.Local)
		for _, prop := range WorkspaceStatuses {
			if _, found := rec.Value(prop.Field); !found {
				local[prop.Field] = cmp.Or(Text(statuses[prop.Field]), prop.Off)
			}
		}
		rec.Local = local
		return rec
	}
	return rec
}

func contextFieldOverrides(rec Record) map[string]bool {
	raw, _ := rec.Value(shareableFieldsProperty)
	switch fields := raw.(type) {
	case map[string]bool:
		return fields
	case map[string]any:
		overrides := make(map[string]bool, len(fields))
		for name, raw := range fields {
			if value, ok := raw.(bool); ok {
				overrides[name] = value
			}
		}
		return overrides
	default:
		return nil
	}
}

// IsFieldShareableAsContext reports whether fieldName participates in compact sharing.
func IsFieldShareableAsContext(schema Schema, rec Record, fieldName string) bool {
	if fieldName == ColID || fieldName == ColRecordKind {
		return true
	}
	if value, ok := contextFieldOverrides(rec)[fieldName]; ok {
		return value
	}
	spec, found := schema.Field(fieldName)
	return found && spec.ShareableAsContext
}

// ShareableFieldNames returns identity, selected schema fields in declaration
// order, and explicitly selected extras in name order.
func ShareableFieldNames(schema Schema, rec Record) []string {
	return shareableFieldNames(schema, contextFieldOverrides(rec))
}

func shareableFieldNames(schema Schema, overrides map[string]bool) []string {
	names := []string{ColID, ColRecordKind}
	declared := map[string]bool{ColID: true, ColRecordKind: true}
	for _, field := range schema.AllFields() {
		if declared[field.Name] {
			continue
		}
		declared[field.Name] = true
		share, overridden := overrides[field.Name]
		if share || (!overridden && field.ShareableAsContext) {
			names = append(names, field.Name)
		}
	}
	var extras []string
	for name, share := range overrides {
		if share && !declared[name] {
			extras = append(extras, name)
		}
	}
	slices.Sort(extras)
	return append(names, extras...)
}

// ShareableContextMap projects the values selected for compact sharing.
// Identity is taken from the record itself, including on sourced records.
func ShareableContextMap(schema Schema, rec Record) map[string]any {
	return shareableContextValues(ShareableFieldNames(schema, rec), rec)
}

func shareableContextValues(names []string, rec Record) map[string]any {
	out := map[string]any{ColID: rec.ID, ColRecordKind: rec.Kind}
	universal := UniversalValues(rec, nil)
	for _, name := range names[2:] {
		value, ok := rec.Value(name)
		if !ok {
			value = universal[name]
		}
		if hasContextValue(value) {
			out[name] = value
		}
	}
	return out
}

func hasContextValue(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(v) != ""
	case core.Ref:
		return v.ID != ""
	}
	switch v := reflect.ValueOf(value); v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice:
		return v.Len() != 0
	case reflect.Pointer:
		return !v.IsNil() && hasContextValue(v.Elem().Interface())
	default:
		return true
	}
}

// FormatShareableContextMarkdown returns a deterministic, compact record block.
func FormatShareableContextMarkdown(schema Schema, rec Record) string {
	names := ShareableFieldNames(schema, rec)
	return formatShareableContextMarkdown(names, shareableContextValues(names, rec))
}

func formatShareableContextMarkdown(names []string, fields map[string]any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### %s\n", FormatInlineCodeMarkdown(Text(fields[ColRecordKind])+":"+Text(fields[ColID])))
	for _, name := range names[2:] {
		if value, ok := fields[name]; ok {
			writeContextMarkdownField(&b, name, value)
		}
	}
	return strings.TrimSpace(b.String())
}

func writeContextMarkdownField(b *strings.Builder, name string, value any) {
	text, ok := value.(string)
	if !ok {
		raw, err := json.Marshal(value)
		if err != nil {
			return
		}
		text = string(raw)
	}
	if strings.ContainsAny(text, "\n\r") {
		fmt.Fprintf(b, "- %s\n", FormatInlineCodeMarkdown(name))
		block := FormatCodeMarkdownBlock(text, "")
		for _, line := range strings.Split(block, "\n") {
			fmt.Fprintf(b, "  %s\n", line)
		}
		return
	}
	fmt.Fprintf(b, "- %s: %s\n", FormatInlineCodeMarkdown(name), text)
}

// ShareableContextBundle contains requested projections and their direct
// neighbors, along with their ordered Markdown rendering.
type ShareableContextBundle struct {
	Records  []map[string]any `json:"records"`
	Related  []map[string]any `json:"related"`
	Markdown string           `json:"-"`
}

// ShareableContextBundle reads current records and, optionally, their direct
// neighbors in either direction.
func (s *Store) ShareableContextBundle(refs []core.Ref, includeRelated bool) (ShareableContextBundle, error) {
	return s.ShareableContextBundleWithReader(refs, includeRelated, s.GetCurrent)
}

// ShareableContextBundleWithReader uses the same projection for callers whose
// reader also serves config or live records.
func (s *Store) ShareableContextBundleWithReader(refs []core.Ref, includeRelated bool, load func(core.Ref) (*Record, error)) (ShareableContextBundle, error) {
	bundle := ShareableContextBundle{Records: []map[string]any{}, Related: []map[string]any{}}
	seen := make(map[core.Ref]bool, len(refs))
	loaded := make(map[core.Ref]bool, len(refs))
	neighbors := map[core.Ref]bool{}
	var requestedBlocks, relatedBlocks []string
	schemas := map[string]Schema{}
	project := func(rec Record) (map[string]any, string) {
		schema, ok := schemas[rec.Kind]
		if !ok {
			schema = s.ContextSchema(rec.Kind)
			schemas[rec.Kind] = schema
		}
		rec = s.contextRecord(schema, rec)
		names := ShareableFieldNames(schema, rec)
		fields := shareableContextValues(names, rec)
		return fields, formatShareableContextMarkdown(names, fields)
	}
	for _, ref := range refs {
		if loaded[ref] {
			continue
		}
		loaded[ref] = true
		rec, err := load(ref)
		if err != nil {
			return ShareableContextBundle{}, err
		}
		if seen[rec.Ref()] {
			continue
		}
		seen[rec.Ref()] = true
		fields, block := project(*rec)
		bundle.Records = append(bundle.Records, fields)
		requestedBlocks = append(requestedBlocks, block)
		if includeRelated {
			rels, err := s.Related(rec.Ref(), "", Both)
			if err != nil {
				return ShareableContextBundle{}, err
			}
			for _, rel := range rels {
				neighbors[rel.Other(rec.Ref())] = true
			}
		}
	}
	var relatedRefs []core.Ref
	for ref := range neighbors {
		if !seen[ref] {
			relatedRefs = append(relatedRefs, ref)
		}
	}
	slices.SortFunc(relatedRefs, func(a, b core.Ref) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID))
	})
	for _, ref := range relatedRefs {
		rec, err := load(ref)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return ShareableContextBundle{}, err
		}
		if seen[rec.Ref()] {
			continue
		}
		seen[rec.Ref()] = true
		fields, block := project(*rec)
		bundle.Related = append(bundle.Related, fields)
		relatedBlocks = append(relatedBlocks, block)
	}
	bundle.Markdown = strings.Join(requestedBlocks, "\n\n")
	if len(relatedBlocks) > 0 {
		bundle.Markdown += "\n\n## Related records\n\n" + strings.Join(relatedBlocks, "\n\n")
	}
	return bundle, nil
}
