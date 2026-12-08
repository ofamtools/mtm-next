package subsystems

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/aitools"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/checklists"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/decks"
	"ofam.dev/mtm-next/subsystems/events"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/messaging"
	"ofam.dev/mtm-next/subsystems/navigation"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/registry"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/serving"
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
	decks      *decks.Decks
	messaging  *messaging.Messaging
	filesystem *filesystem.Filesystem
	serving    *serving.Serving
	aiTools    *aitools.AITools

	settings values.SettingsReader
	reader   values.GraphReader

	undoMu sync.Mutex
	undo   []undoEntry
	clock  func() time.Time
}

type undoEntry struct {
	ref   values.Ref
	title string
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
	return newConfiguredPrototype(store, settings, cfg, aitools.New(aitools.Options{}), options...)
}

// PrototypeOption configures the host's integration with a prototype.
type PrototypeOption func(*prototypeOptions)

type prototypeOptions struct {
	deckBaseURL string
	spawner     decks.Spawner
	clock       func() time.Time
}

// WithDeckHost sets the public origin and optional new-agent spawner for Review Decks.
func WithDeckHost(baseURL string, spawner decks.Spawner) PrototypeOption {
	return func(opts *prototypeOptions) {
		opts.deckBaseURL, opts.spawner = baseURL, spawner
	}
}

// WithClock overrides the wall clock used for toast timestamps and expiry.
func WithClock(now func() time.Time) PrototypeOption {
	return func(opts *prototypeOptions) {
		opts.clock = now
	}
}

