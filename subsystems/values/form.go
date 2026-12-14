package values

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func (r Region) formCapabilities() []Capability {
	root, ok := r.Selected()
	if !ok {
		return nil
	}
	rec, _ := r.ActiveDetailRecord()
	fields := rec.Fields()
	caps, focused := r.fieldCapabilities(rec, fields, "field", nil)
	caps = append(caps, r.containerCapabilities(root, rec, fields, focused, len(fields) > 0)...)
	if r.onSelect != nil && !r.InContainer() && r.input == nil {
		caps = append(caps, Capability{
			Name: "form.submit", Hint: "submit form", Owner: r.Ref(),
			Apply: func(state RunState, _ Args) RunState { return r.onSelect(state, root) },
		})
	}
	return caps
}

func (r Region) fieldCapabilities(rec Record, fields []Field, label string, fieldOrder func(Screen) []int) ([]Capability, Field) {
	if len(fields) == 0 {
		return nil, Field{}
	}
	f := fields[min(r.formField, len(fields)-1)]
	caps := []Capability{
		{Name: "form.previousField", Hint: "previous " + label, Owner: r.Ref(), Apply: r.moveField(DirUp, len(fields), fieldOrder)},
		{Name: "form.nextField", Hint: "next " + label, Owner: r.Ref(), Apply: r.moveField(DirDown, len(fields), fieldOrder)},
		{Name: "form.editField", Hint: "edit " + label, Owner: r.Ref(), Apply: func(rs RunState, a Args) RunState { return r.editField(rs, rec, f, a) }},
	}
	caps = append(caps, Capability{Name: "form.editText", Hint: "edit as text", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState { return r.editFieldText(rs, rec, f) }})
	if f.ItemKind == "keystroke" {
		caps = append(caps, Capability{Name: "form.captureChord", Hint: "capture key chord", Owner: r.Ref(), Apply: func(rs RunState, args Args) RunState { return r.captureChord(rs, rec, f, args) }})
	}
	if ref, ok := f.AsRef(); isReferenceField(f) && ok {
		caps = append(caps, Capability{
			Name: "property.followReference", Hint: "open reference", Owner: r.Ref(),
			Apply: func(rs RunState, args Args) RunState {
				return rs.Invoke(Command{Verb: "route.push", Args: Args{"ref": ref, "view": args.String("view", "")}})
			},
		})
	}
	if fieldOrder != nil {
		caps = append(caps,
			Capability{Name: "form.firstField", Hint: "first " + label, Owner: r.Ref(), Apply: r.moveField(DirTop, len(fields), fieldOrder)},
			Capability{Name: "form.lastField", Hint: "last " + label, Owner: r.Ref(), Apply: r.moveField(DirBottom, len(fields), fieldOrder)},
		)
	}
	return caps, f
}

func (r Region) editField(rs RunState, rec Record, field Field, args Args) RunState {
	referencePage := args.String("picker", "")
	choicePage := args.String("choicePicker", "")
	multiPage := args.String("multiPicker", "")
	multi := field.Kind == FieldMulti || (field.Kind == FieldList && (len(field.Choices) > 0 || field.RefKind != ""))
	switch {
	case field.IsToggle():
		return r.saveField(rs, rec, field.Name, field.ToggleValue(), false)
	case field.Kind == FieldRef && field.RefKind != "" && referencePage != "":
		return r.pickReference(rs, rec, field, referencePage)
	case field.Kind == FieldRef && rs.Screen().Top().Page().Loader() != nil:
		label := field.Label
		if label == "" {
			label = HumanizeLabel(field.Name)
		}
		reader := rs.Screen().Top().Page().Reader()
		if reader == nil {
			reader = rec.reader
		}
		return r.PickReference(rs, reader, choicePage, label, field.RefKind, func(state RunState, value any) RunState {
			return r.saveField(state, rec, field.Name, value, false)
		})
	case multi && multiPage != "":
		return r.pickFieldOptions(rs, rec, field, multiPage, true)
	case !multi && len(field.Choices) > 0 && choicePage != "":
		return r.pickFieldOptions(rs, rec, field, choicePage, false)
	}
	return r.editFieldText(rs, rec, field)
}

