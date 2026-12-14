package values

import "fmt"

func (r Record) setProperty(rs RunState, args Args) RunState {
	target, err := r.propertyTarget(args)
	if err != nil {
		return rs.Fail(err)
	}
	return target.writeProperty(rs, args)
}

func (r Record) propertyTarget(args Args) (Record, error) {
	target, valid := args.Ref("record")
	if args["record"] != nil && !valid {
		return Record{}, fmt.Errorf("expected a target record ref")
	}
	if !valid || target == r.ref {
		return r, nil
	}
	if r.reader == nil {
		return Record{}, fmt.Errorf("cannot resolve %s without a reader", target)
	}
	return r.reader.Load(target)
}

func (r Record) writeProperty(rs RunState, args Args) RunState {
	saved, err := r.Set(args.String("prop", args.String("field", "")), args["value"])
	return r.applyRecordChange(rs, saved, err)
}

func (r Record) hasTitleProperty() bool {
	_, ok := r.schema.FieldDef("title")
	return ok
}

func (r Record) renameTitle(rs RunState, args Args) RunState {
	target, err := r.propertyTarget(args)
	if err != nil {
		return rs.Fail(err)
	}
	if title, ok := args["title"]; ok {
		saved, err := target.Set("title", title)
		return target.applyRecordChange(rs, saved, err)
	}
	if value, ok := args["value"]; ok {
		saved, err := target.Set("title", value)
		return target.applyRecordChange(rs, saved, err)
	}
	return rs.Invoke(Command{
		Verb: "input.open",
		Args: Args{
			"record":      target.ref,
			"label":       "Rename",
			"initial":     target.Field("title").DisplayText(),
			"submitVerb":  "record.rename",
			"submitField": "title",
			"skipBlank":   true,
		},
	})
}

func (r Record) toggleProperty(rs RunState, args Args) RunState {
	target, err := r.propertyTarget(args)
	if err != nil {
		return rs.Fail(err)
	}
	field := args.String("prop", args.String("field", ""))
	next := args["on"]
	if target.Field(field).DisplayText() == fmt.Sprint(next) {
		next = args["off"]
	}
	return target.writeProperty(rs, Args{"field": field, "value": next})
}

func (r Record) applyRecordChange(rs RunState, saved SaveResult, err error) RunState {
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("record", saved.Record()).WithScreen(saved.ApplyScreen(rs.Screen()).refreshRecord(r.ref, saved))
}
