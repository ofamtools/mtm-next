package mcpui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	agentcfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/ochazuke/core"
)

// Pane orchestration MCP tool names.
const (
	ToolPaneSpawn    = "pane.spawn"
	ToolPaneSnapshot = "pane.snapshot"
	ToolPaneSend     = "pane.send"
	ToolPaneStatus   = "pane.status"
	ToolPaneClose    = "pane.close"
)

// Shared pane host contracts defined in panehost.
type (
	PaneOpenRequest     = panehost.PaneOpenRequest
	PaneSnapshot        = panehost.PaneSnapshot
	PaneLiveStatus      = panehost.PaneLiveStatus
	PaneRuntime         = panehost.PaneRuntime
	PaneOnDone          = panehost.PaneOnDone
	PaneCallbackRuntime = panehost.PaneCallbackRuntime
	PaneLaunchSpec      = panehost.PaneLaunchSpec
)

// NewHTTPHandlerFromHost constructs an HTTP MCP handler wired to daemon-owned
// host dependencies without requiring the daemon package to import mcpui.
func NewHTTPHandlerFromHost(deps panehost.MCPHostDeps) http.Handler {
	box := NewToolbox(deps.Store, nil)
	box.ConfigAccess = deps.ConfigAccess
	// The extraction rules' kinds join context's contextKind choices, as in
	// the TUI and the CLI (a file that does not load leaves the bundled rules).
	if deps.Store != nil {
		_, _ = LoadContextRules(deps.ConfigDir, deps.Store.Registry())
	}
	box.RefreshSchemas = deps.RefreshSchemas
	box.ActiveTurn = deps.ActiveTurn
	if box.PaneSearch != nil {
		box.PaneSearch.LiveData = deps.PaneSearchLiveData
	}
	if box.Panes != nil {
		box.Panes.Runtime = deps.Runtime
		box.Panes.Handoffs = deps.Handoffs
		box.Panes.ResolveLaunch = deps.ResolveLaunch
		box.Panes.Deliver = deps.Deliver
		box.Panes.ConfigDir = deps.ConfigDir
		box.Panes.ResolveLaunchWithPrompt = deps.ResolveLaunchWithPrompt
		box.Panes.MCPURL = deps.MCPURL
	}
	return NewHTTPHandlerWithToolbox(box)
}

// PaneTools serves pane.spawn, pane.snapshot, pane.send, pane.status, and
// pane.close over a data.Store and optional live PaneRuntime.
type PaneTools struct {
	store                   *data.Store
	Runtime                 PaneRuntime
	ResolveLaunch           func(harnessID, mcpURL, paneID, customCmd string) (string, map[string]string, error)
	ResolveLaunchWithPrompt func(harnessID, mcpURL, paneID, customCmd, prompt string) (PaneLaunchSpec, error)
	MCPURL                  func(paneID string) string
	// Deliver submits text to a pane's harness through write (the daemon
	// wires harness.DeliverPrompt with that harness's delivery data, see
	// daemon.PromptDelivery). Nil falls back to one raw text+"\r" write.
	Deliver func(ctx context.Context, harnessID, text string, write func([]byte) error) error
	// Handoffs keeps the panes' rolling handoff documents; wired by the host
	// daemon or CLI runtime.
	Handoffs HandoffRefresher
	// ConfigDir holds settings.json, read for the agents.promptContext set
	// a spawn prompt carries; empty gives the defaults.
	ConfigDir string
}

// NewPaneTools returns pane orchestration tools over store.
func NewPaneTools(store *data.Store) *PaneTools {
	return &PaneTools{store: store}
}

