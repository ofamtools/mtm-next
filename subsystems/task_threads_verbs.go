package subsystems

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerTaskThreadSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["task.sendToAgent"] = p.stepTaskSendToAgent
	steps["task.replyFollowUp"] = p.stepTaskReplyFollowUp
	steps["task.setBaseDir"] = p.stepTaskSetBaseDir
	steps["task.setAgentProfile"] = p.stepTaskSetAgentProfile
}

func (p *Prototype) stepTaskSendToAgent(rs values.RunState, args values.Args) values.RunState {
	task, err := taskActionRef(rs, args, "task", data.KindTask)
	if err != nil {
		return rs.Fail(err)
	}
	profile, err := optionalThreadRef(args, "agentProfile", data.KindAgentProfile)
	if err != nil {
		return rs.Fail(err)
	}
	defaults, err := p.store.ResolveTaskDefaultsWithProfile(task.ID, (data.Record{Kind: profile.Kind, ID: profile.ID}).Ref())
	if err != nil {
		return rs.Fail(err)
	}
	defaults.DefaultDir = cmp.Or(strings.TrimSpace(args.String("cwd", "")), defaults.DefaultDir)
	defaults.Harness = cmp.Or(strings.TrimSpace(args.String("harness", "")), defaults.Harness)
	defaults.Model = cmp.Or(strings.TrimSpace(args.String("model", "")), defaults.Model)

	var pane values.Ref
	if !args.Bool("newPane", false) {
		pane, err = optionalThreadRef(args, "pane", data.KindPane)
		if err != nil {
			return rs.Fail(err)
		}
		if pane.IsZero() && taskThreadInteractive(rs) {
			return p.pickThreadDispatchPane(rs, args, task, defaults)
		}
		if !pane.IsZero() && !p.threadPaneLive(pane.ID) {
			return rs.Fail(fmt.Errorf("pane %s is no longer live", pane))
		}
	}
	return p.deliverTaskThread(rs, args, task, pane, defaults, args.String("prompt", ""), false)
}

func (p *Prototype) pickThreadDispatchPane(rs values.RunState, args values.Args, task values.Ref, defaults data.TaskDefaults) values.RunState {
	rec, err := p.reader.Load(task)
	if err != nil {
		return rs.Fail(err)
	}
	current, _ := rec.Field("agentDispatchedPane").AsRef()
	panes, err := p.reader.Query(values.QuerySpec{Kind: data.KindPane})
	if err != nil {
		return rs.Fail(err)
	}
	rows := []values.Map{{"title": "+ New agent pane (" + p.taskLaunchLabel(defaults) + ")", "newPane": true}}
	for _, pane := range panes.Items() {
		ref := pane.Ref()
		if !p.threadPaneLive(ref.ID) {
			continue
		}
		title := cmp.Or(pane.Title(), ref.ID)
		if ref == current {
			title += " · current pane"
		}
		rows = append(rows, values.Map{"title": title, "pane": ref})
	}
	pickerArgs := make(values.Args, len(args)+1)
	maps.Copy(pickerArgs, args)
	pickerArgs["task"] = task
	return p.openRecordPicker(rs, "modal.picker", values.Map{"title": "Send task to agent", "items": rows},
		func(state values.RunState, row values.Record) values.RunState {
			picked := maps.Clone(pickerArgs)
			picked["newPane"] = row.Field("newPane").Value
			picked["pane"], _ = row.Field("pane").AsRef()
			return state.WithScreen(state.Screen().Pop()).Invoke(values.Command{Verb: "task.sendToAgent", Args: picked})
		})
}

func (p *Prototype) stepTaskReplyFollowUp(rs values.RunState, args values.Args) values.RunState {
	ref, err := taskActionRef(rs, args, "ref", "")
	if err != nil {
		return rs.Fail(err)
	}
	mode := cmp.Or(args.String("target", ""), "auto")
	switch mode {
	case "auto", "existing", "new":
	default:
		return rs.Fail(fmt.Errorf("unknown follow-up target %q", mode))
	}
	message, provided := args["message"].(string)
	if !provided && taskThreadInteractive(rs) {
		return taskThreadInput(rs, args, "ref", ref, "Follow-up message", "", "task.replyFollowUp", "message", true)
	}
	target, err := p.store.ResolveThreadFollowUpTarget((data.Record{Kind: ref.Kind, ID: ref.ID}).Ref(), p.threadPaneLive)
	if err != nil {
		return rs.Fail(err)
	}
	profile, err := optionalThreadRef(args, "agentProfile", data.KindAgentProfile)
	if err != nil {
		return rs.Fail(err)
	}
	if !profile.IsZero() {
		target.Defaults, err = p.store.ResolveTaskDefaultsWithProfile(target.Task.ID, (data.Record{Kind: profile.Kind, ID: profile.ID}).Ref())
		if err != nil {
			return rs.Fail(err)
		}
	}
	if target.Live && mode == "auto" && taskThreadInteractive(rs) {
		return p.pickThreadFollowUpPane(rs, args, ref, target)
	}
	pane := values.Ref{}
	if target.Live && mode != "new" {
		pane = values.Ref(target.Pane)
	}
	return p.deliverTaskThread(rs, args, values.Ref(target.Task), pane, target.Defaults, message, true)
}

