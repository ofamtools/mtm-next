package values

import "strings"

// Field projects the parameter through the same schema as record properties.
func (p ParamSpec) Field() Field {
	f := Field{Name: p.Name, Label: HumanizeLabel(p.Name), Description: p.Description, RefKind: p.RefKind}
	switch strings.ToLower(strings.TrimSpace(p.Type)) {
	case "bool", "boolean":
		f.Kind = FieldBool
	case "int", "integer":
		f.Kind = FieldInt
	case "number", "float":
		f.Kind = FieldNumber
	case "ref":
		f.Kind = FieldRef
	case "list", "array":
		f.Kind, f.ItemKind = FieldList, FieldAny
	case "object", "map":
		f.Kind, f.ItemKind = FieldObject, FieldAny
	case "choice", "enum":
		f.Kind = FieldChoice
	case "any":
		f.Kind = FieldAny
	default:
		f.Kind = FieldText
	}
	if f.Kind == FieldChoice || len(p.Enum) > 0 {
		f.Kind = FieldChoice
		f = f.WithPresentation(Map{"display": "picker"})
		for _, option := range p.Enum {
			f.Choices = append(f.Choices, ChoiceOption{Value: option, Label: option})
		}
	}
	return f
}
