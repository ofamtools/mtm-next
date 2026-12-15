package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"

	"ofam.dev/mtm-next/daemon"
	"ofam.dev/mtm-next/data"
	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/ext/clipboard"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

type databaseSession struct {
	store      *data.Store
	proto      *subsystems.Prototype
	term       *terminal.Terminal
	spawn      func(values.Args) (values.Ref, error)
	handler    http.Handler
	storeWatch *storeWatchFeed

	ctx    context.Context
	cancel context.CancelFunc
	work   sync.RWMutex
}

type databaseHostOptions struct {
	socket, baseURL     string
	async, panes, probe bool
}

func newDatabaseSession(ctx context.Context, store *data.Store, cfg *config.Config, host databaseHostOptions) *databaseSession {
	path := store.DBPath()
	rec := records.New(store)
	term := terminal.New(terminal.NewDaemonClient(host.socket), terminal.WithPaneRecords(rec.Reader()))
	launcher := terminal.NewPaneLauncher(host.socket).WithPaneRecords(rec.Reader())
	spawner := deckSpawner{db: path, launcher: launcher, records: rec.Reader(), creator: rec.Creator()}
	opts := []subsystems.PrototypeOption{subsystems.WithDeckHost(host.baseURL, spawner), subsystems.WithDatabasePath(path)}
	if host.async {
		opts = append(opts, subsystems.WithAsyncHost(), subsystems.WithClipboardHost(clipboard.New()))
	}
	var contextControl subsystems.PaneControl
	if host.panes {
		ctrl := &terminalPaneControl{
			term: term, launcher: launcher, daemon: daemon.NewClient(host.socket), store: store, configDir: cfg.Dir(),
		}
		contextControl = ctrl
		opts = append(opts, subsystems.WithPaneHost(term), subsystems.WithPaneControl(ctrl))
	}
	if host.probe {
		opts = append(opts, subsystems.WithExtensionProbing(true))
	}
	opts = append(opts, subsystems.WithContextBridge(newHostContextBridge(store, cfg.Dir(), contextControl)))
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg, opts...)
	workCtx, cancel := context.WithCancel(ctx)
	return &databaseSession{
		store: store, proto: proto, term: term, handler: proto.Serving().Handler(),
		spawn: terminalSpawner{db: path, launcher: launcher, creator: rec.Creator()}.Spawn,
		ctx:   workCtx, cancel: cancel,
	}
}

func (s *databaseSession) close() {
	s.cancel()
	s.storeWatch.close()
	s.work.Lock()
	defer s.work.Unlock()
	s.proto.DetachConfig()
	_ = s.store.Close()
}

type databaseManager struct {
	ctx     context.Context
	cfg     *config.Config
	host    databaseHostOptions
	peer    *daemon.Client
	mu      sync.RWMutex
	current *databaseSession
}

func (d *databaseManager) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.current.close()
}

func (d *databaseManager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	d.current.handler.ServeHTTP(w, r)
}

