package subsystems

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/activity"
	"ofam.dev/mtm-next/subsystems/aitools"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/checklists"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/decks"
	"ofam.dev/mtm-next/subsystems/events"
	"ofam.dev/mtm-next/subsystems/extensions"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/messaging"
	"ofam.dev/mtm-next/subsystems/navigation"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/queue"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/refiner"
	"ofam.dev/mtm-next/subsystems/registry"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

// Prototype bundles the subsystem entry points over a real data.Store.
// The host can supply a daemon spawner for Review Deck submissions.
type Prototype struct {
	records   *records.Records
	catalog   *catalog.Catalog
	actions   *actions.Actions
	ui        *ui.UI
	rendering *rendering.Rendering
	registry  *registry.Registry
	config    *config.Config

	checklists *checklists.Checklists
	activity   *activity.Activity
	decks      *decks.Decks
	queue      *queue.Queue
	pipeline   *pipeline.Pipeline
	dispatcher *pipelineDispatcher
	refiner    *refiner.Refiner
	messaging  *messaging.Messaging
	filesystem *filesystem.Filesystem
	serving    *serving.Serving
	aiTools    *aitools.AITools
	extensions *extensions.Extensions
	shell      *shellio.ShellIO
	manuals    manualIndex
	clipboard  *clipboard.Clipboard

	extBundlesDir  string
	configBindings map[string]values.BindingRule

	store          *data.Store
	hostSettings   values.SettingsReader
	frames         FrameHistory
	pageUsageClock func() time.Time
	refListMu      sync.Mutex

	settings           values.SettingsReader
	reader             values.GraphReader
	asyncHost          bool
	pagePreparers      map[string]pagePreparer
	terminal           interface{ Close(string) error }
	stopConfig         func()
	paneCtrl           PaneControl
	mailNotifier       MailNotifier
	paneLife           *values.PaneLifecycle
	activeProjectCache activeProjectLabelCache
	nounGraphCache     nounGraphCache
}

type paneLifecycleReader struct {
	*peerReader
	*values.PaneLifecycle
}

func (r paneLifecycleReader) Rev() int64 {
	return r.peerReader.Rev() + r.PaneLifecycle.Revision()
}

func (r paneLifecycleReader) NonIndexedRev() int64 {
	return r.peerReader.NonIndexedRev() + r.PaneLifecycle.Revision()
}

// NewPrototype wires every subsystem together over store (and optional
// settings), with the built-in config kept in memory.
func NewPrototype(store *data.Store, settings values.SettingsReader, options ...PrototypeOption) *Prototype {
	cfg, err := config.New("")
	if err != nil {
		panic("subsystems: built-in config: " + err.Error())
	}
	return NewConfiguredPrototype(store, settings, cfg, options...)
}

// NewConfiguredPrototype wires every subsystem together over store and cfg:
// pages, settings and config records come from cfg, and every config change
// reaches the running catalog, records hierarchy, UI and registry at once.
func NewConfiguredPrototype(store *data.Store, settings values.SettingsReader, cfg *config.Config, options ...PrototypeOption) *Prototype {
	return newConfiguredPrototype(store, settings, cfg, nil, options...)
}

// PrototypeOption configures the host's integration with a prototype.
type PrototypeOption func(*prototypeOptions)

type prototypeOptions struct {
	deckBaseURL    string
	spawner        decks.Spawner
	asyncHost      bool
	extensions     extensions.Options
	panes          values.PaneLiveness
	paneCtrl       PaneControl
	mailNotifier   MailNotifier
	shellRunner    shellio.Runner
	clipboard      clipboard.Host
	pageUsageClock func() time.Time
	databasePath   string
	aiLaunch       aitools.LaunchResolver
}

// WithAIToolsLaunchResolver supplies the host's configured harness launcher to AI tools.
func WithAIToolsLaunchResolver(resolve func(string, string) ([]string, map[string]string, string, error)) PrototypeOption {
	return func(opts *prototypeOptions) { opts.aiLaunch = resolve }
}

// WithPaneHost names the terminal host that knows which panes still run.
func WithPaneHost(host values.PaneLiveness) PrototypeOption {
	return func(opts *prototypeOptions) { opts.panes = host }
}

// WithDeckHost sets the public origin and optional new-agent spawner for Review Decks.
func WithDeckHost(baseURL string, spawner decks.Spawner) PrototypeOption {
	return func(opts *prototypeOptions) {
		opts.deckBaseURL, opts.spawner = baseURL, spawner
	}
}

// WithAsyncHost enables instant page-shell mounting and asynchronous page/region
// loading effects when the ui.asyncLoad setting is true.
func WithAsyncHost() PrototypeOption {
	return func(opts *prototypeOptions) {
		opts.asyncHost = true
	}
}

