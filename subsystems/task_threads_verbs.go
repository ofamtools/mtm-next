package subsystems

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/harness"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerTaskThreadSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["task.sendToAgent"] = p.stepTaskSendToAgent
	steps["task.replyFollowUp"] = p.stepTaskReplyFollowUp
	steps["conversation.send"] = p.stepConversationSend
	steps["task.markNotesRead"] = p.stepTaskMarkNotesRead
	steps["task.setBaseDir"] = p.stepTaskSetBaseDir
	steps["task.setAgentProfile"] = p.stepTaskSetAgentProfile
	steps["task.pickAgentProfile"] = p.stepTaskPickAgentProfile
	steps["task.peekPane"] = p.stepTaskPeekPane
	steps["task.answerThreadDecision"] = p.stepTaskAnswerThreadDecision
	p.registerQuestionSteps(steps)
}

func (p *Prototype) stepTaskMarkNotesRead(rs values.RunState, args values.Args) values.RunState {
	task, err := taskActionRef(rs, args, "task", data.KindTask)
	if err != nil {
		return rs.Fail(err)
	}
	marked, err := p.records.MarkTaskNotesRead(task.ID, time.Time{}, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"task": task, "marked": marked})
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
	defaults.Harness = cmp.Or(strings.TrimSpace(args.String("harness", "")), defaults.Harness, p.resolveDefaultAgentHarness())
	defaults.Model = cmp.Or(strings.TrimSpace(args.String("model", "")), defaults.Model)

	var pane values.Ref
	if !args.Bool("newPane", false) {
		pane, err = optionalThreadRef(args, "pane", data.KindPane)
		if err != nil {
			return rs.Fail(err)
		}
		if pane.IsZero() && taskThreadInteractive(rs) {
			return p.pickThreadDispatchPane(rs, args, task, defaults, "task.sendToAgent", "Send task to agent")
		}
		if !pane.IsZero() && !p.threadPaneLive(pane.ID) {
			return rs.Fail(fmt.Errorf("pane %s is no longer live", pane))
		}
	}
	if _, provided := args["prompt"]; !provided && taskThreadInteractive(rs) {
		return taskThreadInput(rs, args, "task", task, "Instructions (optional)", "", "task.sendToAgent", "prompt", false)
	}
	return p.deliverTaskThread(rs, args, task, pane, defaults, args.String("prompt", ""), false)
}

// pickThreadDispatchPane lets the owner choose where verb sends its prompt:
// a live pane of the task, a new agent pane, or any other live pane. The
// choice re-invokes verb with the args and the picked pane.
func (p *Prototype) pickThreadDispatchPane(rs values.RunState, args values.Args, task values.Ref, defaults data.TaskDefaults, verb, title string) values.RunState {
	var active []values.Record
	if !task.IsZero() {
		var err error
		if active, err = p.taskLivePanes(task); err != nil {
			return rs.Fail(err)
		}
	}
	panes, err := p.reader.Query(values.QuerySpec{Kind: data.KindPane})
	if err != nil {
		return rs.Fail(err)
	}
	onTask := make(map[values.Ref]bool, len(active))
	var rows []values.Map
	for _, pane := range active {
		ref := pane.Ref()
		onTask[ref] = true
		state := cmp.Or(pane.Field("runStatus").DisplayText(), "live")
		if state == "unknown" || state == "dead" || state == "exited" {
			state = "live"
		}
		title := "Send to active pane: " + pane.HumanTitle() + " (" + state + ")"
		rows = append(rows, values.Map{"title": title, "pane": ref})
	}
	rows = append(rows,
		values.Map{"title": "+ New agent pane (" + p.taskLaunchLabel(defaults) + ")", "newPane": true},
		values.Map{"title": "+ New agent with profile…", "newPane": true, "chooseProfile": true},
	)
	for _, pane := range panes.Items() {
		ref := pane.Ref()
		if !onTask[ref] && p.threadPaneLive(ref.ID) {
			rows = append(rows, values.Map{"title": pane.HumanTitle(), "pane": ref})
		}
	}
	return p.openRecordPicker(rs, "modal.picker", values.Map{"title": title, "items": rows},
		func(state values.RunState, row values.Record) values.RunState {
			picked := cloneTaskThreadArgs(args)
			if !task.IsZero() {
				picked["task"] = task
			}
			picked["newPane"], _ = row.Field("newPane").AsBool()
			picked["pane"], _ = row.Field("pane").AsRef()
			state = state.WithScreen(state.Screen().Pop())
			if choose, _ := row.Field("chooseProfile").AsBool(); choose {
				return p.pickTaskThreadProfile(state, false, func(state values.RunState, ref values.Ref) values.RunState {
					picked["agentProfile"] = ref
					return state.Invoke(values.Command{Verb: verb, Args: picked})
				})
			}
			return state.Invoke(values.Command{Verb: verb, Args: picked})
		})
}

