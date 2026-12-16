package subsystems

import (
	"cmp"
	"fmt"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepTaskPickAgentProfile(rs values.RunState, args values.Args) values.RunState {
	task, err := taskActionRef(rs, args, "task", data.KindTask)
	if err != nil {
		return rs.Fail(err)
	}
	return p.pickTaskThreadProfile(rs, true, func(state values.RunState, profile values.Ref) values.RunState {
		picked := cloneTaskThreadArgs(args)
		picked["task"], picked["agentProfile"] = task, nil
		if !profile.IsZero() {
			picked["agentProfile"] = profile
		}
		return state.Invoke(values.Command{Verb: "task.setAgentProfile", Args: picked})
	})
}

func (p *Prototype) pickTaskThreadProfile(rs values.RunState, inherit bool, choose func(values.RunState, values.Ref) values.RunState) values.RunState {
	profiles, err := p.reader.Query(values.QuerySpec{Kind: data.KindAgentProfile, SortBy: "name"})
	if err != nil {
		return rs.Fail(err)
	}
	rows := make([]values.Map, 0, profiles.Len()+1)
	if inherit {
		rows = append(rows, values.Map{"title": "(inherit from parent/project)"})
	}
	for _, profile := range profiles.Items() {
		if disabled, _ := profile.Field("disabled").AsBool(); !inherit && disabled {
			continue
		}
		rows = append(rows, values.Map{
			"title":   cmp.Or(profile.Field("name").DisplayText(), profile.Title(), profile.Ref().ID),
			"profile": profile.Ref(),
		})
	}
	if len(rows) == 0 {
		return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "No enabled agent profiles", Tone: "info"}))
	}
	return p.openRecordPicker(rs, "modal.picker", values.Map{"title": "Agent profile", "items": rows},
		func(state values.RunState, row values.Record) values.RunState {
			profile, _ := row.Field("profile").AsRef()
			return choose(state.WithScreen(state.Screen().Pop()), profile)
		})
}

func (p *Prototype) stepTaskPeekPane(rs values.RunState, args values.Args) values.RunState {
	task, err := taskActionRef(rs, args, "task", data.KindTask)
	if err != nil {
		return rs.Fail(err)
	}
	panes, err := p.taskLivePanes(task)
	if err != nil {
		return rs.Fail(err)
	}
	if len(panes) == 0 {
		return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "No live pane for this task", Tone: "info"}))
	}
	return rs.Invoke(values.Command{Verb: "route.push", Args: values.Args{
		"view": args.String("view", "terminal"), "ref": panes[0].Ref(),
	}})
}

// stepTaskAnswerThreadDecision opens a decision the task's agents are waiting
// on, picking one when several are open.
func (p *Prototype) stepTaskAnswerThreadDecision(rs values.RunState, args values.Args) values.RunState {
	task, err := taskActionRef(rs, args, "task", data.KindTask)
	if err != nil {
		return rs.Fail(err)
	}
	record, err := p.reader.Load(task)
	if err != nil {
		return rs.Fail(err)
	}
	viaWhere, _ := argumentMap(args["viaWhere"])
	if raw, ok := args["viaWhere"].(map[string]any); ok {
		viaWhere = values.Map(raw)
	}
	source := values.SourceConfig{From: values.SourceRelated, Kind: data.KindDecision, Via: args.Strings("via"), ViaWhere: viaWhere}
	nav, err := source.RelatedNav("Decisions", record, record.Route(""), p.reader)
	if err != nil {
		return rs.Fail(err)
	}
	rows := nav.Items().Where("status", records.PageBadgeOpen).Where("archiveStatus", "active").Items()
	if len(rows) == 0 {
		return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "No pending decisions for this task", Tone: "info"}))
	}
	open := func(state values.RunState, decision values.Record) values.RunState {
		return state.Invoke(values.Command{Verb: "route.push", Args: values.Args{
			"view": args.String("view", "decision"), "ref": decision.Ref(),
		}})
	}
	if selected, ok := values.Args(rs.Values()).Ref("$subject"); ok {
		for _, decision := range rows {
			if decision.Ref() == selected {
				return open(rs, decision)
			}
		}
	}
	if len(rows) == 1 {
		return open(rs, rows[0])
	}
	return p.openRecordPicker(rs, "modal.picker", values.Map{"title": fmt.Sprintf("Answer a decision (%d)", len(rows)), "items": values.NewRecordSet(rows, p.reader)},
		func(state values.RunState, decision values.Record) values.RunState {
			return open(state.WithScreen(state.Screen().Pop()), decision)
		})
}