func newConfiguredPrototype(store *data.Store, settings values.SettingsReader, cfg *config.Config, tools *aitools.AITools, options ...PrototypeOption) *Prototype {
	opts := prototypeOptions{pageUsageClock: time.Now}
	for _, apply := range options {
		apply(&opts)
	}
	if tools == nil {
		tools = aitools.New(aitools.Options{ResolveLaunch: opts.aiLaunch})
	}
	cat := catalog.New()
	live := layeredSettings{first: settings, then: cfg.Settings()}
	baseRecords := records.New(store)
	rec := baseRecords.WithAmbientScope(func() values.Scope {
		return activeProjectScope(live, baseRecords.Reader())
	})
	files, _ := filesystem.Get(filesystem.DefaultKey)
	lifecycle := &values.PaneLifecycle{}
	reader := paneLifecycleReader{newPeerReader(cfg.Over(rec.Reader())), lifecycle}
	reader.panes, reader.pages = opts.panes, cfg.Pages()
	reader.paneLifecycle = lifecycle
	reader.entities = rec.EntityCache()
	reader.deps = rec.DependencyIndex()
	if syncer, ok := rec.Reader().(interface{ SyncLocalWrites() }); ok {
		reader.syncLocal = syncer
	}
	closer, _ := opts.panes.(interface{ Close(string) error })
	rec.Serve(files.Reader(), filesystem.Kind)
	rec.Serve(tools.Reader(), aitools.Kinds()...)
	reader.serve(rec.Reader(), files.Reader(), filesystem.Kind)
	reader.serve(rec.Reader(), tools.Reader(), aitools.Kinds()...)
	if store != nil {
		reg := store.Registry()
		fields := registryFieldsReader{registry: reg}
		for _, schema := range reg.List() {
			if schema.RecordSource == data.RegistryFieldsSource {
				rec.Serve(fields, schema.Kind)
				reader.serve(rec.Reader(), fields, schema.Kind)
			}
		}
	}
	p := &Prototype{
		store:          store,
		hostSettings:   settings,
		pageUsageClock: opts.pageUsageClock,

		records:       rec,
		catalog:       cat,
		ui:            ui.NewConfigured(reader, live, cfg.Pages()),
		rendering:     rendering.NewWithSettings(live),
		registry:      registry.New(),
		config:        cfg,
		settings:      live,
		reader:        reader,
		asyncHost:     opts.asyncHost,
		pagePreparers: make(map[string]pagePreparer),
		terminal:      closer,
		paneCtrl:      opts.paneCtrl,
		mailNotifier:  opts.mailNotifier,
		paneLife:      lifecycle,

		messaging:  messaging.New(rec.Reader(), rec.Creator()),
		shell:      shellio.New(shellio.Options{Runner: opts.shellRunner}),
		filesystem: files,
		aiTools:    tools,
		clipboard:  clipboard.New(opts.clipboard),
	}
	p.ui.RegisterDiagnostic("binding-conflicts", bindingDiagnostics)
	p.ui.RegisterCollectionProjection("query.union", p.queryUnion)
	p.ui.RegisterCollectionProjection("query.controls", p.queryControls)
	p.ui.RegisterCollectionProjection("nounGraph.subjects", p.nounExplorerSubjects)
	p.ui.RegisterCollectionProjection("nounGraph.connections", p.nounExplorerConnections)
	p.registerPipelineWorkspaceProjections()
	p.registerTextCompletionSources()
	p.serveActivity(reader.peerReader)
	reader.addSubjects(p.ui.Runtime())
	p.decks = decks.NewAt(opts.deckBaseURL, rec.Reader(), rec.Writer(), rec.Creator(), p.messaging, events.New(), opts.spawner)
	p.checklists = checklists.New(rec.Reader(), rec.Writer(), rec.Creator(), events.New())
	p.queue = queue.New(rec.Reader(), rec.Writer(), rec.Creator(), events.New())
	p.pipeline = pipeline.New(rec.Reader(), rec.Writer(), rec.Creator(), events.New())
	p.registerPipelineDispatch()
	p.refiner = p.newRefiner(rec)
	p.registerNouns()
	if store != nil {
		actor := records.DefaultActor
		actor.ID, actor.Label = "mtm.seed", "schema seeding"
		if _, err := store.EnsureSeedRecords(actor); err != nil {
			log.Printf("seed records: %v", err)
		}
	}
	for _, kind := range aitools.Kinds() {
		p.registry.RegisterSource(kind, pagedSource(reader.Query, kind))
	}
	p.registerConfigs()
	p.initExtensions(opts.extensions)
	p.serveDatabases(reader.peerReader, opts.databasePath)
	reader.add(p.extensions.OFAMReader(), extensions.ToolKind)
	p.registry.RegisterSource(extensions.ToolKind, pagedSource(reader.Query, extensions.ToolKind))
	steps := p.globalSteps()
	maps.Copy(steps, serving.DeckSteps(p.Decks()))
	maps.Copy(steps, serving.ChecklistSteps(p.Checklists()))
	p.actions = actions.New(cat.Reader(), prototypeAppRoot{proto: p}, steps)
	p.serving = serving.New(cat.Reader(), p.actions, rec, p.registry).
		WithDecks(p.Decks()).WithChecklists(p.Checklists(), data.ErrNotFound)
	return p
}

