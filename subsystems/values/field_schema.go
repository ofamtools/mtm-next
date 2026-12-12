package values

import "encoding/json"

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
