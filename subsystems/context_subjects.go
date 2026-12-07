package subsystems

import "ofam.dev/mtm-next/subsystems/values"

// stepContextSubjects returns actual writable records for the active scope.
// The JSON composition decides which surface displays the result.
func (p *Prototype) stepContextSubjects(rs values.RunState, _ values.Args) values.RunState {
	p.ui.Runtime().Sync(rs.Screen())
	var rows []values.Record
	seen := map[values.Ref]bool{}
	for _, subject := range rs.Screen().ResponderPath(nil) {
		ref := subject.Ref()
		if seen[ref] {
			continue
		}
		seen[ref] = true
		rec, err := p.reader.Load(ref)
		if err != nil {
			return rs.Fail(err)
		}
		rows = append(rows, rec)
	}
	return rs.WithValue("", rows)
}