// Records returns the records subsystem.
func (p *Prototype) Records() *records.Records { return p.records }

// EntityCache returns the shared normalized entity cache.
func (p *Prototype) EntityCache() *values.EntityCache { return p.records.EntityCache() }

// DependencyIndex returns the shared O(1) reverse dependency index.
func (p *Prototype) DependencyIndex() *values.DependencyIndex { return p.records.DependencyIndex() }

// Catalog returns the catalog subsystem.
func (p *Prototype) Catalog() *catalog.Catalog { return p.catalog }

// Actions returns the actions subsystem.
func (p *Prototype) Actions() *actions.Actions { return p.actions }

// UI returns the ui subsystem.
func (p *Prototype) UI() *ui.UI { return p.ui }

// Rendering returns the rendering subsystem.
func (p *Prototype) Rendering() *rendering.Rendering { return p.rendering }

// Registry returns the registry subsystem.
func (p *Prototype) Registry() *registry.Registry { return p.registry }

// Config returns the config subsystem.
func (p *Prototype) Config() *config.Config { return p.config }

// DetachConfig stops change notifications for a retired prototype.
func (p *Prototype) DetachConfig() {
	if p.stopConfig != nil {
		p.stopConfig()
	}
}

// Decks returns the review deck subsystem.
func (p *Prototype) Decks() *decks.Decks { return p.decks }

// Checklists returns the living checklist subsystem shared by HTTP and TUI.
func (p *Prototype) Checklists() *checklists.Checklists { return p.checklists }

// Pipeline returns the deterministic composable pipeline subsystem.
func (p *Prototype) Pipeline() *pipeline.Pipeline { return p.pipeline }

// Refiner returns the task refinement subsystem.
func (p *Prototype) Refiner() *refiner.Refiner { return p.refiner }

// Messaging returns the messaging subsystem.
func (p *Prototype) Messaging() *messaging.Messaging { return p.messaging }

// Filesystem returns the filesystem subsystem.
func (p *Prototype) Filesystem() *filesystem.Filesystem { return p.filesystem }

// Serving returns the JSON-RPC transport over this prototype's own catalog,
// actions, records and registry.
func (p *Prototype) Serving() *serving.Serving { return p.serving }

// AITools returns the AI tools discovery, Skill Runner, and artifact file handler subsystem.
func (p *Prototype) AITools() *aitools.AITools { return p.aiTools }

// AsyncLoadEnabled reports whether this Prototype mounts page shells and loads
// page/region data asynchronously off the UI thread.
func (p *Prototype) AsyncLoadEnabled() bool {
	return p.asyncHost && p.settings.Bool("ui.asyncLoad", true)
}

// StartupRoute returns the route of the page the app opens on, named by
// startup.page as a page id ("panes") or id:kind ("index:task").
func (p *Prototype) StartupRoute() values.Route {
	return p.RouteForSpec(p.settings.String("startup.page", "panes"))
}

// RouteForSpec returns the route a page id ("panes") or id:kind ("index:task") names.
func (p *Prototype) RouteForSpec(spec string) values.Route {
	view, kind, _ := strings.Cut(strings.TrimSpace(spec), ":")
	route, _ := p.config.DefaultPageRoute(routeFor(view, kind)(), p.settings)
	return route
}

// TasksRoute returns the configured route for Tasks based on tasks.defaultView.
func (p *Prototype) TasksRoute() values.Route {
	route, _ := p.config.DefaultPageRoute(p.tasksRoute(), p.settings)
	return route
}

func (p *Prototype) tasksRoute() values.Route {
	if p.settings.String("tasks.defaultView", "outline") == "table" {
		return values.Route{View: "index", Params: values.Map{"kind": "task"}}
	}
	return values.Route{View: "outline", Params: values.Map{"kind": "task"}}
}

// Step runs one input-to-frame turn through the subsystem entry points and
// keeps it as one Frame, however many evaluations and paints it took.
func (p *Prototype) Step(prev values.Screen, ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	turn := p.newTurn(prev, p.beginFrame(prev, ev, target))
	screen, paint, effects, err := turn.Run(ev, target)
	p.recordFrame(turn.frame.finish(screen, paint, effects, err))
	return screen, paint, effects, err
}

// TurnCoordinator owns the current screen and ordered effects of an input turn.
type TurnCoordinator struct {
	proto          *Prototype
	mounts         []values.ResourceMount
	screen         values.Screen
	effects        []values.Effect
	frame          *Frame // what this turn, and any turn replaying its event, captures
	refreshedSnap  refreshSnapshot
	refreshedReady bool
	jumpBefore     *values.Screen
}

