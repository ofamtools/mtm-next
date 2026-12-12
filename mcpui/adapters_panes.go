package mcpui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	agentcfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/mtm-next/panesearch"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
)

const (
	ToolPaneSpawn          = "pane.spawn"
	ToolPaneSnapshot       = "pane.snapshot"
	ToolPaneSend           = "pane.send"
	ToolPaneStatus         = "pane.status"
	ToolPaneClose          = "pane.close"
	ToolPaneDeprecate      = "pane.deprecate"
	ToolPaneUndeprecate    = "pane.undeprecate"
	ToolPaneHandoffRefresh = "pane.handoff.refresh"
	ToolPaneRotate         = "pane.rotate"
	ToolPaneSearch         = "pane.search"
	HandoffIfStale         = panehost.HandoffIfStale
	HandoffEnsure          = panehost.HandoffEnsure
)

type (
	PaneOpenRequest        = panehost.PaneOpenRequest
	PaneSnapshot           = panehost.PaneSnapshot
	PaneLiveStatus         = panehost.PaneLiveStatus
	PaneRuntime            = panehost.PaneRuntime
	PaneOnDone             = panehost.PaneOnDone
	PaneCallbackRuntime    = panehost.PaneCallbackRuntime
	PaneLaunchSpec         = panehost.PaneLaunchSpec
	HandoffRefreshMode     = panehost.HandoffRefreshMode
	HandoffResult          = panehost.HandoffResult
	HandoffRefresher       = panehost.HandoffRefresher
	PaneSearchLiveSnapshot = panehost.PaneSearchLiveSnapshot

	PaneTools struct {
		store                   *data.Store
		Runtime                 PaneRuntime
		ResolveLaunch           func(harnessID, mcpURL, paneID, customCmd string) (string, map[string]string, error)
		ResolveLaunchWithPrompt func(harnessID, mcpURL, paneID, customCmd, prompt string) (PaneLaunchSpec, error)
		MCPURL                  func(paneID string) string
		Deliver                 func(ctx context.Context, harnessID, text string, write func([]byte) error) error
		Handoffs                HandoffRefresher
		ConfigDir               string
	}
	PaneSpawnArgs struct {
		ID            string            `json:"id,omitempty"`
		Title         string            `json:"title,omitempty"`
		Harness       string            `json:"harness,omitempty"`
		Cwd           string            `json:"cwd,omitempty"`
		Project       string            `json:"project,omitempty"`
		Task          string            `json:"task,omitempty"`
		Lane          string            `json:"lane,omitempty"`
		Directory     string            `json:"directory,omitempty"`
		Cmd           string            `json:"cmd,omitempty"`
		Prompt        string            `json:"prompt,omitempty"`
		PromptContext string            `json:"promptContext,omitempty"`
		Cols          int               `json:"cols,omitempty"`
		Rows          int               `json:"rows,omitempty"`
		Env           map[string]string `json:"env,omitempty"`
		NoLaunch      bool              `json:"noLaunch,omitempty"`
		OnDone        *PaneOnDone       `json:"onDone,omitempty"`
		By            string            `json:"by,omitempty"`
	}
	PaneSpawnResult struct {
		Pane      data.Record    `json:"pane"`
		LaneClaim *data.Relation `json:"laneClaim,omitempty"`
		DirRel    *data.Relation `json:"directoryRelation,omitempty"`
		Spawned   bool           `json:"spawned"`
		Command   string         `json:"command,omitempty"`
		Cwd       string         `json:"cwd,omitempty"`
		OnDone    bool           `json:"onDoneRegistered,omitempty"`
		Prompt    string         `json:"prompt,omitempty"`
	}
	paneIDArgs struct {
		Pane string `json:"pane"`
	}
	paneByArgs       struct{ Pane, By string }
	paneSnapshotArgs struct {
		Pane  string `json:"pane"`
		Lines int    `json:"lines,omitempty"`
	}
	PaneSnapshotResult struct {
		PaneID   string   `json:"paneId"`
		Found    bool     `json:"found"`
		Lines    []string `json:"lines"`
		Cols     int      `json:"cols,omitempty"`
		Rows     int      `json:"rows,omitempty"`
		Exited   bool     `json:"exited,omitempty"`
		ExitCode int      `json:"exitCode,omitempty"`
	}
	paneSendArgs struct {
		Pane  string `json:"pane"`
		Text  string `json:"text"`
		Enter *bool  `json:"enter,omitempty"`
	}
	PaneSendResult struct {
		PaneID string `json:"paneId"`
		Sent   int    `json:"sent"`
		Notice string `json:"notice,omitempty"`
	}
	PaneStatusResult struct {
		Pane    *data.Record   `json:"pane,omitempty"`
		Runtime PaneLiveStatus `json:"runtime"`
		Lanes   []data.Record  `json:"lanes,omitempty"`
		Task    *data.Record   `json:"task,omitempty"`
	}
	PaneCloseResult struct {
		PaneID string       `json:"paneId"`
		Closed bool         `json:"closed"`
		Pane   *data.Record `json:"pane,omitempty"`
	}
	PaneHandoffRefreshArgs struct {
		Pane string `json:"pane"`
		By   string `json:"by,omitempty"`
	}
	paneStateOpArgs struct {
		Pane  string `json:"pane"`
		By    string `json:"by,omitempty"`
		State string `json:"state,omitempty"`
	}
	PaneStateResult struct {
		Pane data.Record `json:"pane"`
	}
	paneRotateArgs struct {
		Pane      string      `json:"pane"`
		Harness   string      `json:"harness,omitempty"`
		Title     string      `json:"title,omitempty"`
		Prompt    string      `json:"prompt,omitempty"`
		NoRefresh bool        `json:"noRefresh,omitempty"`
		NoLaunch  bool        `json:"noLaunch,omitempty"`
		Cols      int         `json:"cols,omitempty"`
		Rows      int         `json:"rows,omitempty"`
		OnDone    *PaneOnDone `json:"onDone,omitempty"`
		By        string      `json:"by,omitempty"`
	}
	PaneRotateResult struct {
		OldPane   data.Record     `json:"oldPane"`
		NewPane   data.Record     `json:"newPane"`
		Handoff   HandoffResult   `json:"handoff"`
		Prompt    string          `json:"prompt"`
		Spawn     PaneSpawnResult `json:"spawn"`
		Continues *data.Relation  `json:"continues,omitempty"`
		Document  *data.Relation  `json:"handoffRelation,omitempty"`
	}
	PaneSearchTools struct {
		store    *data.Store
		cache    *panesearch.Cache
		LiveData func() PaneSearchLiveSnapshot
		HomeDir  string
	}
	paneSearchArgs struct {
		Query              string `json:"query"`
		Source             string `json:"source,omitempty"`
		Mode               string `json:"mode,omitempty"`
		IncludeArchived    bool   `json:"includeArchived,omitempty"`
		IncludeTranscripts *bool  `json:"includeTranscripts,omitempty"`
		Limit              int    `json:"limit,omitempty"`
	}
)

