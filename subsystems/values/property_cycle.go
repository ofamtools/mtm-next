package values

import (
	"fmt"
	"slices"
)

// cycleProperty advances a property through options declared on its record.
func (r Record) cycleProperty(rs RunState, args Args) RunState {
	target, err := r.propertyTarget(args)
	if err != nil {
		return rs.Fail(err)
	}
	field := args.String("field", "")
	if field == "" {
		return rs.Fail(fmt.Errorf("record.cycle: expected a property name"))
	}
	property := target.Field(field)
	options := args.Strings("values")
	if optionsProperty := args.String("optionsProperty", ""); len(options) == 0 && optionsProperty != "" {
		options = Args(target.Raw()).Strings(optionsProperty)
	} else if len(options) == 0 {
		for _, choice := range property.PossibleValues() {
			options = append(options, choice.Value)
		}
		if len(options) == 0 {
			options = Args(target.Raw()).Strings("options")
		}
	}
	if len(options) == 0 {
		return rs.Fail(fmt.Errorf("record.cycle: %s has no options", target.ref))
	}
	current := slices.Index(options, property.DisplayText())
	return target.writeProperty(rs, Args{"field": field, "value": options[(current+1)%len(options)]})
}