type refreshSnapshot struct {
	rev     int64
	z       int
	route   string
	leaf    string
	pageRev int64
	leafRev int64
}

func (t *TurnCoordinator) captureRefreshSnapshot() refreshSnapshot {
	top := t.screen.Top()
	page := top.Page()
	leaf, _ := page.FocusedLeaf()
	return refreshSnapshot{
		rev:     t.proto.reader.Rev(),
		z:       top.Z(),
		route:   page.Route().Key(),
		leaf:    leaf.Route().Key(),
		pageRev: page.Revision(),
		leafRev: leaf.Revision(),
	}
}

func (t *TurnCoordinator) syncRefreshTop() error {
	snap := t.captureRefreshSnapshot()
	if t.refreshedReady && snap == t.refreshedSnap {
		return nil
	}
	if err := t.refreshTop(); err != nil {
		return err
	}
	t.refreshedSnap = t.captureRefreshSnapshot()
	t.refreshedReady = true
	return nil
}

func (p *Prototype) newTurn(prev values.Screen, frame *Frame) TurnCoordinator {
	if p.asyncHost {
		prev = prev.WithFilterDelay(time.Duration(p.settings.Int("filter.delayMs", 100)) * time.Millisecond)
	}
	p.ui.Runtime().Sync(prev)
	return TurnCoordinator{proto: p, mounts: prev.MountedResources(), screen: prev, frame: frame}
}

// ApplyEvaluation refreshes live data, applies input, and reports whether the
// same event must be evaluated again after completing a shorter chord.
func (t *TurnCoordinator) ApplyEvaluation(ev values.InputEvent) (bool, error) {
	if err := t.syncRefreshTop(); err != nil {
		return false, err
	}
	eval := t.proto.Actions().Evaluate(ev, t.screen)
	t.frame.evaluated(ev, t.screen, eval)
	t.screen = eval.Screen()
	if fx, ok := eval.TimeoutEffect(); ok {
		t.effects = append(t.effects, fx)
	}
	if t.applyInput(eval, ev) {
		return true, nil
	}
	return false, t.syncRefreshTop()
}

func (t *TurnCoordinator) applyInput(eval values.Evaluation, ev values.InputEvent) bool {
	if eval.Ready() {
		before := t.screen
		t.jumpBefore = &before
		run := t.proto.Actions().Execute(eval)
		t.frame.ran(run)
		t.applyRun(run)
		return eval.NeedsReplay()
	}
	if fx, ok := eval.PassThroughEffect(ev); ok {
		t.effects = append(t.effects, fx)
	}
	return false
}

func (t *TurnCoordinator) applyRun(run values.ActionRun) {
	t.screen = run.Screen()
	t.effects = append(t.effects, run.Effects()...)
	if run.Failed() {
		t.screen = t.screen.Notify(run.ErrorToast())
	}
}

// Replay evaluates the same event against the action's result and preserves
// effects emitted before the replay.
func (t *TurnCoordinator) Replay(ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	t.recordJump()
	turn := t.proto.newTurn(t.screen, t.frame)
	screen, frame, effects, err := turn.Run(ev, target)
	return screen, frame, append(t.effects, effects...), err
}

// Run evaluates, advances previews, and renders one turn.
func (t *TurnCoordinator) Run(ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	spawnInput, overlaid := values.Ref{}, values.Screen{}
	switch input := ev.(type) {
	case values.PasteEvent:
		ev = t.preparePaste(input)
	case values.LayoutEvent, values.StoreRevEvent:
		t.scheduleAsyncLoads()
		return t.Render(target)
	case values.PageLoadedEvent:
		input.Page = input.Page.RecheckPaneSnapshot()
		if !t.applyPageLoaded(input) {
			return t.Render(target)
		}
		t.AdvancePreviews(ev)
		if err := t.syncCollections(); err != nil {
			return t.result(values.Frame{}, err)
		}
		t.scheduleAsyncLoads()
		return t.Render(target)
	case values.RegionLoadedEvent:
		if !t.applyRegionLoaded(input) {
			return t.Render(target)
		}
		t.AdvancePreviews(ev)
		if err := t.syncCollections(); err != nil {
			return t.result(values.Frame{}, err)
		}
		t.scheduleAsyncLoads()
		return t.Render(target)
	case values.SettleEvent:
		if screen, command, ok := t.screen.SettleChange(input); ok {
			t.screen = screen
			ev = values.CommandEvent{Command: command}
		}
	case values.TerminalFrameEvent:
		buffer := input.TerminalBuffer()
		t.screen = t.screen.WithTerminalBuffer(buffer)
		if buffer.Error() == "" || buffer.Running() {
			t.proto.observePanes(values.PaneLivenessEvent{At: t.frame.At(), Running: map[string]bool{buffer.PaneID(): buffer.Running()}})
		}
		return t.Render(target)
	case values.PaneLivenessEvent:
		t.proto.observePanes(input)
		return t.Render(target)
	case values.TerminalSpawnEvent:
		if input.Error() != "" {
			t.screen = t.screen.Notify(values.Toast{Message: input.Error(), Tone: "error"})
			return t.Render(target)
		}
		args := values.Args{"ref": input.Ref()}
		overlaid = t.screen
		if host := input.TabTarget(); host != "" {
			args["tabTarget"] = host
			if origin := input.OriginFocus(); origin != "" {
				args["originFocus"] = origin
			}
			if input.FocusHost() {
				t.screen = t.screen.FocusTabHost(host)
			}
		}
		if t.proto.settings.Bool("terminal.autoEnterLiveOnSpawn", true) {
			spawnInput = input.Ref()
			if !t.proto.settings.Bool("panes.neverAutoLiveOnCycle", true) {
				args["params"] = values.Map{"mode": values.TerminalInputMode}
			}
		}
		ev = values.CommandEvent{Command: values.Command{Verb: "terminal.open", Args: args}}
	}
	replay, err := t.ApplyEvaluation(ev)
	if err != nil {
		return t.result(values.Frame{}, err)
	} else if replay {
		return t.Replay(ev, target)
	}
	t.screen = t.screen.KeepOverlays(overlaid).EnterFocusedTerminal(spawnInput.ID)
	t.AdvancePreviews(ev)
	if err := t.syncCollections(); err != nil {
		return t.result(values.Frame{}, err)
	}
	t.recordJump()
	t.scheduleAsyncLoads()
	return t.Render(target)
}

