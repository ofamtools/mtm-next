package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"ofam.dev/mtm-next/contextitems"
	"ofam.dev/mtm-next/daemon"
	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/terminal"
)

const mcpUsage = "usage: mtm-next mcp serve [--db PATH] [--live|--demo|--snapshot] [--config-dir DIR] [--socket PATH]"

func runMCP(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New(mcpUsage)
	}
	switch name, rest := args[0], args[1:]; name {
	case "serve":
		return runMCPServe(ctx, rest, stdin, stdout)
	case "help", "-h", "--help":
		_, err := fmt.Fprintln(stdout, mcpUsage)
		return err
	default:
		return fmt.Errorf("unknown mcp subcommand %q\n%s", name, mcpUsage)
	}
}

func runMCPServe(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	flags := flag.NewFlagSet("mtm-next mcp serve", flag.ContinueOnError)
	flags.SetOutput(stdout)
	var db databaseFlags
	db.register(flags)
	socket := flags.String("socket", "", "daemon socket path for live pane verbs")
	if err := flags.Parse(args); err != nil {
		return ignoreHelp(err)
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("mtm-next mcp serve: unexpected argument %q", flags.Arg(0))
	}
	cfgDir := db.configDirectory()
	cfg, err := config.New(cfgDir)
	if err != nil {
		return err
	}
	resolution, err := db.resolve(cfg)
	if err != nil {
		return err
	}
	defer resolution.Cleanup()
	if err := prepareDatabaseDirectory(resolution); err != nil {
		return err
	}
	store, err := records.OpenStore(resolution.Path)
	if err != nil {
		return err
	}
	defer store.Close()
	if store != nil {
		_, _ = contextitems.LoadRules(cfgDir, store.Registry())
	}
	rec := records.New(store)
	term := terminal.New(terminal.NewDaemonClient(*socket), terminal.WithPaneRecords(rec.Reader()))
	launcher := terminal.NewPaneLauncher(*socket).WithPaneRecords(rec.Reader())
	ctrl := &terminalPaneControl{term: term, launcher: launcher, daemon: daemon.NewClient(*socket), store: store, configDir: cfgDir}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg,
		subsystems.WithPaneHost(term),
		subsystems.WithDatabasePath(resolution.Path),
		subsystems.WithPaneControl(ctrl),
		withAIToolsLaunch(store, cfgDir),
		subsystems.WithPaneOpsBridge(newHostPaneOpsBridge(store, nil, nil)),
		subsystems.WithAgentCatalogBridge(newHostAgentCatalogBridge(cfgDir)),
		subsystems.WithContextBridge(newHostContextBridge(store, cfgDir, ctrl)),
	)

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	err = proto.Serving().ServeStdio(ctx, stdin, stdout)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// newDaemonMCPHandler mounts subsystems/serving as the daemon's unified HTTP
// handler for MCP (/mcp, /mcp/{paneID}), Review Decks, Living Checklists,
// and /health.
func newDaemonMCPHandler(deps panehost.MCPHostDeps) http.Handler {
	cfg, err := config.New(deps.ConfigDir)
	if err != nil {
		cfg, _ = config.New("")
	}
	if deps.Store != nil {
		_, _ = contextitems.LoadRules(deps.ConfigDir, deps.Store.Registry())
	}
	dbPath := ""
	if deps.Store != nil {
		dbPath = deps.Store.DBPath()
	}
	ctrl := &hostPaneControl{deps: deps}
	proto := subsystems.NewConfiguredPrototype(deps.Store, nil, cfg,
		subsystems.WithDatabasePath(dbPath),
		subsystems.WithPaneControl(ctrl),
		withAIToolsLaunch(deps.Store, deps.ConfigDir),
		subsystems.WithPaneOpsBridge(newHostPaneOpsBridge(deps.Store, deps.PaneSearchLiveData, deps.Handoffs)),
		subsystems.WithAgentCatalogBridge(newHostAgentCatalogBridge(deps.ConfigDir)),
		subsystems.WithContextBridge(newHostContextBridge(deps.Store, deps.ConfigDir, ctrl)),
	)
	return proto.Serving().Handler()
}

