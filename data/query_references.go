package data

import (
	"fmt"

	"ofam.dev/ochazuke/core"
)

// CanMatchRefText reports whether the store can match the displayed value of
// a declared ref property without projecting each record.
func (s *Store) CanMatchRefText(kind, field string) bool {
	if !safeJSONField(field) {
		return false
	}
	schema, ok := s.reg.Get(kind)
	if !ok {
		return false
	}
	for _, f := range schema.Fields {
		if f.Name == field {
			return f.Type == core.ParamRef
		}
	}
	return false
}

func legacyRefTextSQL(field string) string {
	return fmt.Sprintf("json_type(fields, '$.%s') = 'text'", field)
}

func refTextIndexSQL(field string) string {
	return fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_records_legacy_ref_%[1]s ON records (kind, json_extract(fields, '$.%[1]s')) WHERE %[2]s",
		field, legacyRefTextSQL(field))
}

// refTextMatchesSQL uses the canonical reference index and the smaller
// legacy string index separately, then lets the outer query order and page
// their combined matches after folding in local overrides.
func refTextMatchesSQL(kind, field string, ref core.Ref, local map[core.Ref]map[string]any) (string, []any) {
	text := RefText(ref)
	var ids []string
	for i, ch := range text {
		if ch == ':' && i > 0 && i < len(text)-1 {
			ids = append(ids, text[i+1:])
		}
	}
	base := fmt.Sprintf(`
		SELECT seq FROM records WHERE kind = ?
			AND json_extract(fields, '$.%[1]s.id') IN (SELECT value FROM json_each(?))
			AND json_type(fields, '$.%[1]s.id') = 'text'
			AND json_type(fields, '$.%[1]s.kind') = 'text'
			AND json_remove(fields -> '$.%[1]s', '$.kind', '$.id') = '{}'
			AND json_extract(fields, '$.%[1]s.kind') || ':' || json_extract(fields, '$.%[1]s.id') = ?
		UNION ALL
		SELECT seq FROM records WHERE kind = ?
			AND %[2]s AND json_extract(fields, '$.%[1]s') = ?
	`, field, legacyRefTextSQL(field))
	args := []any{kind, toJSON(ids), text, kind, text}
	rewritten := []string{}
	matching := []string{}
	for candidate, fields := range local {
		if value, exists := fields[field]; exists && candidate.Kind == kind {
			rewritten = append(rewritten, candidate.ID)
			if matchesRefTextValue(value, ref) {
				matching = append(matching, candidate.ID)
			}
		}
	}
	if len(rewritten) == 0 {
		return "seq IN (" + base + ")", args
	}
	predicate := `seq IN (
		SELECT seq FROM records WHERE seq IN (` + base + `) AND id NOT IN (SELECT value FROM json_each(?))
		UNION ALL
		SELECT seq FROM records WHERE kind = ? AND id IN (SELECT value FROM json_each(?))
	)`
	return predicate, append(args, toJSON(rewritten), kind, toJSON(matching))
}

func matchesRefText(record Record, field string, ref core.Ref) bool {
	value, _ := record.Value(field)
	return matchesRefTextValue(value, ref)
}

func matchesRefTextValue(value any, ref core.Ref) bool {
	if text, ok := value.(string); ok {
		return text == RefText(ref)
	}
	if fields, ok := value.(map[string]any); ok && len(fields) != 2 {
		return false
	}
	got, ok := AsRef(value)
	return ok && RefText(got) == RefText(ref)
}