func (p *Prototype) taskLivePanes(task values.Ref) ([]values.Record, error) {
	record, err := p.reader.Load(task)
	if err != nil {
		return nil, err
	}
	current, _ := record.Field("agentDispatchedPane").AsRef()
	related, err := p.reader.Related(task, data.KindPane)
	if err != nil {
		return nil, err
	}
	panes := make([]values.Record, 0, len(related))
	for _, pane := range related {
		if pane.Kind() == data.KindPane && p.threadPaneLive(pane.Ref().ID) {
			panes = append(panes, pane)
		}
	}
	slices.SortStableFunc(panes, func(a, b values.Record) int {
		if a.Ref() == current {
			if b.Ref() == current {
				return 0
			}
			return -1
		}
		if b.Ref() == current {
			return 1
		}
		return strings.Compare(b.Field("updatedAt").DisplayText(), a.Field("updatedAt").DisplayText())
	})
	return panes, nil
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
	target, err := p.store.ResolveThreadFollowUpTarget((data.Record{Kind: ref.Kind, ID: ref.ID}).Ref(), p.threadPaneLive)
	if err != nil {
		return rs.Fail(err)
	}
	task := values.Ref(target.Task)
	message, provided := args["message"].(string)
	if !provided && taskThreadInteractive(rs) {
		label, err := p.threadReplyLabel(task.ID)
		if err != nil {
			return rs.Fail(err)
		}
		return taskThreadInput(rs, args, "ref", ref, label, "", "task.replyFollowUp", "message", true)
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
	target.Defaults.Harness = cmp.Or(target.Defaults.Harness, p.resolveDefaultAgentHarness())
	var pane values.Ref
	if mode != "new" {
		if target.Live {
			pane = values.Ref(target.Pane)
		} else {
			panes, err := p.taskLivePanes(task)
			if err != nil {
				return rs.Fail(err)
			}
			if len(panes) > 0 {
				pane = panes[0].Ref()
			}
		}
	}
	rs = p.deliverTaskThread(rs, args, task, pane, target.Defaults, message, true)
	if rs.Err() != nil {
		return rs
	}
	if _, err := p.records.MarkTaskNotesRead(task.ID, time.Time{}, callActorID(rs, args)); err != nil {
		return rs.Fail(err)
	}
	return rs
}

func (p *Prototype) threadReplyLabel(taskID string) (string, error) {
	thread, err := p.store.ThreadForDispatch(taskID)
	if err != nil {
		return "", err
	}
	for _, message := range slices.Backward(thread.Messages) {
		if message.AuthorKind != "agent" {
			continue
		}
		summary := strings.Join(strings.Fields(cmp.Or(message.Body, message.Title, message.Details)), " ")
		if summary != "" {
			return "Reply to " + cmp.Or(message.AuthorLabel, "agent") + " · " + shortThreadSummary(summary), nil
		}
	}
	task, err := p.reader.Load(values.Ref{Kind: data.KindTask, ID: taskID})
	if err != nil {
		return "", err
	}
	source := values.SourceConfig{From: values.SourceRelated, Kind: data.KindTurn, Via: []string{data.KindPane},
		ViaWhere: values.Map{"task": ""}, SortBy: "createdAt"}
	nav, err := source.RelatedNav("Turns", task, task.Route(""), p.reader)
	if err != nil {
		return "", err
	}
	for _, turn := range slices.Backward(nav.Items().Items()) {
		if summary := shortThreadSummary(turn.Field("summary").DisplayText()); summary != "" {
			return "Reply to agent · " + summary, nil
		}
	}
	return "Follow-up message", nil
}

func shortThreadSummary(summary string) string {
	const maxRunes = 85
	summary = strings.Join(strings.Fields(summary), " ")
	runes := []rune(summary)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return summary
}

const taskAutoAgentNotesSetting = "tasks.autoAgentNotes"

// appendAutoAgentNote uses the same storage and about link as task.note.
func (p *Prototype) appendAutoAgentNote(task, pane values.Ref, body, actorID string) {
	if task.IsZero() || strings.TrimSpace(body) == "" || (p.settings != nil && !p.settings.Bool(taskAutoAgentNotesSetting, true)) {
		return
	}
	_, _, err := p.records.AppendTaskNote(data.AppendTaskNoteInput{
		TaskID: task.ID, Title: shortThreadSummary(body), Body: body,
		AuthorKind: "agent", PaneID: pane.ID,
	}, actorID)
	if err != nil {
		log.Printf("automatic agent note for %s: %v", task, err)
	}
}

func (p *Prototype) deliverTaskThread(rs values.RunState, args values.Args, task, pane values.Ref, defaults data.TaskDefaults, message string, followUp bool) values.RunState {
	if p.paneCtrl == nil {
		return rs.Fail(errors.New("live daemon runtime not available"))
	}
	deliveryMode, err := resolveThreadDeliveryMode(args)
	if err != nil {
		return rs.Fail(err)
	}
	thread, err := p.store.ThreadForDispatch(task.ID)
	if err != nil {
		return rs.Fail(err)
	}
	projectCtx, includeProjCtx, err := p.resolveThreadProjectContext(thread.ProjectID, args)
	if err != nil {
		return rs.Fail(err)
	}
	spawned := pane.IsZero()
	thread.PaneID = pane.ID
	prompt := data.BuildThreadDispatchPrompt(thread, message, includeProjCtx, projectCtx)
	if spawned && followUp {
		prompt = data.BuildFullThreadDispatchPromptWithContext(thread, message, includeProjCtx, projectCtx)
	}
	delivery := paneDelivery{mode: "spawn"}
	if spawned {
		parent := callPaneID(rs, nil)
		if parent == "" {
			parent = rs.Screen().TerminalInputPane()
			if parent == "" && taskThreadInteractive(rs) {
				host, _ := rs.Screen().FocusedRecordTabHost(data.KindPane)
				parent = host.ID
			}
		}
		spawnArgs := values.Args{
			"task": task.ID, "project": thread.ProjectID, "title": thread.Title,
			"cwd": defaults.DefaultDir, "harness": defaults.Harness, "model": defaults.Model,
			"prompt": prompt, "by": args["by"], "parentPane": parent,
		}
		if profile := values.Ref(defaults.AgentProfile); !profile.IsZero() {
			spawnArgs["agentProfile"] = profile
		}
		rs = p.stepPaneSpawn(rs, spawnArgs)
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
		subject := cmp.Or(shortThreadSummary(message), thread.Title, "Task follow-up")
		rs, delivery = p.deliverPanePrompt(rs, args, pane, deliveryMode, prompt, subject, "task:"+task.ID)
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
	if err := p.appendOwnerThreadMessage(rs, args, task.ID, pane.ID, message); err != nil {
		return rs.Fail(err)
	}
	if !followUp && !delivery.queued() {
		p.appendAutoAgentNote(task, pane, "Dispatched to "+p.threadPaneTitle(pane), callActorID(rs, args))
	}
	out := values.Map{"task": task, "pane": pane, "spawned": spawned, "queued": delivery.queued(), "mode": delivery.mode}
	if delivery.busyReason != "" {
		out["busyReason"] = delivery.busyReason
	}
	if delivery.interrupted {
		out["interrupted"] = true
	}
	if delivery.message != nil {
		out["message"] = delivery.message
		out["notified"] = delivery.notified
	}
	rs = rs.WithValue("", out)
	if taskThreadInteractive(rs) {
		var toast values.Toast
		name := p.threadPaneTitle(pane)
		switch {
		case spawned:
			toast = values.Toast{Message: "Started " + cmp.Or(defaults.Harness, "an agent") + " as " + name, Tone: "success"}
		case delivery.queued() && delivery.busyReason != "":
			toast = values.Toast{Message: name + " is " + delivery.busyReason + "; queued follow-up for delivery when idle", Tone: "info"}
		case delivery.queued():
			toast = values.Toast{Message: "Queued follow-up for " + name, Tone: "info"}
		case delivery.interrupted:
			toast = values.Toast{Message: "Interrupted and sent to " + name, Tone: "success"}
		default:
			toast = values.Toast{Message: "Sent to " + name, Tone: "success"}
		}
		rs = rs.WithScreen(rs.Screen().Notify(toast))
	}
	return rs
}

// threadPaneTitle names a pane by its human title, never by its id.
func (p *Prototype) threadPaneTitle(pane values.Ref) string {
	if rec, err := p.reader.Load(pane); err == nil {
		return rec.HumanTitle()
	}
	return "the agent's pane"
}

func (p *Prototype) resolveThreadProjectContext(projectID string, args values.Args) ([]data.Record, bool, error) {
	var incProjCtx *bool
	if raw, ok := args["includeProjectContext"].(bool); ok {
		incProjCtx = &raw
	}
	ctxIDs := stringListArg(args, "contextIds")
	ctxSet := p.resolvePromptContextSet(args.String("promptContext", ""), incProjCtx)
	if len(ctxIDs) == 0 && (ctxSet == data.PromptContextNone || (incProjCtx != nil && !*incProjCtx)) {
		return nil, false, nil
	}
	projectCtx, err := p.store.ResolveProjectContextBundle(projectID, data.ProjectContextOverrides{
		IncludeProjectContext: incProjCtx,
		ContextIDs:            ctxIDs,
		Set:                   ctxSet,
	})
	if err != nil {
		return nil, false, err
	}
	return projectCtx, len(projectCtx) > 0, nil
}

func resolveThreadDeliveryMode(args values.Args) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(args.String("mode", "")))
	if mode == "" {
		switch {
		case args.Bool("interrupt", false):
			return "interrupt", nil
		case args.Bool("force", false):
			return "send", nil
		default:
			return "", nil
		}
	}
	switch mode {
	case "auto":
		return "", nil
	case "send", "queue", "interrupt":
		return mode, nil
	default:
		return "", fmt.Errorf("unknown delivery mode %q (want send, queue, or interrupt)", mode)
	}
}

