package subsystems

import "ofam.dev/mtm-next/subsystems/values"

// stepPickerChooseHint selects the matched badge row, then invokes its existing
// Enter binding through the ordinary action executor.
func (p *Prototype) stepPickerChooseHint(rs values.RunState, args values.Args) values.RunState {
	ref, ok := args.Ref("choice")
	if !ok {
		return rs
	}
	screen := rs.Screen().WithChord(values.Chord{}).UpdateFocusedRegion(func(region values.Region) values.Region {
		return region.FocusChoice(ref)
	})
	evaluation := p.actions.Evaluate(values.KeyEvent{Key: "enter"}, screen)
	rs = rs.WithScreen(evaluation.Screen())
	if command, ok := evaluation.Command(); ok {
		return rs.Invoke(command)
	}
	return rs
}
