package ui

import (
	"fmt"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// paramTypes maps a Field kind to the form parameter type that edits it.
var paramTypes = map[values.FieldKind]core.ParamType{
	values.FieldText:   core.ParamString,
	values.FieldChoice: core.ParamString,
	values.FieldBool:   core.ParamBool,
	values.FieldRef:    core.ParamRef,
	values.FieldNumber: core.ParamFloat,
	values.FieldTime:   core.ParamString,
	values.FieldList:   core.ParamList,
	values.FieldMulti:  core.ParamList,
	values.FieldObject: core.ParamObject,
}

func paramSpec(f values.Field) core.ParamSpec {
	t, ok := paramTypes[f.Kind]
	if !ok {
		t = core.ParamString
	}
	spec := core.ParamSpec{Name: f.Name, Type: t}
	for _, ch := range f.Choices {
		spec.Enum = append(spec.Enum, ch.Value)
	}
	if f.RefKind != "" {
		spec.RefKinds = []string{f.RefKind}
	}
	return spec
}

func formatEditObjectCue(raw any) string {
	n := len(values.NormalizeObjectValue(raw))
	switch n {
	case 0:
		return "(empty object) ▸  (Enter to edit)"
	case 1:
		return "{1 key} ▸  (Enter to edit)"
	default:
		return fmt.Sprintf("{%d keys} ▸  (Enter to edit)", n)
	}
}

func formatEditListCue(raw any) string {
	n := len(values.NormalizeListValue(raw))
	switch n {
	case 0:
		return "(empty list) ▸  (Enter to edit)"
	case 1:
		return "[1 item] ▸  (Enter to edit)"
	default:
		return fmt.Sprintf("[%d items] ▸  (Enter to edit)", n)
	}
}

func buildEdit(in values.ViewInput) (ochazukeui.ViewNode, error) {
	rec, err := inputRecord(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	fields := rec.Fields()
	specs := make([]core.ParamSpec, 0, len(fields))
	vals := make(map[string]any, len(fields))
	labels := make(map[string]string, len(fields))
	maxLabelW := 0
	for _, f := range fields {
		lbl := humanizeLabel(fieldLabel(f))
		labels[f.Name] = lbl
		maxLabelW = max(maxLabelW, len([]rune(lbl)))
	}
	params := values.Args(in.Params)
	compact := params.Bool("compactCollections", true)
	structured := params.Bool("structuredJsonEditor", true)
	width := params.Int("width", 0)
	for _, f := range fields {
		spec := paramSpec(f)
		value := f.Value
		multi := f.Kind == values.FieldMulti || (f.Kind == values.FieldList && (len(f.Choices) > 0 || f.RefKind != ""))
		switch f.Kind {
		case values.FieldObject:
			if structured {
				spec.Type, spec.Enum = core.ParamString, nil
				value = formatEditObjectCue(f.Value)
			} else if compact {
				spec.Type, spec.Enum = core.ParamString, nil
				value = f.DisplayText()
			}
		case values.FieldList:
			if !multi && structured {
				spec.Type, spec.Enum = core.ParamString, nil
				value = formatEditListCue(f.Value)
			} else if compact {
				spec.Type, spec.Enum = core.ParamString, nil
				value = f.DisplayText()
			}
		case values.FieldMulti:
			if compact {
				spec.Type, spec.Enum = core.ParamString, nil
				value = f.DisplayText()
			}
		case values.FieldChoice:
			formatted := make([]string, len(spec.Enum))
			for i, opt := range spec.Enum {
				formatted[i] = formatEditChoice(opt)
			}
			if shouldUseCompactEditPicker(formatted, width, maxLabelW) {
				count := len(formatted)
				spec.Type, spec.Enum = core.ParamString, nil
				display := formatEditChoice(f.DisplayText())
				if display == "" {
					display = "—"
				}
				cue := " ▾"
				if !f.HasDropdown() {
					cue = ""
				}
				value = fmt.Sprintf("%s%s  (Enter to pick from %d)", display, cue, count)
			} else {
				spec.Enum = formatted
				if s, ok := value.(string); ok {
					value = formatEditChoice(s)
				}
			}
		case values.FieldTime:
			if t, ok := value.(time.Time); ok {
				value = t.Format("2006-01-02 15:04")
			} else {
				value = formatShowValue(f, f.DisplayText())
			}
		case values.FieldText:
			// Choices on text fields are suggestions for the picker.
			spec.Enum = nil
			if s, ok := value.(string); ok {
				value = formatShowValue(f, s)
			}
		}
		if spec.Type != core.ParamBool && len(spec.Enum) == 0 && isEmptyEditValue(value) {
			spec.Description = "—"
		}
		specs = append(specs, spec)
		vals[f.Name] = value
	}
	id := nodeID(in, "edit")
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindForm, Ref: coreRef(rec.Ref()), Title: "Edit " + rec.Title(),
		Focusable: true, Facts: recordFacts(rec, nil),
		Props: map[string]any{"fields": specs, "values": vals, "labels": labels, "active": params.Int("active", 0), "editing": false, "submitLabel": editSubmitLabel(width)},
	}, nil
}
