package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/ext/clipboard"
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
}

func newModel(proto *subsystems.Prototype, theme, dbMode string) (model, error) {
	var page values.Page
	var err error
	if proto.AsyncLoadEnabled() {
		page, err = proto.UI().OpenShell(proto.StartupRoute())
	} else {
		page, err = proto.UI().Open(proto.StartupRoute())
	}
	if err != nil {
		return model{}, err
	}
	target := values.RenderTarget{
		Surface: values.SurfaceTerminal,
		Theme:   theme,
		Size:    values.Size{Width: 120, Height: 34},
	}
	return mountModel(proto, page, target, dbMode)
}

func mountModel(proto *subsystems.Prototype, page values.Page, target values.RenderTarget, dbMode string) (model, error) {
	screen, frame, effects, err := proto.Step(proto.UI().Mount(page), values.LayoutEvent{}, target)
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
		lastEvt:     statusHelp(dbMode, "ready", screen, nil),
		terminal:    host,
		initEffects: initEffects,
	}, nil
}

func (m model) Init() tea.Cmd {
	cmds := effectCmds(m.context(), m.proto, m.initEffects)
	if len(m.terminal.queue) > 0 || len(m.screen.MountedResources()) > 0 {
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
		return m, cmd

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
		return m.step(values.KeyEvent{Key: "paste", Text: msg.Content}, "paste")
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
	cmds = append(cmds, m.terminal.effectCmd(), m.terminal.tickCmd(m.screen))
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
		case "pty.attach", "pty.detach", "pty.resize", "pty.send", "pty.spawn":
			m.terminal.enqueue(e)
			fxNotes = append(fxNotes, e.Kind)
		case "timeout":
			tok := e.Token
			cmds = append(cmds, tea.Tick(time.Second, func(time.Time) tea.Msg {
				return chordTimeoutMsg{token: tok}
			}))
		case values.EffectPreviewSettle, values.EffectFilterSettle:
			settle := e.AsSettleEvent()
			cmds = append(cmds, tea.Tick(e.Delay, func(time.Time) tea.Msg {
				return previewSettleMsg{event: settle}
			}))
			fxNotes = append(fxNotes, e.Kind)
		case values.EffectPageLoad:
			if cmd := pageLoadCmd(m.context(), m.proto, e); cmd != nil {
				cmds = append(cmds, cmd)
			}
			fxNotes = append(fxNotes, e.Kind)
		case "ofam.install":
			cmds = append(cmds, installCmd(m.context(), m.proto, e))
		case subsystems.EffectShellRun:
			cmds = append(cmds, shellCmd(m.context(), m.proto, e))
			fxNotes = append(fxNotes, e.Kind)
		case values.EffectRegionLoad:
			if cmd := regionLoadCmd(m.context(), m.proto, e); cmd != nil {
				cmds = append(cmds, cmd)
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
		m.lastEvt = statusHelp(m.dbMode, label, m.screen, fxNotes)
	}
	return cmds, false
}

func statusHelp(dbMode, keyLabel string, screen values.Screen, fxNotes []string) string {
	parts := []string{
		"mtm-next[" + dbMode + "]",
		"key=" + keyLabel,
		fmt.Sprintf("Z=%d", screen.Top().Z()),
		"route=" + screen.ActiveRoute().Key(),
	}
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

func defaultLiveDBPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "matomeru", "mtm.db")
}

func defaultNextDBPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "matomeru", "matomeru.db")
}

func defaultNextConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "matomeru-next")
}

