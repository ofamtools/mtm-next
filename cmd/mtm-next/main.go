package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"ofam.dev/mtm-next/daemon"
	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

type chordTimeoutMsg struct{ token uint64 }

type previewSettleMsg struct{ event values.SettleEvent }

type model struct {
	proto       *subsystems.Prototype
	screen      values.Screen
	frame       values.Frame
	target      values.RenderTarget
	dbMode      string
	lastEvt     string
	terminal    terminalHost
	initEffects []values.Effect
	upgradeReq  *upgradeRequest
	stats       *statsFeed
	storeWatch  *storeWatchFeed
	databases   *databaseManager
	session     *databaseSession
}

func newModel(proto *subsystems.Prototype, theme, dbMode string, overlay ...func(values.Screen) (values.Screen, error)) (model, error) {
	return newModelAt(proto, proto.StartupRoute(), theme, dbMode, overlay...)
}

// newModelAt opens the app on route.
func newModelAt(proto *subsystems.Prototype, route values.Route, theme, dbMode string, overlay ...func(values.Screen) (values.Screen, error)) (model, error) {
	var page values.Page
	var err error
	if proto.AsyncLoadEnabled() {
		page, err = proto.UI().OpenShell(route)
	} else {
		page, err = proto.UI().Open(route)
	}
	if err != nil {
		return model{}, err
	}
	target := values.RenderTarget{
		Surface: values.SurfaceTerminal,
		Theme:   theme,
		Size:    values.Size{Width: 120, Height: 34},
	}
	screen := proto.UI().Mount(page)
	for _, open := range overlay {
		screen, err = open(screen)
		if err != nil {
			return model{}, err
		}
	}
	return mountScreenModel(proto, screen, target, dbMode)
}

func mountModel(proto *subsystems.Prototype, page values.Page, target values.RenderTarget, dbMode string) (model, error) {
	return mountScreenModel(proto, proto.UI().Mount(page), target, dbMode)
}

func mountScreenModel(proto *subsystems.Prototype, screen values.Screen, target values.RenderTarget, dbMode string) (model, error) {
	screen, frame, effects, err := proto.Step(screen, values.LayoutEvent{}, target)
	if err != nil {
		return model{}, err
	}
	host := terminalHost{ctx: context.Background(), liveness: proto.PaneLive}
	var initEffects []values.Effect
	for _, effect := range effects {
		switch effect.Kind {
		case "pty.attach", "pty.detach", "pty.resize", "pty.send", "pty.spawn":
			host.enqueue(effect)
		case values.EffectPageLoad, values.EffectRegionLoad, values.EffectPreviewSettle:
			initEffects = append(initEffects, effect)
		}
	}
	return model{
		proto:       proto,
		screen:      screen,
		frame:       frame,
		target:      target,
		dbMode:      dbMode,
		lastEvt:     statusHelp(proto, dbMode, "ready", screen, nil),
		terminal:    host,
		initEffects: initEffects,
	}, nil
}

