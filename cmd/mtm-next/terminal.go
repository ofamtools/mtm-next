package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

type terminalStartMsg struct{}

type terminalTickMsg struct{ id uint64 }

type terminalFrameMsg struct {
	generation uint64
	buffers    []values.TerminalBuffer
	liveness   map[string]bool
	expiry     bool
	navOnly    bool
}

type terminalEffectMsg struct {
	effect values.Effect
	pane   values.Ref
	err    error
}

type terminalGeometryRetry struct {
	effect values.Effect
	after  time.Time
}

// terminalHost schedules daemon work from Update. Only one effect runs at a
// time so keystrokes, resizes, and attachment changes keep their order.
type terminalHost struct {
	ctx             context.Context
	spawn           func(values.Args) (values.Ref, error)
	liveness        func(string) (bool, bool)
	live            *terminalLiveInput
	livePane        string
	reportLiveAgain bool

	queue      []values.Effect
	running    bool
	geometry   int
	generation uint64
	retries    map[string]terminalGeometryRetry

	polling    bool
	navPolling bool
	tickDelay  time.Duration
	tickExpiry time.Time
	navPollAt  time.Time
	tickID     uint64
	stopTick   context.CancelFunc
}

const terminalLiveInputEffect = "pty.liveInput"

// terminalLiveInput lasts for the TUI process, including any database switch.
// The lock orders the final release after every in-flight report.
type terminalLiveInput struct {
	clientID  string
	set       func(context.Context, string, string) error
	mu        sync.Mutex
	attempted bool
	closed    bool
}

func newTerminalLiveInput(set func(context.Context, string, string) error) *terminalLiveInput {
	return &terminalLiveInput{clientID: "tui-" + rand.Text(), set: set}
}

func (l *terminalLiveInput) report(pane string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.attempted = true
	return l.set(context.Background(), l.clientID, pane)
}

func (l *terminalLiveInput) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.attempted {
		_ = l.set(context.Background(), l.clientID, "")
	}
}

func (h *terminalHost) reportLiveInput(screen values.Screen, beforeKeys bool) {
	if h.live == nil {
		return
	}
	pane := screen.TerminalInputPane()
	// Claim a new target before sending its keys. Release after any keys
	// emitted by the same event so the daemon sees them before trying a wake.
	if pane == "" && beforeKeys {
		return
	}
	if pane != h.livePane || h.reportLiveAgain {
		h.reportLiveAgain = false
		h.livePane = pane
		h.enqueue(values.Effect{Kind: terminalLiveInputEffect, PaneID: pane})
	}
}

func (h *terminalHost) enqueue(effect values.Effect) {
	if changesTerminalGeometry(effect) {
		h.generation++
		h.geometry++
	}
	h.queue = append(h.queue, effect)
}

func changesTerminalGeometry(effect values.Effect) bool {
	switch effect.Kind {
	case "pty.attach", "pty.resize", "pty.detach":
		return true
	default:
		return false
	}
}

func (h *terminalHost) effectCmd() tea.Cmd {
	if h.running || len(h.queue) == 0 {
		return nil
	}
	effect := h.queue[0]
	h.queue[0] = values.Effect{}
	h.queue = h.queue[1:]
	h.running = true
	ctx, spawn, live := h.ctx, h.spawn, h.live
	return func() tea.Msg {
		result := terminalEffectMsg{effect: effect}
		if result.err = ctx.Err(); result.err != nil {
			return result
		}
		switch effect.Kind {
		case terminalLiveInputEffect:
			result.err = live.report(effect.PaneID)
		case "pty.spawn":
			if spawn == nil {
				result.err = errors.New("terminal launcher is unavailable")
			} else {
				result.pane, result.err = spawn(values.Args(effect.Payload))
			}
		default:
			result.err = runTerminalEffect(effect)
		}
		return result
	}
}

func runTerminalEffect(effect values.Effect) error {
	term, ok := terminal.Get("")
	if !ok {
		return errors.New("terminal is unavailable")
	}
	size := values.Size{Width: effect.Width, Height: effect.Height}
	switch effect.Kind {
	case "pty.attach":
		_, err := term.Attach(effect.PaneID, size)
		return err
	case "pty.detach":
		err := term.Detach(effect.PaneID)
		if errors.Is(err, terminal.ErrNotAttached) {
			return nil
		}
		return err
	case "pty.resize":
		if !slices.Contains(term.Attached(), effect.PaneID) {
			_, err := term.Attach(effect.PaneID, size)
			return err
		}
		return term.Resize(effect.PaneID, size)
	case "pty.send":
		return term.SendKey(effect.PaneID, effect.Key)
	default:
		return fmt.Errorf("unknown terminal effect %q", effect.Kind)
	}
}

func (h *terminalHost) completeEffect(result terminalEffectMsg) {
	h.running = false
	effect := result.effect
	if !changesTerminalGeometry(effect) {
		return
	}
	h.geometry--
	if result.err == nil || effect.Kind == "pty.detach" {
		delete(h.retries, effect.PaneID)
		return
	}
	if h.retries == nil {
		h.retries = make(map[string]terminalGeometryRetry)
	}
	h.retries[effect.PaneID] = terminalGeometryRetry{effect: effect, after: time.Now().Add(time.Second)}
}

