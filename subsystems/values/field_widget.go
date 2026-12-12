package values

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Default widget template IDs for structured property kinds. Each names an
// ordinary template record (config templates.json), so a user, extension or
// MCP caller restyles a kind by editing or replacing that record.
const (
	FieldWidgetMulti  = "field.multi"
	FieldWidgetChoice = "field.choice"
	FieldWidgetList   = "field.list"
	FieldWidgetObject = "field.object"
)

// WidgetTemplate names the template that presents this property's value.
// A schema field's presentation "widget" names any template record; otherwise
// the kind picks its default. Scalars and toggles answer "" and keep their
// plain text or badge presentation.
func (f Field) WidgetTemplate() string {
	if widget := Args(f.presentation).String("widget", ""); widget != "" {
		return widget
	}
	switch {
	case f.IsToggle():
		return ""
	case f.Kind == FieldMulti, f.Kind == FieldList && (len(f.Choices) > 0 || f.RefKind != ""):
		return FieldWidgetMulti
	case f.ContainerKind() == "list":
		return FieldWidgetList
	case f.ContainerKind() == "object":
		return FieldWidgetObject
	case f.Kind != FieldText && len(f.Choices) > 2:
		return FieldWidgetChoice
	}
	return ""
}

// FieldOption is one option of a choice or multiselect property with its
// current selection state.
type FieldOption struct {
	Value    string
	Label    string
	Tone     string
	Selected bool
}

// Options lists every declared choice, then every selected value that no
// choice declares, so a selection is never dropped from view.
func (f Field) Options() []FieldOption {
	var selected []string
	if f.Kind == FieldMulti || f.ContainerKind() == "list" {
		selected = fieldSelection(f)
	} else if f.Value != nil {
		if text := fmt.Sprint(f.Value); text != "" {
			selected = []string{text}
		}
	}
	out := make([]FieldOption, 0, len(f.Choices)+len(selected))
	declared := make(map[string]bool, len(f.Choices))
	for _, choice := range f.Choices {
		declared[choice.Value] = true
		label := choice.Label
		if label == "" {
			label = choice.Value
		}
		out = append(out, FieldOption{Value: choice.Value, Label: label, Tone: choice.Tone, Selected: slices.Contains(selected, choice.Value)})
	}
	for _, value := range selected {
		if !declared[value] {
			declared[value] = true
			out = append(out, FieldOption{Value: value, Label: value, Selected: true})
		}
	}
	return out
}

// FieldEntry is one item of a list property or one key of an object property.
// Text is a single-line rendering; Kind is the nested container kind ("list",
// "object") or "" for a scalar.
type FieldEntry struct {
	Key  string
	Text string
	Kind string
}

// Entries lists a container property's items in order (lists) or by key
// (objects). Nothing is dropped: a nested container is summarised by its count.
func (f Field) Entries() []FieldEntry {
	switch v := f.Value.(type) {
	case []string:
		out := make([]FieldEntry, len(v))
		for i, item := range v {
			out[i] = FieldEntry{Key: fmt.Sprint(i), Text: item}
		}
		return out
	case []any:
		out := make([]FieldEntry, len(v))
		for i, item := range v {
			out[i] = fieldEntry(fmt.Sprint(i), item)
		}
		return out
	case []Map:
		out := make([]FieldEntry, len(v))
		for i, item := range v {
			out[i] = fieldEntry(fmt.Sprint(i), item)
		}
		return out
	case Map:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := make([]FieldEntry, len(keys))
		for i, key := range keys {
			out[i] = fieldEntry(key, v[key])
		}
		return out
	}
	return nil
}

func fieldEntry(key string, value any) FieldEntry {
	nested := Field{Value: value}
	if kind := nested.ContainerKind(); kind != "" {
		return FieldEntry{Key: key, Text: entrySummary(nested, kind), Kind: kind}
	}
	switch v := value.(type) {
	case nil:
		return FieldEntry{Key: key}
	case string:
		return FieldEntry{Key: key, Text: singleLine(v)}
	case Ref:
		return FieldEntry{Key: key, Text: v.String()}
	}
	if encoded, err := json.Marshal(value); err == nil {
		return FieldEntry{Key: key, Text: string(encoded)}
	}
	return FieldEntry{Key: key, Text: fmt.Sprint(value)}
}

// entrySummary names a nested container by its title-like key when it has one.
func entrySummary(f Field, kind string) string {
	if object, ok := f.Value.(Map); ok {
		for _, name := range []string{"title", "label", "name", "id", "key"} {
			if text, ok := object[name].(string); ok && text != "" {
				return singleLine(text)
			}
		}
	}
	return strings.TrimSuffix(f.ContainerBadge(), " ▸")
}

func singleLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