func withAIToolsLaunch(store *data.Store, configDir string) subsystems.PrototypeOption {
	return subsystems.WithAIToolsLaunchResolver(func(id, model string) ([]string, map[string]string, string, error) {
		return daemon.ResolveHarnessModelCommand(store, configDir, id, model)
	})
}

// hostPaneControl adapts daemon panehost.MCPHostDeps to subsystems.PaneControl
// and subsystems.MailNotifier.
type hostPaneControl struct {
	deps panehost.MCPHostDeps
}

func (h *hostPaneControl) SpawnPane(ctx context.Context, req subsystems.PaneSpawnRequest) (subsystems.PaneSpawnOutcome, error) {
	if h.deps.Runtime == nil {
		return subsystems.PaneSpawnOutcome{}, errors.New("live daemon runtime not available")
	}
	mcpURL := ""
	if h.deps.MCPURL != nil {
		mcpURL = h.deps.MCPURL(req.PaneID)
	}
	cmdStr, launchEnv, promptInCmd, err := h.resolveLaunch(req.Harness, req.Model, mcpURL, req.PaneID, req.Cmd, req.Prompt)
	if err != nil {
		return subsystems.PaneSpawnOutcome{}, err
	}
	maps.Copy(launchEnv, req.Env)
	launchEnv[panehost.EnvPaneID] = req.PaneID
	if req.TaskID != "" {
		launchEnv[panehost.EnvTaskID] = req.TaskID
	}
	openReq := panehost.PaneOpenRequest{
		ID:   req.PaneID,
		Cmd:  cmdStr,
		Cwd:  req.Cwd,
		Cols: cmp.Or(req.Cols, 120),
		Rows: cmp.Or(req.Rows, 36),
		Env:  launchEnv,
	}
	if err := h.deps.Runtime.Open(ctx, openReq); err != nil {
		return subsystems.PaneSpawnOutcome{}, err
	}
	out := subsystems.PaneSpawnOutcome{Command: cmdStr, Prompt: req.Prompt}
	if !req.OnDone.Empty() {
		cb, ok := h.deps.Runtime.(panehost.PaneCallbackRuntime)
		if !ok {
			return out, errors.New("onDone: runtime does not support callbacks")
		}
		err := cb.RegisterOnDone(ctx, req.PaneID, panehost.PaneOnDone{
			Persistent: req.OnDone.Persistent,
			Command:    req.OnDone.Command,
			Webhook:    req.OnDone.Webhook,
			Headers:    req.OnDone.Headers,
			TimeoutSec: req.OnDone.TimeoutSec,
			NotifyPane: req.OnDone.NotifyPane,
		})
		if err != nil {
			return out, fmt.Errorf("onDone: %w", err)
		}
		out.OnDoneRegistered = true
	}
	if strings.TrimSpace(req.Prompt) != "" && !promptInCmd {
		return out, h.deliverInitialPrompt(ctx, req.PaneID, req.Harness, req.Prompt)
	}
	return out, nil
}

func (h *hostPaneControl) resolveLaunch(harnessID, model, mcpURL, paneID, customCmd, prompt string) (string, map[string]string, bool, error) {
	launchEnv := map[string]string{}
	if h.deps.ResolveLaunchWithModel != nil {
		spec, err := h.deps.ResolveLaunchWithModel(harnessID, model, mcpURL, paneID, customCmd, prompt)
		if err != nil {
			return "", nil, false, err
		}
		maps.Copy(launchEnv, spec.Env)
		return cmp.Or(spec.Cmd, customCmd), launchEnv, spec.PromptDeliveredInCmd, nil
	}
	if h.deps.ResolveLaunchWithPrompt != nil {
		spec, err := h.deps.ResolveLaunchWithPrompt(harnessID, mcpURL, paneID, customCmd, prompt)
		if err != nil {
			return "", nil, false, err
		}
		maps.Copy(launchEnv, spec.Env)
		return cmp.Or(spec.Cmd, customCmd), launchEnv, spec.PromptDeliveredInCmd, nil
	}
	if h.deps.ResolveLaunch != nil {
		cmd, env, err := h.deps.ResolveLaunch(harnessID, mcpURL, paneID, customCmd)
		if err != nil {
			return "", nil, false, err
		}
		maps.Copy(launchEnv, env)
		return cmp.Or(cmd, customCmd), launchEnv, false, nil
	}
	return customCmd, launchEnv, false, nil
}