func NewPaneTools(store *data.Store) *PaneTools { return &PaneTools{store: store} }
func NewPaneSearchTools(store *data.Store) *PaneSearchTools {
	return &PaneSearchTools{store: store, cache: panesearch.NewCache()}
}
func (p *PaneTools) Call(ctx context.Context, actor core.Actor, name string, raw json.RawMessage) (any, error) {
	return (&Toolbox{Panes: p, Getenv: func(string) string { return "" }}).Call(ctx, actor, name, raw)
}

func (p *PaneTools) Spawn(ctx context.Context, actor core.Actor, args PaneSpawnArgs) (PaneSpawnResult, error) {
	if p.store == nil {
		return PaneSpawnResult{}, errors.New("pane.spawn: no store configured")
	}
	act, harnessID := agentActor(actor, args.By), cmp.Or(strings.TrimSpace(args.Harness), "zsh")
	taskID, projectID, laneID := strings.TrimSpace(args.Task), strings.TrimSpace(args.Project), strings.TrimSpace(args.Lane)
	cwd, dirPath := strings.TrimSpace(args.Cwd), strings.TrimSpace(args.Directory)

	var laneRec *data.Record
	if laneID != "" {
		rec, err := p.store.Get(laneRef(laneID))
		if err != nil {
			return PaneSpawnResult{}, fmt.Errorf("lane %q: %w", laneID, err)
		}
		laneRec, cwd = rec, cmp.Or(cwd, strings.TrimSpace(rec.Text("worktree")))
		if taskID == "" && projectID == "" {
			taskID = refFieldID(rec, "task")
		}
	}
	effectiveTaskID := cmp.Or(taskID, projectID)
	if cwd = cmp.Or(cwd, p.resolveProjectCwd(effectiveTaskID), dirPath); cwd == "" {
		cwd, _ = os.Getwd()
	}
	title := strings.TrimSpace(args.Title)
	if title == "" && laneRec != nil && strings.TrimSpace(laneRec.Text("title")) != "" {
		title = harnessID + ": " + strings.TrimSpace(laneRec.Text("title"))
	}
	runStatus := "running"
	if args.NoLaunch {
		runStatus = "idle"
	}
	fields := map[string]any{"title": cmp.Or(title, harnessID), "harness": harnessID, "cwd": cwd, "runStatus": runStatus}
	setRefFields(fields, "", effectiveTaskID)
	rec, _, err := p.store.Create(data.CreateInput{ID: strings.TrimSpace(args.ID), Kind: data.KindPane, Fields: fields}, act)
	if err != nil {
		return PaneSpawnResult{}, err
	}
	args.Prompt = p.withPromptContext(ctx, args, cmp.Or(projectID, effectiveTaskID))
	res := PaneSpawnResult{Pane: *rec, Cwd: cwd, Prompt: args.Prompt}

	if dirPath != "" {
		if res.DirRel, _, err = p.store.Relate(data.RelateInput{From: rec.Ref(), Kind: data.RelDirectory, To: core.Ref{Kind: "directory", ID: dirPath}}, act); err != nil {
			return res, err
		}
	}
	if laneRec != nil {
		if res.LaneClaim, _, err = p.store.Relate(data.RelateInput{From: laneRec.Ref(), Kind: data.RelClaim, To: rec.Ref()}, act); err != nil {
			return res, err
		}
		if effectiveTaskID != "" && refFieldID(laneRec, "task") == "" {
			_, _, _ = p.store.Patch(data.PatchInput{Ref: laneRec.Ref(), Fields: map[string]any{"task": taskRef(effectiveTaskID)}}, act)
		}
	}
	if args.NoLaunch {
		return res, nil
	}
	if p.Runtime == nil {
		return res, errors.New("live daemon runtime not available")
	}
	mcpURL := ""
	if p.MCPURL != nil {
		mcpURL = p.MCPURL(rec.ID)
	}
	cmdStr, launchEnv, promptInCmd, err := p.resolveSpawnLaunch(harnessID, mcpURL, rec.ID, strings.TrimSpace(args.Cmd), args.Prompt)
	if err != nil {
		return res, err
	}
	maps.Copy(launchEnv, args.Env)
	launchEnv[EnvPaneID] = rec.ID
	if effectiveTaskID != "" {
		launchEnv[EnvTaskID] = effectiveTaskID
	}
	if err := p.Runtime.Open(ctx, PaneOpenRequest{ID: rec.ID, Cmd: cmdStr, Cwd: cwd, Cols: cmp.Or(args.Cols, 120), Rows: cmp.Or(args.Rows, 36), Env: launchEnv}); err != nil {
		return res, err
	}
	res.Spawned, res.Command = true, cmdStr
	if !args.OnDone.Empty() {
		cb, ok := p.Runtime.(PaneCallbackRuntime)
		if !ok {
			return res, errors.New("onDone: runtime does not support callbacks")
		}
		if err := cb.RegisterOnDone(ctx, rec.ID, *args.OnDone); err != nil {
			return res, fmt.Errorf("onDone: %w", err)
		}
		res.OnDone = true
	}
	if cmdStr != "" {
		if updated, _, err := p.store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: map[string]any{"command": cmdStr}}, act); err == nil && updated != nil {
			res.Pane = *updated
		}
	}
	if strings.TrimSpace(args.Prompt) != "" && !promptInCmd {
		return res, p.deliverInitialStdinPrompt(ctx, rec.ID, args.Prompt)
	}
	return res, nil
}

