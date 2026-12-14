package subsystems

import (
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepTerminalSpawn(rs values.RunState, a values.Args) values.RunState {
	payload := values.Map{
		"harness":   a.String("harness", ""),
		"prompt":    a.String("prompt", ""),
		"title":     a.String("title", ""),
		"command":   a.Strings("command"),
		"tabTarget": a.String("tabTarget", ""),
	}
	if kind := a.String("inheritFromTabHost", ""); kind != "" {
		return p.spawnInRecordTabHost(rs, a, kind, payload)
	}
	project, task, cwd := p.terminalProjectArgs(a)
	payload["project"], payload["task"], payload["cwd"] = project.String(), task.String(), cwd
	return rs.WithEffect(values.Effect{Kind: "pty.spawn", Payload: payload})
}

// spawnInRecordTabHost captures the containing record and host before asynchronous
// launch so that selection changes cannot redirect the new terminal.
func (p *Prototype) spawnInRecordTabHost(rs values.RunState, a values.Args, kind string, payload values.Map) values.RunState {
	screen := rs.Screen()
	ref, target := screen.FocusedRecordTabHost(kind)
	if ref.IsZero() {
		return rs.Fail(fmt.Errorf("terminal.spawn: focus a workspace for a %s record", kind))
	}
	record, err := p.reader.Load(ref)
	if err != nil {
		return rs.Fail(err)
	}
	_, focus := screen.Top().Page().FocusedLeaf()
	project := terminalScopeRef(record, "project")
	task := terminalScopeRef(record, "task")
	payload["cwd"], payload["project"], payload["task"] = record.Field("cwd").DisplayText(), project.String(), task.String()
	payload["tabTarget"], payload["originFocus"] = target, focus.ID()
	if role := a.String("role", ""); role != "" {
		payload["role"], payload["parentPane"] = role, ref.String()
	}
	return rs.WithEffect(values.Effect{Kind: "pty.spawn", Payload: payload})
}

func terminalScopeRef(record values.Record, kind string) values.Ref {
	if ref, ok := record.Field(kind).AsRef(); ok {
		return ref
	}
	related, _ := record.Singular(kind)
	return related.Ref()
}
