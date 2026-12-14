package subsystems

import (
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// stepContextSubjects returns actual writable records for the active scope.
// The JSON composition decides which surface displays the result.
func (p *Prototype) stepContextSubjects(rs values.RunState, _ values.Args) values.RunState {
	p.ui.Runtime().Sync(rs.Screen())
	var rows []values.Record
	seen := map[values.Ref]bool{}
	add := func(ref values.Ref) error {
		if ref.IsZero() || seen[ref] {
			return nil
		}
		seen[ref] = true
		rec, err := p.reader.Load(ref)
		if err != nil {
			return err
		}
		rows = append(rows, rec)
		return nil
	}
	if subject, ok := rs.Value("$subject"); ok {
		if rec, isRec := subject.(values.Record); isRec && rec.Kind() == "noun" {
			if err := add(rec.Ref()); err != nil {
				return rs.Fail(err)
			}
		}
	}
	for _, subject := range rs.Screen().ResponderPath(nil) {
		if err := add(subject.Ref()); err != nil {
			return rs.Fail(err)
		}
	}
	return rs.WithValue("", rows)
}

// stepContextRef resolves the nearest matching record or one of its properties.
func (p *Prototype) stepContextRef(rs values.RunState, args values.Args) values.RunState {
	kinds, via := args.Strings("kinds"), args.Strings("via")
	for _, responder := range rs.Screen().ResponderPath(nil) {
		ref := responder.Ref()
		switch current := responder.(type) {
		case values.Page:
			if current.Route().Ref == nil {
				continue
			}
			ref = *current.Route().Ref
		case values.Record:
			if slices.Contains(kinds, ref.Kind) {
				return rs.WithValue("", ref)
			}
			for _, field := range via {
				if viaRef, ok := current.Field(field).AsRef(); ok && slices.Contains(kinds, viaRef.Kind) {
					return rs.WithValue("", viaRef)
				}
			}
		}
		if slices.Contains(kinds, ref.Kind) {
			return rs.WithValue("", ref)
		}
	}
	for _, scope := range []values.Scope{p.records.Scope(), activeProjectScope(p.settings, p.reader)} {
		for _, kind := range kinds {
			if ref, ok := scope.Ref(kind); ok {
				return rs.WithValue("", ref)
			}
		}
	}
	return rs.WithValue("", nil)
}