func (p *Prototype) pickThreadFollowUpPane(rs values.RunState, args values.Args, ref values.Ref, target data.FollowUpTarget) values.RunState {
	pane, _ := p.reader.Load(values.Ref(target.Pane))
	title := cmp.Or(pane.Title(), target.Pane.ID)
	rows := []values.Map{
		{"title": "Reply in existing pane (" + title + ")", "target": "existing"},
		{"title": "Send to new pane (" + p.taskLaunchLabel(target.Defaults) + ")", "target": "new"},
	}
	pickerArgs := make(values.Args, len(args)+1)
	maps.Copy(pickerArgs, args)
	pickerArgs["ref"] = ref
	return p.openRecordPicker(rs, "modal.picker", values.Map{"title": "Send follow-up", "items": rows},
		func(state values.RunState, row values.Record) values.RunState {
			picked := maps.Clone(pickerArgs)
			picked["target"] = row.Field("target").DisplayText()
			return state.WithScreen(state.Screen().Pop()).Invoke(values.Command{Verb: "task.replyFollowUp", Args: picked})
		})
}

func (p *Prototype) deliverTaskThread(rs values.RunState, args values.Args, task, pane values.Ref, defaults data.TaskDefaults, message string, followUp bool) values.RunState {
	if p.paneCtrl == nil {
		return rs.Fail(errors.New("live daemon runtime not available"))
	}
	thread, err := p.store.ThreadForDispatch(task.ID)
	if err != nil {
		return rs.Fail(err)
	}
	if followUp {
		if err := p.appendOwnerThreadMessage(rs, args, task.ID, message); err != nil {
			return rs.Fail(err)
		}
	}
	spawned := pane.IsZero()
	thread.PaneID = pane.ID
	prompt := data.BuildThreadDispatchPrompt(thread, message, false, nil)
	if spawned && followUp {
		prompt = data.BuildFullThreadDispatchPrompt(thread, message)
	}
	if spawned {
		parent := callPaneID(rs, nil)
		if parent == "" {
			parent = rs.Screen().TerminalInputPane()
			if parent == "" && taskThreadInteractive(rs) {
				host, _ := rs.Screen().FocusedRecordTabHost(data.KindPane)
				parent = host.ID
			}
		}
		rs = p.stepPaneSpawn(rs, values.Args{
			"task": task.ID, "project": thread.ProjectID, "title": thread.Title,
			"cwd": defaults.DefaultDir, "harness": defaults.Harness, "model": defaults.Model,
			"prompt": prompt, "by": args["by"], "parentPane": parent,
		})
		if rs.Err() != nil {
			return rs
		}
		out, _ := rs.Value("$prev")
		result, _ := out.(values.Map)
		spawnedPane, _ := result["pane"].(values.Map)
		pane, _ = values.Args(spawnedPane).Ref("ref")
		if pane.IsZero() {
			return rs.Fail(errors.New("pane.spawn did not return a pane reference"))
		}
	} else {
		rs = p.stepPaneSend(rs, values.Args{"pane": pane, "text": prompt, "enter": true})
		if rs.Err() != nil {
			return rs
		}
	}
	_, err = p.records.PatchWithOptions(records.PatchSpec{
		Ref: task,
		Fields: values.Map{
			"agentDispatchedPane": pane,
			"agentDispatchedAt":   time.Now().UTC().Format(data.TimeFormat),
			"agentStatus":         data.AgentStatusWorking,
		},
		ActorID: callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	if !followUp {
		if err := p.appendOwnerThreadMessage(rs, args, task.ID, message); err != nil {
			return rs.Fail(err)
		}
	}
	rs = rs.WithValue("", values.Map{"task": task, "pane": pane, "spawned": spawned})
	if taskThreadInteractive(rs) {
		rs = rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "Sent to pane " + pane.ID, Tone: "success"}))
	}
	return rs
}

func (p *Prototype) appendOwnerThreadMessage(rs values.RunState, args values.Args, taskID, message string) error {
	if strings.TrimSpace(message) == "" {
		return nil
	}
	_, _, err := p.records.AppendTaskNote(data.AppendTaskNoteInput{
		TaskID: taskID, Body: message, AuthorKind: "owner",
	}, callActorID(rs, args))
	return err
}

func (p *Prototype) threadPaneLive(id string) bool {
	if live, known := p.PaneLive(id); known {
		return live
	}
	if p.paneCtrl != nil {
		info, err := p.paneCtrl.PaneStatus(context.Background(), id)
		if err == nil && (info.Live || info.Exited) {
			return info.Live && !info.Exited
		}
	}
	pane, err := p.reader.Load(values.Ref{Kind: data.KindPane, ID: id})
	if err != nil {
		return false
	}
	pid, _ := strconv.Atoi(pane.Field("pid").DisplayText())
	status, _ := data.ProbeServiceLiveness("", 0, pid, 0)
	return status == data.ServiceStatusRunning
}

