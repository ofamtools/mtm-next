package subsystems

import "ofam.dev/mtm-next/subsystems/values"

func (p *Prototype) registerAboutSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["app.about"] = p.stepAppAbout
}

func (p *Prototype) stepAppAbout(rs values.RunState, _ values.Args) values.RunState {
	info := values.CurrentAbout()
	return rs.Invoke(values.Command{
		Verb: "route.open",
		Args: values.Args{
			"view":     "about",
			"markdown": info.Markdown(),
		},
	})
}
