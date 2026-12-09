package subsystems

import "ofam.dev/mtm-next/subsystems/values"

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