func (h *hostPaneControl) deliverInitialPrompt(ctx context.Context, paneID, harnessID, prompt string) error {
	deadline := time.Now().Add(150 * time.Millisecond)
	for {
		if snap, found, err := h.deps.Runtime.Snapshot(ctx, paneID); err == nil && found && hasNonBlankLine(snap.Plain) {
			return h.deliver(ctx, paneID, harnessID, prompt)
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return h.deliver(ctx, paneID, harnessID, prompt)
		}
		select {
		case <-time.After(min(25*time.Millisecond, rem)):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (h *hostPaneControl) deliver(ctx context.Context, paneID, harnessID, text string) error {
	write := func(b []byte) error { return h.deps.Runtime.Write(ctx, paneID, b) }
	if h.deps.Deliver == nil {
		return write([]byte(text + "\r"))
	}
	return h.deps.Deliver(ctx, harnessID, text, write)
}

func hasNonBlankLine(lines []string) bool {
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			return true
		}
	}
	return false
}

func (h *hostPaneControl) SnapshotPane(ctx context.Context, paneID string, lines int) (subsystems.PaneSnapshotData, error) {
	if h.deps.Runtime == nil {
		return subsystems.PaneSnapshotData{}, errors.New("live daemon runtime not available")
	}
	snap, found, err := h.deps.Runtime.Snapshot(ctx, paneID)
	if err != nil {
		return subsystems.PaneSnapshotData{}, err
	}
	plain := snap.Plain
	if lines > 0 && len(plain) > lines {
		plain = plain[len(plain)-lines:]
	}
	return subsystems.PaneSnapshotData{
		Found: found, Lines: plain, Cols: snap.Cols, Rows: snap.Rows,
		Exited: snap.Exited, ExitCode: snap.ExitCode,
	}, nil
}

func (h *hostPaneControl) SendPane(ctx context.Context, paneID, text string, enter bool) (int, error) {
	if h.deps.Runtime == nil {
		return 0, errors.New("live daemon runtime not available")
	}
	sent := len(text)
	if enter {
		return sent + 1, h.deliver(ctx, paneID, "", text)
	}
	return sent, h.deps.Runtime.Write(ctx, paneID, []byte(text))
}

func (h *hostPaneControl) PaneStatus(ctx context.Context, paneID string) (subsystems.PaneLiveInfo, error) {
	if h.deps.Runtime == nil {
		return subsystems.PaneLiveInfo{}, nil
	}
	st, err := h.deps.Runtime.Status(ctx, paneID)
	if err != nil {
		return subsystems.PaneLiveInfo{}, err
	}
	return subsystems.PaneLiveInfo{
		Live: st.Live, Exited: st.Exited, ExitCode: st.ExitCode,
		Cols: st.Cols, Rows: st.Rows, Cmd: st.Cmd, Cwd: st.Cwd,
		HookState: st.HookState, PendingCount: st.PendingCount, MCPURL: st.MCPURL,
	}, nil
}

func (h *hostPaneControl) ClosePane(ctx context.Context, paneID string) error {
	if h.deps.Runtime == nil {
		return errors.New("live daemon runtime not available")
	}
	return h.deps.Runtime.Close(ctx, paneID)
}

func (h *hostPaneControl) NotifyMail(ctx context.Context, notice subsystems.MailNoticeData) error {
	n, ok := h.deps.Runtime.(panehost.MailNotifyRuntime)
	if !ok {
		return errors.New("no live daemon runtime; message recorded only")
	}
	return n.NotifyMail(ctx, panehost.MailNotice{
		MessageID: notice.MessageID,
		FromPane:  notice.FromPane,
		ToPane:    notice.ToPane,
		Lane:      notice.Lane,
		Thread:    notice.Thread,
		MsgKind:   notice.MsgKind,
		Subject:   notice.Subject,
	})
}

// terminalPaneControl adapts subsystems/terminal (Unix socket client) to
// subsystems.PaneControl for `mtm-next mcp serve` stdio runs.
type terminalPaneControl struct {
	term      *terminal.Terminal
	launcher  *terminal.PaneLauncher
	daemon    *daemon.Client
	store     *data.Store
	configDir string
}

func (t *terminalPaneControl) SpawnPane(ctx context.Context, req subsystems.PaneSpawnRequest) (subsystems.PaneSpawnOutcome, error) {
	mcpURL := ""
	if status, err := t.daemon.Status(ctx); err == nil && status.MCPURL != "" {
		mcpURL = status.MCPURL + "/mcp/" + url.PathEscape(req.PaneID)
	}
	cmd, env, delivered, err := daemon.ResolveHarnessLaunchWithModel(t.store, t.configDir, req.Harness, req.Model, mcpURL, req.PaneID, req.Cmd, req.Prompt)
	if err != nil {
		return subsystems.PaneSpawnOutcome{}, err
	}
	if env == nil {
		env = make(map[string]string)
	}
	maps.Copy(env, req.Env)
	spec := terminal.PaneLaunch{
		ID: req.PaneID, Harness: req.Harness, Cwd: req.Cwd, Env: env,
	}
	if cmd != "" {
		spec = spec.WithCommand(stdioPaneArgv(cmd, req.Harness, req.Cmd))
	}
	if err := t.launcher.Launch(spec); err != nil {
		return subsystems.PaneSpawnOutcome{}, err
	}
	out := subsystems.PaneSpawnOutcome{Command: cmd, Prompt: req.Prompt}
	if !delivered && strings.TrimSpace(req.Prompt) != "" {
		return out, daemon.PromptDelivery(t.configDir)(ctx, req.Harness, req.Prompt, func(data []byte) error {
			return t.term.Send(req.PaneID, string(data))
		})
	}
	return out, nil
}

// A resolver fallback is a literal executable name. Launching it directly
// keeps the pane launcher's executable lookup and argv quoting.
func stdioPaneArgv(command, harnessID, customCommand string) []string {
	if strings.TrimSpace(customCommand) == "" && command == strings.ToLower(strings.TrimSpace(harnessID)) {
		return []string{command}
	}
	return []string{"/bin/sh", "-c", command}
}

func (t *terminalPaneControl) SnapshotPane(_ context.Context, paneID string, lines int) (subsystems.PaneSnapshotData, error) {
	buf, err := t.term.Snapshot(paneID, lines)
	if err != nil {
		return subsystems.PaneSnapshotData{}, err
	}
	return subsystems.PaneSnapshotData{
		Found: true, Lines: buf.Lines(), Cols: buf.Size().Width, Rows: buf.Size().Height,
	}, nil
}

func (t *terminalPaneControl) SendPane(_ context.Context, paneID, text string, enter bool) (int, error) {
	payload := text
	if enter {
		payload += "\r"
	}
	return len(payload), t.term.Send(paneID, payload)
}

func (t *terminalPaneControl) PaneStatus(_ context.Context, paneID string) (subsystems.PaneLiveInfo, error) {
	st, err := t.term.Status(paneID)
	if err != nil {
		return subsystems.PaneLiveInfo{}, err
	}
	return subsystems.PaneLiveInfo{
		Live: st.Running, Exited: !st.Running, ExitCode: st.ExitCode,
		Cols: st.Size.Width, Rows: st.Size.Height, HookState: st.HookState,
	}, nil
}

func (t *terminalPaneControl) ClosePane(_ context.Context, paneID string) error {
	return t.term.Close(paneID)
}