func (p *Prototype) paneBusyReason(paneID string) (string, bool) {
	if p.paneCtrl == nil || strings.TrimSpace(paneID) == "" {
		return "", false
	}
	info, err := p.paneCtrl.PaneStatus(context.Background(), paneID)
	if err != nil || !info.Live || info.Exited {
		return "", false
	}
	if info.PendingCount > 0 {
		return "awaiting approval", true
	}
	switch strings.ToLower(strings.TrimSpace(info.HookState)) {
	case "running", "working", "busy":
		return "running", true
	case "needs_you", "waiting", "awaiting_input":
		return "awaiting input", true
	default:
		return "", false
	}
}

func (p *Prototype) appendOwnerThreadMessage(rs values.RunState, args values.Args, taskID, paneID, message string) error {
	if strings.TrimSpace(message) == "" {
		return nil
	}
	_, _, err := p.records.AppendTaskNote(data.AppendTaskNoteInput{
		TaskID: taskID, Body: message, AuthorKind: "owner", PaneID: paneID,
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
	return cmp.Or(profile, defaults.Harness, p.resolveDefaultAgentHarness(), "default harness") + " · " + cmp.Or(defaults.DefaultDir, "default directory")
}

func (p *Prototype) resolveDefaultAgentHarness() string {
	if p.config != nil {
		if dir := strings.TrimSpace(p.config.Dir()); dir != "" {
			if cfg, err := harness.LoadFile(filepath.Join(dir, "harnesses.json")); err == nil {
				if id := harness.DefaultAgentID(cfg); id != "" {
					return id
				}
			}
		}
	}
	if p.reader == nil {
		return ""
	}
	res, err := p.reader.Query(values.QuerySpec{Kind: "harness"})
	if err != nil {
		return ""
	}
	var installed []string
	for _, rec := range res.Items() {
		if disabled, _ := rec.Field("disabled").AsBool(); disabled {
			continue
		}
		if shell, _ := rec.Field("shell").AsBool(); shell {
			continue
		}
		id := strings.TrimSpace(rec.Ref().ID)
		if id == "" {
			continue
		}
		if isDefault, _ := rec.Field("default").AsBool(); isDefault {
			return id
		}
		if ok, _ := rec.Field("installed").AsBool(); ok {
			installed = append(installed, id)
		}
	}
	if len(installed) > 0 {
		slices.Sort(installed)
		return installed[0]
	}
	return ""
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
			return p.stepTaskPickAgentProfile(rs, args)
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
	input := cloneTaskThreadArgs(args)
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
	matches := func(ref values.Ref) bool {
		if ref.IsZero() {
			return false
		}
		if kind == "" {
			return ref.Kind == data.KindTask || ref.Kind == data.KindNote
		}
		return ref.Kind == kind
	}
	if ref.IsZero() {
		subject, _ := rs.Value("$subject")
		if picked, _ := (values.Args{"subject": subject}).Ref("subject"); matches(picked) {
			ref = picked
		}
	}
	if ref.IsZero() {
		if route := rs.Screen().ActiveRoute(); route.Ref != nil && matches(*route.Ref) {
			ref = *route.Ref
		}
	}
	if ref.IsZero() {
		ref = values.Ref{Kind: data.KindTask, ID: callTaskID(rs, nil)}
	}
	if !matches(ref) {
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

func cloneTaskThreadArgs(args values.Args) values.Args {
	out := make(values.Args, len(args))
	maps.Copy(out, args)
	return out
}
