package values

import (
	"fmt"
	"slices"
)

// nextPropertyValue computes the next value for field according to explicit or
// schema-declared options and a signed delta.
func (r Record) nextPropertyValue(field Field, args Args) (any, bool) {
	options := args.Strings("values")
	if len(options) == 0 {
		if source := args.String("optionsProperty", ""); source != "" {
			options = stringList(r.raw[source])
		} else {
			if field.Kind == FieldMulti || field.Kind == FieldList {
				return nil, false
			}
			if field.Kind == FieldBool {
				return field.ToggleValue(), true
			}
			for _, choice := range field.PossibleValues() {
				options = append(options, choice.Value)
			}
			if len(options) == 0 && field.Name == "value" {
				options = stringList(r.raw["options"])
			}
		}
	}
	if len(options) == 0 {
		return nil, false
	}
	delta := args.Int("delta", 1)
	curText := ""
	if field.Value != nil {
		curText = fmt.Sprint(field.Value)
	}
	current := slices.Index(options, curText)
	if current < 0 {
		if delta < 0 {
			return options[len(options)-1], true
		}
		return options[0], true
	}
	size := len(options)
	return options[(current+delta%size+size)%size], true
}

// cycleProperty advances a property through options declared on its record.
func (r Record) cycleProperty(rs RunState, args Args) RunState {
	target, valid := args.Ref("record")
	if args["record"] != nil && !valid {
		return rs.Fail(fmt.Errorf("record.cycle: expected a target record ref"))
	}
	if valid && target != r.ref {
		if r.reader == nil {
			return rs.Fail(fmt.Errorf("record.cycle: cannot resolve %s without a reader", target))
		}
		var err error
		r, err = r.reader.Load(target)
		if err != nil {
			return rs.Fail(err)
		}
	}
	field := args.String("field", "")
	if field == "" {
		return rs.Fail(fmt.Errorf("record.cycle: expected a property name"))
	}
	next, ok := r.nextPropertyValue(r.Field(field), args)
	if !ok {
		return rs.Fail(fmt.Errorf("record.cycle: %s has no options", r.ref))
	}
	return r.writeProperty(rs, Args{"field": field, "value": next})
}