func (p *Prototype) taskLaunchLabel(defaults data.TaskDefaults) string {
	profile := defaults.AgentProfile.ID
	if profile != "" {
		if rec, err := p.reader.Load(values.Ref(defaults.AgentProfile)); err == nil {
			profile = cmp.Or(rec.Field("name").DisplayText(), rec.Title(), profile)
		}
	}
	return cmp.Or(profile, defaults.Harness, "default harness") + " · " + cmp.Or(defaults.DefaultDir, "default directory")
}

func (p *Prototype) stepTaskSetBaseDir(rs values.RunState, args values.Args) values.RunState {
	task, err := taskActionRef(rs, args, "task", data.KindTask)
	if err != nil {
		return rs.Fail(err)
	}
	if _, provided := args["cwd"]; !provided && taskThreadInteractive(rs) {
		rec, err := p.reader.Load(task)
		if err != nil {
			return rs.Fail(err)
		}
		return taskThreadInput(rs, args, "task", task, "Default directory", rec.Field("defaultDir").DisplayText(), "task.setBaseDir", "cwd", false)
	}
	cwd, provided := args["cwd"].(string)
	if !provided {
		return rs.Fail(errors.New("cwd is required; use an empty string to inherit"))
	}
	return p.setTaskDefault(rs, args, task, "defaultDir", strings.TrimSpace(cwd))
}

func (p *Prototype) stepTaskSetAgentProfile(rs values.RunState, args values.Args) values.RunState {
	task, err := taskActionRef(rs, args, "task", data.KindTask)
	if err != nil {
		return rs.Fail(err)
	}
	if _, provided := args["agentProfile"]; !provided {
		if taskThreadInteractive(rs) {
			region, ok := rs.Screen().Top().Page().FocusedRegion()
			if ok {
				return region.PickReference(rs, p.reader, "modal.picker", "Default agent profile", data.KindAgentProfile,
					func(state values.RunState, picked any) values.RunState {
						return p.setTaskDefault(state, args, task, "defaultAgentProfile", picked)
					})
			}
		}
		return rs.Fail(errors.New("agentProfile is required; use null to inherit"))
	}
	profile, err := optionalThreadRef(args, "agentProfile", data.KindAgentProfile)
	if err != nil {
		return rs.Fail(err)
	}
	var fieldValue any
	if !profile.IsZero() {
		fieldValue = profile
	}
	return p.setTaskDefault(rs, args, task, "defaultAgentProfile", fieldValue)
}

func (p *Prototype) setTaskDefault(rs values.RunState, args values.Args, task values.Ref, field string, value any) values.RunState {
	return p.stepDataUpdate(rs, values.Args{"ref": task, "fields": values.Map{field: value}, "by": args["by"]})
}

func taskThreadInteractive(rs values.RunState) bool {
	_, called := rs.Value(values.CallContextKey)
	return !called && rs.Screen().Top().Page().Loader() != nil
}

func taskThreadInput(rs values.RunState, args values.Args, key string, ref values.Ref, label, initial, verb, field string, skipBlank bool) values.RunState {
	input := maps.Clone(args)
	if input == nil {
		input = values.Args{}
	}
	input[key] = ref
	input["label"], input["initial"] = label, initial
	input["submitVerb"], input["submitField"], input["skipBlank"] = verb, field, skipBlank
	return rs.Invoke(values.Command{Verb: "input.open", Args: input})
}

func taskActionRef(rs values.RunState, args values.Args, key, kind string) (values.Ref, error) {
	ref, err := optionalThreadRef(args, key, kind)
	if err != nil {
		return values.Ref{}, err
	}
	if ref.IsZero() {
		subject, _ := rs.Value("$subject")
		ref, _ = values.Args{"subject": subject}.Ref("subject")
	}
	if ref.IsZero() {
		if id := callTaskID(rs, nil); id != "" {
			ref = values.Ref{Kind: data.KindTask, ID: id}
		}
	}
	if ref.IsZero() || kind != "" && ref.Kind != kind {
		return values.Ref{}, fmt.Errorf("%s requires a %s reference", key, cmp.Or(kind, "note or task"))
	}
	return ref, nil
}

func optionalThreadRef(args values.Args, key, kind string) (values.Ref, error) {
	if args[key] == nil {
		return values.Ref{}, nil
	}
	ref, ok := args.Ref(key)
	if !ok {
		if id, stringValue := args[key].(string); stringValue {
			id = strings.TrimSpace(id)
			if id == "" {
				return values.Ref{}, nil
			}
			if kind != "" && !strings.Contains(id, ":") {
				ref, ok = values.Ref{Kind: kind, ID: id}, true
			}
		}
	}
	if !ok || kind != "" && ref.Kind != kind {
		return values.Ref{}, fmt.Errorf("invalid %s reference", key)
	}
	return ref, nil
}