// AdvancePreviews settles the event, then follows the current selection.
func (t *TurnCoordinator) AdvancePreviews(ev values.InputEvent) {
	if settle, ok := ev.(values.SettleEvent); ok {
		if settle.Filter {
			t.screen = t.screen.SettleFilter(settle)
		} else {
			t.screen = t.proto.settlePreview(t.screen, settle)
		}
	}
	next, effects := t.proto.syncPreviews(t.screen)
	t.screen = next
	t.effects = append(t.effects, effects...)
}

// Render paints the screen and emits resource effects after the layout is known.
func (t *TurnCoordinator) Render(target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	// Layout and resource-frame events also present the current live graph.
	// Refresh owns data access; the renderer still consumes only value trees.
	// Return focus before a refresh can replace the exited terminal's tab.
	if err := t.settleExitedTerminals(); err != nil {
		return t.result(values.Frame{}, err)
	}
	if err := t.syncRefreshTop(); err != nil {
		return t.result(values.Frame{}, err)
	}
	t.trackPageUsage()
	t.screen = t.screen.WithActiveProject(t.proto.activeProjectLabel())
	t.proto.ui.Runtime().Sync(t.screen)
	frame, err := t.paint(target)
	if err != nil {
		return t.result(frame, err)
	}
	priorMounts := t.screen.MountedResources()
	var reflow bool
	t.screen, reflow = t.screen.WithSize(frame.Size()).Reflow(frame.Layout())
	nextMounts := t.screen.MountedResources()
	if reflow || len(nextMounts) > 0 && !slices.Equal(priorMounts, nextMounts) {
		frame, err = t.paint(target)
		if err != nil {
			return t.result(frame, err)
		}
		t.screen = t.screen.WithLayout(frame.Layout())
	}
	t.effects = append(t.effects, t.screen.ResourceDiffFrom(t.mounts)...)
	return t.result(frame, nil)
}

// paint draws the screen and captures the projection it drew; a second paint
// of the turn replaces the first.
func (t *TurnCoordinator) paint(target values.RenderTarget) (values.Frame, error) {
	tree := t.proto.UI().Project(t.screen)
	t.frame.projected(tree)
	subject, order := tree.FocusedPropertyOrder()
	t.screen = t.screen.WithPropertyOrder(subject, order)
	return t.proto.Rendering().Paint(tree, target)
}

func (p *Prototype) observePanes(event values.PaneLivenessEvent) {
	p.paneLife.Observe(event, values.PaneDeadGrace(p.settings))
}

func (t *TurnCoordinator) settleExitedTerminals() error {
	p := t.proto
	t.screen = t.screen.WithPaneExpiry(p.paneLife.NextExpiry(values.PaneDeadGrace(p.settings)))
	if len(p.paneLife.PaneExits().DiedAt) == 0 {
		return nil
	}
	var fallback values.Page
	if t.screen.NeedsTerminalFallback() {
		route := p.TasksRoute()
		if view := p.domainHostView(t.screen.Top().Page().Domain()); view != "" {
			route = values.Route{View: view}
		}
		var err error
		fallback, err = p.openPageForScreen(route)
		if err != nil {
			return err
		}
	}
	t.screen = t.screen.CloseExitedTerminals(fallback)
	t.scheduleAsyncLoads()
	return nil
}

