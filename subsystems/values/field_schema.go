package values

import (
	"encoding/json"
	"slices"
)

// IsZero reports whether the field value is empty.
func (f Field) IsZero() bool {
	if f.Value == nil {
		return true
	}
	switch v := f.Value.(type) {
	case string:
		return v == ""
	case bool:
		return !v
	case []string:
		return len(v) == 0
	case []any:
		return len(v) == 0
	case []Map:
		return len(v) == 0
	}
	return false
}

// IsChoice reports whether the field has finite choice options.
func (f Field) IsChoice() bool { return f.Kind == FieldChoice || len(f.Choices) > 0 }

// PossibleValues returns all declared choices for this field.
func (f Field) PossibleValues() []ChoiceOption { return slices.Clone(f.Choices) }

// Choice returns the declared choice matching the field's current value.
func (f Field) Choice() (ChoiceOption, bool) {
	text := f.DisplayText()
	for _, opt := range f.Choices {
		if text != "" && opt.Value == text {
			return opt, true
		}
	}
	return ChoiceOption{}, false
}

// AsBool extracts a boolean value when present.
func (f Field) AsBool() (bool, bool) {
	b, ok := f.Value.(bool)
	return b, ok
}

// AsRef extracts a Ref value when present.
func (f Field) AsRef() (Ref, bool) {
	switch v := f.Value.(type) {
	case Ref:
		return v, !v.IsZero()
	case string:
		if ref, ok := ParseRef(v); ok {
			return ref, true
		}
		if f.RefKind != "" && v != "" {
			return Ref{Kind: f.RefKind, ID: v}, true
		}
	case Map:
		ref := Ref{Kind: Args(v).String("kind", ""), ID: Args(v).String("id", "")}
		return ref, ref.Kind != "" && ref.ID != ""
	}
	return Ref{}, false
}

// FieldDef returns the schema definition for name.
func (s Schema) FieldDef(name string) (Field, bool) {
	for _, f := range s.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// OptionsField names the sibling property supplying this field's choices.
func (f Field) OptionsField() string { return f.optionsField }

func (f Field) withOptions(options []string) Field {
	if len(options) == 0 {
		return f
	}
	if f.Kind == FieldText {
		f.Kind = FieldChoice
	}
	f.Choices = make([]ChoiceOption, 0, len(options))
	for _, option := range options {
		f.Choices = append(f.Choices, ChoiceOption{Value: option, Label: option})
	}
	return f
}

type fieldJSON Field

type fieldSchemaJSON struct {
	*fieldJSON
	Presentation Map    `json:"presentation,omitempty"`
	OptionsField string `json:"optionsField,omitempty"`
}

// MarshalJSON includes the configured choice source with the field definition.
func (f Field) MarshalJSON() ([]byte, error) {
	return json.Marshal(fieldSchemaJSON{fieldJSON: (*fieldJSON)(&f), OptionsField: f.optionsField, Presentation: f.presentation})
}

// UnmarshalJSON decodes the field definition and its choice source.
func (f *Field) UnmarshalJSON(data []byte) error {
	raw := fieldSchemaJSON{fieldJSON: (*fieldJSON)(f)}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	f.optionsField = raw.OptionsField
	f.presentation = CopyJSONMap(raw.Presentation)
	return nil
}

// RefText preserves the kind unless the field already supplies it.
func (f Field) RefText(ref Ref) string {
	if ref.Kind == f.RefKind {
		return ref.ID
	}
	return ref.String()
}
