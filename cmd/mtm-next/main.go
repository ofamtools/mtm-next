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
	"unicode/utf8"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	defaultToastTickInterval = 500 * time.Millisecond
	statusErrorPrefix        = "✖ "
)

type chordTimeoutMsg struct{ token uint64 }

type previewSettleMsg struct{ event values.SettleEvent }

type toastTickMsg struct{ token uint64 }

type model struct {
	proto             *subsystems.Prototype
	screen            values.Screen
	frame             values.Frame
	target            values.RenderTarget
	dbMode            string
	debug             bool
	lastEvt           string
	lastKey           string
	lastFx            []string
	terminal          terminalHost
	toastTicking      bool
	toastTickToken    uint64
	toastTickInterval time.Duration
}

func newModel(proto *subsystems.Prototype, theme, dbMode string) (model, error) {
	page, err := proto.UI().Open(proto.TasksRoute())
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
	host := terminalHost{ctx: context.Background()}
	for _, effect := range effects {
		host.enqueue(effect)
	}
	m := model{
		proto:    proto,
		screen:   screen,
		frame:    frame,
		target:   target,
		dbMode:   dbMode,
		lastKey:  "ready",
		terminal: host,
	}
	m.lastEvt = m.statusLine()
	return m, nil
}

func (m model) withDebug(debug bool) model {
	m.debug = debug
	m.lastEvt = m.statusLine()
	return m
}

func (m model) statusLine() string {
	return statusHelpFor(m.dbMode, m.lastKey, m.screen, m.lastFx, m.target.Size.Width, m.debug)
}