func copyDBSnapshot(src string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "mtm-next-snapshot-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	dst := filepath.Join(dir, "mtm.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		inPath := src + suffix
		in, err := os.Open(inPath)
		if err != nil {
			if os.IsNotExist(err) && suffix != "" {
				continue
			}
			cleanup()
			return "", nil, err
		}
		out, err := os.Create(dst + suffix)
		if err != nil {
			in.Close()
			cleanup()
			return "", nil, err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		in.Close()
		if copyErr != nil || closeErr != nil {
			cleanup()
			if copyErr != nil {
				return "", nil, copyErr
			}
			return "", nil, closeErr
		}
	}
	return dst, cleanup, nil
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

func resolveDB(dbFlag string, live, snapshot, demo bool) (path, mode string, cleanup func(), err error) {
	cleanup = func() {}
	switch {
	case dbFlag != "":
		return dbFlag, "custom", cleanup, nil
	case demo:
		dir, mkErr := os.MkdirTemp("", "mtm-next-demo-*")
		if mkErr != nil {
			return "", "", cleanup, mkErr
		}
		return filepath.Join(dir, "matomeru.db"), "demo", func() { _ = os.RemoveAll(dir) }, nil
	case live:
		p := defaultLiveDBPath()
		if p == "" {
			return "", "", cleanup, fmt.Errorf("cannot locate home directory for --live")
		}
		return p, "live", cleanup, nil
	case snapshot:
		src := defaultNextDBPath()
		if _, statErr := os.Stat(src); statErr != nil {
			src = defaultLiveDBPath()
		}
		if _, statErr := os.Stat(src); statErr != nil {
			return "", "", cleanup, fmt.Errorf("snapshot source %s: %w", src, statErr)
		}
		dst, fn, copyErr := copyDBSnapshot(src)
		return dst, "snapshot", fn, copyErr
	default:
		p := defaultNextDBPath()
		if p == "" {
			return "", "", cleanup, fmt.Errorf("cannot locate home directory for default matomeru.db")
		}
		if mkErr := os.MkdirAll(filepath.Dir(p), 0o755); mkErr != nil {
			return "", "", cleanup, mkErr
		}
		return p, "matomeru", cleanup, nil
	}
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
		{"rich", values.CommandEvent{Command: values.Command{Verb: "app.openRich"}}},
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
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	values.SetBuildVersion(Version)
	if ok, asJSON := isVersionSubcommand(args); ok {
		return printVersion(stdout, false, asJSON)
	}
	if len(args) > 0 {
		switch args[0] {
		case "daemon":
			return runDaemon(ctx, args[1:], stdout)
		case "mcp":
			return runMCP(ctx, args[1:], os.Stdin, stdout)
		case "prime":
			return runPrime(args[1:], stdout)
		case "clip":
			return runClip(args[1:], os.Stdin, stdout, clipboard.New())
		case "skill":
			return runSkill(args[1:], stdout)
		case "setup":
			return runSetup(args[1:], stdout)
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
	dbPath := flags.String("db", "", "path to a specific SQLite DB (defaults to ~/.local/share/matomeru/matomeru.db)")
	demo := flags.Bool("demo", false, "open an isolated temporary demo DB")
	live := flags.Bool("live", false, "open legacy ~/.local/share/matomeru/mtm.db directly")
	snapshot := flags.Bool("snapshot", false, "open a safe temporary copy of matomeru.db (or mtm.db)")
	dirFlag := flags.String("dir", "", "root directory for the filesystem browser (defaults to cwd)")
	configDir := flags.String("config-dir", "", "directory for persisted live config edits (defaults to ~/.config/matomeru-next; empty in --demo/--smoke)")
	theme := flags.String("theme", "", "ochazuke theme preset name")
	socket := flags.String("socket", "", "Matomeru daemon socket path for terminal peer")
	serveMCP := flags.String("serve-mcp", "", "optional HTTP listen address for MCP and Review Decks")
	serveOnly := flags.Bool("serve-only", false, "serve HTTP without starting the terminal UI")
	baseURL := flags.String("base-url", "", "public base URL for Review Deck links (defaults to the listening URL)")
	smoke := flags.Bool("smoke", false, "cycle all 9 pages, command palette, and help non-interactively and exit")
	flags.Usage = func() {
		fmt.Fprintln(stdout, "Usage of mtm-next")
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
	useDemo := *demo || (*smoke && *dbPath == "" && !*live && !*snapshot)
	cfgDir := *configDir
	if cfgDir == "" && !useDemo && !*smoke && *dbPath == "" {
		cfgDir = defaultNextConfigDir()
	}
	if handled, err := runConfigRecords(flags.Args(), cfgDir, stdout); handled {
		return err
	}
	if *serveOnly && *serveMCP == "" {
		return fmt.Errorf("--serve-only requires --serve-mcp")
	}

	path, mode, cleanup, err := resolveDB(*dbPath, *live, *snapshot, useDemo)
	if err != nil {
		return err
	}
	defer cleanup()

	if *dirFlag != "" {
		filesystem.Register(filesystem.DefaultKey, filesystem.New(*dirFlag))
	}

	store, err := records.OpenStore(path)
	if err != nil {
		return err
	}
	defer store.Close()

	cfg, err := config.New(cfgDir)
	if err != nil {
		return err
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

	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	// The daemon answers, and has reconciled its panes, before the first frame.
	if !useDemo && !*smoke && !*snapshot && !*serveOnly && daemonEnabled(cfg.Settings(), os.Getenv) {
		if _, err := ensureDaemon(ctx, *socket, absPath, cfgDir); err != nil {
			fmt.Fprintf(os.Stderr, "mtm-next: continuing without the daemon: %v\n", err)
		}
	}
	rec := records.New(store)
	terminal.Register(terminal.DefaultKey, terminal.New(terminal.NewDaemonClient(*socket), terminal.WithPaneRecords(rec.Reader())))
	launcher := terminal.NewPaneLauncher(*socket).WithPaneRecords(rec.Reader())
	spawner := deckSpawner{
		db: absPath, launcher: launcher,
		records: rec.Reader(), creator: rec.Creator(),
	}
	opts := []subsystems.PrototypeOption{subsystems.WithDeckHost(*baseURL, spawner)}
	if !*smoke && !*serveOnly {
		opts = append(opts, subsystems.WithAsyncHost(), subsystems.WithClipboardHost(clipboard.New()))
	}
	if term, ok := terminal.Get(terminal.DefaultKey); ok && !useDemo && !*smoke {
		opts = append(opts, subsystems.WithPaneHost(term))
	}
	if !useDemo && !*smoke && !*serveOnly && cfg.Settings().Bool("extensions.enabled", true) && !cfg.HasOverride("setting", "extensions.probeTools") {
		opts = append(opts, subsystems.WithExtensionProbing(true))
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg, opts...)
	if mode == "demo" {
		seedDemo(proto)
	}
	if *serveOnly {
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		fmt.Fprintln(stdout, "serving mtm-next on "+listenURL)
		return proto.Serving().Serve(ctx, listener)
	}
	if listener != nil {
		serveCtx, cancel := context.WithCancel(ctx)
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			if err := proto.Serving().Serve(serveCtx, listener); err != nil {
				fmt.Fprintf(os.Stderr, "mcp server error: %v\n", err)
			}
		}()
		defer func() {
			cancel()
			<-stopped
		}()
	}

	m, err := newModel(proto, *theme, mode)
	if err != nil {
		return err
	}
	if *smoke {
		return runSmoke(m)
	}
	hostCtx, cancelHost := context.WithCancel(ctx)
	defer cancelHost()
	m.terminal.ctx = hostCtx
	m.terminal.spawn = terminalSpawner{db: absPath, launcher: launcher, creator: rec.Creator()}.Spawn
	m.stats = startStatsFeed(statsInterval(cfg.Settings()))
	defer m.stats.close()
	m.storeWatch = startStoreWatchFeed(defaultStoreWatchInterval, proto)
	defer m.storeWatch.close()
	finalModel, err := tea.Run(m)
	if err != nil {
		return err
	}
	if fm, ok := finalModel.(model); ok && fm.upgradeReq != nil {
		cancelHost()
		if listener != nil {
			_ = listener.Close()
		}
		_ = store.Close()
		return performUpgradeWithHooks(ctx, *fm.upgradeReq, *socket, os.Args, os.Stderr, defaultUpgradeHooks())
	}
	return nil
}
