package subsystems

import "ofam.dev/mtm-next/subsystems/values"

func (p *Prototype) registerSegmentSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["segments.cycle"] = p.stepCycleSegments
}

// stepCycleSegments moves the focused page's segmented control dir segments
// along, wrapping, by running the segment's own command.
func (p *Prototype) stepCycleSegments(rs values.RunState, args values.Args) values.RunState {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	control, ok := page.PageSegments()
	if !ok {
		return rs
	}
	return rs.Invoke(control.Cycle(page.Route(), args.Int("dir", 1)))
}
