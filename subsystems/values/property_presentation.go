package values

import (
	"fmt"
	"slices"
)

// WithPresentation supplies declarative styling without coupling a field to a surface.
func (f Field) WithPresentation(meta Map) Field { f.presentation = CopyJSONMap(meta); return f }
func (f Field) Section() string {
	if section := Args(f.presentation).String("section", ""); section != "" {
		return section
	}
	if f.Kind == FieldTime {
		return "Metadata"
	}
	if f.Kind == FieldRef {
		return "References & Links"
	}
	return "Core Fields"
}
func (f Field) IsToggle() bool { return f.Kind == FieldBool || len(f.Choices) == 2 }
func (f Field) ToggleValue() any {
	if f.Kind == FieldBool {
		v, _ := f.AsBool()
		return !v
	}
	on := Args(f.presentation).String("on", f.Choices[len(f.Choices)-1].Value)
	off := Args(f.presentation).String("off", f.Choices[0].Value)
	if fmt.Sprint(f.Value) == on {
		return off
	}
	return on
}

// Presentation returns text, tone and active state from the same schema on every surface.
func (f Field) Presentation() (string, string, bool) {
	if !f.IsToggle() {
		return f.DisplayText(), f.Tone, false
	}
	active := false
	if f.Kind == FieldBool {
		active, _ = f.AsBool()
	} else {
		active = fmt.Sprint(f.Value) == Args(f.presentation).String("on", f.Choices[len(f.Choices)-1].Value)
	}
	label := f.Label
	if label == "" {
		label = f.Name
	}
	key, prefix, tone := "offLabel", "○ ", "muted"
	if active {
		key, prefix, tone = "onLabel", "● ", "accent"
	}
	if styled := Args(f.presentation).String(key, ""); styled != "" {
		label = styled
	} else {
		label = prefix + label
	}
	return label, tone, active
}

// DetailFields orders every property once. Layout changes never omit a property.
func (r Record) DetailFields() []Field {
	fields := r.Fields()
	rank := func(f Field) int {
		if f.IsToggle() {
			return 0
		}
		switch f.Section() {
		case "References & Links":
			return 2
		case "Metadata":
			return 3
		}
		return 1
	}
	slices.SortStableFunc(fields, func(a, b Field) int { return rank(a) - rank(b) })
	return fields
}

// WithReader binds cross-peer reference resolution without changing the writer.
func (r Record) WithReader(reader GraphReader) Record { r.reader = reader; return r }

// ResolveReference resolves a property's human label before rendering.
func (r Record) ResolveReference(f Field) (Record, error) {
	ref, ok := f.AsRef()
	if !ok {
		return Record{}, fmt.Errorf("%s is not a reference", f.Name)
	}
	if r.reader == nil {
		return Record{}, fmt.Errorf("no reader for %s", ref)
	}
	return r.Resolve(ref)
}

// WithScreenChange carries an atomic runtime mutation through the ordinary save path.
func (s SaveResult) WithScreenChange(apply func(Screen) Screen) SaveResult {
	s.applyScreen = apply
	return s
}
func (s SaveResult) ApplyScreen(screen Screen) Screen {
	if s.applyScreen != nil {
		return s.applyScreen(screen)
	}
	return screen
}

func (s SaveResult) WithReader(reader GraphReader) SaveResult {
	s.record = s.record.WithReader(reader)
	return s
}

// HumanTitle presents a record without falling back to a storage address.
func (r Record) HumanTitle() string {
	if title, ok := r.raw["title"].(string); ok && title != "" {
		return title
	}
	summary := r.Field(r.schema.SummaryField)
	if summary.Name != "" && summary.Section() != "Metadata" && !summary.IsZero() {
		return summary.DisplayText()
	}
	if label, ok := r.raw["label"].(string); ok && label != "" {
		return label
	}
	if description, ok := r.raw["description"].(string); ok && description != "" {
		return description
	}
	if r.schema.Title != "" {
		return r.schema.Title
	}
	return "Untitled record"
}

func (f Field) clone() Field {
	f.presentation = CopyJSONMap(f.presentation)
	f.Choices = slices.Clone(f.Choices)
	f.Value = copyJSONValue(f.Value)
	return f
}

// AsSet keeps this record's peer reader attached to an ordinary one-record collection.
func (r Record) AsSet() RecordSet { return NewRecordSet([]Record{r}, r.reader) }

// Resolve loads another subject through the same universal peer reader.
func (r Record) Resolve(ref Ref) (Record, error) {
	if r.reader == nil {
		return Record{}, fmt.Errorf("no reader for %s", ref)
	}
	return r.reader.Load(ref)
}