// retryGeometry lets a recovered pane catch up with its rendered size.
func (h *terminalHost) retryGeometry(buf values.TerminalBuffer, now time.Time) {
	retry, ok := h.retries[buf.PaneID()]
	if ok && buf.Running() && buf.Error() == "" && !now.Before(retry.after) {
		delete(h.retries, buf.PaneID())
		h.enqueue(retry.effect)
	}
}

func (h *terminalHost) cancelTick() {
	if h.stopTick != nil {
		h.stopTick()
		h.stopTick = nil
	}
}

// tickCmd maintains one lazy timer. A resize or remount invalidates any
// in-flight read without serializing typing behind a daemon snapshot.
func (h *terminalHost) tickCmd(screen values.Screen) tea.Cmd {
	expiry := screen.PaneExpiry()
	mounted := pollPanes(screen)
	frames := !h.polling && h.geometry == 0 && len(mounted) != 0
	nav := !h.navPolling && len(railOnlyPanes(screen, mounted)) != 0
	if !frames && !nav && expiry.IsZero() {
		h.cancelTick()
		return nil
	}
	delay := 500 * time.Millisecond
	if frames {
		delay = 150 * time.Millisecond
		if screen.TerminalInputPane() != "" {
			delay = 40 * time.Millisecond
		}
	} else if !nav {
		delay = 0
	}
	if h.stopTick != nil && delay == h.tickDelay && expiry.Equal(h.tickExpiry) {
		return nil
	}
	h.cancelTick()
	ctx, stop := context.WithCancel(h.ctx)
	h.stopTick, h.tickDelay, h.tickExpiry = stop, delay, expiry
	h.tickID++
	id := h.tickID
	return func() tea.Msg {
		wait := delay
		if delay == 0 {
			wait = time.Until(expiry)
		} else if !expiry.IsZero() {
			wait = min(delay, time.Until(expiry))
		}
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			return terminalTickMsg{id: id}
		}
	}
}

func (h *terminalHost) readFrames(tick terminalTickMsg, screen values.Screen) tea.Cmd {
	if h.stopTick == nil || tick.id != h.tickID {
		return nil
	}
	h.cancelTick()
	now := time.Now()
	expiry := screen.PaneExpiry()
	if !expiry.IsZero() && !now.Before(expiry) {
		return func() tea.Msg { return terminalFrameMsg{expiry: true} }
	}
	mounted := pollPanes(screen)
	var frames, nav tea.Cmd
	if !h.polling && h.geometry == 0 && len(mounted) > 0 {
		h.polling = true
		frames = readMountedFrames(h.ctx, h.generation, mounted, h.liveness)
	}
	if !h.navPolling && !now.Before(h.navPollAt) {
		ids := railOnlyPanes(screen, mounted)
		h.navPollAt = now.Add(500 * time.Millisecond)
		if len(ids) > 0 {
			h.navPolling = true
			nav = readRailLiveness(h.ctx, ids, h.liveness)
		}
	}
	return tea.Batch(frames, nav, h.tickCmd(screen))
}

func railOnlyPanes(screen values.Screen, mounted []string) []string {
	return slices.DeleteFunc(screen.LivePaneIDs(), func(id string) bool { return slices.Contains(mounted, id) })
}

func readMountedFrames(ctx context.Context, generation uint64, panes []string, liveness func(string) (bool, bool)) tea.Cmd {
	return func() tea.Msg {
		result := terminalFrameMsg{generation: generation}
		term, ok := terminal.Get("")
		if !ok {
			return result
		}
		for _, pane := range panes {
			if ctx.Err() != nil {
				break
			}
			buffer := term.Frame(pane)
			result.buffers = append(result.buffers, buffer)
			switch {
			case buffer.Running(), buffer.Error() == "":
				result.observe(pane, buffer.Running())
			default:
				// The frame combines snapshot and status errors. Confirm
				// process state before deciding that an errored frame died.
				if running, known := liveness(pane); known {
					result.observe(pane, running)
				}
			}
		}
		return result
	}
}

func readRailLiveness(ctx context.Context, panes []string, liveness func(string) (bool, bool)) tea.Cmd {
	return func() tea.Msg {
		result := terminalFrameMsg{navOnly: true}
		for _, pane := range panes {
			if ctx.Err() != nil {
				break
			}
			if running, known := liveness(pane); known {
				result.observe(pane, running)
			}
		}
		return result
	}
}

func (m *terminalFrameMsg) observe(pane string, running bool) {
	if m.liveness == nil {
		m.liveness = make(map[string]bool)
	}
	m.liveness[pane] = running
}