func (m model) Init() tea.Cmd {
	cmds := effectCmds(m.context(), m.proto, m.initEffects)
	for i, cmd := range cmds {
		cmds[i] = m.session.guard(cmd)
	}
	if m.terminal.live != nil || len(m.terminal.queue) > 0 || len(m.screen.MountedResources()) > 0 {
		cmds = append(cmds, func() tea.Msg { return terminalStartMsg{} })
	}
	if next := m.stats.next(); next != nil {
		cmds = append(cmds, next)
	}
	if next := m.storeWatch.next(); next != nil {
		cmds = append(cmds, next)
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if scoped, ok := msg.(databaseMessage); ok {
		if scoped.session != m.session {
			return m, nil
		}
		msg = scoped.message
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.target.Size = values.Size{Width: max(1, msg.Width), Height: max(1, msg.Height-1)}
		return m.step(values.LayoutEvent{}, "")

	case terminalStartMsg:
		return m.withCommands(nil)

	case terminalEffectMsg:
		return m.finishTerminalEffect(msg)

	case terminalTickMsg:
		cmd := m.terminal.readFrames(msg, m.screen)
		return m, m.session.guard(cmd)

	case terminalFrameMsg:
		return m.receiveTerminalFrames(msg)

	case systemStatsMsg:
		return m.receiveSystemStats(msg)

	case storeRevMsg:
		return m.receiveStoreRev(msg)

	case chordTimeoutMsg:
		return m.step(values.TimeoutEvent{Token: msg.token}, "timeout")

	case previewSettleMsg:
		return m.step(msg.event, "settle")

	case pageLoadedMsg:
		return m.step(msg.event, "")

	case installFinishedMsg:
		return m.step(msg.event, "")

	case regionLoadedMsg:
		return m.step(msg.event, "")

	case tea.KeyPressMsg:
		k := msg.Key()
		name := tea.KeyName(msg)
		return m.step(values.KeyEvent{Key: name, Text: k.Text}, name)

	case tea.PasteMsg:
		return m.step(values.PasteEvent{Text: msg.Content}, "paste")
	}
	return m, nil
}

func (m model) step(ev values.InputEvent, label string) (tea.Model, tea.Cmd) {
	cmds, quit := m.applyEvent(ev, label, nil)
	if quit {
		m.terminal.cancelTick()
		return m, tea.Quit
	}
	return m.withCommands(cmds)
}

func (m model) withCommands(cmds []tea.Cmd) (tea.Model, tea.Cmd) {
	m.terminal.reportLiveInput(m.screen, false)
	cmds = append(cmds, m.session.guard(m.terminal.effectCmd()), m.session.guard(m.terminal.tickCmd(m.screen)))
	return m, tea.Batch(cmds...)
}

func (m *model) applyEvent(ev values.InputEvent, label string, cmds []tea.Cmd) ([]tea.Cmd, bool) {
	next, frame, fx, err := m.proto.Step(m.screen, ev, m.target)
	if err != nil {
		m.lastEvt = "err: " + err.Error()
		return cmds, false
	}
	m.screen = next
	m.frame = frame
	m.terminal.reportLiveInput(m.screen, true)

	var fxNotes []string
	for _, e := range fx {
		switch e.Kind {
		case "quit":
			return cmds, true
		case values.EffectUpgrade:
			args := values.Args(e.Payload)
			m.upgradeReq = &upgradeRequest{
				Binary:     args.String("binary", "auto"),
				SkipDaemon: args.Bool("skipDaemon", false),
			}
			return cmds, true
		case subsystems.EffectDatabaseSwitch, subsystems.EffectDatabaseCutover:
			next, err := m.applyDatabaseEffect(e)
			cmds = append(cmds, next...)
			if err != nil {
				m.screen = m.screen.Notify(values.Toast{Message: err.Error(), Tone: "error"})
			}
			refreshed, paint, _, paintErr := m.proto.Step(m.screen, values.LayoutEvent{}, m.target)
			if paintErr == nil {
				m.screen, m.frame = refreshed, paint
			}
			m.lastEvt = statusHelp(m.proto, m.dbMode, e.Kind, m.screen, nil)
			return cmds, false
		case "pty.attach", "pty.detach", "pty.resize", "pty.send", "pty.spawn":
			if e.Kind == "pty.send" && !m.screen.AllowsTerminalSend(e.PaneID) {
				continue
			}
			m.terminal.enqueue(e)
			fxNotes = append(fxNotes, e.Kind)
		case "timeout":
			tok := e.Token
			cmds = append(cmds, m.session.tag(tea.Tick(time.Second, func(time.Time) tea.Msg {
				return chordTimeoutMsg{token: tok}
			})))
		case values.EffectPreviewSettle, values.EffectFilterSettle:
			settle := e.AsSettleEvent()
			cmds = append(cmds, m.session.tag(tea.Tick(e.Delay, func(time.Time) tea.Msg {
				return previewSettleMsg{event: settle}
			})))
			fxNotes = append(fxNotes, e.Kind)
		case values.EffectPageLoad:
			if cmd := pageLoadCmd(m.context(), m.proto, e); cmd != nil {
				cmds = append(cmds, m.session.guard(cmd))
			}
			fxNotes = append(fxNotes, e.Kind)
		case "ofam.install":
			cmds = append(cmds, m.session.guard(installCmd(m.context(), m.proto, e)))
		case subsystems.EffectShellRun:
			cmds = append(cmds, m.session.guard(shellCmd(m.context(), m.proto, e)))
			fxNotes = append(fxNotes, e.Kind)
		case values.EffectRegionLoad:
			if cmd := regionLoadCmd(m.context(), m.proto, e); cmd != nil {
				cmds = append(cmds, m.session.guard(cmd))
			}
			fxNotes = append(fxNotes, e.Kind)
		default:
			if e.PaneID != "" {
				fxNotes = append(fxNotes, fmt.Sprintf("%s(%s)", e.Kind, e.PaneID))
			} else {
				fxNotes = append(fxNotes, e.Kind)
			}
		}
	}
	if label != "" {
		m.lastEvt = statusHelp(m.proto, m.dbMode, label, m.screen, fxNotes)
	}
	return cmds, false
}

func statusHelp(proto *subsystems.Prototype, dbMode, keyLabel string, screen values.Screen, fxNotes []string) string {
	var parts []string
	for _, hint := range proto.Actions().StatusHints(screen) {
		parts = append(parts, hint.Key+":"+hint.Label)
	}
	parts = append(parts,
		"mtm-next["+dbMode+"]",
		"key="+keyLabel,
		fmt.Sprintf("Z=%d", screen.Top().Z()),
		"route="+screen.ActiveRoute().Key(),
	)
	if !screen.Chord().Idle() {
		parts = append(parts, "chord="+strings.Join(screen.Chord().Keys(), " "))
	}
	if len(fxNotes) > 0 {
		parts = append(parts, "fx="+strings.Join(fxNotes, ","))
	}
	parts = append(parts, "g p:Pages  ;:Act  ::Palette  ?:Help  ctrl+q:Quit")
	return strings.Join(parts, " │ ")
}

func (m model) View() tea.View {
	v := tea.NewView(m.frame.String() + "\n" + m.lastEvt)
	v.AltScreen = true
	v.Cursor = tea.NewCursor(m.frame.Cursor())
	return v
}

func seedDemo(proto *subsystems.Prototype) {
	rec := proto.Records()
	t1, _ := rec.Create("task", values.Map{"title": "Auth token refresh", "workStatus": "active", "priority": "P1", "description": "Rotate OAuth tokens cleanly before expiry"})
	t2, _ := rec.Create("task", values.Map{"title": "Build clean-room subsystems", "workStatus": "active", "priority": "P1", "description": "Encapsulated subsystems with SQLite paging, config JSON pages, and AI Tools Hub"})
	t3, _ := rec.Create("task", values.Map{"title": "Clean up stale worktrees", "workStatus": "open", "priority": "P3", "description": "Reclaim disk space after PR merges"})
	t4, _ := rec.Create("task", values.Map{"title": "Z-index modal isolation", "workStatus": "done", "priority": "P1", "description": "Top Z layer always traps focus & bindings"})

	l1, _ := rec.Create("lane", values.Map{"title": "Auth refactor lane", "laneStatus": "running", "branch": "feat/auth-refresh"})
	l2, _ := rec.Create("lane", values.Map{"title": "Subsystems parity lane", "laneStatus": "review", "branch": "refactor/encapsulated-subsystems-architecture"})
	l3, _ := rec.Create("lane", values.Map{"title": "AI Tools Hub lane", "laneStatus": "done", "branch": "feat/subsystems-ai-management"})
	p1, _ := rec.Create("pane", values.Map{"title": "Orchestrator", "runStatus": "running"})
	p2, _ := rec.Create("pane", values.Map{"title": "Codex Sol Worker", "runStatus": "idle"})

	_, _ = l1.Relate("track", t1.Ref())
	_, _ = l2.Relate("track", t2.Ref())
	_, _ = l3.Relate("track", t2.Ref())
	_, _ = l1.Relate("claim", p1.Ref())
	_, _ = l2.Relate("claim", p2.Ref())
	_, _ = proto.Messaging().Send(p2.Ref().ID, p1.Ref().ID, "note", "mtm-next ready: try g p pages, ; act picker, : palette, / filter, [ ] page tabs, PgUp/PgDn list paging, and ? help.", l2.Ref())
	_, _ = t3, t4
}

func runSmoke(m model) error {
	steps := []struct {
		label string
		event values.InputEvent
	}{
		{"j", values.KeyEvent{Key: "j", Text: "j"}},
		{"portal", values.CommandEvent{Command: values.Command{Verb: "app.openPortal"}}},
		{"explorer", values.CommandEvent{Command: values.Command{Verb: "app.openExplorer"}}},
		{"configs", values.CommandEvent{Command: values.Command{Verb: "route.open", Args: values.Args{"view": "configs"}}}},
		{"inbox", values.CommandEvent{Command: values.Command{Verb: "route.open", Args: values.Args{"view": "inbox"}}}},
		{"files", values.CommandEvent{Command: values.Command{Verb: "route.open", Args: values.Args{"view": "files"}}}},
		{"ai_tools", values.CommandEvent{Command: values.Command{Verb: "route.open", Args: values.Args{"view": "ai_tools"}}}},
		{"skill_runner", values.CommandEvent{Command: values.Command{Verb: "app.openSkillRunner"}}},
		{":", values.KeyEvent{Key: ":", Text: ":"}},
		{"esc", values.KeyEvent{Key: "esc", Text: "esc"}},
		{"?", values.KeyEvent{Key: "?", Text: "?"}},
	}
	cur := tea.Model(m)
	for _, s := range steps {
		cur, _ = cur.(model).step(s.event, s.label)
		if strings.HasPrefix(cur.(model).lastEvt, "err:") {
			return fmt.Errorf("smoke step %q failed: %s", s.label, cur.(model).lastEvt)
		}
	}
	fmt.Println(cur.(model).frame.String())
	fmt.Println(cur.(model).lastEvt)
	return nil
}

func listeningURL(addr *net.TCPAddr) string {
	host, port, _ := net.SplitHostPort(addr.String())
	if addr.IP.IsUnspecified() {
		if addr.IP.To4() != nil {
			host = "127.0.0.1"
		} else {
			host = "::1"
		}
	}
	return "http://" + net.JoinHostPort(host, port)
}

func main() {
	os.Exit(exitCode(run(context.Background(), os.Args[1:], os.Stdout), os.Stderr))
}

// exitCode reports err and returns the process's exit code. A trial that ran
// has already reported its own failure, so only its code is passed on.
func exitCode(err error, stderr io.Writer) int {
	var trial trialExit
	switch {
	case err == nil:
		return 0
	case errors.As(err, &trial):
		return int(trial)
	}
	fmt.Fprintln(stderr, err)
	return 1
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	values.SetBuildVersion(Version)
	if ok, asJSON := isVersionSubcommand(args); ok {
		return printVersion(stdout, false, asJSON)
	}
	commands := topLevelCommands(ctx, stdout)
	if len(args) > 0 {
		for _, command := range commands {
			if args[0] == command.name {
				return command.run(args[1:])
			}
		}
		if skillArgs, ok := parseTopLevelSkillFlag(args); ok {
			return runSkill(skillArgs, stdout)
		}
	}
	flags := flag.NewFlagSet("mtm-next", flag.ContinueOnError)
	flags.SetOutput(stdout)
	showVersion := flags.Bool("version", false, "print build version and exit")
	showVersionShort := flags.Bool("v", false, "print build version and exit")
	asJSON := flags.Bool("json", false, "emit JSON output for --version")
	var db databaseFlags
	db.register(flags)
	dirFlag := flags.String("dir", "", "root directory for the filesystem browser (defaults to cwd)")
	theme := flags.String("theme", "", "ochazuke theme preset name")
	socket := flags.String("socket", "", "Matomeru daemon socket path for terminal peer")
	serveMCP := flags.String("serve-mcp", "", "optional HTTP listen address for MCP and Review Decks")
	serveOnly := flags.Bool("serve-only", false, "serve HTTP without starting the terminal UI")
	baseURL := flags.String("base-url", "", "public base URL for Review Deck links (defaults to the listening URL)")
	view := flags.String("view", "", "initial page route to open (e.g. pipeline_config, pipelines, index:model)")
	smoke := flags.Bool("smoke", false, "cycle all 9 pages, command palette, and help non-interactively and exit")
	flags.Usage = func() {
		fmt.Fprintln(stdout, "Usage of mtm-next")
		fmt.Fprintln(stdout, "\nCommands:")
		for _, command := range commands {
			fmt.Fprintf(stdout, "  %-10s %s\n", command.name, command.description)
		}
		fmt.Fprintln(stdout, "\nOptions:")
		flags.PrintDefaults()
		fmt.Fprintln(stdout, "\nConfig records use KIND list, KIND show ID, KIND create or KIND edit ID.")
	}
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if *showVersion || *showVersionShort {
		return printVersion(stdout, true, *asJSON)
	}
	db.demo = db.demo || (*smoke && db.path == "" && !db.live && !db.snapshot)
	cfgDir := db.configDirectory()
	if handled, err := runConfigRecords(flags.Args(), cfgDir, stdout); handled {
		return err
	}
	if *serveOnly && *serveMCP == "" {
		return fmt.Errorf("--serve-only requires --serve-mcp")
	}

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
	path, mode := resolution.Path, resolution.Mode
	useDemo := mode == "demo"

	if *dirFlag != "" {
		filesystem.Register(filesystem.DefaultKey, filesystem.New(*dirFlag))
	}

	var listener net.Listener
	var listenURL string
	if *serveMCP != "" {
		listener, err = net.Listen("tcp", *serveMCP)
		if err != nil {
			return err
		}
		defer listener.Close()
		listenURL = listeningURL(listener.Addr().(*net.TCPAddr))
		if *baseURL == "" {
			*baseURL = listenURL
		}
	}

	path, err = storeDatabasePath(path)
	if err != nil {
		return err
	}
	store, err := records.OpenStore(path)
	if err != nil {
		return err
	}
	var peer *daemon.Client
	connectDaemon := !useDemo && !*smoke && mode != "snapshot" && !*serveOnly &&
		isDatabaseFile(path) && daemonEnabled(cfg.Settings(), os.Getenv)
	if connectDaemon {
		pinned := db.path != "" || db.live
		launchPath := ""
		if pinned {
			launchPath = path
		}
		status, daemonErr := ensureDaemon(ctx, *socket, launchPath, cfgDir)
		if daemonErr != nil {
			fmt.Fprintf(os.Stderr, "mtm-next: continuing without the daemon: %v\n", daemonErr)
		}
		peer = daemon.NewClient(*socket)
		if !pinned && shouldAlignDaemonDatabase(status, cfgDir, cfg.Settings().String("db.path", ""), path) {
			if err := peer.SwitchDB(ctx, status.DBPath, path, status.ConfigDir); err != nil {
				fmt.Fprintf(os.Stderr, "mtm-next: daemon database handoff failed: %v\n", err)
			}
		}
	}

	host := databaseHostOptions{
		socket: *socket, baseURL: *baseURL, async: !*smoke && !*serveOnly, panes: !useDemo && !*smoke,
		probe: !useDemo && !*smoke && !*serveOnly && cfg.Settings().Bool("extensions.enabled", true) &&
			!cfg.HasOverride("setting", "extensions.probeTools"),
	}
	session := newDatabaseSession(ctx, store, cfg, host)
	manager := &databaseManager{ctx: ctx, cfg: cfg, host: host, current: session, peer: peer}
	defer manager.close()
	terminal.Register(terminal.DefaultKey, session.term)
	proto := session.proto
	if mode == "demo" {
		seedDemo(proto)
	}
	if *serveOnly {
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		fmt.Fprintln(stdout, "serving mtm-next on "+listenURL)
		return manager.serve(ctx, listener)
	}
	if listener != nil {
		serveCtx, cancel := context.WithCancel(ctx)
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			if err := manager.serve(serveCtx, listener); err != nil {
				fmt.Fprintf(os.Stderr, "mcp server error: %v\n", err)
			}
		}()
		defer func() {
			cancel()
			<-stopped
		}()
	}

	var overlays []func(values.Screen) (values.Screen, error)
	switch resolution.State {
	case records.LegacyOnly, records.BothExist, records.BothOutOfSync:
		overlays = append(overlays, func(screen values.Screen) (values.Screen, error) {
			return proto.OpenDatabaseStartupPrompt(screen, resolution.LegacyPath, resolution.CanonicalPath, resolution.State == records.BothOutOfSync)
		})
	}
	route := proto.StartupRoute()
	if *view != "" {
		route = proto.RouteForSpec(*view)
	}
	m, err := newModelAt(proto, route, *theme, mode, overlays...)
	if err != nil {
		return err
	}
	if *smoke {
		return runSmoke(m)
	}
	m.databases, m.session = manager, session
	m.terminal.ctx = session.ctx
	m.terminal.spawn = session.spawn
	if host.panes {
		m.terminal.live = newTerminalLiveInput(daemon.NewClient(*socket).SetLiveInput)
	}
	m.stats = startStatsFeed(statsInterval(cfg.Settings()))
	defer m.stats.close()
	session.storeWatch = startStoreWatchFeed(defaultStoreWatchInterval, proto)
	m.storeWatch = session.storeWatch
	finalModel, err := tea.Run(m)
	if m.terminal.live != nil {
		m.terminal.live.close()
	}
	if err != nil {
		return err
	}
	if fm, ok := finalModel.(model); ok && fm.upgradeReq != nil {
		manager.current.cancel()
		if listener != nil {
			_ = listener.Close()
		}
		return performUpgradeWithHooks(ctx, *fm.upgradeReq, *socket, os.Args, os.Stderr, defaultUpgradeHooks())
	}
	return nil
}
