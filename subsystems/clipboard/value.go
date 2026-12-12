package clipboard

import (
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// RefsKind is the valueKind of a value that carries record references.
const RefsKind = "refs"

// ValueSpec describes one yanked value.
type ValueSpec struct {
	Text   string
	Kind   string // text, code, path, url, refs, field
	Field  string // the format or property the text came from
	Origin string // the page it was yanked on
	Refs   []values.Ref
	Cut    bool // a paste moves the records instead of copying them
}

// Value is one immutable yanked value: its text and the records it stands for.
type Value struct{ spec ValueSpec }

// NewValue returns the value spec describes.
func NewValue(spec ValueSpec) Value {
	spec.Refs = slices.Clone(spec.Refs)
	if spec.Kind == "" {
		spec.Kind = "text"
		if len(spec.Refs) > 0 {
			spec.Kind = RefsKind
		}
	}
	return Value{spec}
}

func (v Value) Text() string       { return v.spec.Text }
func (v Value) Kind() string       { return v.spec.Kind }
func (v Value) Field() string      { return v.spec.Field }
func (v Value) Refs() []values.Ref { return slices.Clone(v.spec.Refs) }
func (v Value) Origin() string     { return v.spec.Origin }
func (v Value) Cut() bool          { return v.spec.Cut && len(v.spec.Refs) > 0 }

// Empty reports whether the value holds nothing to paste.
func (v Value) Empty() bool { return v.spec.Text == "" && len(v.spec.Refs) == 0 }

// Copied returns the value as a copy: pasting it again leaves its records
// where they are.
func (v Value) Copied() Value { v.spec.Cut = false; return v }

// Plain returns the value as text alone, without its records.
func (v Value) Plain() Value {
	return NewValue(ValueSpec{Text: v.spec.Text, Field: v.spec.Field, Origin: v.spec.Origin})
}

// Lines returns the non-empty lines of the text, trimmed.
func (v Value) Lines() []string {
	var lines []string
	for line := range strings.Lines(v.spec.Text) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// NamesRefs reports whether the text is exactly the value's references.
func (v Value) NamesRefs() bool {
	return len(v.spec.Refs) > 0 && slices.Equal(v.Lines(), refTexts(v.spec.Refs))
}

func refTexts(refs []values.Ref) []string {
	out := make([]string, len(refs))
	for i, ref := range refs {
		out[i] = ref.String()
	}
	return out
}

// Preview returns the text on one line, cut to limit runes.
func Preview(text string, limit int) string {
	line := strings.ReplaceAll(strings.TrimSpace(text), "\n", " ⏎ ")
	if runes := []rune(line); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return line
}