func newConfiguredPrototype(store *data.Store, settings values.SettingsReader, cfg *config.Config, tools *aitools.AITools, options ...PrototypeOption) *Prototype {
	var opts prototypeOptions
	for _, apply := range options {
		apply(&opts)
	}
	rec := records.New(store)
	cat := catalog.New()
	live := layeredSettings{first: settings, then: cfg.Settings()}
	files, _ := filesystem.Get(filesystem.DefaultKey)
	reader := newPeerReader(cfg.Over(rec.Reader()))
	reader.add(files.Reader(), filesystem.Kind)
	reader.add(tools.Reader(), aitools.Kinds()...)
	p := &Prototype{
		records:   rec,
		catalog:   cat,
		ui:        ui.NewConfigured(reader, live, cfg.Pages()),
		rendering: rendering.NewWithSettings(live),
		registry:  registry.New(),
		config:    cfg,
		settings:  live,
		reader:    reader,

		messaging:  messaging.New(rec.Reader(), rec.Creator()),
		filesystem: files,
		aiTools:    tools,
		clock:      opts.clock,
	}
	reader.addSubjects(p.ui.Runtime())
	p.decks = decks.NewAt(opts.deckBaseURL, rec.Reader(), rec.Writer(), rec.Creator(), p.messaging, events.New(), opts.spawner)
	p.checklists = checklists.New(rec.Reader(), rec.Writer(), rec.Creator(), events.New())
	p.registerNouns()
	for _, kind := range aitools.Kinds() {
		p.registry.RegisterSource(kind, pagedSource(reader.Query, kind))
	}
	p.registerConfigs()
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

// Decks returns the review deck subsystem.
func (p *Prototype) Decks() *decks.Decks { return p.decks }

// Checklists returns the living checklist subsystem shared by HTTP and TUI.
func (p *Prototype) Checklists() *checklists.Checklists { return p.checklists }

// Messaging returns the messaging subsystem.
func (p *Prototype) Messaging() *messaging.Messaging { return p.messaging }

// Filesystem returns the filesystem subsystem.
func (p *Prototype) Filesystem() *filesystem.Filesystem { return p.filesystem }

// Serving returns the JSON-RPC transport over this prototype's own catalog,
// actions, records and registry.
func (p *Prototype) Serving() *serving.Serving { return p.serving }

// AITools returns the AI tools discovery, Skill Runner, and artifact file handler subsystem.
func (p *Prototype) AITools() *aitools.AITools { return p.aiTools }

// TasksRoute returns the configured route for Tasks based on tasks.defaultView.
func (p *Prototype) TasksRoute() values.Route {
	if p.settings.String("tasks.defaultView", "outline") == "table" {
		return values.Route{View: "index", Params: values.Map{"kind": "task"}}
	}
	return values.Route{View: "outline", Params: values.Map{"kind": "task"}}
}

// Step runs one input-to-frame turn through the subsystem entry points.
func (p *Prototype) Step(prev values.Screen, ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	turn := p.newTurn(prev)
	return turn.Run(ev, target)
}

// TurnCoordinator owns the current screen and ordered effects of an input turn.
type TurnCoordinator struct {
	proto    *Prototype
	previous values.Screen
	screen   values.Screen
	effects  []values.Effect
}

func (p *Prototype) newTurn(prev values.Screen) TurnCoordinator {
	p.ui.Runtime().Sync(prev)
	return TurnCoordinator{proto: p, previous: prev, screen: prev}
}

// ApplyEvaluation refreshes live data, applies input, and reports whether the
// same event must be evaluated again after completing a shorter chord.
func (t *TurnCoordinator) ApplyEvaluation(ev values.InputEvent) (bool, error) {
	ready, err := t.screen.RefreshTop()
	if err != nil {
		return false, err
	}
	eval := t.proto.Actions().Evaluate(ev, ready)
	t.screen = eval.Screen()
	if fx, ok := eval.TimeoutEffect(); ok {
		t.effects = append(t.effects, fx)
	}
	if t.applyInput(eval, ev) {
		return true, nil
	}
	t.screen, err = t.screen.RefreshTop()
	return false, err
}

func (t *TurnCoordinator) applyInput(eval values.Evaluation, ev values.InputEvent) bool {
	if eval.Ready() {
		cmd, _ := eval.Command()
		t.applyRun(cmd, t.proto.Actions().Execute(eval))
		return eval.NeedsReplay()
	}
	if fx, ok := eval.PassThroughEffect(ev); ok {
		t.effects = append(t.effects, fx)
	}
	return false
}

func (t *TurnCoordinator) applyRun(cmd values.Command, run values.ActionRun) {
	t.screen = run.Screen()
	t.effects = append(t.effects, run.Effects()...)
	if run.Failed() {
		t.screen = t.screen.NotifyAt(values.Toast{
			Message: humanizeError(run.Err()),
			Tone:    "error",
		}, t.proto.now())
		return
	}
	if run.Completed() {
		t.recordMutationFeedback(cmd, run)
	}
}

// Replay evaluates the same event against the action's result and preserves
// effects emitted before the replay.
func (t *TurnCoordinator) Replay(ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	screen, frame, effects, err := t.proto.Step(t.screen, ev, target)
	return screen, frame, append(t.effects, effects...), err
}

// Run evaluates, advances previews, and renders one turn.
func (t *TurnCoordinator) Run(ev values.InputEvent, target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	t.screen = t.screen.PruneToasts(t.proto.now())
	switch input := ev.(type) {
	case values.LayoutEvent:
		return t.Render(target)
	case values.TerminalFrameEvent:
		t.screen = t.screen.WithTerminalBuffer(input.TerminalBuffer())
		return t.Render(target)
	case values.TerminalSpawnEvent:
		if input.Error() != "" {
			t.screen = t.screen.NotifyAt(values.Toast{Message: humanizeErrorString(input.Error()), Tone: "error"}, t.proto.now())
			return t.Render(target)
		}
		args := values.Args{"ref": input.Ref()}
		if host := input.TabTarget(); host != "" {
			args["tabTarget"] = host
			args["params"] = values.Map{"mode": values.TerminalInputMode}
		}
		ev = values.CommandEvent{Command: values.Command{Verb: "terminal.open", Args: args}}
	}
	replay, err := t.ApplyEvaluation(ev)
	if err != nil {
		return t.result(values.Frame{}, err)
	} else if replay {
		return t.Replay(ev, target)
	}
	t.AdvancePreviews(ev)
	t.screen, err = t.screen.SyncCollections()
	if err != nil {
		return t.result(values.Frame{}, err)
	}
	return t.Render(target)
}

// AdvancePreviews settles the event, then follows the current selection.
func (t *TurnCoordinator) AdvancePreviews(ev values.InputEvent) {
	if settle, ok := ev.(values.SettleEvent); ok {
		t.screen = t.proto.settlePreview(t.screen, settle)
	}
	next, effects := t.proto.syncPreviews(t.screen)
	t.screen = next
	t.effects = append(t.effects, effects...)
}

// Render paints the screen and emits resource effects after the layout is known.
func (t *TurnCoordinator) Render(target values.RenderTarget) (values.Screen, values.Frame, []values.Effect, error) {
	// Layout and resource-frame events also present the current live graph.
	// Refresh owns data access; the renderer still consumes only value trees.
	fresh, err := t.screen.RefreshTop()
	if err != nil {
		return t.result(values.Frame{}, err)
	}
	t.screen = fresh
	t.proto.ui.Runtime().Sync(t.screen)
	frame, err := t.proto.Rendering().Paint(t.proto.UI().Project(t.screen), target)
	if err != nil {
		return t.result(frame, err)
	}
	priorMounts := t.screen.MountedResources()
	var reflow bool
	t.screen, reflow = t.screen.WithSize(frame.Size()).Reflow(frame.Layout())
	nextMounts := t.screen.MountedResources()
	if reflow || len(nextMounts) > 0 && !slices.Equal(priorMounts, nextMounts) {
		frame, err = t.proto.Rendering().Paint(t.proto.UI().Project(t.screen), target)
		if err != nil {
			return t.result(frame, err)
		}
		t.screen = t.screen.WithLayout(frame.Layout())
	}
	t.effects = append(t.effects, t.previous.ResourceDiff(t.screen)...)
	return t.result(frame, nil)
}

func (t *TurnCoordinator) result(frame values.Frame, err error) (values.Screen, values.Frame, []values.Effect, error) {
	t.proto.ui.Runtime().Sync(t.screen)
	return t.screen, frame, t.effects, err
}

func (p *Prototype) baseSteps() map[string]func(values.RunState, values.Args) values.RunState {
	return map[string]func(values.RunState, values.Args) values.RunState{
		"crossref.pick":           p.stepCrossRefPick,
		"crossref.open":           p.stepCrossRefOpen,
		"records.related":         p.stepRecordsRelated,
		"records.query":           p.stepRecordsQuery,
		"records.load":            p.stepRecordsLoad,
		"records.create":          p.stepRecordsCreate,
		"records.patchMany":       p.stepRecordsPatchMany,
		"record.set":              p.stepRecordSet,
		"record.prop.cycle":       p.stepRecordPropCycle,
		"record.undo":             p.stepRecordUndo,
		"question.submit":         p.stepQuestionSubmit,
		"registry.kinds":          p.stepRegistryKinds,
		"registry.page":           p.stepRegistryPage,
		"route.open":              p.stepRouteOpen,
		"route.push":              p.stepRoutePush,
		"screen.selectTab":        p.stepSelectTab,
		"terminal.spawn":          p.stepTerminalSpawn,
		"navigation.jumpBack":     p.stepJumpBack,
		"navigation.jumpForward":  p.stepJumpForward,
		"aitools.prepare":         p.stepAIPrepare,
		"aitools.invoke":          p.stepAIInvoke,
		"aitools.launch_handler":  p.stepLaunchHandler,
		"aitools.record_artifact": p.stepRecordArtifact,
		"ui.pick":                 p.stepUIPick,
		"ui.notify":               p.stepUINotify,
		"ui.commands.open":        p.stepCommandsOpen,
		"ui.commands.openContext": p.stepCommandsOpenContext,
		"ui.commands.choose":      p.stepCommandsChoose,
		"bindings.active":         p.stepBindingsActive,
		"context.subjects":        p.stepContextSubjects,
	}
}

func (p *Prototype) stepRecordSet(rs values.RunState, args values.Args) values.RunState {
	return p.stepRecordCapability(rs, args, "record.set")
}

func (p *Prototype) stepRecordPropCycle(rs values.RunState, args values.Args) values.RunState {
	return p.stepRecordCapability(rs, args, "record.prop.cycle")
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

func (p *Prototype) stepRouteOpen(rs values.RunState, a values.Args) values.RunState {
	if a["page"] != nil {
		entry, err := p.readStepRecord(a, "page")
		if err != nil {
			return rs.Fail(err)
		}
		if entry.Kind() != "page" {
			return rs.Fail(fmt.Errorf("route.open: expected a page record, got %s", entry.Ref()))
		}
		cfg, err := values.DecodePageConfig(entry)
		if err != nil {
			return rs.Fail(err)
		}
		a = maps.Clone(a)
		delete(a, "page")
		if _, hasRef := a.Ref("ref"); cfg.OpenWith != "" && !hasRef {
			return rs.Invoke(values.Command{Verb: cfg.OpenWith, Args: a})
		}
		a["view"] = entry.Ref().ID
	}
	route, err := p.resolveRouteArg(rs, a)
	if err != nil {
		return rs.Fail(err)
	}
	if a.Bool("toggle", false) && rs.Screen().ActiveRoute().Key() == route.Key() {
		return p.stepReturnToPreviousRoute(rs)
	}
	if params, ok := a["params"].(values.Map); ok {
		merged := make(values.Map, len(route.Params)+len(params))
		maps.Copy(merged, route.Params)
		maps.Copy(merged, params)
		route.Params = merged
	}
	tabTarget := a.String("tabTarget", "")
	if tabTarget == "" {
		if tab, exists := rs.Screen().TabForRoute(route); exists {
			return p.activateLiveTab(rs, rs.Screen(), tab, true)
		}
	}
	page, err := p.ui.Open(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().OpenTargetTab(tabTarget, page))
}

func (p *Prototype) stepReturnToPreviousRoute(rs values.RunState) values.RunState {
	return p.stepJumpBack(rs, nil)
}

func (p *Prototype) stepRoutePush(rs values.RunState, a values.Args) values.RunState {
	route, err := p.resolveRouteArg(rs, a)
	if err != nil {
		return rs.Fail(err)
	}
	top := rs.Screen().Top()
	if top.Z() > 0 && top.Page().Route().Key() == route.Key() {
		return rs
	}
	page, err := p.ui.Open(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().Push(page))
}

func (p *Prototype) stepJumpBack(rs values.RunState, _ values.Args) values.RunState {
	return p.stepJump(rs, values.Screen.JumpBack)
}

func (p *Prototype) stepJumpForward(rs values.RunState, _ values.Args) values.RunState {
	return p.stepJump(rs, values.Screen.JumpForward)
}

func (p *Prototype) stepJump(rs values.RunState, move func(values.Screen) (values.Screen, values.Route, bool)) values.RunState {
	next, route, ok := move(rs.Screen())
	if !ok {
		return rs
	}
	if tab, exists := next.TabForRoute(route); exists {
		return p.activateLiveTab(rs, next, tab, false)
	}
	page, err := p.ui.Open(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(next.ActivateRoutePage(page))
}

func (p *Prototype) activateLiveTab(rs values.RunState, screen values.Screen, tab values.Page, recordJump bool) values.RunState {
	if recordJump {
		screen = screen.OpenTab(tab)
	} else {
		screen = screen.ActivateRoutePage(tab)
	}
	if tab.Revision() != p.reader.Rev() {
		refreshed, err := screen.RefreshTop()
		if err != nil {
			return rs.Fail(err)
		}
		screen = refreshed
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) resolveRouteArg(rs values.RunState, a values.Args) (values.Route, error) {
	ref, ok := a.Ref("ref")
	if !ok {
		ref, ok = a.Ref("fallbackRef")
	}
	if ok {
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
		return values.Route{View: view, Params: values.Map(a)}, nil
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

func (p *Prototype) stepTerminalSpawn(rs values.RunState, a values.Args) values.RunState {
	return rs.WithEffect(values.Effect{Kind: "pty.spawn", Payload: values.Map{
		"harness":   a.String("harness", ""),
		"cwd":       a.String("cwd", ""),
		"prompt":    a.String("prompt", ""),
		"title":     a.String("title", ""),
		"command":   a.Strings("command"),
		"tabTarget": a.String("tabTarget", ""),
	}})
}

func (p *Prototype) stepUIPick(rs values.RunState, a values.Args) values.RunState {
	view := a.String("page", "modal.picker")
	if view == "" {
		view = "modal.picker"
	}
	route, err := p.resolveRouteArg(rs, values.Args{
		"view": view, "items": a["items"], "title": a["title"],
	})
	if err != nil {
		return rs.Fail(err)
	}
	top := rs.Screen().Top()
	if top.Z() > 0 && top.Page().Route().Key() == route.Key() {
		return rs
	}
	page, err := p.ui.Open(route)
	if err != nil {
		return rs.Fail(err)
	}
	if onPick := a.String("onPick", ""); onPick != "" {
		tmpl, hasArgs := pickArgsTemplate(a["onPickArgs"])
		page = page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region {
			return region.WithSelection(func(state values.RunState, picked values.Record) values.RunState {
				state = state.WithScreen(state.Screen().Pop())
				return state.Invoke(values.Command{
					Verb: onPick,
					Args: resolveOnPickArgs(tmpl, hasArgs, picked),
				})
			})
		})
	}
	return rs.WithScreen(rs.Screen().Push(page))
}

func pickArgsTemplate(raw any) (values.Args, bool) {
	switch m := raw.(type) {
	case values.Args:
		if m == nil {
			return nil, false
		}
		return maps.Clone(m), true
	case values.Map:
		if m == nil {
			return nil, false
		}
		return maps.Clone(values.Args(m)), true
	}
	return nil, false
}

func resolveOnPickArgs(tmpl values.Args, hasArgs bool, picked values.Record) values.Args {
	if !hasArgs {
		return values.Args{"ref": picked.Ref()}
	}
	out := make(values.Args, len(tmpl))
	for k, v := range tmpl {
		out[k] = resolvePickValue(v, picked)
	}
	return out
}

func resolvePickValue(v any, picked values.Record) any {
	switch val := v.(type) {
	case string:
		return resolvePickString(val, picked)
	case values.Args:
		out := make(values.Args, len(val))
		for k, item := range val {
			out[k] = resolvePickValue(item, picked)
		}
		return out
	case values.Map:
		out := make(values.Map, len(val))
		for k, item := range val {
			out[k] = resolvePickValue(item, picked)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = resolvePickValue(item, picked)
		}
		return out
	}
	return v
}

func resolvePickString(s string, picked values.Record) any {
	if s == "$picked" {
		return picked.Ref()
	}
	if s == "$picked.ref" {
		return picked.Ref().String()
	}
	if field, ok := strings.CutPrefix(s, "$picked."); ok && field != "" && !strings.ContainsAny(field, " \t\n") {
		return resolvePickedField(picked, field)
	}
	if strings.Contains(s, "$picked") {
		return interpolatePicked(s, picked)
	}
	return s
}

func resolvePickedField(picked values.Record, field string) any {
	f := picked.Field(field)
	if f.Value != nil {
		return f.Value
	}
	switch field {
	case "id":
		return picked.Ref().ID
	case "kind":
		return picked.Ref().Kind
	case "title":
		return picked.Title()
	}
	return f.DisplayText()
}

func interpolatePicked(s string, picked values.Record) string {
	var b strings.Builder
	for len(s) > 0 {
		idx := strings.Index(s, "$picked")
		if idx < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:idx])
		rest := s[idx+len("$picked"):]
		if !strings.HasPrefix(rest, ".") {
			b.WriteString(picked.Ref().String())
			s = rest
			continue
		}
		afterDot := rest[1:]
		end := 0
		for end < len(afterDot) && isPickIdentChar(afterDot[end]) {
			end++
		}
		if end == 0 {
			b.WriteString(picked.Ref().String())
			s = rest
			continue
		}
		field := afterDot[:end]
		if field == "ref" {
			b.WriteString(picked.Ref().String())
		} else {
			b.WriteString(fmt.Sprint(resolvePickedField(picked, field)))
		}
		s = afterDot[end:]
	}
	return b.String()
}

func isPickIdentChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

func (p *Prototype) stepUINotify(rs values.RunState, a values.Args) values.RunState {
	return rs.WithScreen(rs.Screen().NotifyAt(values.Toast{Message: a.String("text", ""), Tone: a.String("tone", "info")}, p.now()))
}

func (p *Prototype) now() time.Time {
	if p.clock != nil {
		return p.clock()
	}
	return time.Now()
}

func (p *Prototype) pushUndo(ref values.Ref, title string) {
	if ref.IsZero() {
		return
	}
	p.undoMu.Lock()
	defer p.undoMu.Unlock()
	p.undo = append(p.undo, undoEntry{ref: ref, title: title})
	if len(p.undo) > 50 {
		p.undo = p.undo[len(p.undo)-50:]
	}
}

func (p *Prototype) popUndo() (undoEntry, bool) {
	p.undoMu.Lock()
	defer p.undoMu.Unlock()
	if len(p.undo) == 0 {
		return undoEntry{}, false
	}
	last := p.undo[len(p.undo)-1]
	p.undo = p.undo[:len(p.undo)-1]
	return last, true
}

func (p *Prototype) stepRecordUndo(rs values.RunState, _ values.Args) values.RunState {
	entry, ok := p.popUndo()
	if !ok {
		return rs.WithScreen(rs.Screen().NotifyAt(values.Toast{Message: "Nothing to undo", Tone: "info"}, p.now()))
	}
	saved, err := p.records.Writer().Restore(entry.ref)
	if err != nil {
		return rs.Fail(err)
	}
	title := recordLabel(saved.Record(), entry.title, entry.ref)
	screen := rs.Screen().AtRev(saved.Rev()).NotifyAt(values.Toast{Message: fmt.Sprintf("Restored %q", title), Tone: "success"}, p.now())
	return rs.WithValue("record", saved.Record()).WithScreen(screen)
}

func (t *TurnCoordinator) recordMutationFeedback(cmd values.Command, run values.ActionRun) {
	vals, steps := run.Values(), run.Steps()
	if archived, ok := t.archivedRecord(cmd, steps, vals); ok {
		title := recordLabel(archived, "", archived.Ref())
		t.proto.pushUndo(archived.Ref(), title)
		t.screen = t.screen.NotifyAt(values.Toast{Message: fmt.Sprintf("Archived %q · u to undo", title), Tone: "info"}, t.proto.now())
		return
	}
	rec, ok := vals["$step.record"].(values.Record)
	if !ok || rec.Ref().IsZero() {
		return
	}
	title := recordLabel(rec, "", rec.Ref())
	notify := func(msg, tone string) {
		t.screen = t.screen.NotifyAt(values.Toast{Message: msg, Tone: tone}, t.proto.now())
	}
	switch {
	case cmd.Verb == "record.star" || cmd.Verb == "record.unstar" || hasRanStep(steps, "record.star") || (hasRanStep(steps, "record.prop.toggle") && cmd.Args.String("field", "") == "starStatus"):
		if rec.Field("starStatus").DisplayText() == "starred" {
			notify(fmt.Sprintf("Starred %q", title), "success")
		} else {
			notify(fmt.Sprintf("Unstarred %q", title), "info")
		}
	case cmd.Verb == "record.pin" || cmd.Verb == "record.unpin" || (hasRanStep(steps, "record.prop.toggle") && cmd.Args.String("field", "") == "pinStatus"):
		if rec.Field("pinStatus").DisplayText() == "pinned" {
			notify(fmt.Sprintf("Pinned %q", title), "success")
		} else {
			notify(fmt.Sprintf("Unpinned %q", title), "info")
		}
	case cmd.Verb == "record.set":
		notify(fmt.Sprintf("Saved %q", title), "success")
	}
}

func (t *TurnCoordinator) archivedRecord(cmd values.Command, steps []values.StepTrace, vals values.Map) (values.Record, bool) {
	for _, step := range steps {
		if step.Skipped {
			continue
		}
		if step.Verb == "record.archive" || (strings.HasSuffix(step.Verb, ".archive") && step.Verb != "outline.archive") {
			if rec, ok := vals["$step.record"].(values.Record); ok && !rec.Ref().IsZero() {
				return rec, true
			}
			if rec, ok := vals["$subject"].(values.Record); ok && !rec.Ref().IsZero() {
				return rec, true
			}
		}
		if step.Verb == "checklist.removeItem" {
			if rec, ok := vals["$subject"].(values.Record); ok && !rec.Ref().IsZero() {
				return rec, true
			}
			if ref, ok := cmd.Args.Ref("item"); ok {
				if rec, err := t.proto.reader.Load(ref); err == nil {
					return rec, true
				}
				return values.NewRecord(ref, values.Schema{Kind: ref.Kind}, nil, nil, nil), true
			}
		}
	}
	return values.Record{}, false
}

func hasRanStep(steps []values.StepTrace, verb string) bool {
	return slices.ContainsFunc(steps, func(s values.StepTrace) bool { return !s.Skipped && s.Verb == verb })
}

func recordLabel(rec values.Record, fallback string, ref values.Ref) string {
	if title := strings.TrimSpace(rec.Title()); title != "" {
		return title
	}
	if fallback != "" {
		return fallback
	}
	return ref.String()
}

func humanizeError(err error) string {
	if err == nil {
		return ""
	}
	return humanizeErrorString(err.Error())
}

func humanizeErrorString(raw string) string {
	msg := strings.TrimSpace(raw)
	for range 3 {
		prefix, rest, ok := strings.Cut(msg, ": ")
		if !ok || !isInternalPrefix(prefix) || strings.TrimSpace(rest) == "" {
			break
		}
		msg = strings.TrimSpace(rest)
	}
	switch {
	case strings.HasPrefix(msg, "no live capability or global step for "):
		return fmt.Sprintf("Command %s is not available here", strings.TrimPrefix(msg, "no live capability or global step for "))
	case strings.HasPrefix(msg, "recursive invocation of "):
		return "Blocked " + msg
	case msg == "no target ref or view":
		return "Nothing selected to open"
	case msg == "expected a target record ref":
		return "Select a valid record first"
	case msg == "missing from ref":
		return "Missing source record"
	}
	runes := []rune(msg)
	if len(runes) > 0 && unicode.IsLower(runes[0]) {
		runes[0] = unicode.ToUpper(runes[0])
		return string(runes)
	}
	return msg
}

func isInternalPrefix(prefix string) bool {
	if prefix == "" {
		return false
	}
	for i, r := range prefix {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && ((r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'))) {
			return false
		}
	}
	return true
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
		a.openTabCap("app.openTasks", "tasks", a.proto.TasksRoute),
		a.openTabCap("app.openPortal", "project portal", routeFor("portal", "")),
		a.openTabCap("app.openRich", "rich view", routeFor("rich", "task")),
		a.openTabCap("app.openExplorer", "noun explorer", a.explorerRoute),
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
		target := route()
		screen := rs.Screen()
		if tab, exists := screen.TabForRoute(target); exists {
			return a.proto.activateLiveTab(rs, screen, tab, true)
		}
		page, err := a.proto.UI().Open(target)
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithScreen(screen.OpenTab(page))
	})
}

func (a prototypeAppRoot) capability(name, hint string, apply func(values.RunState, values.Args) values.RunState) values.Capability {
	return values.Capability{Name: name, Hint: hint, Owner: a.Ref(), Apply: apply}
}

func (a prototypeAppRoot) explorerRoute() values.Route {
	return values.Route{View: "explorer", Params: values.Map{"kinds": a.proto.explorerKinds()}}
}

func routeFor(view, kind string) func() values.Route {
	return func() values.Route {
		if kind == "" {
			return values.Route{View: view}
		}
		return values.Route{View: view, Params: values.Map{"kind": kind}}
	}
}

func (p *Prototype) stepBindingsActive(rs values.RunState, _ values.Args) values.RunState {
	eval := p.Actions().Evaluate(values.KeyEvent{}, rs.Screen())
	path := eval.Chain().Path()
	bindings := eval.Help()
	rows := make([]values.Record, 0, len(bindings))
	catalog := p.Catalog().Open()
	for _, binding := range bindings {
		verb, _ := catalog.Verb(binding.Rule.Verb)
		rows = append(rows, bindingRecord(path[binding.Depth].NounKind(), binding, verb.Params))
	}
	return rs.WithValue("", rows)
}

func bindingRecord(scope string, binding values.LiveBinding, params []values.ParamSpec) values.Record {
	key := binding.Class
	if len(binding.Keys) > 0 {
		key = strings.Join(binding.Keys, " ")
	}
	hint := binding.Rule.Hint
	if hint == "" {
		hint = binding.Capability.Hint
	}
	command := values.Command{Verb: binding.Rule.Verb, Owner: binding.Capability.Owner, Args: maps.Clone(binding.Rule.Args)}
	ref := values.Ref{Kind: "binding", ID: fmt.Sprintf("%d/%s", binding.Depth, key)}
	return values.NewRecord(ref, values.Schema{}, values.Map{
		"scope": scope, "key": key, "verb": command.Verb, "owner": command.Owner, "hint": hint,
		"command": command, "params": params,
	}, nil, nil)
}