func (t *TurnCoordinator) result(frame values.Frame, err error) (values.Screen, values.Frame, []values.Effect, error) {
	t.proto.ui.Runtime().Sync(t.screen)
	t.effects = t.screen.AdmitTerminalSends(t.effects)
	return t.screen, frame, t.effects, err
}

func (p *Prototype) baseSteps() map[string]func(values.RunState, values.Args) values.RunState {
	steps := map[string]func(values.RunState, values.Args) values.RunState{
		"crossref.pick":           p.stepCrossRefPick,
		"crossref.open":           p.stepCrossRefOpen,
		"records.related":         p.stepRecordsRelated,
		"records.query":           p.stepRecordsQuery,
		"records.visibleUnread":   p.stepVisibleUnread,
		"records.markAllRead":     p.stepMarkAllRead,
		"record.markRead":         p.stepRecordMarkRead,
		"record.markUnread":       p.stepRecordMarkUnread,
		"record.toggleRead":       p.stepRecordToggleRead,
		"record.runAction":        p.stepRunRecordAction,
		"record.routeChoices":     p.stepRecordRouteChoices,
		"records.confirmUndo":     p.stepRecordsConfirmUndo,
		"records.undo":            p.stepRecordsUndo,
		"records.load":            p.stepRecordsLoad,
		"records.create":          p.stepRecordsCreate,
		"query.presets":           p.stepQueryPresets,
		"query.preset.save":       p.stepSaveQueryPreset,
		"query.preset.toggle":     p.stepToggleQueryPreset,
		"records.patchMany":       p.stepRecordsPatchMany,
		"record.set":              p.stepRecordSet,
		"record.prop.cycle":       p.stepRecordPropCycle,
		"record.prop.toggle":      p.stepRecordPropToggle,
		"binding.set":             p.stepBindingSet,
		"bindingMatrix.open":      p.stepBindingMatrixOpen,
		"bindingMatrix.change":    p.stepBindingMatrixChange,
		"bindingMatrix.enter":     p.stepBindingMatrixEnter,
		"bindingMatrix.context":   p.stepBindingMatrixContext,
		"bindingMatrix.create":    p.stepBindingMatrixCreate,
		"decision.submit":         p.stepDecisionSubmit,
		"approval.allowOnce":      p.stepApprovalAllowOnce,
		"approval.allowAlways":    p.stepApprovalAllowAlways,
		"approval.deny":           p.stepApprovalDeny,
		"approval.submitFeedback": p.stepApprovalSubmitFeedback,
		"approval.chooseOption":   p.stepApprovalChooseOption,
		"approval.jumpPane":       p.stepApprovalJumpPane,
		"registry.kinds":          p.stepRegistryKinds,
		"registry.page":           p.stepRegistryPage,
		"route.open":              p.stepRouteOpen,
		"route.push":              p.stepRoutePush,
		"screen.selectTab":        p.stepSelectTab,
		"terminal.spawn":          p.stepTerminalSpawn,
		"terminal.close":          p.stepTerminalClose,
		"app.quickAdd":            p.stepQuickAdd,
		"quickAdd.submit":         p.stepQuickAddSubmit,
		"link.open":               p.stepLinkOpen,
		"link.yank":               p.stepLinkYank,
		"app.pinProject":          p.stepPinProject,
		"panes.pickFocusProject":  p.stepPickPanesFocusProject,
		"panes.switches":          p.stepPanesSwitches,
		"panes.toggleSwitch":      p.stepPanesToggleSwitch,
		"view.switches":           p.stepViewSwitches,
		"view.toggleSwitch":       p.stepViewToggleSwitch,
		"input.showActions":       p.stepShowInputActions,
		"app.unpinProject":        p.stepUnpinProject,
		"navigation.jumpBack":     p.stepJumpBack,
		"navigation.jumpForward":  p.stepJumpForward,
		"db.inspect":              p.stepDatabaseInspect,
		"db.sync":                 p.stepDatabaseSync,
		"db.cutover":              p.stepDatabaseCutover,
		"db.switch":               p.stepDatabaseSwitch,
		"db.syncSummary":          p.stepDatabaseSyncSummary,
		"db.otherDatabases":       p.stepOtherDatabases,
		"db.checkPair":            p.stepDatabaseCheckPair,
		"ofam.install":            p.stepOFAMInstall,
		"ofam.refresh":            p.stepOFAMRefresh,
		"ofam.installed":          p.stepOFAMInstalled,
		"aitools.prepare":         p.stepAIPrepare,
		"aitools.invoke":          p.stepAIInvoke,
		"aitools.launch_handler":  p.stepLaunchHandler,
		"aitools.record_artifact": p.stepRecordArtifact,
		"ui.pick":                 p.stepUIPick,
		"picker.chooseHint":       p.stepPickerChooseHint,
		"ui.notify":               p.stepUINotify,
		"ui.commands.open":        p.stepCommandsOpen,
		"ui.commands.openContext": p.stepCommandsOpenContext,
		"ui.commands.choose":      p.stepCommandsChoose,
		"commands.natural":        p.stepCommandsNatural,
		"bindings.active":         p.stepBindingsActive,
		"context.ref":             p.stepContextRef,
		"context.subjects":        p.stepContextSubjects,
		"context.settings":        p.stepContextSettings,
		"extension.refresh":       p.stepExtensionRefresh,
	}
	p.registerMarkdownSteps(steps)
	p.registerNounExplorerSteps(steps)
	p.registerSearchSteps(steps)
	p.registerUserPageSteps(steps)
	p.registerPipelineSteps(steps)
	return steps
}

