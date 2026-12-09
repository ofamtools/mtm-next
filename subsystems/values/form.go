package values

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func (r Region) initialFormField(record Record) int {
	name := Args(r.viewParams).String("focusProperty", "")
	if name != "" {
		for i, field := range record.Fields() {
			if field.Name == name {
				return i
			}
		}
	}
	return 0
}

func (r Region) formCapabilities() []Capability {
	if r.viewKey == "object_editor" || r.viewKey == "list_editor" {
		return r.structuredEditorCapabilities()
	}
	rec, ok := r.Selected()
	if !ok || len(rec.Fields()) == 0 {
		return r.formActionCapabilities(rec, ok)
	}
	fields := rec.Fields()
	total := len(fields)
	hasSubmit := r.onSelect != nil
	if hasSubmit {
		total++
	}
	idx := min(r.formField, total-1)
	caps := []Capability{
		{Name: "form.previousField", Hint: "previous field", Owner: r.Ref(), Apply: r.moveField(-1, total)},
		{Name: "form.nextField", Hint: "next field", Owner: r.Ref(), Apply: r.moveField(1, total)},
	}
	if hasSubmit && idx == len(fields) {
		caps = append(caps,
			Capability{
				Name: "form.editField", Hint: "run command", Owner: r.Ref(),
				Apply: func(rs RunState, _ Args) RunState { return r.onSelect(rs, rec) },
			},
			Capability{
				Name: "form.cycleField", Hint: "run command", Owner: r.Ref(),
				Apply: func(rs RunState, _ Args) RunState { return r.onSelect(rs, rec) },
			},
		)
	} else {
		f := fields[idx]
		caps = append(caps,
			Capability{
				Name: "form.editField", Hint: "edit field", Owner: r.Ref(),
				Apply: func(rs RunState, a Args) RunState { return r.editField(rs, rec, f, a) },
			},
			r.cycleFieldCapability(rec, f),
		)
	}
	return append(caps, r.formActionCapabilities(rec, ok)...)
}

func (r Region) cycleFieldCapability(rec Record, field Field) Capability {
	return Capability{
		Name: "form.cycleField", Hint: "toggle or cycle field", Owner: r.Ref(),
		Apply: func(rs RunState, a Args) RunState {
			if next, ok := rec.nextPropertyValue(field, a); ok {
				return r.saveField(rs, rec, field.Name, next, false)
			}
			if a.Bool("fallbackEdit", false) {
				return r.editField(rs, rec, field, a)
			}
			return rs
		},
	}
}

func (r Region) moveField(delta, total int) func(RunState, Args) RunState {
	return func(rs RunState, _ Args) RunState {
		return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(region Region) Region {
			region.formField = (region.formField + total + delta) % total
			return region
		}))
	}
}

func (r Region) editField(rs RunState, rec Record, field Field, args Args) RunState {
	referencePage := args.String("picker", Args(r.viewParams).String("picker", ""))
	choicePage := args.String("choicePicker", Args(r.viewParams).String("choicePicker", ""))
	multiPage := args.String("multiPicker", Args(r.viewParams).String("multiPicker", ""))
	objectPage := args.String("objectEditor", Args(r.viewParams).String("objectEditor", ""))
	listPage := args.String("listEditor", Args(r.viewParams).String("listEditor", ""))
	multi := field.Kind == FieldMulti || (field.Kind == FieldList && (len(field.Choices) > 0 || field.RefKind != ""))
	settings := rs.Screen().Top().Page().Settings()
	structuredEnabled := settings == nil || settings.Bool("form.structuredJsonEditor", true)
	switch {
	case field.IsToggle():
		return r.saveField(rs, rec, field.Name, field.ToggleValue(), false)
	case field.Kind == FieldRef && field.RefKind != "" && referencePage != "":
		return r.pickReference(rs, rec, field, referencePage)
	case multi && multiPage != "":
		return r.pickFieldOptions(rs, rec, field, multiPage, true)
	case !multi && field.IsChoice() && choicePage != "":
		return r.pickFieldOptions(rs, rec, field, choicePage, false)
	case field.Kind == FieldObject && structuredEnabled && objectPage != "":
		return r.editStructuredObject(rs, rec, field, objectPage, args)
	case !multi && field.Kind == FieldList && structuredEnabled && listPage != "":
		return r.editStructuredList(rs, rec, field, listPage, args)
	}
	return r.editFieldText(rs, rec, field)
}

func (r Region) editFieldText(rs RunState, rec Record, field Field) RunState {
	input := NewTextInput(r.ID()+".field", field.DisplayLabel(), field.DisplayText(), "insert",
		func(state RunState, text string) RunState {
			value, err := parseFieldText(field, text)
			if err != nil {
				return state.Fail(err)
			}
			return r.saveField(state, rec, field.Name, value, false)
		},
		func(state RunState) RunState {
			return state.WithScreen(state.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		},
	)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(region Region) Region { return region.WithInput(input) }))
}

func (r Region) pickReference(rs RunState, rec Record, field Field, view string) RunState {
	screen := rs.Screen()
	loader := screen.Top().Page().Loader()
	if loader == nil {
		return rs.Fail(fmt.Errorf("reference picker requires a page loader"))
	}
	page, err := loader.Open(Route{View: view, SetSpec: &QuerySpec{Kind: field.RefKind}})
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

func parseFieldText(field Field, text string) (any, error) {
	switch field.Kind {
	case FieldBool:
		return strconv.ParseBool(text)
	case FieldNumber:
		return strconv.ParseFloat(text, 64)
	case FieldRef:
		if text == "" {
			return nil, nil
		}
		if ref, ok := ParseRef(text); ok {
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