func pollPanes(screen values.Screen) []string {
	mounts := screen.MountedResources()
	panes := make([]string, 0, len(mounts))
	seen := make(map[string]bool, len(mounts))
	for _, mount := range mounts {
		if !seen[mount.PaneID] {
			seen[mount.PaneID] = true
			panes = append(panes, mount.PaneID)
		}
	}
	if input := slices.Index(panes, screen.TerminalInputPane()); input > 0 {
		panes[0], panes[input] = panes[input], panes[0]
	}
	return panes
}

func (m model) finishTerminalEffect(msg terminalEffectMsg) (tea.Model, tea.Cmd) {
	m.terminal.completeEffect(msg)
	if msg.effect.Kind == "pty.spawn" {
		detail := ""
		if msg.err != nil {
			detail = msg.err.Error()
		}
		args := values.Args(msg.effect.Payload)
		event := values.NewTerminalSpawnEvent(msg.pane, detail).WithTabTarget(args.String("tabTarget", ""))
		if origin := args.String("originFocus", ""); origin != "" {
			event = event.WithOriginFocus(origin)
		} else {
			event = event.WithFocusedHost()
		}
		return m.step(event, msg.effect.Kind)
	}
	if errors.Is(msg.err, terminal.ErrNoPane) && msg.effect.PaneID != "" {
		if running, known := m.terminal.liveness(msg.effect.PaneID); known {
			return m.step(values.PaneLivenessEvent{At: time.Now(), Running: map[string]bool{msg.effect.PaneID: running}}, "")
		}
	}
	if msg.err != nil && msg.effect.Kind != terminalLiveInputEffect {
		m.lastEvt = statusHelp(m.proto, m.dbMode, msg.effect.Kind, m.screen, []string{msg.err.Error()})
	}
	return m.withCommands(nil)
}

func (m model) receiveTerminalFrames(msg terminalFrameMsg) (tea.Model, tea.Cmd) {
	if msg.navOnly {
		m.terminal.navPolling = false
	} else if !msg.expiry {
		m.terminal.polling = false
	}
	var cmds []tea.Cmd
	now := time.Now()
	for pane, running := range msg.liveness {
		if running == !m.screen.PaneExited(pane) {
			delete(msg.liveness, pane)
		}
	}
	if len(msg.liveness) > 0 || msg.expiry || !m.screen.PaneExpiry().IsZero() && !now.Before(m.screen.PaneExpiry()) {
		var quit bool
		cmds, quit = m.applyEvent(values.PaneLivenessEvent{At: now, Running: msg.liveness}, "", cmds)
		if quit {
			m.terminal.cancelTick()
			return m, tea.Quit
		}
	}
	if msg.generation != m.terminal.generation {
		return m.withCommands(cmds)
	}
	for _, buf := range msg.buffers {
		m.terminal.retryGeometry(buf, now)
		prior, ok := m.screen.TerminalBuffer(buf.PaneID())
		if !ok || !prior.SameFrame(buf) {
			var quit bool
			cmds, quit = m.applyEvent(values.NewTerminalFrameEvent(buf), "", cmds)
			if quit {
				m.terminal.cancelTick()
				return m, tea.Quit
			}
		}
	}
	return m.withCommands(cmds)
}

type terminalSpawner struct {
	db       string
	launcher interface {
		Launch(terminal.PaneLaunch) error
	}
	creator values.RecordCreator
}

func (s terminalSpawner) Spawn(args values.Args) (values.Ref, error) {
	cwd := strings.TrimSpace(args.String("cwd", ""))
	if cwd == "" {
		cwd = "."
	}
	cwd, err := filepath.Abs(cwd)
	if err != nil {
		return values.Ref{}, err
	}
	harness := strings.TrimSpace(args.String("harness", ""))
	argv := args.Strings("command")
	title := strings.TrimSpace(args.String("title", ""))
	if title == "" {
		title = harness
		if title == "" && len(argv) != 0 {
			title = filepath.Base(argv[0])
		}
		if title == "" {
			title = filepath.Base(os.Getenv("SHELL"))
			if title == "." {
				title = "Terminal"
			}
		}
	}
	fields := values.Map{"title": title, "harness": harness, "cwd": cwd}
	if role := args.String("role", ""); role != "" {
		fields["role"] = role
	}
	if parent, ok := args.Ref("parentPane"); ok {
		fields["parentPane"] = parent
	}
	env := map[string]string{"MTM_DB": s.db}
	if project, ok := args.Ref("project"); ok {
		fields["project"] = project
	}
	if task, ok := args.Ref("task"); ok {
		fields["task"] = task
		env["MTM_TASK_ID"] = task.ID
	}
	pane, err := s.creator.Create("pane", fields)
	if err != nil {
		return values.Ref{}, err
	}
	spec := (terminal.PaneLaunch{
		ID: pane.Ref().ID, Harness: harness, Cwd: cwd, Prompt: args.String("prompt", ""),
		Env: env,
	}).WithCommand(argv)
	if err := s.launcher.Launch(spec); err != nil {
		_, patchErr := pane.Patch(values.Map{"runStatus": "dead", "error": err.Error()})
		return pane.Ref(), errors.Join(err, patchErr)
	}
	_, err = pane.Set("runStatus", "running")
	return pane.Ref(), err
}