func (p *Prototype) stepRecordSet(rs values.RunState, args values.Args) values.RunState {
	return p.stepRecordCapability(rs, args, "record.set")
}

func (p *Prototype) stepRecordPropCycle(rs values.RunState, args values.Args) values.RunState {
	return p.stepRecordCapability(rs, args, "record.prop.cycle")
}

func (p *Prototype) stepRecordPropToggle(rs values.RunState, args values.Args) values.RunState {
	return p.stepRecordCapability(rs, args, "record.prop.toggle")
}

func (p *Prototype) stepRecordCapability(rs values.RunState, args values.Args, verb string) values.RunState {
	rec, err := p.readStepRecord(args, "record")
	if err != nil && args["record"] == nil {
		if subject, ok := rs.Value("$subject"); ok {
			if srec, isRec := subject.(values.Record); isRec {
				rec, err = srec, nil
			} else if ref, ok := (values.Args{"record": subject}).Ref("record"); ok {
				rec, err = p.reader.Load(ref)
			}
		}
	}
	if err != nil {
		return rs.Fail(err)
	}
	for _, c := range rec.Capabilities() {
		if c.Name == verb {
			return c.Apply(rs, args)
		}
	}
	if !rec.Ref().IsZero() && p.reader != nil {
		if loaded, lerr := p.reader.Load(rec.Ref()); lerr == nil {
			for _, c := range loaded.Capabilities() {
				if c.Name == verb {
					return c.Apply(rs, args)
				}
			}
		}
	}
	return rs.Fail(fmt.Errorf("%s is unavailable for %s", verb, rec.Ref()))
}

func (p *Prototype) stepRecordsRelated(rs values.RunState, a values.Args) values.RunState {
	ref, ok := a.Ref("from")
	if !ok {
		return rs.Fail(fmt.Errorf("records.related: missing from ref"))
	}
	rec, err := p.reader.Load(ref)
	if err != nil {
		if errors.Is(err, data.ErrNotFound) {
			return rs.WithValue(a.String("as", ""), values.NewRecordSet(nil, p.reader))
		}
		return rs.Fail(err)
	}
	set := rec.Related(a.Strings("hops")...)
	return rs.WithValue(a.String("as", ""), set)
}

func (p *Prototype) stepReturnToPreviousRoute(rs values.RunState) values.RunState {
	return p.stepJumpBack(rs, nil)
}

func (p *Prototype) stepRoutePush(rs values.RunState, a values.Args) values.RunState {
	route, err := p.resolveRouteArg(rs, a)
	if err == nil {
		route, err = p.defaultPageRoute(route, a)
	}
	if err != nil {
		return rs.Fail(err)
	}
	top := rs.Screen().Top()
	if top.Z() > 0 && top.Page().Route().Key() == route.Key() {
		return rs
	}
	page, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().Push(page))
}

