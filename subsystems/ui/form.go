package ui

import (
	"strings"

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
	values.FieldInt:    core.ParamInt,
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
	spec := core.ParamSpec{Name: f.Name, Type: t, Description: f.Description}
	for _, ch := range f.Choices {
		spec.Enum = append(spec.Enum, ch.Value)
	}
	if f.RefKind != "" {
		spec.RefKinds = []string{f.RefKind}
	}
	return spec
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
	fieldStyles := make(map[string]map[string]any)
	args := values.Args(in.Params)
	compact := args.Bool("compactCollections", true)
	boolStyle := args.String("boolStyle", "badge")
	if boolStyle == "" {
		boolStyle = "badge"
	}
	enumStyle := args.String("enumStyle", "value")
	if enumStyle == "" {
		enumStyle = "value"
	}
	active := args.Int("active", 0)
	editingInline := in.Input != nil && in.Input.InlinePlacement() == "replace"
	for i, f := range fields {
		spec := paramSpec(f)
		value := f.Value
		if compact && (f.IsContainer() || f.Kind == values.FieldMulti) {
			spec.Type, spec.Enum = core.ParamString, nil
			value = f.DisplayText()
			if args.String("collectionStyle", "") == "badge" && f.IsContainer() {
				value = f.ContainerBadge()
			}
		}
		if f.Kind == values.FieldText {
			// Choices on text fields are suggestions for the picker.
			spec.Enum = nil
		}
		if editingInline && i == active {
			spec.Type, spec.Enum = core.ParamString, nil
			value = in.Input.Value()
		}
		if meta := f.FormStyleMeta(); len(meta) > 0 || f.IsToggle() {
			if boolStyle == "badge" && f.IsToggle() {
				meta["display"] = "badge"
			} else if boolStyle == "checkbox" && meta["display"] == "badge" {
				delete(meta, "display")
			}
			if len(meta) > 0 {
				fieldStyles[f.Name] = meta
			}
		}
		specs = append(specs, spec)
		vals[f.Name] = value
		labels[f.Name] = fieldLabel(f)
	}
	id := nodeID(in, "edit")
	props := map[string]any{
		"fields":      specs,
		"values":      vals,
		"labels":      labels,
		"active":      active,
		"submitLabel": args.String("submitLabel", "auto-saves on edit"),
		"boolStyle":   boolStyle,
		"enumStyle":   enumStyle,
	}
	containerFacts, _ := in.Params["containerFacts"].(values.Map)
	facts := recordFacts(rec, containerFacts)
	if editingInline {
		props["editing"] = true
		props["cursor"] = in.Input.Cursor()
		facts["inlineInput"] = true
		facts["mode"] = in.Input.Mode()
	}
	if len(fieldStyles) > 0 {
		props["fieldStyles"] = fieldStyles
	}
	title := "Edit " + rec.HumanTitle()
	if trail := args.Strings("containerTrail"); len(trail) > 0 {
		title = strings.Join(trail, " › ")
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindForm, Ref: coreRef(rec.Ref()), Title: title,
		Focusable: true, Facts: facts,
		Props: props,
	}, nil
}
