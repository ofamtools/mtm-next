package values

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// DisplayText returns a human-readable string for the field value.
func (f Field) DisplayText() string {
	if f.Value == nil {
		return ""
	}
	switch v := f.Value.(type) {
	case string:
		return v
	case Ref:
		return v.String()
	case []string:
		return displayList(v, v, len(v))
	case []any:
		return displayList(v, stringList(v), len(v))
	}
	switch f.Kind {
	case FieldList, FieldMulti, FieldObject:
		if encoded, err := json.Marshal(f.Value); err == nil {
			return string(encoded)
		}
	}
	return fmt.Sprint(f.Value)
}

func displayList(raw any, stringsOnly []string, count int) string {
	if len(stringsOnly) == count && !slices.ContainsFunc(stringsOnly, func(value string) bool {
		return value == "" || strings.TrimSpace(value) != value || strings.HasPrefix(value, "[") || strings.Contains(value, ",")
	}) {
		return strings.Join(stringsOnly, ", ")
	}
	if encoded, err := json.Marshal(raw); err == nil {
		return string(encoded)
	}
	return fmt.Sprint(raw)
}

// Title returns the human display title of the record.
func (r Record) Title() string {
	if title := r.HumanTitle(); title != "" {
		return title
	}
	return r.ref.String()
}

// HumanTitle returns the record's label, if it has one.
func (r Record) HumanTitle() string {
	if title, _ := r.raw["title"].(string); strings.TrimSpace(title) != "" {
		return title
	}
	var parts []string
	for _, key := range r.schema.SummaryFields {
		if text := strings.TrimSpace(r.Field(key).DisplayText()); text != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, " · ")
	}
	for _, key := range []string{r.schema.SummaryField, "name", "slug"} {
		if key == "" {
			continue
		}
		if s, ok := r.raw[key].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