func (m model) Init() tea.Cmd {
	var cmds []tea.Cmd
	if len(m.terminal.queue) > 0 || len(m.screen.MountedResources()) > 0 {
		cmds = append(cmds, func() tea.Msg { return terminalStartMsg{} })
	}
	if len(m.screen.Notifications()) > 0 {
		tok := m.toastTickToken
		cmds = append(cmds, func() tea.Msg { return toastTickMsg{token: tok} })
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

	case chordTimeoutMsg:
		return m.step(values.TimeoutEvent{Token: msg.token}, "timeout")

	case previewSettleMsg:
		return m.step(msg.event, "settle")

	case toastTickMsg:
		if msg.token != m.toastTickToken {
			return m, nil
		}
		m.toastTicking = false
		if len(m.screen.Notifications()) == 0 {
			return m, nil
		}
		return m.step(values.LayoutEvent{}, "")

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
	cmds = append(cmds, m.terminal.effectCmd(), m.terminal.tickCmd(m.screen), m.toastTickCmd())
	return m, tea.Batch(cmds...)
}

func (m *model) toastTickCmd() tea.Cmd {
	if len(m.screen.Notifications()) == 0 {
		if m.toastTicking {
			m.toastTicking = false
			m.toastTickToken++
		}
		return nil
	}
	if m.toastTicking {
		return nil
	}
	m.toastTicking = true
	m.toastTickToken++
	tok := m.toastTickToken
	interval := m.toastTickInterval
	if interval <= 0 {
		interval = defaultToastTickInterval
	}
	return tea.Tick(interval, func(time.Time) tea.Msg {
		return toastTickMsg{token: tok}
	})
}

func (m *model) applyEvent(ev values.InputEvent, label string, cmds []tea.Cmd) ([]tea.Cmd, bool) {
	next, frame, fx, err := m.proto.Step(m.screen, ev, m.target)
	if err != nil {
		m.lastEvt = formatStatusError(err, m.target.Size.Width)
		return cmds, false
	}
	m.screen = next
	m.frame = frame

	var fxNotes []string
	for _, e := range fx {
		switch e.Kind {
		case "quit":
			return cmds, true
		case "pty.attach", "pty.detach", "pty.resize", "pty.send", "pty.spawn":
			m.terminal.enqueue(e)
			fxNotes = append(fxNotes, e.Kind)
		case "timeout":
			tok := e.Token
			cmds = append(cmds, tea.Tick(time.Second, func(time.Time) tea.Msg {
				return chordTimeoutMsg{token: tok}
			}))
		case values.EffectPreviewSettle:
			settle := values.SettleEvent{RegionID: e.NodeID, Kind: e.Ref.Kind, Token: e.Token}
			cmds = append(cmds, tea.Tick(e.Delay, func(time.Time) tea.Msg {
				return previewSettleMsg{event: settle}
			}))
			fxNotes = append(fxNotes, e.Kind)
		case values.EffectClipboardCopy:
			cmds = append(cmds, tea.SetClipboard(values.Args(e.Payload).String("text", "")))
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
		m.lastKey = label
		m.lastFx = fxNotes
	}
	m.lastEvt = m.statusLine()
	return cmds, false
}

func statusHelp(dbMode, keyLabel string, screen values.Screen, fxNotes []string) string {
	return statusHelpFor(dbMode, keyLabel, screen, fxNotes, screen.Size().Width, false)
}

func statusHelpFor(dbMode, keyLabel string, screen values.Screen, fxNotes []string, width int, debug bool) string {
	if debug {
		return debugStatusHelp(dbMode, keyLabel, screen, fxNotes)
	}
	return userStatusBar(dbMode, screen, width)
}

func debugStatusHelp(dbMode, keyLabel string, screen values.Screen, fxNotes []string) string {
	if keyLabel == "" {
		keyLabel = "ready"
	}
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
	parts = append(parts, "? Help · Ctrl+Q Quit")
	return strings.Join(parts, " │ ")
}

func userStatusBar(dbMode string, screen values.Screen, width int) string {
	if width <= 0 {
		width = 80
	}
	prefix := "Matomeru"
	if dbMode != "" && dbMode != "matomeru" {
		prefix = fmt.Sprintf("Matomeru [%s]", dbMode)
	}
	if title := strings.TrimSpace(screen.Top().Page().Title()); width >= 100 && title != "" {
		prefix += " · " + clampStatusTitle(title, width)
	}
	if !screen.Chord().Idle() {
		prefix += " │ " + strings.Join(screen.Chord().Keys(), " ") + " …"
	}
	hints := statusHints(screen)
	return fitStatusBar(prefix, hints, width)
}

func clampStatusTitle(title string, width int) string {
	maxTitle := min(28, max(12, width/4))
	if utf8.RuneCountInString(title) <= maxTitle {
		return title
	}
	return truncateRunes(title, maxTitle-1) + "…"
}

func statusHints(screen values.Screen) []string {
	if !screen.Chord().Idle() {
		return []string{"Esc Cancel chord"}
	}
	page, region := screen.Top().Page().FocusedLeaf()
	isHelp := screen.Top().Z() > 0 && screen.ActiveRoute().View == "help"
	if ti, hasInput := region.Input(); hasInput {
		if ti.Mode() == "insert" {
			return []string{"Enter Submit", "Esc Normal"}
		}
		if isHelp {
			return []string{"Enter Submit", "Esc Cancel"}
		}
		return []string{"Enter Submit", "Esc Cancel", "? Help"}
	}
	if term, ok := page.TerminalRegion(region); ok {
		switch term.LocalMode() {
		case values.TerminalInputMode:
			return []string{"Ctrl+A d Detach", "Ctrl+A q Browse", "Ctrl+A h/l Focus"}
		case values.TerminalLeaderMode:
			return []string{"Esc/q Browse", "z Zoom", "[ Scroll", "1-9 Tabs"}
		case values.TerminalBrowseMode, "":
			return []string{"i Input", "n Shell", "; Act", "? Help"}
		}
	}
	if screen.ActiveRoute().View == "theme_picker" {
		return []string{"Enter Apply", "f Focus", "Esc Close"}
	}
	if screen.Top().Z() > 0 {
		if region.LocalMode() == "act-context" {
			return []string{"Enter Actions", "/ Filter", "Esc Close"}
		}
		if region.LocalMode() == "act-actions" || screen.ActiveRoute().View == "act_picker" {
			return []string{"Key Run", "Enter Select", "/ Filter", "Esc Close"}
		}
		if screen.ActiveRoute().View == "details_modal" {
			if region.Kind() == values.RegionDetail || region.Kind() == values.RegionForm || region.ViewKey() == "show" || region.ViewKey() == "edit" {
				return []string{"Enter Edit", "Tab Panes", "Esc Close"}
			}
			return []string{"Enter Inspect", "Tab Panes", "Esc Close"}
		}
		switch region.LocalMode() {
		case "picker-search":
			return []string{"Type filter", "↓/↑ Move", "Enter Select", "/ Query", "Esc Close"}
		case "multi-select":
			return []string{"Type filter", "Space Toggle", "Ctrl+S Apply", "Esc Browse"}
		case "multi-select-browse":
			return []string{"Space Toggle", "Enter Apply", "/ Filter", "Esc Close"}
		case "query-pattern":
			return []string{"Enter Apply", "Esc Back"}
		case "query", "query-input", "query-badges", "query-config":
			return []string{"Tab Zone", "#f/#s/#g/#v Mode", "Enter Apply", "Esc Close"}
		}
		hints := []string{"Enter Select"}
		if region.Kind() == values.RegionList && (region.Nav().Items().Len() > 2 || region.Nav().Filter().Active()) {
			hints = append(hints, "/ Filter")
		}
		hints = append(hints, "Esc Close")
		if !isHelp {
			hints = append(hints, "? Help")
		}
		return hints
	}
	if screen.ActiveRoute().View == "outline" {
		return []string{"o New", "Enter Open", "; Act", ": Palette", "? Help", "Ctrl+Q Quit"}
	}
	if region.Kind() == values.RegionDetail || region.Kind() == values.RegionForm || region.ViewKey() == "show" || region.ViewKey() == "edit" {
		return []string{"Enter Edit", "; Act", ": Palette", "g p Pages", "? Help", "Ctrl+Q Quit"}
	}
	return []string{"Enter Open", "; Act", ": Palette", "g p Pages", "? Help", "Ctrl+Q Quit"}
}

func fitStatusBar(prefix string, hints []string, width int) string {
	if utf8.RuneCountInString(prefix) >= width {
		return truncateRunes(prefix, width)
	}
	const sep = " │ "
	const dot = " · "
	sepLen := utf8.RuneCountInString(sep)
	dotLen := utf8.RuneCountInString(dot)
	prefixLen := utf8.RuneCountInString(prefix)

	selected := make([]bool, len(hints))
	used := prefixLen
	count := 0
	tryInclude := func(i int) bool {
		if i < 0 || i >= len(hints) || selected[i] {
			return false
		}
		gap := dotLen
		if count == 0 {
			gap = sepLen
		}
		need := gap + utf8.RuneCountInString(hints[i])
		if used+need > width {
			return false
		}
		selected[i] = true
		used += need
		count++
		return true
	}

	// Pin critical escape/help hints in priority order before filling remaining hints.
	for _, pin := range []string{"Esc Cancel chord", "Esc Close", "Esc Browse", "Esc Back", "Enter Apply", "? Help"} {
		for i, h := range hints {
			if h == pin {
				tryInclude(i)
				break
			}
		}
	}
	for i := range hints {
		tryInclude(i)
	}

	if count == 0 {
		return prefix
	}
	included := make([]string, 0, count)
	for i, h := range hints {
		if selected[i] {
			included = append(included, h)
		}
	}
	return prefix + sep + strings.Join(included, dot)
}

func formatStatusError(err error, width int) string {
	msg := strings.Join(strings.Fields(err.Error()), " ")
	msg = strings.TrimPrefix(msg, "err: ")
	msg = strings.TrimPrefix(msg, "err:")
	msg = strings.TrimSpace(msg)
	if msg == "" {
		msg = "unexpected error"
	}
	out := statusErrorPrefix + msg
	if width <= 0 || utf8.RuneCountInString(out) <= width {
		return out
	}
	if width == 1 {
		return "…"
	}
	return truncateRunes(out, width-1) + "…"
}

func truncateRunes(s string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= width {
		return s
	}
	return string(runes[:width])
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
	_, _ = proto.Messaging().Send(p2.Ref().ID, p1.Ref().ID, "note", "mtm-next ready: try keys 1-9, : palette, / filter, [ ] page tabs, PgUp/PgDn list paging, and ? help.", l2.Ref())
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
	keys := []string{"j", "2", "3", "4", "5", "6", "7", "8", "9", ":", "esc", "?"}
	cur := tea.Model(m)
	for _, k := range keys {
		cur, _ = cur.(model).step(values.KeyEvent{Key: k, Text: k}, k)
		if strings.HasPrefix(cur.(model).lastEvt, statusErrorPrefix) {
			return fmt.Errorf("smoke step %q failed: %s", k, cur.(model).lastEvt)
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
	if ok, asJSON := isVersionSubcommand(args); ok {
		return printVersion(stdout, false, asJSON)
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
	debug := flags.Bool("debug", false, "show debug telemetry (key, Z-layer, route, effects) in the status bar")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if *showVersion || *showVersionShort {
		return printVersion(stdout, true, *asJSON)
	}
	if *serveOnly && *serveMCP == "" {
		return fmt.Errorf("--serve-only requires --serve-mcp")
	}

	useDemo := *demo || (*smoke && *dbPath == "" && !*live && !*snapshot)
	path, mode, cleanup, err := resolveDB(*dbPath, *live, *snapshot, useDemo)
	if err != nil {
		return err
	}
	defer cleanup()

	cfgDir := *configDir
	if cfgDir == "" && !useDemo && !*smoke && *dbPath == "" {
		cfgDir = defaultNextConfigDir()
	}

	if *dirFlag != "" {
		filesystem.Register(filesystem.DefaultKey, filesystem.New(*dirFlag))
	}
	terminal.Register(terminal.DefaultKey, terminal.New(terminal.NewDaemonClient(*socket)))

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
	rec := records.New(store)
	launcher := terminal.NewPaneLauncher(*socket)
	spawner := deckSpawner{
		db: absPath, launcher: launcher,
		records: rec.Reader(), creator: rec.Creator(),
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg, subsystems.WithDeckHost(*baseURL, spawner))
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
	if *debug {
		m = m.withDebug(true)
	}
	if *smoke {
		return runSmoke(m)
	}
	hostCtx, cancelHost := context.WithCancel(ctx)
	defer cancelHost()
	m.terminal.ctx = hostCtx
	m.terminal.spawn = terminalSpawner{db: absPath, launcher: launcher, creator: rec.Creator()}.Spawn
	_, err = tea.Run(m)
	return err
}