func (d *databaseManager) serve(ctx context.Context, listener net.Listener) error {
	server := &http.Server{Handler: d, BaseContext: func(net.Listener) context.Context { return ctx }}
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	defer stop()
	err := server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// SwitchDB verifies and builds the replacement before any live references move.
// prepare can render the existing screen against the candidate while it is
// still private. No request can enter the old HTTP handler during publication.
func (d *databaseManager) SwitchDB(path string, persist bool, prepare func(*databaseSession) error) error {
	target, err := verifiedDatabasePath(path)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	old := d.current
	same := samePath(old.store.DBPath(), target)
	if same {
		if err := prepare(old); err != nil {
			return err
		}
		if persist {
			return d.persist(target)
		}
		return nil
	}
	store, err := records.OpenStore(target)
	if err != nil {
		return err
	}
	host := d.host
	host.probe = false // switch does not re-run executable discovery
	next := newDatabaseSession(d.ctx, store, d.cfg, host)
	if err := prepare(next); err != nil {
		next.close()
		return err
	}
	if persist {
		if err := d.persist(target); err != nil {
			next.close()
			return err
		}
	}
	old.close()
	d.current = next
	terminal.Register(terminal.DefaultKey, next.term)
	return nil
}

func (d *databaseManager) persist(target string) error {
	cfg := d.cfg
	if cfg.Dir() == "" {
		var err error
		cfg, err = config.New(defaultNextConfigDir())
		if err != nil {
			return err
		}
	}
	return selectDatabase(d.ctx, cfg, d.peer, target, true)
}

type databaseMessage struct {
	session *databaseSession
	message tea.Msg
}

func (s *databaseSession) guard(cmd tea.Cmd) tea.Cmd {
	if s == nil || cmd == nil {
		return cmd
	}
	return func() tea.Msg {
		s.work.RLock()
		defer s.work.RUnlock()
		if s.ctx.Err() != nil {
			return nil
		}
		return s.scopedMessage(cmd())
	}
}

func (s *databaseSession) scopedMessage(msg tea.Msg) tea.Msg {
	switch msg := msg.(type) {
	case nil:
		return nil
	case tea.BatchMsg:
		for i, cmd := range msg {
			msg[i] = s.guard(cmd)
		}
		return msg
	default:
		return databaseMessage{s, msg}
	}
}

// tag scopes delayed events to their database without making a switch wait
// for a timer that has no access to the store.
func (s *databaseSession) tag(cmd tea.Cmd) tea.Cmd {
	if s == nil || cmd == nil {
		return cmd
	}
	return func() tea.Msg {
		if msg := cmd(); msg != nil {
			return databaseMessage{s, msg}
		}
		return nil
	}
}

func (m *model) switchDatabase(path string, persist bool, route string) ([]tea.Cmd, error) {
	if m.databases == nil {
		return nil, errors.New("no database session is mounted")
	}
	var candidate model
	var session *databaseSession
	err := m.databases.SwitchDB(path, persist, func(next *databaseSession) error {
		session = next
		screen, err := rebindDatabaseScreen(next.proto, m.screen, route)
		if err != nil {
			return err
		}
		candidate, err = mountScreenModel(next.proto, screen.Notify(values.Toast{
			Message: "Database: " + next.store.DBPath(), Tone: "success",
		}), m.target, "custom")
		return err
	})
	if err != nil {
		return nil, err
	}
	m.terminal.cancelTick()
	candidate.terminal.live = m.terminal.live
	// Force the new session to reconcile the claim even if an old report
	// was queued and canceled before reaching the daemon.
	candidate.terminal.reportLiveAgain = m.terminal.live != nil
	m.terminal = candidate.terminal
	m.terminal.ctx = session.ctx
	m.terminal.spawn = session.spawn
	m.proto, m.screen, m.frame, m.dbMode = candidate.proto, candidate.screen, candidate.frame, candidate.dbMode
	var watch tea.Cmd
	if session != m.session {
		m.session = session
		session.storeWatch = startStoreWatchFeed(defaultStoreWatchInterval, m.proto)
		m.storeWatch = session.storeWatch
		watch = m.storeWatch.next()
	}
	cmds := effectCmds(session.ctx, m.proto, candidate.initEffects)
	for i, cmd := range cmds {
		cmds[i] = session.guard(cmd)
	}
	return append(cmds, watch), nil
}

func rebindDatabaseScreen(proto *subsystems.Prototype, old values.Screen, view string) (values.Screen, error) {
	tabs := old.Tabs().Pages()
	active := old.Tabs().Active()
	var opened []values.Page
	selected := 0
	for i, tab := range tabs {
		page, err := proto.UI().Open(tab.Route())
		if err != nil && i == active {
			page, err = proto.UI().Open(proto.StartupRoute())
		}
		if err != nil {
			continue
		}
		if focus, ok := tab.FocusedRegion(); ok {
			page = page.Focus(focus.ID())
		}
		if i == active {
			selected = len(opened)
		}
		opened = append(opened, page)
	}
	if len(opened) == 0 {
		page, err := proto.UI().Open(proto.StartupRoute())
		if err != nil {
			return values.Screen{}, err
		}
		opened = append(opened, page)
	}
	screen := proto.UI().Mount(opened[0])
	for _, page := range opened[1:] {
		screen = screen.OpenTab(page)
	}
	screen = screen.SelectTab(selected + 1)
	if view != "" {
		page, err := proto.UI().Open(values.Route{View: view})
		if err != nil {
			return values.Screen{}, err
		}
		screen = screen.OpenTab(page)
	}
	return screen, nil
}

func (m *model) applyDatabaseEffect(effect values.Effect) ([]tea.Cmd, error) {
	args := values.Args(effect.Payload)
	switch effect.Kind {
	case subsystems.EffectDatabaseSwitch:
		return m.switchDatabase(args.String("path", ""), args.Bool("persist", false), args.String("route", ""))
	case subsystems.EffectDatabaseCutover:
		if m.databases == nil {
			return nil, errors.New("no database session is mounted")
		}
		source, target := args.String("source", ""), args.String("target", "")
		var cmds []tea.Cmd
		backup := m.databases.cfg.Settings().Bool("db.backupBeforeSync", true)
		report, err := stageDatabaseCutover(source, target, records.SyncOptions{Backup: backup, Cutover: true}, func(path string) error {
			var switchErr error
			cmds, switchErr = m.switchDatabase(path, true, "")
			return switchErr
		})
		if err == nil {
			_, _, _ = m.proto.Records().SyncExternalRev()
			m.screen = m.screen.Notify(values.Toast{Tone: "success", Message: fmt.Sprintf(
				"Cutover complete. Inserted %d, updated %d, kept %d, relations %d, turns %d.",
				report.Inserted, report.Updated, report.Kept, report.RelationsMerged, report.TurnsPreserved)})
		}
		return cmds, err
	default:
		return nil, fmt.Errorf("unknown database effect %q", strings.TrimSpace(effect.Kind))
	}
}
