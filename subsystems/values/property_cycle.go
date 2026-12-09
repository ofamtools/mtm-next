package values

import (
	"fmt"
	"slices"
)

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
	options := args.Strings("values")
	if optionsProperty := args.String("optionsProperty", ""); len(options) == 0 && optionsProperty != "" {
		options = Args(r.Raw()).Strings(optionsProperty)
	} else if len(options) == 0 {
		for _, choice := range r.Field(field).PossibleValues() {
			options = append(options, choice.Value)
		}
		if len(options) == 0 {
			options = Args(r.Raw()).Strings("options")
		}
	}
	if len(options) == 0 {
		return rs.Fail(fmt.Errorf("record.cycle: %s has no options", r.ref))
	}
	current := slices.Index(options, r.Field(field).DisplayText())
	return r.writeProperty(rs, Args{"field": field, "value": options[(current+1)%len(options)]})
}