func (r Region) editFieldText(rs RunState, rec Record, field Field) RunState {
	text := field.DisplayText()
	if field.IsContainer() {
		value := field.Value
		if value == nil {
			if field.ContainerKind() == "list" {
				value = []any{}
			} else {
				value = Map{}
			}
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return rs.Fail(err)
		}
		text = string(encoded)
	}
	input := NewTextInput(r.ID()+".field", field.Name, text, "insert",
		func(state RunState, text string) RunState {
			value, err := field.ParseText(text)
			if err != nil {
				return state.Fail(err)
			}
			return r.saveField(state, rec, field.Name, value, false)
		},
		func(state RunState) RunState {
			return state.WithScreen(state.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		},
	).withInlinePlacement("replace")
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(region Region) Region { return region.WithInput(input) }))
}

func (r Region) pickReference(rs RunState, rec Record, field Field, view string) RunState {
	screen := rs.Screen()
	page, err := screen.Top().Page().Loader().Open(Route{View: view, SetSpec: &QuerySpec{Kind: field.RefKind}})
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(region Region) Region {
		return region.WithSelection(func(state RunState, picked Record) RunState {
			return r.saveField(state, rec, field.Name, picked.Ref(), true)
		})
	})
	return rs.WithScreen(screen.Push(page))
}

func (r Region) saveField(rs RunState, rec Record, field string, value any, closePicker bool) RunState {
	if ref, ok := value.(Ref); ok && rec.Field(field).RefKind != "" {
		value = rec.Field(field).RefText(ref)
	}
	saved, err := rec.Set(field, value)
	if err != nil {
		return rs.Fail(err)
	}
	if closePicker {
		rs = rs.WithScreen(rs.Screen().Pop())
	}
	rs = rec.applyRecordChange(rs, saved, nil)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), Region.CloseInput))
}

// ParseText decodes editor input using the field schema.
func (field Field) ParseText(text string) (any, error) {
	switch field.Kind {
	case FieldBool:
		return strconv.ParseBool(text)
	case FieldNumber:
		return strconv.ParseFloat(text, 64)
	case FieldInt:
		return strconv.Atoi(text)
	case FieldAny:
		if text == "null" {
			return nil, nil
		}
		if text == "true" || text == "false" {
			return strconv.ParseBool(text)
		}
		if integer, err := strconv.Atoi(text); err == nil {
			return integer, nil
		}
		if number, err := strconv.ParseFloat(text, 64); err == nil && strings.ContainsAny(text, ".eE") {
			return number, nil
		}
		if len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"' {
			return strconv.Unquote(text)
		}
		return text, nil
	case FieldRef:
		if text == "" {
			return nil, nil
		}
		field.Value = text
		if ref, ok := field.AsRef(); ok {
			return ref, nil
		}
		return nil, fmt.Errorf("enter a reference as kind:id")
	case FieldList, FieldMulti:
		text = strings.TrimSpace(text)
		if strings.HasPrefix(text, "[") {
			var items []any
			if err := json.Unmarshal([]byte(text), &items); err != nil {
				return nil, err
			}
			if names := stringList(items); len(names) == len(items) {
				return names, nil
			}
			if field.Kind == FieldMulti {
				return nil, fmt.Errorf("enter a list of strings")
			}
			return items, nil
		}
		if text == "" {
			return []string{}, nil
		}
		parts := strings.Split(text, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts, nil
	case FieldObject:
		if text == "" {
			return nil, nil
		}
		var object Map
		err := json.Unmarshal([]byte(text), &object)
		return object, err
	default:
		return text, nil
	}
}
