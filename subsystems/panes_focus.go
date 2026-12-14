package subsystems

import "ofam.dev/mtm-next/subsystems/values"

func (p *Prototype) stepPickPanesFocusProject(rs values.RunState, args values.Args) values.RunState {
	_, rail := rs.Screen().Top().Page().FocusedLeaf()
	items, err := rail.Nav().PanesFocusProjects()
	if err != nil {
		return rs.Fail(err)
	}
	params := values.Map{"title": args.String("title", "Pick project to focus"), "items": items}
	return p.openRecordPicker(rs, args.String("picker", "modal.picker"), params, func(state values.RunState, picked values.Record) values.RunState {
		return state.WithScreen(state.Screen().Pop()).Invoke(values.Command{
			Verb: "panes.focusProject", Owner: rail.Ref(), Args: values.Args{"ref": picked.Ref()},
		})
	})
}
