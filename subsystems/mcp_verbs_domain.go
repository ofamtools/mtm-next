package subsystems

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/messaging"
	"ofam.dev/mtm-next/subsystems/queue"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/refiner"
	"ofam.dev/mtm-next/subsystems/values"
)

var validTaskQueueStatuses = []string{
	data.AgentStatusQueued, data.AgentStatusWorking, data.AgentStatusNeedsYou,
	data.AgentStatusDone, "open", "all",
}

func (p *Prototype) registerMCPDomainVerbs(steps map[string]func(values.RunState, values.Args) values.RunState) {
	p.registerSlackTriageVerbs(steps)
	p.registerSignalVerbs(steps)
	p.registerOncallVerbs(steps)

	// Messaging (4).
	steps["agent.send"] = p.stepAgentSend
	steps["agent.inbox"] = p.stepAgentInbox
	steps["agent.ack"] = p.stepAgentAck
	steps["agent.reply"] = p.stepAgentReply

	// Terminal / Panes (4).
	steps["pane.spawn"] = p.stepPaneSpawn
	steps["pane.snapshot"] = p.stepPaneSnapshot
	steps["pane.send"] = p.stepPaneSend
	steps["pane.status"] = p.stepPaneStatus

	// Refiner (6).
	steps["refiner.run"] = p.stepRefinerRun
	steps["refiner.propose"] = p.stepRefinerPropose
	steps["refiner.approve"] = p.stepRefinerApprove
	steps["refiner.approve_queue"] = p.stepRefinerApproveQueue
	steps["refiner.leave_raw"] = p.stepRefinerLeaveRaw
	steps["refiner.deny"] = p.stepRefinerDeny

	// Config (2).
	steps["config.defaults"] = p.stepConfigDefaults
	steps["config.sources"] = p.stepConfigSources

	// Queue (1).
	steps["task.queue"] = p.stepTaskQueue

	// Pipeline dispatch and run controls (5).
	p.registerPipelineDispatchSteps(steps)
}

// --- Messaging (4) -----------------------------------------------------------

func (p *Prototype) notifyMail(rec values.Record) (bool, string) {
	notifier := p.mailNotifier
	if notifier == nil {
		if n, ok := p.paneCtrl.(MailNotifier); ok {
			notifier = n
		}
	}
	if notifier == nil {
		return false, "no live daemon runtime; message recorded only"
	}
	fromRef, _ := rec.Field("fromPane").AsRef()
	toRef, _ := rec.Field("toPane").AsRef()
	laneRef, _ := rec.Field("lane").AsRef()
	thread := strings.TrimSpace(rec.Field("thread").DisplayText())
	if thread == "" {
		thread = rec.Ref().ID
	}
	notice := MailNoticeData{
		MessageID: rec.Ref().ID,
		FromPane:  fromRef.ID,
		ToPane:    toRef.ID,
		Lane:      laneRef.ID,
		Thread:    thread,
		MsgKind:   rec.Field("msgKind").DisplayText(),
		Subject:   rec.Field("subject").DisplayText(),
	}
	if err := notifier.NotifyMail(context.Background(), notice); err != nil {
		return false, err.Error()
	}
	return true, ""
}

func messageSpecFromArgs(rs values.RunState, args values.Args) messaging.MessageSpec {
	var lane values.Ref
	if raw := strings.TrimSpace(args.String("lane", "")); raw != "" {
		if parsed, ok := values.ParseRef(raw); ok {
			lane = parsed
		} else {
			lane = values.Ref{Kind: data.KindLane, ID: raw}
		}
	} else if ref, ok := args.Ref("lane"); ok {
		lane = ref
	}
	return messaging.MessageSpec{
		FromPane:  callPaneID(rs, args, "from"),
		ToPane:    strings.TrimPrefix(strings.TrimSpace(args.String("to", "")), data.KindPane+":"),
		Kind:      cmp.Or(args.String("msgKind", ""), args.String("kind", "")),
		Subject:   args.String("subject", ""),
		Body:      args.String("body", ""),
		Thread:    args.String("thread", ""),
		Lane:      lane,
		Artifacts: stringListArg(args, "artifacts"),
	}
}