// PaneSpawnArgs are the arguments of pane.spawn.
type PaneSpawnArgs struct {
	ID        string `json:"id,omitempty"`
	Title     string `json:"title,omitempty"`
	Harness   string `json:"harness,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
	Project   string `json:"project,omitempty"`
	Task      string `json:"task,omitempty"`
	Lane      string `json:"lane,omitempty"`
	Directory string `json:"directory,omitempty"`
	Cmd       string `json:"cmd,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
	// PromptContext overrides the agents.promptContext set for this spawn
	// ("official+pinned+starred", "official", "none", ...).
	PromptContext string            `json:"promptContext,omitempty"`
	Cols          int               `json:"cols,omitempty"`
	Rows          int               `json:"rows,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	NoLaunch      bool              `json:"noLaunch,omitempty"`
	OnDone        *PaneOnDone       `json:"onDone,omitempty"`
	By            string            `json:"by,omitempty"`
}

// PaneSpawnResult is returned by pane.spawn.
type PaneSpawnResult struct {
	Pane      data.Record    `json:"pane"`
	LaneClaim *data.Relation `json:"laneClaim,omitempty"`
	DirRel    *data.Relation `json:"directoryRelation,omitempty"`
	Spawned   bool           `json:"spawned"`
	Command   string         `json:"command,omitempty"`
	Cwd       string         `json:"cwd,omitempty"`
	OnDone    bool           `json:"onDoneRegistered,omitempty"`
	// Prompt is the prompt delivered: the given one with its prompt context.
	Prompt string `json:"prompt,omitempty"`
}

// PaneSnapshotArgs are the arguments of pane.snapshot.
type PaneSnapshotArgs struct {
	Pane  string `json:"pane"`
	Lines int    `json:"lines,omitempty"`
}

// PaneSnapshotResult is returned by pane.snapshot.
type PaneSnapshotResult struct {
	PaneID   string   `json:"paneId"`
	Found    bool     `json:"found"`
	Lines    []string `json:"lines"`
	Cols     int      `json:"cols,omitempty"`
	Rows     int      `json:"rows,omitempty"`
	Exited   bool     `json:"exited,omitempty"`
	ExitCode int      `json:"exitCode,omitempty"`
}

// PaneSendArgs are the arguments of pane.send.
type PaneSendArgs struct {
	Pane  string `json:"pane"`
	Text  string `json:"text"`
	Enter *bool  `json:"enter,omitempty"`
}

// PaneSendResult is returned by pane.send.
type PaneSendResult struct {
	PaneID string `json:"paneId"`
	Sent   int    `json:"sent"`
	// Notice warns, without blocking the send, that the pane is deprecated.
	Notice string `json:"notice,omitempty"`
}

// PaneStatusArgs are the arguments of pane.status.
type PaneStatusArgs struct {
	Pane string `json:"pane"`
}

// PaneStatusResult is returned by pane.status.
type PaneStatusResult struct {
	Pane    *data.Record   `json:"pane,omitempty"`
	Runtime PaneLiveStatus `json:"runtime"`
	Lanes   []data.Record  `json:"lanes,omitempty"`
	Task    *data.Record   `json:"task,omitempty"`
}

// PaneCloseArgs are the arguments of pane.close.
type PaneCloseArgs struct {
	Pane string `json:"pane"`
	By   string `json:"by,omitempty"`
}

// PaneCloseResult is returned by pane.close.
type PaneCloseResult struct {
	PaneID string       `json:"paneId"`
	Closed bool         `json:"closed"`
	Pane   *data.Record `json:"pane,omitempty"`
}

// Call dispatches one pane.* tool call via the unified Dispatcher.
func (p *PaneTools) Call(ctx context.Context, actor core.Actor, name string, raw json.RawMessage) (any, error) {
	return (&Toolbox{Panes: p, Getenv: func(string) string { return "" }}).Call(ctx, actor, name, raw)
}

// Spawn creates a pane record, wires task/project/lane/directory associations,
// and starts a live PTY session via Runtime (unless NoLaunch is true).
func (p *PaneTools) Spawn(ctx context.Context, actor core.Actor, args PaneSpawnArgs) (PaneSpawnResult, error) {
	if p.store == nil {
		return PaneSpawnResult{}, errors.New("pane.spawn: no store configured")
	}
	act := agentActor(actor, args.By)

	harnessID := strings.TrimSpace(args.Harness)
	if harnessID == "" {
		harnessID = "zsh"
	}
	taskID := strings.TrimSpace(args.Task)
	projectID := strings.TrimSpace(args.Project)
	laneID := strings.TrimSpace(args.Lane)
	cwd := strings.TrimSpace(args.Cwd)
	dirPath := strings.TrimSpace(args.Directory)

	// Inherit task/worktree from lane when provided.
	var laneRec *data.Record
	if laneID != "" {
		rec, err := p.store.Get(core.Ref{Kind: data.KindLane, ID: laneID})
		if err != nil {
			return PaneSpawnResult{}, fmt.Errorf("pane.spawn: lane %q: %w", laneID, err)
		}
		laneRec = rec
		if taskID == "" && projectID == "" {
			if tRef, ok := rec.RefField("task"); ok && tRef.Kind == data.KindTask && tRef.ID != "" {
				taskID = tRef.ID
			}
		}
		if cwd == "" {
			if wt := strings.TrimSpace(rec.Text("worktree")); wt != "" {
				cwd = wt
			}
		}
	}

	effectiveTaskID := taskID
	if effectiveTaskID == "" {
		effectiveTaskID = projectID
	}

	// Inherit cwd from task or its root project's defaultDir / directory relation.
	if cwd == "" && effectiveTaskID != "" {
		cwd = p.resolveProjectCwd(effectiveTaskID)
	}
	if cwd == "" && dirPath != "" {
		cwd = dirPath
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}

	title := strings.TrimSpace(args.Title)
	if title == "" {
		if laneRec != nil {
			if lt := strings.TrimSpace(laneRec.Text("title")); lt != "" {
				title = harnessID + ": " + lt
			}
		}
		if title == "" {
			title = harnessID
		}
	}

	fields := map[string]any{
		"title":     title,
		"harness":   harnessID,
		"cwd":       cwd,
		"runStatus": "running",
	}
	if effectiveTaskID != "" {
		fields["task"] = core.Ref{Kind: data.KindTask, ID: effectiveTaskID}
	}
	if args.NoLaunch {
		fields["runStatus"] = "idle"
	}

	rec, _, err := p.store.Create(data.CreateInput{
		ID:     strings.TrimSpace(args.ID),
		Kind:   data.KindPane,
		Fields: fields,
	}, act)
	if err != nil {
		return PaneSpawnResult{}, fmt.Errorf("pane.spawn: create pane: %w", err)
	}

	res := PaneSpawnResult{Pane: *rec, Cwd: cwd}
	args.Prompt = p.withPromptContext(args, cmp.Or(projectID, effectiveTaskID))
	res.Prompt = args.Prompt

	// Relate directory if specified.
	if dirPath != "" {
		rel, _, err := p.store.Relate(data.RelateInput{
			From: rec.Ref(),
			Kind: data.RelDirectory,
			To:   core.Ref{Kind: "directory", ID: dirPath},
		}, act)
		if err != nil {
			return res, fmt.Errorf("pane.spawn: relate directory: %w", err)
		}
		res.DirRel = rel
	}

	// Relate lane --claim--> pane (and attach task to lane if lane has none yet).
	if laneRec != nil {
		rel, _, err := p.store.Relate(data.RelateInput{
			From: laneRec.Ref(),
			Kind: data.RelClaim,
			To:   rec.Ref(),
		}, act)
		if err != nil {
			return res, fmt.Errorf("pane.spawn: claim pane on lane %s: %w", laneID, err)
		}
		res.LaneClaim = rel
		if effectiveTaskID != "" {
			if _, has := laneRec.RefField("task"); !has {
				_, _, _ = p.store.Patch(data.PatchInput{
					Ref:    laneRec.Ref(),
					Fields: map[string]any{"task": core.Ref{Kind: data.KindTask, ID: effectiveTaskID}},
				}, act)
			}
		}
	}

	if args.NoLaunch {
		return res, nil
	}
	if p.Runtime == nil {
		return res, errors.New("pane.spawn: live daemon runtime not available")
	}

	mcpURL := ""
	if p.MCPURL != nil {
		mcpURL = p.MCPURL(rec.ID)
	}
	cmdStr, launchEnv, promptDeliveredInCmd, err := p.resolveSpawnLaunch(harnessID, mcpURL, rec.ID, strings.TrimSpace(args.Cmd), args.Prompt)
	if err != nil {
		return res, fmt.Errorf("pane.spawn: resolve harness %q: %w", harnessID, err)
	}
	for k, v := range args.Env {
		launchEnv[k] = v
	}
	launchEnv[EnvPaneID] = rec.ID
	if effectiveTaskID != "" {
		launchEnv[EnvTaskID] = effectiveTaskID
	}

	cols, rows := args.Cols, args.Rows
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 36
	}
	if err := p.Runtime.Open(ctx, PaneOpenRequest{
		ID:   rec.ID,
		Cmd:  cmdStr,
		Cwd:  cwd,
		Cols: cols,
		Rows: rows,
		Env:  launchEnv,
	}); err != nil {
		return res, fmt.Errorf("pane.spawn: open PTY: %w", err)
	}
	res.Spawned = true
	res.Command = cmdStr
	if !args.OnDone.Empty() {
		cb, ok := p.Runtime.(PaneCallbackRuntime)
		if !ok {
			return res, errors.New("pane.spawn: onDone: runtime does not support callbacks")
		}
		if err := cb.RegisterOnDone(ctx, rec.ID, *args.OnDone); err != nil {
			return res, fmt.Errorf("pane.spawn: onDone: %w", err)
		}
		res.OnDone = true
	}
	if cmdStr != "" {
		if updated, _, err := p.store.Patch(data.PatchInput{
			Ref:    rec.Ref(),
			Fields: map[string]any{"command": cmdStr},
		}, act); err == nil && updated != nil {
			res.Pane = *updated
		}
	}

	if strings.TrimSpace(args.Prompt) != "" && !promptDeliveredInCmd {
		if err := p.deliverInitialStdinPrompt(ctx, rec.ID, args.Prompt); err != nil {
			return res, err
		}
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
		cmdStr := customCmd
		if spec.Cmd != "" {
			cmdStr = spec.Cmd
		}
		for k, v := range spec.Env {
			launchEnv[k] = v
		}
		return cmdStr, launchEnv, spec.PromptDeliveredInCmd, nil
	}
	if p.ResolveLaunch != nil {
		resolvedCmd, hEnv, err := p.ResolveLaunch(harnessID, mcpURL, paneID, customCmd)
		if err != nil {
			return "", nil, false, err
		}
		cmdStr := customCmd
		if resolvedCmd != "" {
			cmdStr = resolvedCmd
		}
		for k, v := range hEnv {
			launchEnv[k] = v
		}
		return cmdStr, launchEnv, false, nil
	}
	return customCmd, launchEnv, false, nil
}

func (p *PaneTools) deliverInitialStdinPrompt(ctx context.Context, paneID, prompt string) error {
	// Wait briefly until the PTY shows initial output (shell/prompt ready) or
	// the bounded startup window elapses, then write the prompt.
	const (
		pollEvery = 25 * time.Millisecond
		maxWait   = 150 * time.Millisecond
	)
	deadline := time.Now().Add(maxWait)
	for {
		if snap, found, err := p.Runtime.Snapshot(ctx, paneID); err == nil && found && hasNonBlankLine(snap.Plain) {
			break
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		wait := min(pollEvery, remaining)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return p.deliverPrompt(ctx, paneID, prompt)
}

// deliverPrompt submits text to a live pane through p.Deliver, with the
// pane's harness.
func (p *PaneTools) deliverPrompt(ctx context.Context, paneID, text string) error {
	write := func(b []byte) error { return p.Runtime.Write(ctx, paneID, b) }
	if p.Deliver == nil {
		return write([]byte(text + "\r"))
	}
	hid := ""
	if p.store != nil {
		if rec, err := p.store.Get(core.Ref{Kind: data.KindPane, ID: paneID}); err == nil && rec != nil {
			hid = rec.Text("harness")
		}
	}
	return p.Deliver(ctx, hid, text, write)
}

func hasNonBlankLine(lines []string) bool {
	for _, ln := range lines {
		if strings.TrimSpace(ln) != "" {
			return true
		}
	}
	return false
}

func (p *PaneTools) resolveProjectCwd(taskID string) string {
	if p.store == nil || taskID == "" {
		return ""
	}
	checkIDs := []string{taskID}
	if rootID := p.store.RootProjectID(taskID); rootID != "" && rootID != taskID {
		checkIDs = append(checkIDs, rootID)
	}
	for _, id := range checkIDs {
		rec, err := p.store.Get(core.Ref{Kind: data.KindTask, ID: id})
		if err != nil || rec == nil {
			continue
		}
		if dir := strings.TrimSpace(rec.Text("defaultDir")); dir != "" {
			return dir
		}
		if rels, err := p.store.Related(rec.Ref(), data.RelDirectory, data.Outgoing); err == nil {
			for _, rel := range rels {
				if strings.TrimSpace(rel.To.ID) != "" {
					return strings.TrimSpace(rel.To.ID)
				}
			}
		}
	}
	return ""
}

// Snapshot reads the live terminal screen lines of pane.
func (p *PaneTools) Snapshot(ctx context.Context, args PaneSnapshotArgs) (PaneSnapshotResult, error) {
	id := strings.TrimSpace(args.Pane)
	if id == "" {
		return PaneSnapshotResult{}, errors.New("pane.snapshot: pane is required")
	}
	if p.Runtime == nil {
		return PaneSnapshotResult{}, errors.New("pane.snapshot: live daemon runtime not available")
	}
	snap, found, err := p.Runtime.Snapshot(ctx, id)
	if err != nil {
		return PaneSnapshotResult{}, err
	}
	lines := snap.Plain
	if args.Lines > 0 && len(lines) > args.Lines {
		lines = lines[len(lines)-args.Lines:]
	}
	return PaneSnapshotResult{
		PaneID:   id,
		Found:    found,
		Lines:    lines,
		Cols:     snap.Cols,
		Rows:     snap.Rows,
		Exited:   snap.Exited,
		ExitCode: snap.ExitCode,
	}, nil
}

// Send writes text (plus optional \r) to a live pane's PTY.
func (p *PaneTools) Send(ctx context.Context, args PaneSendArgs) (PaneSendResult, error) {
	id := strings.TrimSpace(args.Pane)
	if id == "" {
		return PaneSendResult{}, errors.New("pane.send: pane is required")
	}
	if p.Runtime == nil {
		return PaneSendResult{}, errors.New("pane.send: live daemon runtime not available")
	}
	payload := args.Text
	addEnter := args.Enter == nil || *args.Enter
	if addEnter {
		if err := p.deliverPrompt(ctx, id, args.Text); err != nil {
			return PaneSendResult{}, err
		}
		return PaneSendResult{PaneID: id, Sent: len(args.Text) + 1, Notice: p.deprecatedNotice(id)}, nil
	}
	if err := p.Runtime.Write(ctx, id, []byte(payload)); err != nil {
		return PaneSendResult{}, err
	}
	return PaneSendResult{PaneID: id, Sent: len(payload), Notice: p.deprecatedNotice(id)}, nil
}

// Status returns pane record, live PTY/hook status, linked task, and claiming lanes.
func (p *PaneTools) Status(ctx context.Context, args PaneStatusArgs) (PaneStatusResult, error) {
	id := strings.TrimSpace(args.Pane)
	if id == "" {
		return PaneStatusResult{}, errors.New("pane.status: pane is required")
	}
	res := PaneStatusResult{}
	if p.store != nil {
		if rec, err := p.store.Get(core.Ref{Kind: data.KindPane, ID: id}); err == nil && rec != nil {
			res.Pane = rec
			if tRef, ok := rec.RefField("task"); ok && tRef.Kind == data.KindTask && tRef.ID != "" {
				if tRec, err := p.store.Get(tRef); err == nil && tRec != nil {
					res.Task = tRec
				}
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
	}
	if p.Runtime != nil {
		st, err := p.Runtime.Status(ctx, id)
		if err != nil {
			return res, err
		}
		res.Runtime = st
	}
	return res, nil
}

// Close terminates a live PTY pane and marks its record dead.
func (p *PaneTools) Close(ctx context.Context, actor core.Actor, args PaneCloseArgs) (PaneCloseResult, error) {
	id := strings.TrimSpace(args.Pane)
	if id == "" {
		return PaneCloseResult{}, errors.New("pane.close: pane is required")
	}
	if p.Runtime == nil {
		return PaneCloseResult{}, errors.New("pane.close: live daemon runtime not available")
	}
	if err := p.Runtime.Close(ctx, id); err != nil {
		return PaneCloseResult{}, err
	}
	res := PaneCloseResult{PaneID: id, Closed: true}
	if p.store != nil {
		if updated, _, err := p.store.Patch(data.PatchInput{
			Ref:    core.Ref{Kind: data.KindPane, ID: id},
			Fields: map[string]any{"runStatus": "dead"},
		}, agentActor(actor, args.By)); err == nil && updated != nil {
			res.Pane = updated
		}
	}
	return res, nil
}

// withPromptContext runs a spawn prompt through the shared prompt-context
// composer for projectID: the spawn's own promptContext set, else the
// settings' (none when auto-inject is off).
func (p *PaneTools) withPromptContext(args PaneSpawnArgs, projectID string) string {
	if strings.TrimSpace(args.Prompt) == "" || p.store == nil {
		return args.Prompt
	}
	set := strings.TrimSpace(args.PromptContext)
	if set == "" {
		set = agentcfg.LoadPromptContextSet(p.ConfigDir)
	}
	out, err := p.store.WithPromptContext(args.Prompt, projectID, set)
	if err != nil {
		return args.Prompt
	}
	return out
}
