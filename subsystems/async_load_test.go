package subsystems_test

import (
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

type spyGraphReader struct {
	loads   atomic.Int64
	queries atomic.Int64
	related atomic.Int64
	revs    atomic.Int64
}

func (s *spyGraphReader) Load(values.Ref) (values.Record, error) {
	s.loads.Add(1)
	return values.Record{}, nil
}

func (s *spyGraphReader) Query(values.QuerySpec) (values.RecordSet, error) {
	s.queries.Add(1)
	return values.NewRecordSet(nil, s), nil
}

func (s *spyGraphReader) Related(values.Ref, string) ([]values.Record, error) {
	s.related.Add(1)
	return nil, nil
}

func (s *spyGraphReader) Schema(kind string) (values.Schema, bool) {
	return values.Schema{Kind: kind, Title: kind, Plural: kind + "s"}, true
}

func (s *spyGraphReader) Rev() int64 {
	s.revs.Add(1)
	return 1
}

func openAsyncPrototype(t *testing.T) (*subsystems.Prototype, *config.Config) {
	t.Helper()
	store := openTestStore(t, "async.db")
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	return subsystems.NewConfiguredPrototype(store, nil, cfg, subsystems.WithAsyncHost()), cfg
}

func findEffects(effects []values.Effect, kind string) []values.Effect {
	var out []values.Effect
	for _, fx := range effects {
		if fx.Kind == kind {
			out = append(out, fx)
		}
	}
	return out
}

func execPageLoad(t *testing.T, proto *subsystems.Prototype, fx values.Effect) values.PageLoadedEvent {
	t.Helper()
	if fx.Route == nil {
		t.Fatalf("EffectPageLoad missing Route: %+v", fx)
	}
	args := values.Args(fx.Payload)
	var (
		page values.Page
		err  error
	)
	if args.Bool("refresh", false) {
		page, err = proto.UI().OpenRefresh(*fx.Route)
	} else {
		page, err = proto.UI().Open(*fx.Route)
	}
	var rev int64
	if raw, ok := fx.Payload["rev"].(int64); ok {
		rev = raw
	}
	return values.PageLoadedEvent{
		RouteKey:     args.String("routeKey", fx.Route.Key()),
		HostRegionID: args.String("hostRegionID", ""),
		LayerZ:       args.Int("layerZ", 0),
		Token:        fx.Token,
		Rev:          rev,
		Page:         page,
		Err:          err,
	}
}

func execRegionLoad(t *testing.T, proto *subsystems.Prototype, fx values.Effect) values.RegionLoadedEvent {
	t.Helper()
	if fx.RegionLoad == nil {
		t.Fatalf("EffectRegionLoad missing RegionLoad: %+v", fx)
	}
	return proto.LoadRegion(*fx.RegionLoad, fx.Token)
}

func hasLoadingFact(proto *subsystems.Prototype, screen values.Screen) bool {
	for _, node := range proto.UI().Project(screen).Nodes() {
		if loading, _ := node.Facts["loading"].(bool); loading {
			return true
		}
	}
	return false
}

func TestOpenShellZeroIOAndLoadingPlaceholders(t *testing.T) {
	t.Parallel()
	spy := &spyGraphReader{}
	u := ui.New(spy, nil)
	docRef := values.Ref{Kind: "document", ID: "doc-1"}

	routes := []values.Route{
		{View: "task-summary"},
		{View: "outline", Params: values.Map{"kind": "task"}},
		{View: "index", Params: values.Map{"kind": "task"}},
		{View: "portal"},
		{View: "explorer", Params: values.Map{"kinds": []string{"task", "note"}}},
		{View: "configs"},
		{View: "document", Ref: &docRef},
		{View: "show", Ref: &docRef},
	}
	for _, route := range routes {
		page, err := u.OpenShell(route)
		if err != nil {
			t.Fatalf("OpenShell(%s): %v", route.Key(), err)
		}
		if !page.IsLoading() {
			t.Errorf("OpenShell(%s): expected IsLoading() == true", route.Key())
		}
		if len(page.Regions()) == 0 {
			t.Errorf("OpenShell(%s): expected regions from PageConfig", route.Key())
		}
		tree := u.Project(u.Mount(page))
		foundLoading := false
		for _, node := range tree.Nodes() {
			if loading, _ := node.Facts["loading"].(bool); loading {
				foundLoading = true
				break
			}
		}
		if !foundLoading {
			t.Errorf("OpenShell(%s): projected ViewTree missing loading fact", route.Key())
		}
	}

	if spy.loads.Load() != 0 || spy.queries.Load() != 0 || spy.related.Load() != 0 || spy.revs.Load() != 0 {
		t.Fatalf("OpenShell touched GraphReader: loads=%d queries=%d related=%d revs=%d",
			spy.loads.Load(), spy.queries.Load(), spy.related.Load(), spy.revs.Load())
	}

	// Pure in-memory items pages mount ready without needing an async load.
	helpPage, err := u.OpenShell(values.Route{View: "help", Params: values.Map{
		"items": []values.Map{{"scope": "app", "key": "?", "verb": "app.help", "hint": "help"}},
	}})
	if err != nil {
		t.Fatalf("OpenShell(help): %v", err)
	}
	if helpPage.IsLoading() {
		t.Fatalf("in-memory help page should not require async load")
	}
}

func TestAsyncPageShellMountHydrateAndPreserveState(t *testing.T) {
	t.Parallel()
	proto, _ := openAsyncPrototype(t)
	seedPrototypeGraph(t, proto)

	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
	shell, err := proto.UI().OpenShell(proto.TasksRoute())
	if err != nil {
		t.Fatalf("OpenShell: %v", err)
	}
	if !shell.IsLoading() {
		t.Fatalf("expected shell page to be loading")
	}

	screen, frame, fx, err := proto.Step(proto.UI().Mount(shell), values.LayoutEvent{}, target)
	if err != nil {
		t.Fatalf("initial LayoutEvent: %v", err)
	}
	if !strings.Contains(frame.String(), "Loading Tasks...") {
		t.Fatalf("expected loading placeholder in shell frame, got:\n%s", frame.String())
	}
	if !hasLoadingFact(proto, screen) {
		t.Fatalf("expected Facts[loading]=true on shell ViewTree")
	}
	pageLoads := findEffects(fx, values.EffectPageLoad)
	if len(pageLoads) != 1 || pageLoads[0].Token == 0 {
		t.Fatalf("expected 1 EffectPageLoad with nonzero token, got %+v", pageLoads)
	}

	// Delivering the matching PageLoadedEvent hydrates the page and clears loading.
	loadedEv := execPageLoad(t, proto, pageLoads[0])
	screen, frame, _, err = proto.Step(screen, loadedEv, target)
	if err != nil {
		t.Fatalf("Step(PageLoadedEvent): %v", err)
	}
	if screen.Top().Page().IsLoading() {
		t.Fatalf("page still marked loading after hydration")
	}
	if hasLoadingFact(proto, screen) {
		t.Fatalf("ViewTree still carries loading fact after hydration")
	}
	if strings.Contains(frame.String(), "Loading Tasks...") {
		t.Fatalf("loading placeholder remained in frame:\n%s", frame.String())
	}
	if !strings.Contains(frame.String(), "Auth token refresh") {
		t.Fatalf("expected hydrated task in frame:\n%s", frame.String())
	}
}

func TestAsyncStaleTokensDroppedOnTabSwitchAndOverlayClose(t *testing.T) {
	t.Parallel()
	proto, _ := openAsyncPrototype(t)
	seedPrototypeGraph(t, proto)

	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 110, Height: 30}}
	shell, err := proto.UI().OpenShell(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen, _, fx1, err := proto.Step(proto.UI().Mount(shell), values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	loads1 := findEffects(fx1, values.EffectPageLoad)
	if len(loads1) != 1 {
		t.Fatalf("expected 1 initial load effect, got %+v", loads1)
	}
	staleTab0Event := execPageLoad(t, proto, loads1[0])

	// Switch to Portal tab BEFORE Tab 0 finishes loading.
	screen, frame, fx2, err := proto.Step(screen, values.CommandEvent{Command: values.Command{Verb: "app.openPortal"}}, target)
	if err != nil {
		t.Fatalf("switch to portal: %v", err)
	}
	if screen.ActiveRoute().View != "portal" || !screen.Top().Page().IsLoading() {
		t.Fatalf("expected loading portal shell, got route=%s loading=%v", screen.ActiveRoute().Key(), screen.Top().Page().IsLoading())
	}
	if !strings.Contains(frame.String(), "Loading Portal...") {
		t.Fatalf("expected portal loading placeholder:\n%s", frame.String())
	}
	loads2 := findEffects(fx2, values.EffectPageLoad)
	if len(loads2) != 1 || loads2[0].Token <= loads1[0].Token {
		t.Fatalf("expected monotonic token > %d, got %+v", loads1[0].Token, loads2)
	}

	// Stale Tab 0 load arrives while viewing Portal -> must be dropped silently!
	screen, _, _, err = proto.Step(screen, staleTab0Event, target)
	if err != nil {
		t.Fatal(err)
	}
	if screen.ActiveRoute().View != "portal" || !screen.Top().Page().IsLoading() {
		t.Fatalf("stale tab 0 event clobbered active portal tab")
	}

	// Hydrate Portal with its matching token.
	screen, _, _, err = proto.Step(screen, execPageLoad(t, proto, loads2[0]), target)
	if err != nil {
		t.Fatal(err)
	}
	if screen.Top().Page().IsLoading() {
		t.Fatalf("portal did not hydrate")
	}

	// Switch back to Tab 0 (still unhydrated) -> must re-arm a fresh token!
	screen, _, fx3, err := proto.Step(screen, values.CommandEvent{Command: values.Command{Verb: "screen.prevTab"}}, target)
	if err != nil {
		t.Fatalf("switch back to tab 0: %v", err)
	}
	loads3 := findEffects(fx3, values.EffectPageLoad)
	if len(loads3) != 1 || loads3[0].Token <= loads2[0].Token {
		t.Fatalf("expected re-armed token > %d on return to loading tab, got %+v", loads2[0].Token, loads3)
	}
	// Old Tab 0 token is STILL stale and dropped; new token hydrates cleanly.
	screen, _, _, err = proto.Step(screen, staleTab0Event, target)
	if err != nil {
		t.Fatal(err)
	}
	if !screen.Top().Page().IsLoading() {
		t.Fatalf("stale token should not hydrate re-armed tab")
	}
	screen, frame, _, err = proto.Step(screen, execPageLoad(t, proto, loads3[0]), target)
	if err != nil {
		t.Fatal(err)
	}
	if screen.Top().Page().IsLoading() || !strings.Contains(frame.String(), "Auth token refresh") {
		t.Fatalf("fresh token failed to hydrate tab 0:\n%s", frame.String())
	}

	// Open overlay (ctrl+p page_picker) at Z=1, close with Esc before load finishes -> stale overlay load dropped.
	screen, _, fxOverlay, err := proto.Step(screen, values.KeyEvent{Key: "ctrl+p"}, target)
	if err != nil {
		t.Fatalf("open page_picker: %v", err)
	}
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "page_picker" || !screen.Top().Page().IsLoading() {
		t.Fatalf("expected loading page_picker at Z=1, got %s", screen.FormatSummary())
	}
	overlayLoads := findEffects(fxOverlay, values.EffectPageLoad)
	if len(overlayLoads) != 1 {
		t.Fatalf("expected 1 overlay load effect, got %+v", overlayLoads)
	}
	staleOverlayEvent := execPageLoad(t, proto, overlayLoads[0])

	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "esc"}, target)
	if err != nil {
		t.Fatalf("close overlay: %v", err)
	}
	if screen.Top().Z() != 0 {
		t.Fatalf("expected Z=0 after esc, got Z=%d", screen.Top().Z())
	}
	screen, _, _, err = proto.Step(screen, staleOverlayEvent, target)
	if err != nil {
		t.Fatal(err)
	}
	if screen.Top().Z() != 0 || screen.ActiveRoute().View != "outline" {
		t.Fatalf("stale overlay load mutated base screen: %s", screen.FormatSummary())
	}
}