func (p *Prototype) stepAgentSend(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.messaging.SendSpec(messageSpecFromArgs(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	notified, notifyErr := p.notifyMail(rec)
	out := values.Map{"message": mcpRecord(rec), "notified": notified}
	if notifyErr != "" {
		out["notifyError"] = notifyErr
	}
	return rs.WithValue("", out)
}

func (p *Prototype) stepAgentReply(rs values.RunState, args values.Args) values.RunState {
	id := strings.TrimSpace(args.String("id", ""))
	if id == "" {
		return rs.Fail(errors.New("id is required"))
	}
	rec, err := p.messaging.ReplySpec(id, messageSpecFromArgs(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	notified, notifyErr := p.notifyMail(rec)
	out := values.Map{"message": mcpRecord(rec), "notified": notified}
	if notifyErr != "" {
		out["notifyError"] = notifyErr
	}
	return rs.WithValue("", out)
}

func (p *Prototype) stepAgentInbox(rs values.RunState, args values.Args) values.RunState {
	pane := callPaneID(rs, args, "pane")
	all := args.Bool("all", false)
	threadFilter := strings.TrimSpace(args.String("thread", ""))
	limit := args.Int("limit", 0)
	ack := args.Bool("ack", false)

	var (
		set values.RecordSet
		err error
	)
	if pane != "" {
		set, err = p.messaging.Inbox(pane, !all)
	} else if threadFilter != "" {
		set, err = p.messaging.Thread(threadFilter)
	} else {
		set, err = p.reader.Query(values.QuerySpec{Kind: messaging.Kind, SortBy: "createdAt"})
	}
	if err != nil {
		return rs.Fail(err)
	}
	filtered := make([]values.Record, 0, set.Len())
	for _, rec := range set.Items() {
		if pane == "" && !all && !rec.Field("readAt").IsZero() {
			continue
		}
		if threadFilter != "" {
			th := strings.TrimSpace(rec.Field("thread").DisplayText())
			if th == "" {
				th = rec.Ref().ID
			}
			if th != threadFilter {
				continue
			}
		}
		filtered = append(filtered, rec)
		if limit > 0 && len(filtered) >= limit {
			break
		}
	}
	acked := 0
	if ack {
		for _, rec := range filtered {
			if rec.Field("readAt").IsZero() {
				if _, err := p.messaging.Ack(rec.Ref().ID); err == nil {
					acked++
				}
			}
		}
	}
	out := values.Map{"pane": pane, "messages": mcpRecords(filtered)}
	if acked > 0 {
		out["acked"] = acked
	}
	return rs.WithValue("", out)
}

func (p *Prototype) stepAgentAck(rs values.RunState, args values.Args) values.RunState {
	ids := stringListArg(args, "ids")
	if id := strings.TrimSpace(args.String("id", "")); id != "" {
		ids = append([]string{id}, ids...)
	}
	if len(ids) == 0 {
		return rs.Fail(errors.New("id or ids is required"))
	}
	acked := make([]values.Record, 0, len(ids))
	for _, id := range ids {
		saved, err := p.messaging.Ack(id)
		if err != nil {
			return rs.Fail(err)
		}
		acked = append(acked, saved.Record())
	}
	return rs.WithValue("", values.Map{"acked": mcpRecords(acked)})
}

// --- Terminal / Panes (4) ----------------------------------------------------

func (p *Prototype) stepPaneSpawn(rs values.RunState, args values.Args) values.RunState {
	out, err := p.spawnPane(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", out)
}

// spawnPane is the one shared pane spawn core: it records the pane, relates its directory and lane
// claim, and launches it through paneCtrl unless noLaunch is set. pane.spawn and the pipeline
// dispatcher both call it. The returned map always holds the pane record under "pane".
func (p *Prototype) spawnPane(rs values.RunState, args values.Args) (values.Map, error) {
	profile, hasProfile := args.Ref("agentProfile")
	if args["agentProfile"] != nil && (!hasProfile || profile.Kind != data.KindAgentProfile) {
		return nil, fmt.Errorf("pane.spawn: invalid agent profile reference")
	}
	actor := callActorID(rs, args)
	harnessID := strings.TrimSpace(args.String("harness", ""))
	modelID := strings.TrimSpace(args.String("model", ""))
	prompt := args.String("prompt", "")
	if hasProfile && (harnessID == "" || modelID == "") {
		if profRec, err := p.reader.Load(profile); err == nil {
			if harnessID == "" {
				if href, ok := profRec.Field("harness").AsRef(); ok {
					harnessID = strings.TrimSpace(href.ID)
				} else {
					harnessID = strings.TrimSpace(profRec.Field("harness").DisplayText())
				}
			}
			if modelID == "" {
				if mref, ok := profRec.Field("model").AsRef(); ok {
					modelID = strings.TrimSpace(mref.ID)
				} else {
					modelID = strings.TrimSpace(profRec.Field("model").DisplayText())
				}
			}
		}
	}
	if harnessID == "" && strings.TrimSpace(prompt) != "" {
		harnessID = p.resolveDefaultAgentHarness()
	}
	harnessID = cmp.Or(harnessID, "zsh")
	taskID := strings.TrimPrefix(strings.TrimSpace(args.String("task", "")), data.KindTask+":")
	projectID := strings.TrimPrefix(strings.TrimSpace(args.String("project", "")), data.KindTask+":")
	laneID := strings.TrimPrefix(strings.TrimSpace(args.String("lane", "")), data.KindLane+":")
	cwd := strings.TrimSpace(args.String("cwd", ""))
	dirPath := strings.TrimSpace(args.String("directory", ""))
	noLaunch := args.Bool("noLaunch", false)
	onDone := decodeOnDoneArg(args["onDone"])
	recID := strings.TrimSpace(args.String("id", ""))

	var (
		laneRec values.Record
		hasLane bool
	)
	if laneID != "" {
		rec, err := p.records.Load(values.Ref{Kind: data.KindLane, ID: laneID})
		if err != nil {
			return nil, fmt.Errorf("lane %q: %w", laneID, err)
		}
		laneRec, hasLane = rec, true
		cwd = cmp.Or(cwd, strings.TrimSpace(rec.Field("worktree").DisplayText()))
		if taskID == "" && projectID == "" {
			if tref, ok := rec.Field("task").AsRef(); ok {
				taskID = tref.ID
			}
		}
	}
	effectiveTaskID := cmp.Or(taskID, projectID)
	if cwd = cmp.Or(cwd, p.records.ResolveProjectCwd(effectiveTaskID), dirPath); cwd == "" {
		cwd, _ = os.Getwd()
	}
	title := strings.TrimSpace(args.String("title", ""))
	if title == "" && hasLane && strings.TrimSpace(laneRec.Title()) != "" {
		title = harnessID + ": " + strings.TrimSpace(laneRec.Title())
	}
	runStatus := "running"
	if noLaunch {
		runStatus = "idle"
	}
	fields := values.Map{
		"title":     cmp.Or(title, harnessID),
		"harness":   harnessID,
		"cwd":       cwd,
		"runStatus": runStatus,
	}
	if hasProfile {
		fields["agentProfile"] = profile
	}
	if effectiveTaskID != "" {
		fields["task"] = values.Ref{Kind: data.KindTask, ID: effectiveTaskID}
	}
	paneKind := args.String("paneKind", "")
	if !args.Bool("topLevel", false) && p.settings.Bool("panes.spawnInheritsParent", true) {
		parentPaneID := strings.TrimPrefix(strings.TrimSpace(args.String("parentPane", "")), data.KindPane+":")
		if ref, ok := args.Ref("parentPane"); parentPaneID == "" && ok && ref.Kind == data.KindPane {
			parentPaneID = strings.TrimSpace(ref.ID)
		}
		parentPaneID = cmp.Or(parentPaneID, callPaneID(rs, nil))
		if parentPaneID == "" && onDone != nil {
			parentPaneID = strings.TrimPrefix(strings.TrimSpace(onDone.NotifyPane), data.KindPane+":")
		}
		if parentPaneID != "" && parentPaneID != recID {
			fields["parentPane"] = values.Ref{Kind: data.KindPane, ID: parentPaneID}
			paneKind = cmp.Or(paneKind, "subagent")
		}
	}
	if paneKind != "" {
		fields["paneKind"] = paneKind
	}
	rec, err := p.records.CreateWithOptions(records.CreateSpec{
		Kind:    data.KindPane,
		ID:      recID,
		Fields:  fields,
		ActorID: actor,
	})
	if err != nil {
		return nil, err
	}
	out := values.Map{"pane": mcpRecord(rec), "cwd": cwd, "spawned": false}
	if prompt != "" {
		out["prompt"] = prompt
	}
	if dirPath != "" {
		relRes, err := p.records.RelateEdge(rec.Ref(), data.RelDirectory, values.Ref{Kind: "directory", ID: dirPath}, actor)
		if err != nil {
			return out, err
		}
		out["directoryRelation"] = relRes["relation"]
	}
	if hasLane {
		relRes, err := p.records.RelateEdge(laneRec.Ref(), data.RelClaim, rec.Ref(), actor)
		if err != nil {
			return out, err
		}
		out["laneClaim"] = relRes["relation"]
		if _, hasTask := laneRec.Field("task").AsRef(); effectiveTaskID != "" && !hasTask {
			_, _ = p.records.PatchWithOptions(records.PatchSpec{
				Ref:     laneRec.Ref(),
				Fields:  values.Map{"task": values.Ref{Kind: data.KindTask, ID: effectiveTaskID}},
				ActorID: actor,
			})
		}
	}
	if noLaunch {
		return out, nil
	}
	if p.paneCtrl == nil {
		return out, errors.New("live daemon runtime not available")
	}
	if taskID != "" && p.store != nil && p.settings.Bool(promptSubtasksSettingKey, true) {
		withSubtasks, err := p.store.WithSubtasks(prompt, taskID)
		if err != nil {
			return out, err
		}
		prompt = withSubtasks
	}
	req := PaneSpawnRequest{
		PaneID:        rec.Ref().ID,
		Harness:       harnessID,
		Model:         modelID,
		Cwd:           cwd,
		Cmd:           strings.TrimSpace(args.String("cmd", "")),
		Prompt:        prompt,
		PromptContext: strings.TrimSpace(args.String("promptContext", "")),
		ProjectID:     cmp.Or(projectID, effectiveTaskID),
		TaskID:        effectiveTaskID,
		Cols:          args.Int("cols", 120),
		Rows:          args.Int("rows", 36),
		Env:           stringMapArg(args["env"]),
		OnDone:        onDone,
	}
	outcome, err := p.paneCtrl.SpawnPane(context.Background(), req)
	if err != nil {
		return out, err
	}
	out["spawned"] = true
	if outcome.Command != "" {
		out["command"] = outcome.Command
		if updated, perr := p.records.PatchWithOptions(records.PatchSpec{
			Ref:     rec.Ref(),
			Fields:  values.Map{"command": outcome.Command},
			ActorID: actor,
		}); perr == nil {
			out["pane"] = mcpRecord(updated)
		}
	}
	if outcome.Prompt != "" {
		out["prompt"] = outcome.Prompt
	}
	if outcome.OnDoneRegistered {
		out["onDoneRegistered"] = true
	}
	return out, nil
}

func (p *Prototype) stepPaneSnapshot(rs values.RunState, args values.Args) values.RunState {
	id, err := resolvePaneRef(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if p.paneCtrl == nil {
		return rs.Fail(errors.New("live daemon runtime not available"))
	}
	snap, err := p.paneCtrl.SnapshotPane(context.Background(), id, args.Int("lines", 0))
	if err != nil {
		return rs.Fail(err)
	}
	lines := snap.Lines
	if lines == nil {
		lines = []string{}
	}
	return rs.WithValue("", values.Map{
		"paneId":   id,
		"found":    snap.Found,
		"lines":    lines,
		"cols":     snap.Cols,
		"rows":     snap.Rows,
		"exited":   snap.Exited,
		"exitCode": snap.ExitCode,
	})
}

func (p *Prototype) stepPaneSend(rs values.RunState, args values.Args) values.RunState {
	id, err := resolvePaneRef(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if p.paneCtrl == nil {
		return rs.Fail(errors.New("live daemon runtime not available"))
	}
	text := args.String("text", "")
	enter := args.Bool("enter", true)
	sent, err := p.paneCtrl.SendPane(context.Background(), id, text, enter)
	if err != nil {
		return rs.Fail(err)
	}
	out := values.Map{"paneId": id, "sent": sent}
	if notice := p.paneDeprecatedNotice(id); notice != "" {
		out["notice"] = notice
	}
	return rs.WithValue("", out)
}

func (p *Prototype) paneDeprecatedNotice(paneID string) string {
	rec, err := p.reader.Load(values.Ref{Kind: data.KindPane, ID: paneID})
	if err != nil || rec.Field(data.FieldPaneState).DisplayText() != data.PaneStateDeprecated {
		return ""
	}
	return "pane " + paneID + " is deprecated"
}

func (p *Prototype) stepPaneStatus(rs values.RunState, args values.Args) values.RunState {
	id, err := resolvePaneRef(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	out := values.Map{}
	if rec, err := p.reader.Load(values.Ref{Kind: data.KindPane, ID: id}); err == nil {
		out["pane"] = mcpRecord(rec)
		if taskRef, ok := rec.Field("task").AsRef(); ok && taskRef.Kind == data.KindTask && taskRef.ID != "" {
			if taskRec, err := p.reader.Load(taskRef); err == nil {
				out["task"] = mcpRecord(taskRec)
			}
		}
		if related, err := p.records.RelatedEdges(rec.Ref(), data.RelClaim, data.DirectionIncoming); err == nil {
			if recs, ok := related["records"].([]data.Record); ok {
				var lanes []data.Record
				for _, r := range recs {
					if r.Kind == data.KindLane {
						lanes = append(lanes, r)
					}
				}
				if len(lanes) > 0 {
					out["lanes"] = lanes
				}
			}
		}
	}
	var live PaneLiveInfo
	if p.paneCtrl != nil {
		var err error
		if live, err = p.paneCtrl.PaneStatus(context.Background(), id); err != nil {
			return rs.Fail(err)
		}
	}
	out["runtime"] = live
	return rs.WithValue("", out)
}

// --- Refiner (6) -------------------------------------------------------------

func (p *Prototype) stepRefinerRun(rs values.RunState, args values.Args) values.RunState {
	if roots := refList(args["roots"]); len(roots) > 0 {
		proposal, err := p.refiner.Dispatch(refiner.RefineSpec{
			Roots:      roots,
			Prompt:     args.String("prompt", ""),
			FromPane:   callPaneID(rs, args, "fromPane"),
			TargetPane: strings.TrimPrefix(strings.TrimSpace(args.String("targetPane", "")), data.KindPane+":"),
			Agent:      args.String("agent", ""),
		})
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithValue("", proposalMap(proposal))
	}
	if p.paneCtrl == nil {
		return rs.Fail(errors.New("refiner: live daemon runtime not available"))
	}
	sources := stringListArg(args, "sources")
	project := cmp.Or(args.String("project", ""), callTaskID(rs, nil))
	project, body, count, err := p.records.RefinerHandoff(project, sources)
	if err != nil {
		return rs.Fail(err)
	}
	harness := cmp.Or(p.settings.String("refiner.harness", ""), "zsh")
	spawnState := p.stepPaneSpawn(rs, values.Args{
		"title":   "Refiner",
		"project": project,
		"harness": harness,
		"prompt":  body,
	})
	if spawnState.Err() != nil {
		return spawnState
	}
	prev, _ := spawnState.Value("$prev")
	return rs.WithValue("", values.Map{"pane": prev, "count": count})
}

func (p *Prototype) stepRefinerPropose(rs values.RunState, args values.Args) values.RunState {
	if propRef, ok := args.Ref("proposal"); ok {
		rewrites, err := decodeRewrittenNodes(args["rewrites"])
		if err != nil {
			return rs.Fail(err)
		}
		proposal, err := p.refiner.RecordRewrite(propRef, rewrites)
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithValue("", proposalMap(proposal))
	}
	var req data.RefineProposalRequest
	if err := decodeJSONValue(args, &req); err != nil {
		return rs.Fail(err)
	}
	pane := cmp.Or(strings.TrimSpace(req.Pane), callPaneID(rs, args, "pane"))
	autoAccept := p.settings.Bool("refiner.autoAccept", false)
	foldOriginals := p.settings.Bool("refiner.foldOriginals", true)
	out, err := p.records.RefinerPropose(req, pane, autoAccept, foldOriginals, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", toValuesMap(out))
}

func (p *Prototype) stepRefinerApprove(rs values.RunState, args values.Args) values.RunState {
	if propRef, ok := args.Ref("proposal"); ok {
		proposal, err := p.refiner.Approve(propRef)
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithValue("", proposalMap(proposal))
	}
	foldOriginals := p.settings.Bool("refiner.foldOriginals", true)
	out, err := p.records.RefinerAction("approve", nil, stringListArg(args, "items"), "", foldOriginals, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", toValuesMap(out))
}

func (p *Prototype) stepRefinerApproveQueue(rs values.RunState, args values.Args) values.RunState {
	if propRef, ok := args.Ref("proposal"); ok {
		proposal, err := p.refiner.Approve(propRef)
		if err != nil {
			return rs.Fail(err)
		}
		rewrites := proposal.Rewrites()
		out := proposalMap(proposal)
		if len(rewrites) > 0 {
			enq := p.stepQueueEnqueue(rs, values.Args{"items": rewrites, "queue": args["queue"], "project": args["project"]})
			if enq.Err() != nil {
				return enq
			}
			if v, ok := enq.Value("$prev"); ok {
				out["queued"] = v
			}
		}
		return rs.WithValue("", out)
	}
	foldOriginals := p.settings.Bool("refiner.foldOriginals", true)
	out, err := p.records.RefinerAction("approve_queue", nil, stringListArg(args, "items"), args.String("queue", ""), foldOriginals, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", toValuesMap(out))
}

func (p *Prototype) stepRefinerLeaveRaw(rs values.RunState, args values.Args) values.RunState {
	out, err := p.records.RefinerAction("leave_raw", stringListArg(args, "sources"), nil, "", true, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", toValuesMap(out))
}

func (p *Prototype) stepRefinerDeny(rs values.RunState, args values.Args) values.RunState {
	if propRef, ok := args.Ref("proposal"); ok {
		proposal, err := p.refiner.Reject(propRef, args.String("reason", ""))
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithValue("", proposalMap(proposal))
	}
	out, err := p.records.RefinerAction("deny", nil, stringListArg(args, "items"), "", true, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", toValuesMap(out))
}

func proposalMap(proposal refiner.Proposal) values.Map {
	return values.Map{
		"ref":       proposal.Ref(),
		"status":    proposal.Status(),
		"snapshot":  proposal.Snapshot(),
		"originals": proposal.Originals(),
		"rewrites":  proposal.Rewrites(),
		"record":    mcpRecord(proposal.Record()),
	}
}

// --- Config (2) --------------------------------------------------------------

func (p *Prototype) stepConfigDefaults(rs values.RunState, args values.Args) values.RunState {
	kind := strings.TrimSpace(args.String("kind", ""))
	val, err := p.config.Defaults(kind)
	if err != nil {
		return rs.Fail(err)
	}
	if m, ok := val.(values.Map); ok {
		return rs.WithValue("", m)
	}
	return rs.WithValue("", values.Map{"kind": kind, "items": val})
}

func (p *Prototype) stepConfigSources(rs values.RunState, _ values.Args) values.RunState {
	return rs.WithValue("", values.Map{
		"dir":     p.config.Dir(),
		"sources": p.config.Sources(),
	})
}

// --- Queue (1) ---------------------------------------------------------------

func (p *Prototype) stepTaskQueue(rs values.RunState, args values.Args) values.RunState {
	if qRef, ok := args.Ref("queue"); ok {
		wq, err := p.queue.Open(qRef)
		if err != nil {
			return rs.Fail(err)
		}
		pending := queue.Pending(wq)
		rows := make([]values.Map, 0, len(pending))
		for _, item := range pending {
			rows = append(rows, mcpRecord(item.Record()))
		}
		return rs.WithValue("", values.Map{"queue": wq.Ref(), "items": rows, "count": len(rows)})
	}
	status := cmp.Or(strings.TrimSpace(args.String("status", "")), data.AgentStatusQueued)
	if !slices.Contains(validTaskQueueStatuses, status) {
		return rs.Fail(fmt.Errorf("invalid status %q (want %s)", status, strings.Join(validTaskQueueStatuses, ", ")))
	}
	projID := strings.TrimPrefix(strings.TrimSpace(args.String("project", "")), data.KindTask+":")
	var incProjCtx *bool
	if raw, ok := args["includeProjectContext"].(bool); ok {
		incProjCtx = &raw
	}
	items, err := p.records.QueryAgentQueue(data.AgentQueueFilter{
		ProjectID:             projID,
		Status:                status,
		IncludeSubtree:        projID != "",
		IncludeNotes:          args.Bool("includeNotes", true),
		IncludeContext:        args.Bool("includeContext", true),
		IncludeProjectContext: incProjCtx,
		ContextIDs:            stringListArg(args, "contextIds"),
		ContextSet:            strings.TrimSpace(args.String("promptContext", "")),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"items": items, "count": len(items)})
}

// --- small decoding helpers --------------------------------------------------

func stringMapArg(raw any) map[string]string {
	m, ok := raw.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out
}

func decodeOnDoneArg(raw any) *PaneOnDoneSpec {
	if raw == nil {
		return nil
	}
	var spec PaneOnDoneSpec
	if err := decodeJSONValue(raw, &spec); err != nil || spec.Empty() {
		return nil
	}
	return &spec
}

func decodeRewrittenNodes(raw any) ([]refiner.RewrittenNode, error) {
	items, ok := raw.([]any)
	if !ok {
		var direct []refiner.RewrittenNode
		if err := decodeJSONValue(raw, &direct); err != nil {
			return nil, err
		}
		return direct, nil
	}
	out := make([]refiner.RewrittenNode, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("refiner.propose: each rewrite must be an object")
		}
		a := values.Args(m)
		fields, _ := m["fields"].(map[string]any)
		out = append(out, refiner.RewrittenNode{
			Originals: refList(m["originals"]),
			Kind:      a.String("kind", ""),
			Fields:    fields,
		})
	}
	return out, nil
}

func decodeJSONValue(raw any, dst any) error {
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func toValuesMap(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var m values.Map
	if json.Unmarshal(b, &m) == nil && m != nil {
		return m
	}
	return v
}