func (p *Prototype) activateLiveTab(rs values.RunState, screen values.Screen, tab values.Page, recordJump bool) values.RunState {
	if recordJump {
		screen = screen.OpenTab(tab)
	} else {
		screen = screen.ActivateRoutePage(tab)
	}
	if !p.AsyncLoadEnabled() && tab.Revision() != p.reader.Rev() {
		refreshed, err := screen.RefreshTop()
		if err != nil {
			return rs.Fail(err)
		}
		screen = refreshed
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) resolveRouteArg(rs values.RunState, a values.Args) (values.Route, error) {
	route, err := p.resolveRouteTarget(rs, a)
	if err != nil {
		return values.Route{}, err
	}
	return routeWithParams(route, a), nil
}

// routeWithParams keeps top-level route payload and lets nested caller params
// override it. Route action arguments are consumed before applying that merge.
func routeWithParams(route values.Route, args values.Args) values.Route {
	payload := maps.Clone(values.Map(args))
	nested, _ := argumentMap(payload["params"])
	for _, name := range [...]string{"view", "page", "ref", "fallbackRef", "toggle", "tabTarget", "originFocus", "topTab", "exactPage", "params", "refKinds", "replaceTab", "defaultAction", "behaviorSlot"} {
		delete(payload, name)
	}
	if len(payload) == 0 && len(nested) == 0 {
		return route
	}
	params := make(values.Map, len(route.Params)+len(payload)+len(nested))
	maps.Copy(params, route.Params)
	maps.Copy(params, payload)
	maps.Copy(params, nested)
	route.Params = params
	return route
}

func argumentMap(raw any) (values.Map, bool) {
	switch obj := raw.(type) {
	case values.Map:
		return obj, true
	case values.Args:
		return values.Map(obj), true
	default:
		return nil, false
	}
}

func (p *Prototype) resolveRouteTarget(rs values.RunState, a values.Args) (values.Route, error) {
	ref, ok := a.Ref("ref")
	if !ok {
		ref, ok = a.Ref("fallbackRef")
	}
	if ok {
		if view := a.String("view", ""); view != "" && p.AsyncLoadEnabled() {
			r := ref
			return values.Route{View: view, Ref: &r}, nil
		}
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		if rec, sel := region.Selected(); sel && rec.Ref() == ref {
			if view := a.String("view", ""); view != "" {
				return rec.Route(view), nil
			}
			return p.config.DefaultRoute(rec, p.settings)
		}
		rec, err := p.reader.Load(ref)
		if err != nil {
			return values.Route{}, err
		}
		if view := a.String("view", ""); view != "" {
			return rec.Route(view), nil
		}
		return p.config.DefaultRoute(rec, p.settings)
	}
	if view := a.String("view", ""); view != "" {
		return values.Route{View: view}, nil
	}
	if subject, ok := rs.Value("$subject"); ok {
		if rec, ok := subject.(values.Record); ok && !rec.Ref().IsZero() {
			return p.config.DefaultRoute(rec, p.settings)
		}
	}
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	if rec, ok := region.Selected(); ok {
		return p.config.DefaultRoute(rec, p.settings)
	}
	return values.Route{}, fmt.Errorf("route.open: no target ref or view")
}

func (p *Prototype) stepSelectTab(rs values.RunState, a values.Args) values.RunState {
	return rs.WithScreen(rs.Screen().SelectTab(a.Int("number", 0)))
}

func (p *Prototype) stepTerminalClose(rs values.RunState, args values.Args) values.RunState {
	ref, found := args.Ref("ref")
	if !found {
		subject, _ := rs.Value("$subject")
		ref, _ = (values.Args{"subject": subject}).Ref("subject")
	}
	screen, err := p.closePane(rs.Screen(), ref)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) stepUINotify(rs values.RunState, a values.Args) values.RunState {
	msg := a.String("text", "")
	tone := a.String("tone", "info")
	return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: msg, Tone: tone}))
}

// prototypeAppRoot provides root app-level capabilities.
type prototypeAppRoot struct {
	proto *Prototype
}

func (a prototypeAppRoot) NounKind() string  { return "app" }
func (a prototypeAppRoot) Title() string     { return "Matomeru" }
func (a prototypeAppRoot) LocalMode() string { return "" }
func (a prototypeAppRoot) Ref() values.Ref   { return values.Ref{Kind: "app", ID: "root"} }

func (a prototypeAppRoot) Capabilities() []values.Capability {
	return []values.Capability{
		a.screenCap("app.cancel", "cancel", navigation.CancelOverlay),
		a.openTabCap("app.openTasks", "tasks", a.proto.tasksRoute),
		a.openTabCap("app.openPortal", "project portal", routeFor("portal", "")),
		a.openTabCap("app.openPanes", "live panes", routeFor("panes", "")),
		a.screenCap("app.clearToasts", "clear toasts", values.Screen.ClearToasts),
		a.capability("app.quit", "quit", func(rs values.RunState, _ values.Args) values.RunState {
			return rs.WithEffect(values.Effect{Kind: "quit"})
		}),
	}
}

func (a prototypeAppRoot) screenCap(name, hint string, change func(values.Screen) values.Screen) values.Capability {
	return a.capability(name, hint, func(rs values.RunState, _ values.Args) values.RunState {
		return rs.WithScreen(change(rs.Screen()))
	})
}

func (a prototypeAppRoot) openTabCap(name, hint string, route func() values.Route) values.Capability {
	return a.capability(name, hint, func(rs values.RunState, _ values.Args) values.RunState {
		target, err := a.proto.config.DefaultPageRoute(route(), a.proto.settings)
		if err != nil {
			return rs.Fail(err)
		}
		screen := rs.Screen()
		if tab, exists := screen.TabForRoute(target); exists {
			return a.proto.activateLiveTab(rs, screen, tab, true)
		}
		page, err := a.proto.openPageForScreen(target)
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithScreen(screen.OpenTab(page))
	})
}

func (a prototypeAppRoot) capability(name, hint string, apply func(values.RunState, values.Args) values.RunState) values.Capability {
	return values.Capability{Name: name, Hint: hint, Owner: a.Ref(), Apply: apply}
}

func routeFor(view, kind string) func() values.Route {
	return func() values.Route {
		if kind == "" {
			return values.Route{View: view}
		}
		return values.Route{View: view, Params: values.Map{"kind": kind}}
	}
}