func (p *PaneTools) resolveSpawnLaunch(harnessID, mcpURL, paneID, customCmd, prompt string) (string, map[string]string, bool, error) {
	launchEnv := map[string]string{}
	if p.ResolveLaunchWithPrompt != nil {
		spec, err := p.ResolveLaunchWithPrompt(harnessID, mcpURL, paneID, customCmd, prompt)
		if err != nil {
			return "", nil, false, err
		}
		maps.Copy(launchEnv, spec.Env)
		return cmp.Or(spec.Cmd, customCmd), launchEnv, spec.PromptDeliveredInCmd, nil
	}
	if p.ResolveLaunch != nil {
		resolvedCmd, hEnv, err := p.ResolveLaunch(harnessID, mcpURL, paneID, customCmd)
		if err != nil {
			return "", nil, false, err
		}
		maps.Copy(launchEnv, hEnv)
		return cmp.Or(resolvedCmd, customCmd), launchEnv, false, nil
	}
	return customCmd, launchEnv, false, nil
}

func (p *PaneTools) deliverInitialStdinPrompt(ctx context.Context, paneID, prompt string) error {
	deadline := time.Now().Add(150 * time.Millisecond)
	for {
		if snap, found, err := p.Runtime.Snapshot(ctx, paneID); err == nil && found && firstTrim(snap.Plain...) != "" {
			return p.deliverPrompt(ctx, paneID, prompt)
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return p.deliverPrompt(ctx, paneID, prompt)
		}
		select {
		case <-time.After(min(25*time.Millisecond, rem)):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (p *PaneTools) deliverPrompt(ctx context.Context, paneID, text string) error {
	write := func(b []byte) error { return p.Runtime.Write(ctx, paneID, b) }
	if p.Deliver == nil {
		return write([]byte(text + "\r"))
	}
	hid := ""
	if rec := lookupContentPane(p.store, paneID); rec != nil {
		hid = rec.Text("harness")
	}
	return p.Deliver(ctx, hid, text, write)
}

func (p *PaneTools) resolveProjectCwd(taskID string) string {
	if p.store == nil || taskID == "" {
		return ""
	}
	for _, id := range []string{taskID, p.store.RootProjectID(taskID)} {
		rec, err := p.store.Get(taskRef(id))
		if id == "" || err != nil || rec == nil {
			continue
		}
		if dir := strings.TrimSpace(rec.Text("defaultDir")); dir != "" {
			return dir
		}
		if rels, err := p.store.Related(rec.Ref(), data.RelDirectory, data.Outgoing); err == nil {
			for _, rel := range rels {
				if dir := strings.TrimSpace(rel.To.ID); dir != "" {
					return dir
				}
			}
		}
	}
	return ""
}

func (p *PaneTools) withPromptContext(ctx context.Context, args PaneSpawnArgs, projectID string) string {
	if strings.TrimSpace(args.Prompt) == "" || p.store == nil {
		return args.Prompt
	}
	set := cmp.Or(strings.TrimSpace(args.PromptContext), agentcfg.LoadPromptContextSet(resolveConfigDir(ctx, p.ConfigDir, nil)))
	if out, err := p.store.WithPromptContext(args.Prompt, projectID, set); err == nil {
		return out
	}
	return args.Prompt
}

func (p *PaneTools) needPaneRuntime(rawID string) (string, error) {
	if id := strings.TrimSpace(rawID); id == "" {
		return "", errors.New("pane is required")
	} else if p.Runtime == nil {
		return "", errors.New("live daemon runtime not available")
	} else {
		return id, nil
	}
}

func (p *PaneTools) Snapshot(ctx context.Context, args paneSnapshotArgs) (PaneSnapshotResult, error) {
	id, err := p.needPaneRuntime(args.Pane)
	if err != nil {
		return PaneSnapshotResult{}, err
	}
	snap, found, err := p.Runtime.Snapshot(ctx, id)
	if err != nil {
		return PaneSnapshotResult{}, err
	}
	lines := snap.Plain
	if args.Lines > 0 && len(lines) > args.Lines {
		lines = lines[len(lines)-args.Lines:]
	}
	return PaneSnapshotResult{PaneID: id, Found: found, Lines: lines, Cols: snap.Cols, Rows: snap.Rows, Exited: snap.Exited, ExitCode: snap.ExitCode}, nil
}

func (p *PaneTools) Send(ctx context.Context, args paneSendArgs) (PaneSendResult, error) {
	id, err := p.needPaneRuntime(args.Pane)
	if err != nil {
		return PaneSendResult{}, err
	}
	sent := len(args.Text)
	if boolOr(args.Enter, true) {
		err, sent = p.deliverPrompt(ctx, id, args.Text), sent+1
	} else {
		err = p.Runtime.Write(ctx, id, []byte(args.Text))
	}
	return PaneSendResult{PaneID: id, Sent: sent, Notice: p.deprecatedNotice(id)}, err
}

func (p *PaneTools) Status(ctx context.Context, args paneIDArgs) (PaneStatusResult, error) {
	id := strings.TrimSpace(args.Pane)
	if id == "" {
		return PaneStatusResult{}, errors.New("pane is required")
	}
	var res PaneStatusResult
	if rec := lookupContentPane(p.store, id); rec != nil {
		res.Pane = rec
		if tRef, ok := rec.RefField("task"); ok && tRef.Kind == data.KindTask && tRef.ID != "" {
			res.Task, _ = p.store.Get(tRef)
		}
		if rels, err := p.store.Related(rec.Ref(), data.RelClaim, data.Incoming); err == nil {
			for _, rel := range rels {
				if rel.From.Kind == data.KindLane {
					if lRec, err := p.store.Get(rel.From); err == nil && lRec != nil {
						res.Lanes = append(res.Lanes, *lRec)
					}
				}
			}
		}
	}
	if p.Runtime != nil {
		var err error
		if res.Runtime, err = p.Runtime.Status(ctx, id); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (p *PaneTools) Close(ctx context.Context, actor core.Actor, args paneByArgs) (PaneCloseResult, error) {
	id, err := p.needPaneRuntime(args.Pane)
	if err != nil {
		return PaneCloseResult{}, err
	}
	if err := p.Runtime.Close(ctx, id); err != nil {
		return PaneCloseResult{}, err
	}
	res := PaneCloseResult{PaneID: id, Closed: true}
	if p.store != nil {
		res.Pane, _, _ = p.store.Patch(data.PatchInput{Ref: paneRef(id), Fields: map[string]any{"runStatus": "dead"}}, agentActor(actor, args.By))
	}
	return res, nil
}

func (p *PaneTools) applyState(actor core.Actor, args paneStateOpArgs) (PaneStateResult, error) {
	state := ""
	if args.State == data.PaneStateDeprecated {
		state = data.PaneStateDeprecated
	}
	return p.setPaneState(agentActor(actor, args.By), args.Pane, state)
}

func (p *PaneTools) setPaneState(actor core.Actor, paneID, state string) (PaneStateResult, error) {
	if p.store == nil {
		return PaneStateResult{}, errors.New("no store configured")
	}
	if paneID = strings.TrimSpace(paneID); paneID == "" {
		return PaneStateResult{}, errors.New("pane is required")
	}
	rec, _, err := p.store.Patch(data.PatchInput{Ref: paneRef(paneID), Fields: map[string]any{data.FieldPaneState: state}}, actor)
	if err != nil {
		return PaneStateResult{}, err
	}
	return PaneStateResult{Pane: *rec}, nil
}

func (p *PaneTools) deprecatedNotice(paneID string) string {
	pane := lookupContentPane(p.store, paneID)
	if pane == nil || !data.IsPaneDeprecated(*pane) {
		return ""
	}
	notice := "pane " + paneID + " is deprecated"
	if rels, err := p.store.Related(pane.Ref(), data.RelContinues, data.Incoming); err == nil && len(rels) > 0 {
		notice += "; pane " + rels[len(rels)-1].From.ID + " continues its work"
	}
	return notice
}

func (p *PaneTools) HandoffRefresh(ctx context.Context, actor core.Actor, args PaneHandoffRefreshArgs) (HandoffResult, error) {
	if p.Handoffs == nil {
		return HandoffResult{}, errors.New("pane.handoff.refresh: no handoff refresher configured")
	}
	return p.Handoffs.Refresh(ctx, agentActor(actor, args.By), args.Pane, HandoffIfStale)
}

func (p *PaneTools) Rotate(ctx context.Context, actor core.Actor, args paneRotateArgs) (PaneRotateResult, error) {
	if p.store == nil || p.Handoffs == nil {
		return PaneRotateResult{}, errors.New("no store configured")
	}
	oldID := strings.TrimSpace(args.Pane)
	if oldID == "" {
		return PaneRotateResult{}, errors.New("pane is required")
	}
	act := agentActor(actor, args.By)
	old, err := p.store.Get(paneRef(oldID))
	if err != nil {
		return PaneRotateResult{}, err
	}
	res, mode := PaneRotateResult{OldPane: *old}, HandoffIfStale
	if args.NoRefresh {
		mode = HandoffEnsure
	}
	if res.Handoff, err = p.Handoffs.Refresh(ctx, act, oldID, mode); err != nil {
		return res, err
	}
	wasDeprecated := data.IsPaneDeprecated(*old)
	dep, err := p.setPaneState(act, oldID, data.PaneStateDeprecated)
	if err != nil {
		return res, err
	}
	res.OldPane = dep.Pane
	lanes := p.claimingLanes(old.Ref())
	spawn := PaneSpawnArgs{
		Title: firstTrim(args.Title, old.Text("title")), Harness: firstTrim(args.Harness, old.Text("harness")),
		Cwd: old.Text("cwd"), Task: refFieldID(old, "task"), Cols: args.Cols, Rows: args.Rows,
		NoLaunch: args.NoLaunch, OnDone: args.OnDone, By: args.By, Prompt: RotatePrompt(*old, res.Handoff.Path, args.Prompt),
	}
	if len(lanes) > 0 {
		spawn.Lane = lanes[0].ID
	}
	res.Prompt = spawn.Prompt
	res.Spawn, err = p.Spawn(ctx, actor, spawn)
	res.NewPane = res.Spawn.Pane
	if res.NewPane.ID == "" {
		if !wasDeprecated {
			if back, uerr := p.setPaneState(act, oldID, ""); uerr == nil {
				res.OldPane = back.Pane
			}
		}
		return res, err
	}
	spawnErr, newRef := err, res.NewPane.Ref()
	for _, lane := range lanes[min(1, len(lanes)):] {
		_, _, _ = p.store.Relate(data.RelateInput{From: lane, Kind: data.RelClaim, To: newRef}, act)
	}
	if res.Continues, _, err = p.store.Relate(data.RelateInput{From: newRef, Kind: data.RelContinues, To: old.Ref()}, act); err != nil {
		return res, err
	}
	if doc := res.Handoff.Document; doc != nil {
		if res.Document, _, err = p.store.Relate(data.RelateInput{From: newRef, Kind: data.RelHandoff, To: doc.Ref()}, act); err != nil {
			return res, err
		}
	}
	return res, spawnErr
}

func (p *PaneTools) claimingLanes(pane core.Ref) (open []core.Ref) {
	if rels, err := p.store.Related(pane, data.RelClaim, data.Incoming); err == nil {
		for _, rel := range rels {
			if rel.From.Kind == data.KindLane {
				if lane, err := p.store.Get(rel.From); err == nil && data.LaneProgressOf(*lane).IsOpen() {
					open = append(open, rel.From)
				}
			}
		}
	}
	return open
}

func RotatePrompt(old data.Record, handoffPath, extra string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are continuing the work of pane %s", old.ID)
	if t := strings.TrimSpace(old.Text("title")); t != "" {
		fmt.Fprintf(&b, " (%q)", t)
	}
	fmt.Fprintf(&b, ", which has been retired. Read its handoff document first: %s . It holds the goal, the current state, the decisions made and the next steps. Then carry on from its next steps; ask only if the handoff leaves something undecided.", handoffPath)
	if extra = strings.TrimSpace(extra); extra != "" {
		b.WriteString("\n\n" + extra)
	}
	return b.String()
}

func (p *PaneSearchTools) Search(args paneSearchArgs) (*panesearch.SearchResult, error) {
	if p == nil || p.store == nil {
		return nil, errors.New("store is nil")
	}
	src, ok := panesearch.NormalizeSource(args.Source)
	if !ok {
		return nil, fmt.Errorf("invalid source %q (want all, scrollback, chat, or records)", args.Source)
	}
	modes := map[string]traits.MatchMode{"": traits.MatchSubstring, "substring": traits.MatchSubstring, "fuzzy": traits.MatchFuzzy, "regex": traits.MatchRegex}
	mode, ok := modes[strings.ToLower(strings.TrimSpace(args.Mode))]
	if !ok {
		return nil, fmt.Errorf("invalid mode %q (want substring, fuzzy, or regex)", args.Mode)
	}
	opts := panesearch.BuildOptions{
		IncludeArchived: args.IncludeArchived, IncludeTranscripts: boolOr(args.IncludeTranscripts, true),
		MaxLogBytes: panesearch.DefaultMaxLogBytes, HomeDir: p.HomeDir, Cache: p.cache,
	}
	if p.LiveData != nil {
		live := p.LiveData()
		opts.Frames, opts.Turns, opts.TranscriptPaths, opts.SessionIDs = live.Frames, live.Turns, live.TranscriptPaths, live.SessionIDs
	}
	docs, err := panesearch.BuildDocuments(p.store, opts)
	if err != nil {
		return nil, err
	}
	res := panesearch.Search(docs, args.Query, panesearch.SearchOptions{Source: src, Mode: mode, Limit: max(0, args.Limit), MaxSnippets: 6})
	return &res, nil
}
