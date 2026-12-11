package subsystems

import (
	"context"
	"fmt"

	"ofam.dev/mtm-next/subsystems/extensions"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepOFAMInstall(rs values.RunState, args values.Args) values.RunState {
	ref, ok := args.Ref("tool")
	if !ok {
		region, _ := rs.Screen().Top().Page().FocusedRegion()
		if rec, found := region.Selected(); found {
			ref = rec.Ref()
		}
	}
	if ref.Kind != extensions.ToolKind {
		return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "Select an OFAM tool", Tone: "error"}))
	}
	name := ref.ID
	if rec, err := p.reader.Load(ref); err == nil {
		name = rec.Field("name").DisplayText()
	}
	return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "Installing " + name, Tone: "info"})).WithEffect(values.Effect{Kind: "ofam.install", Ref: ref})
}

// InstallOFAM executes the install effect off the UI thread and returns the
// ordinary completion command. The host supplies its lifetime context.
func (p *Prototype) InstallOFAM(ctx context.Context, ref values.Ref) values.CommandEvent {
	name := ref.ID
	if rec, err := p.reader.Load(ref); err == nil {
		name = rec.Field("name").DisplayText()
	}
	_, err := p.extensions.InstallOFAM(ctx, ref)
	args := values.Args{"name": name}
	if err != nil {
		args["error"] = err.Error()
	}
	return values.CommandEvent{Command: values.Command{Verb: "ofam.installed", Args: args}}
}
func (p *Prototype) stepOFAMInstalled(rs values.RunState, args values.Args) values.RunState {
	msg, tone := "Installed "+args.String("name", "tool"), "success"
	if failure := args.String("error", ""); failure != "" {
		msg, tone = failure, "error"
	}
	return rs.WithScreen(rs.Screen().AtRev(p.reader.Rev()).Notify(values.Toast{Message: msg, Tone: tone}))
}
func (p *Prototype) stepOFAMRefresh(rs values.RunState, _ values.Args) values.RunState {
	msg, tone := "OFAM tools refreshed", "info"
	if err := p.extensions.DiscoverOFAM(); err != nil {
		msg, tone = fmt.Sprintf("OFAM tools: %v", err), "error"
	}
	return rs.WithScreen(rs.Screen().AtRev(p.reader.Rev()).Notify(values.Toast{Message: msg, Tone: tone}))
}