func TestAsyncLivePageRefreshNonBlocking(t *testing.T) {
	t.Parallel()
	proto, _ := openAsyncPrototype(t)
	seedPrototypeGraph(t, proto)

	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
	shell, err := proto.UI().OpenShell(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen, _, fx, err := proto.Step(proto.UI().Mount(shell), values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	screen, _, _, err = proto.Step(screen, execPageLoad(t, proto, findEffects(fx, values.EffectPageLoad)[0]), target)
	if err != nil {
		t.Fatal(err)
	}
	// Move cursor to second task so we can verify cursor preservation across async refresh.
	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := screen.Top().Page().FocusedRegion()
	if r.Nav().Window().Cursor != 1 {
		t.Fatalf("cursor = %d, want 1", r.Nav().Window().Cursor)
	}

	// Mutate store externally to bump revision on live page.
	if _, err := proto.Records().Create("task", values.Map{"title": "Fresh async task", "workStatus": "open"}); err != nil {
		t.Fatal(err)
	}

	// Next turn detects rev bump, keeps rendering current frame smoothly without blocking, and emits 1 async refresh.
	screen, frame, fxRefresh, err := proto.Step(screen, values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	if screen.Top().Page().IsLoading() {
		t.Fatalf("live refresh should not blank page back into loading placeholder")
	}
	if !strings.Contains(frame.String(), "Auth token refresh") {
		t.Fatalf("current frame should remain visible during background refresh:\n%s", frame.String())
	}
	if strings.Contains(frame.String(), "Fresh async task") {
		t.Fatalf("live refresh blocked synchronously instead of deferring to EffectPageLoad")
	}
	refreshes := findEffects(fxRefresh, values.EffectPageLoad)
	if len(refreshes) != 1 {
		t.Fatalf("expected 1 async refresh EffectPageLoad, got %+v", refreshes)
	}

	// Another turn before completion must not emit a duplicate refresh, even if
	// the store advances again while the first refresh is still in flight.
	firstLoad := execPageLoad(t, proto, refreshes[0])
	if _, err := proto.Records().Create("task", values.Map{"title": "Second async task", "workStatus": "open"}); err != nil {
		t.Fatal(err)
	}
	screen, _, fxDup, err := proto.Step(screen, values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	if dups := findEffects(fxDup, values.EffectPageLoad); len(dups) != 0 {
		t.Fatalf("unexpected overlapping refresh while one is in flight: %+v", dups)
	}

	// Deliver first refresh -> new task appears, cursor stays at 1, and one
	// catch-up refresh is scheduled for the write that arrived mid-flight.
	screen, frame, fxCatchup, err := proto.Step(screen, firstLoad, target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frame.String(), "Fresh async task") {
		t.Fatalf("refreshed task missing after PageLoadedEvent:\n%s", frame.String())
	}
	r, _ = screen.Top().Page().FocusedRegion()
	if r.Nav().Window().Cursor != 1 {
		t.Fatalf("cursor after async refresh = %d, want 1", r.Nav().Window().Cursor)
	}
	catchups := findEffects(fxCatchup, values.EffectPageLoad)
	if len(catchups) != 1 {
		t.Fatalf("expected 1 catch-up refresh after mid-flight write, got %+v", catchups)
	}
	screen, frame, _, err = proto.Step(screen, execPageLoad(t, proto, catchups[0]), target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frame.String(), "Second async task") {
		t.Fatalf("catch-up task missing after second PageLoadedEvent:\n%s", frame.String())
	}
}

func TestAsyncFollowerPanesRapidScrollAndCache(t *testing.T) {
	t.Parallel()
	proto, _ := openAsyncPrototype(t)
	for _, doc := range []struct{ title, body string }{
		{"Doc Alpha", "Body of alpha document"},
		{"Doc Beta", "Body of beta document"},
		{"Doc Gamma", "Body of gamma document"},
	} {
		if _, err := proto.Records().Create("document", values.Map{"title": doc.title, "body": doc.body}); err != nil {
			t.Fatal(err)
		}
	}

	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}}

	t.Run("route page follower rapid j/j drops stale token and caches", func(t *testing.T) {
		route := values.Route{View: "index", Params: values.Map{"kind": "document"}}
		shell, err := proto.UI().OpenShell(route)
		if err != nil {
			t.Fatal(err)
		}
		screen, _, fxInit, err := proto.Step(proto.UI().Mount(shell), values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		screen, _, _, err = proto.Step(screen, execPageLoad(t, proto, findEffects(fxInit, values.EffectPageLoad)[0]), target)
		if err != nil {
			t.Fatal(err)
		}

		// Rapid j -> Doc Beta, j -> Doc Gamma.
		screen, frame1, fxJ1, err := proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
		if err != nil {
			t.Fatal(err)
		}
		regLoads1 := findEffects(fxJ1, values.EffectRegionLoad)
		if len(regLoads1) != 1 {
			t.Fatalf("first j expected 1 EffectRegionLoad, got %+v", regLoads1)
		}
		if !strings.Contains(frame1.String(), "Loading") {
			t.Fatalf("expected follower loading placeholder on first j:\n%s", frame1.String())
		}
		staleEv := execRegionLoad(t, proto, regLoads1[0])

		screen, _, fxJ2, err := proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
		if err != nil {
			t.Fatal(err)
		}
		regLoads2 := findEffects(fxJ2, values.EffectRegionLoad)
		if len(regLoads2) != 1 || regLoads2[0].Token <= regLoads1[0].Token {
			t.Fatalf("second j expected monotonic EffectRegionLoad > %d, got %+v", regLoads1[0].Token, regLoads2)
		}

		// Stale Doc Beta load arrives -> dropped silently!
		screen, _, _, err = proto.Step(screen, staleEv, target)
		if err != nil {
			t.Fatal(err)
		}
		detail, _ := screen.Top().Page().RegionByID("index:document/noun.detail")
		if !detail.IsLoading() {
			t.Fatalf("stale follower load cleared loading state for newer selection")
		}

		// Matching Doc Gamma load hydrates cleanly.
		screen, frame2, _, err := proto.Step(screen, execRegionLoad(t, proto, regLoads2[0]), target)
		if err != nil {
			t.Fatal(err)
		}
		detail, _ = screen.Top().Page().RegionByID("index:document/noun.detail")
		if detail.IsLoading() {
			t.Fatalf("follower still loading after matching RegionLoadedEvent")
		}
		if !strings.Contains(frame2.String(), "Body of gamma document") {
			t.Fatalf("hydrated follower missing gamma body:\n%s", frame2.String())
		}

		// Move away (k) then back (j) -> Doc Gamma hits cache immediately with zero EffectRegionLoad!
		screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "k", Text: "k"}, target)
		if err != nil {
			t.Fatal(err)
		}
		screen, frame3, fxCached, err := proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
		if err != nil {
			t.Fatal(err)
		}
		if loads := findEffects(fxCached, values.EffectRegionLoad); len(loads) != 0 {
			t.Fatalf("expected cache hit with zero EffectRegionLoad, got %+v", loads)
		}
		if !strings.Contains(frame3.String(), "Body of gamma document") {
			t.Fatalf("cached follower missing gamma body:\n%s", frame3.String())
		}
	})

	t.Run("collection follower rapid move drops stale token and cascades chained follower", func(t *testing.T) {
		shell, err := proto.UI().OpenShell(values.Route{View: "configs"})
		if err != nil {
			t.Fatal(err)
		}
		screen, _, fxInit, err := proto.Step(proto.UI().Mount(shell), values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		screen, _, _, err = proto.Step(screen, execPageLoad(t, proto, findEffects(fxInit, values.EffectPageLoad)[0]), target)
		if err != nil {
			t.Fatal(err)
		}

		// Rapid j, j in Config Types rail -> emits EffectRegionLoad for catalog.
		screen, _, fx1, err := proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
		if err != nil {
			t.Fatal(err)
		}
		loads1 := findEffects(fx1, values.EffectRegionLoad)
		if len(loads1) == 0 {
			t.Fatalf("expected collection follower EffectRegionLoad on first j")
		}
		staleCatalog := execRegionLoad(t, proto, loads1[0])

		screen, _, fx2, err := proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
		if err != nil {
			t.Fatal(err)
		}
		loads2 := findEffects(fx2, values.EffectRegionLoad)
		if len(loads2) == 0 || loads2[0].Token <= loads1[0].Token {
			t.Fatalf("expected newer EffectRegionLoad token on second j, got %+v", loads2)
		}

		// Drop stale token for first j.
		screen, _, _, err = proto.Step(screen, staleCatalog, target)
		if err != nil {
			t.Fatal(err)
		}
		catalog, _ := screen.Top().Page().RegionByID("configs/catalog")
		if !catalog.IsLoading() {
			t.Fatalf("stale collection follower load should have been dropped")
		}

		// Deliver matching token -> hydrates catalog and triggers chained editor load.
		screen, _, fxChain, err := proto.Step(screen, execRegionLoad(t, proto, loads2[0]), target)
		if err != nil {
			t.Fatal(err)
		}
		catalog, _ = screen.Top().Page().RegionByID("configs/catalog")
		if catalog.IsLoading() || catalog.Nav().Items().Len() == 0 {
			t.Fatalf("catalog did not hydrate: loading=%v len=%d", catalog.IsLoading(), catalog.Nav().Items().Len())
		}
		if editorLoads := findEffects(fxChain, values.EffectRegionLoad); len(editorLoads) == 0 {
			t.Fatalf("expected chained editor EffectRegionLoad after catalog hydration")
		} else {
			screen, _, _, err = proto.Step(screen, execRegionLoad(t, proto, editorLoads[0]), target)
			if err != nil {
				t.Fatal(err)
			}
			editor, _ := screen.Top().Page().RegionByID("configs/editor")
			if editor.IsLoading() {
				t.Fatalf("editor did not hydrate after chained load")
			}
		}
	})
}

func TestAsyncLoadOptOutSetting(t *testing.T) {
	t.Parallel()
	proto, cfg := openAsyncPrototype(t)
	seedPrototypeGraph(t, proto)

	if !proto.AsyncLoadEnabled() {
		t.Fatalf("expected ui.asyncLoad to default to true")
	}
	setting, err := cfg.Load(values.Ref{Kind: "setting", ID: "ui.asyncLoad"})
	if err != nil {
		t.Fatalf("load ui.asyncLoad setting: %v", err)
	}
	if _, err := setting.Set("value", false); err != nil {
		t.Fatalf("set ui.asyncLoad=false: %v", err)
	}
	if proto.AsyncLoadEnabled() {
		t.Fatalf("expected AsyncLoadEnabled() == false when ui.asyncLoad is false")
	}

	page, err := proto.UI().Open(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
	screen, _, fx, err := proto.Step(proto.UI().Mount(page), values.KeyEvent{Key: "2", Text: "2"}, target)
	if err != nil {
		t.Fatal(err)
	}
	if screen.Top().Page().IsLoading() {
		t.Fatalf("opt-out ui.asyncLoad=false should load synchronously")
	}
	if loads := findEffects(fx, values.EffectPageLoad); len(loads) != 0 {
		t.Fatalf("opt-out ui.asyncLoad=false emitted async EffectPageLoad: %+v", loads)
	}
}

func TestAsyncConcurrentLoadRaceSafety(t *testing.T) {
	t.Parallel()
	store := openTestStore(t, filepath.Base(t.Name())+".db")
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg, subsystems.WithAsyncHost())
	seedPrototypeGraph(t, proto)

	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
	shell, err := proto.UI().OpenShell(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen, _, fx, err := proto.Step(proto.UI().Mount(shell), values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}

	results := make(chan values.InputEvent, 32)
	var wg sync.WaitGroup
	dispatch := func(effects []values.Effect) {
		for _, e := range effects {
			switch e.Kind {
			case values.EffectPageLoad:
				eff := e
				wg.Add(1)
				go func() {
					defer wg.Done()
					results <- execPageLoad(t, proto, eff)
				}()
			case values.EffectRegionLoad:
				eff := e
				wg.Add(1)
				go func() {
					defer wg.Done()
					results <- execRegionLoad(t, proto, eff)
				}()
			}
		}
	}
	dispatch(fx)

	// Concurrently step keys and tab switches while background loads run against the same store/runtime.
	for _, key := range []string{"2", "3", "4", "1", "j", "k"} {
		screen, _, fx, err = proto.Step(screen, values.KeyEvent{Key: key, Text: key}, target)
		if err != nil {
			t.Fatalf("step %q: %v", key, err)
		}
		dispatch(fx)
	}

	wg.Wait()
	close(results)
	for ev := range results {
		screen, _, fx, err = proto.Step(screen, ev, target)
		if err != nil {
			t.Fatalf("deliver %T: %v", ev, err)
		}
		for _, e := range fx {
			switch e.Kind {
			case values.EffectPageLoad:
				screen, _, _, err = proto.Step(screen, execPageLoad(t, proto, e), target)
				if err != nil {
					t.Fatal(err)
				}
			case values.EffectRegionLoad:
				screen, _, _, err = proto.Step(screen, execRegionLoad(t, proto, e), target)
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestAsyncLivePageRefreshSingleFlightAcrossRapidRevs(t *testing.T) {
	t.Parallel()
	proto, _ := openAsyncPrototype(t)
	seedPrototypeGraph(t, proto)

	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
	shell, err := proto.UI().OpenShell(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen, _, fx, err := proto.Step(proto.UI().Mount(shell), values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	screen, _, _, err = proto.Step(screen, execPageLoad(t, proto, findEffects(fx, values.EffectPageLoad)[0]), target)
	if err != nil {
		t.Fatal(err)
	}

	// First external mutation triggers exactly one background refresh.
	if _, err := proto.Records().Create("task", values.Map{"title": "Burst task 1", "workStatus": "open"}); err != nil {
		t.Fatal(err)
	}
	screen, _, fx1, err := proto.Step(screen, values.StoreRevEvent{Rev: proto.Records().Reader().Rev()}, target)
	if err != nil {
		t.Fatal(err)
	}
	loads1 := findEffects(fx1, values.EffectPageLoad)
	if len(loads1) != 1 {
		t.Fatalf("expected 1 in-flight refresh, got %+v", loads1)
	}
	// Simulate the background refresh reading the store BEFORE the second write lands.
	inFlightLoaded := execPageLoad(t, proto, loads1[0])

	// Subsequent mutations while the first refresh is still in flight must NOT
	// spawn overlapping EffectPageLoad goroutines or invalidate the in-flight token.
	for _, title := range []string{"Burst task 2", "Burst task 3"} {
		if _, err := proto.Records().Create("task", values.Map{"title": title, "workStatus": "open"}); err != nil {
			t.Fatal(err)
		}
		var fxDuring []values.Effect
		screen, _, fxDuring, err = proto.Step(screen, values.StoreRevEvent{Rev: proto.Records().Reader().Rev()}, target)
		if err != nil {
			t.Fatal(err)
		}
		if dup := findEffects(fxDuring, values.EffectPageLoad); len(dup) != 0 {
			t.Fatalf("overlapping refresh emitted while one was already in flight: %+v", dup)
		}
	}

	// Completing the first refresh applies it and schedules exactly one catch-up refresh.
	screen, frame1, fxCatchUp, err := proto.Step(screen, inFlightLoaded, target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frame1.String(), "Burst task 1") {
		t.Fatalf("first in-flight refresh was dropped instead of hydrated:\n%s", frame1.String())
	}
	catchUp := findEffects(fxCatchUp, values.EffectPageLoad)
	if len(catchUp) != 1 {
		t.Fatalf("expected 1 catch-up refresh after in-flight completion, got %+v", catchUp)
	}
	screen, frame2, fxDone, err := proto.Step(screen, execPageLoad(t, proto, catchUp[0]), target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frame2.String(), "Burst task 3") {
		t.Fatalf("catch-up refresh missing latest task:\n%s", frame2.String())
	}
	if extra := findEffects(fxDone, values.EffectPageLoad); len(extra) != 0 {
		t.Fatalf("unexpected extra refresh after catching up: %+v", extra)
	}
}
