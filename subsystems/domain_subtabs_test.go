package subsystems_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

// mountTasksIndex mounts a page outside every domain, so a domain page opened
// from it has no host on screen yet.
func mountTasksIndex(t *testing.T, proto *subsystems.Prototype) values.Screen {
	t.Helper()
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	return proto.UI().Mount(page)
}

// domainHost returns the active page's declared inner-tab host region.
func domainHost(t *testing.T, screen values.Screen) values.Region {
	t.Helper()
	page := screen.Top().Page()
	host, ok := page.RegionByID(page.InnerTabHostID())
	if !ok {
		t.Fatalf("active page %s declares no inner-tab host", page.Route().Key())
	}
	return host
}

func innerRouteKeys(region values.Region) []string {
	var keys []string
	for _, page := range region.InnerTabs().Pages() {
		keys = append(keys, page.Route().Key())
	}
	return keys
}

func topViews(screen values.Screen) []string {
	var views []string
	for _, page := range screen.Tabs().Pages() {
		views = append(views, page.Route().View)
	}
	return views
}

func terminalKey(pane values.Record) string { return pane.Route("terminal").Key() }

// wantInnerTerminal asserts the active page is view, holds want top tabs, and
// draws pane's terminal as its host's active inner tab.
func wantInnerTerminal(t *testing.T, screen values.Screen, view string, topTabs int, pane values.Record) values.Region {
	t.Helper()
	if got := topViews(screen); len(got) != topTabs || slices.Contains(got, "terminal") || screen.ActiveRoute().View != view {
		t.Fatalf("top tabs = %v on %s, want %d tabs on %s and no terminal tab", got, screen.ActiveRoute().View, topTabs, view)
	}
	host := domainHost(t, screen)
	active, ok := host.InnerTabs().ActivePage()
	if !ok || active.Route().Key() != terminalKey(pane) {
		t.Fatalf("active inner tab = %q of %v, want %s", active.Route().Key(), innerRouteKeys(host), terminalKey(pane))
	}
	return host
}

func TestDomainSubTabsKeepTerminalsInOneDomainTab(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	origin := mountTasksIndex(t, proto)

	// terminal.open: the panes host opens once and the terminal is its inner tab.
	screen := commandCollection(t, proto, origin, "terminal.open", values.Args{"ref": f.build.Ref()})
	wantInnerTerminal(t, screen, "panes", 2, f.build)
	screen = commandCollection(t, proto, screen, "terminal.open", values.Args{"ref": f.review.Ref()})
	host := wantInnerTerminal(t, screen, "panes", 2, f.review)
	if keys := innerRouteKeys(host); !slices.Contains(keys, terminalKey(f.build)) {
		t.Fatalf("second terminal dropped the first: %v", keys)
	}

	// terminal.spawn from another tab: no tab is added while the launch runs,
	// and its outcome lands in the same single panes tab.
	away := screen.PrevTab()
	if away.ActiveRoute().View != "index" {
		t.Fatalf("previous tab = %s, want the tasks index", away.ActiveRoute().View)
	}
	launching, effects := collectionEvent(t, proto, away, values.CommandEvent{Command: values.Command{Verb: "terminal.spawn"}})
	spawn := slices.IndexFunc(effects, func(fx values.Effect) bool { return fx.Kind == "pty.spawn" })
	if spawn < 0 || launching.Tabs().Len() != 2 {
		t.Fatalf("terminal.spawn gave effects %v and %d top tabs, want pty.spawn and 2", effects, launching.Tabs().Len())
	}
	outcome := values.NewTerminalSpawnEvent(f.loose.Ref(), "").WithTabTarget(values.Args(effects[spawn].Payload).String("tabTarget", ""))
	screen, _ = collectionEvent(t, proto, launching, outcome)
	host = wantInnerTerminal(t, screen, "panes", 2, f.loose)
	for _, pane := range []values.Record{f.build, f.review, f.loose} {
		if !slices.Contains(innerRouteKeys(host), terminalKey(pane)) {
			t.Fatalf("panes tab lost %s: %v", pane.Title(), innerRouteKeys(host))
		}
	}
	screen, _ = collectionEvent(t, proto, screen, values.NewTerminalSpawnEvent(f.side.Ref(), ""))
	if host = wantInnerTerminal(t, screen, "panes", 2, f.side); host.InnerTabs().Len() != 4 {
		t.Fatalf("four terminals share %d inner tabs: %v", host.InnerTabs().Len(), innerRouteKeys(host))
	}
}

func TestDomainSubTabsOptOutRestoresTopTabs(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	setSetting(t, proto, "tabs.domainSubTabs", false)

	screen := commandCollection(t, proto, mountTasksIndex(t, proto), "terminal.open", values.Args{"ref": f.build.Ref()})
	screen, _ = collectionEvent(t, proto, screen, values.NewTerminalSpawnEvent(f.review.Ref(), ""))
	if got := topViews(screen); !slices.Equal(got, []string{"index", "terminal", "terminal"}) || screen.ActiveRoute().Key() != terminalKey(f.review) {
		t.Fatalf("tabs.domainSubTabs=false gave top tabs %v on %s, want each terminal in its own top tab", got, screen.ActiveRoute().Key())
	}
}

func TestDomainSubTabsReuseAnOpenDomainHost(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)

	// A host page is never captured: it opens as its own top tab.
	screen := commandCollection(t, proto, mountTasksIndex(t, proto), "route.open", values.Args{"view": "portal"})
	if got := topViews(screen); !slices.Equal(got, []string{"index", "portal"}) {
		t.Fatalf("opening a host page gave top tabs %v", got)
	}
	// From another tab the open panes-domain host is activated and reused;
	// the configured default host is not opened beside it.
	screen = commandCollection(t, proto, screen.PrevTab(), "terminal.open", values.Args{"ref": f.build.Ref()})
	wantInnerTerminal(t, screen, "portal", 2, f.build)
	screen = commandCollection(t, proto, screen, "terminal.open", values.Args{"ref": f.review.Ref()})
	wantInnerTerminal(t, screen, "portal", 2, f.review)
}

func TestDomainSubTabsHostIsConfigured(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	hosts := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "tabs.domainHosts"})
	want := map[string]any{"panes": "panes", "files": "files", "work": "work"}
	if got, _ := json.Marshal(hosts.Field("value").Value); string(got) != `{"files":"files","panes":"panes","work":"work"}` {
		t.Fatalf("tabs.domainHosts defaults to %s, want %v", got, want)
	}
	if on := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "tabs.domainSubTabs"}); on.Field("value").Value != true {
		t.Fatalf("tabs.domainSubTabs defaults to %v, want true", on.Field("value").Value)
	}
	mustSet(t, hosts, "value", map[string]any{"panes": "classic_panes"})
	screen := commandCollection(t, proto, mountTasksIndex(t, proto), "terminal.open", values.Args{"ref": f.build.Ref()})
	wantInnerTerminal(t, screen, "classic_panes", 2, f.build)

	// A domain with no host page that holds inner tabs keeps a top tab.
	mustSet(t, hosts, "value", map[string]any{})
	screen = commandCollection(t, proto, mountTasksIndex(t, proto), "terminal.open", values.Args{"ref": f.build.Ref()})
	if got := topViews(screen); !slices.Equal(got, []string{"index", "terminal"}) {
		t.Fatalf("a domain without a host gave top tabs %v, want the terminal in a top tab", got)
	}
}

func TestDomainSubTabsDeclaredOnPages(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	for domain, pages := range map[string]struct{ hosts, children []string }{
		"panes": {[]string{"panes", "portal", "classic_panes"}, []string{"terminal", "pane-home", "screen", "portal_panes", "turns-feed", "panes_collection"}},
		"files": {[]string{"files", "classic_files"}, []string{"code", "file_code", "file_record", "file_text", "classic_code_viewer"}},
		"work":  {nil, []string{"work", "classic_work"}},
	} {
		for _, id := range slices.Concat(pages.hosts, pages.children) {
			cfg, err := values.DecodePageConfig(mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: id}))
			if err != nil {
				t.Fatal(err)
			}
			host := slices.ContainsFunc(cfg.Regions, func(rc values.RegionConfig) bool { return rc.InnerTabs })
			if cfg.Domain != domain || host != slices.Contains(pages.hosts, id) {
				t.Errorf("page %s: domain %q, inner-tab host %t; want domain %q, host %t", id, cfg.Domain, host, domain, !host)
			}
		}
	}
	for _, id := range []string{"panes", "portal", "classic_panes", "files", "classic_files"} {
		page, err := proto.UI().Open(values.Route{View: id})
		if err != nil {
			t.Fatal(err)
		}
		if page.Domain() == "" || page.InnerTabHostID() == "" {
			t.Errorf("opened %s carries domain %q and host %q", id, page.Domain(), page.InnerTabHostID())
		}
	}
}

func TestLivePanesPreviewKeepsOpenedSubTabs(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	setSetting(t, proto, "panes.paneView", "terminal")
	// The cursor walks straight between pane rows, never resting on a
	// routeless group heading that would clear the preview slot.
	setSetting(t, proto, "panes.focusableGroupHeaders", false)
	h := mountPanes(t, proto)
	focusKeys := func() []string { return innerRouteKeys(h.region("focus")) }
	command := func(verb string, args values.Args) {
		h.t.Helper()
		h.step(values.CommandEvent{Command: values.Command{Verb: verb, Args: args}})
	}

	// The cursor previews in one slot: moving it replaces the preview.
	h.selectRow("Build")
	h.selectRow("Review")
	if keys := focusKeys(); !slices.Equal(keys, []string{terminalKey(f.review)}) {
		t.Fatalf("cursor preview = %v, want only Review's terminal", keys)
	}

	// An opened terminal joins as its own inner tab and stays active while
	// the selection does not change.
	command("terminal.open", values.Args{"ref": f.loose.Ref()})
	h.step(values.LayoutEvent{})
	h.step(values.LayoutEvent{})
	if keys := focusKeys(); h.screen.Tabs().Len() != 1 || !slices.Equal(keys, []string{terminalKey(f.review), terminalKey(f.loose)}) || h.focusPage().Route().Key() != terminalKey(f.loose) {
		t.Fatalf("opened terminal: inner tabs %v active %s in %d top tabs", keys, h.focusPage().Route().Key(), h.screen.Tabs().Len())
	}

	// Moving the cursor previews again in the preview slot and keeps the
	// opened tab.
	command("page.focusLeft", nil)
	h.selectRow("Build")
	if keys := focusKeys(); !slices.Equal(keys, []string{terminalKey(f.build), terminalKey(f.loose)}) || h.focusPage().Route().Key() != terminalKey(f.build) {
		t.Fatalf("cursor on Build: inner tabs %v active %s", keys, h.focusPage().Route().Key())
	}
	// Selecting the opened pane activates its tab instead of duplicating it.
	h.selectRow("Scratch")
	if keys := focusKeys(); len(keys) != 2 || h.focusPage().Route().Key() != terminalKey(f.loose) {
		t.Fatalf("cursor on the opened pane: inner tabs %v active %s", keys, h.focusPage().Route().Key())
	}
	// A page reload after a store change keeps both tabs.
	createPortalRecord(t, proto, "pane", values.Map{"title": "Later", "runStatus": "running"})
	h.step(values.LayoutEvent{})
	h.selectRow("Review")
	if keys := focusKeys(); !slices.Equal(keys, []string{terminalKey(f.review), terminalKey(f.loose)}) {
		t.Fatalf("after a reload the cursor preview gave %v, want Review beside the opened Scratch", keys)
	}
}

// settleAsync steps ev and then every page and region load it starts.
func settleAsync(t *testing.T, proto *subsystems.Prototype, screen values.Screen, ev values.InputEvent) values.Screen {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 150, Height: 50}}
	queue := []values.InputEvent{ev}
	for i := 0; len(queue) > 0; i++ {
		if i > 40 {
			t.Fatal("async loads did not settle")
		}
		next, _, effects, err := proto.Step(screen, queue[0], target)
		if err != nil {
			t.Fatalf("step %v: %v", queue[0], err)
		}
		screen, queue = next, queue[1:]
		for _, fx := range findEffects(effects, values.EffectPageLoad) {
			queue = append(queue, execPageLoad(t, proto, fx))
		}
		for _, fx := range findEffects(effects, values.EffectRegionLoad) {
			queue = append(queue, execRegionLoad(t, proto, fx))
		}
	}
	return screen
}

// A terminal opened before its domain host exists stays the active inner tab
// once the host's rail loads and selects another pane.
func TestAsyncColdDomainHostKeepsTheOpenedTerminalActive(t *testing.T) {
	t.Parallel()
	proto, _ := openAsyncPrototype(t)
	f := seedPanes(t, proto)
	shell, err := proto.UI().OpenShell(values.Route{View: "outline", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := settleAsync(t, proto, proto.UI().Mount(shell), values.LayoutEvent{})
	for _, pane := range []values.Record{f.loose, f.build} {
		open := values.CommandEvent{Command: values.Command{Verb: "terminal.open", Args: values.Args{"ref": pane.Ref()}}}
		screen = settleAsync(t, proto, screen, open)
		screen = settleAsync(t, proto, screen, values.LayoutEvent{})
		nav, _ := screen.Top().Page().RegionByID("panes/nav")
		if nav.IsLoading() || nav.Nav().Items().Len() == 0 {
			t.Fatalf("the panes rail did not load: loading %t, %d rows", nav.IsLoading(), nav.Nav().Items().Len())
		}
		wantInnerTerminal(t, screen, "panes", 2, pane)
	}
	if keys := innerRouteKeys(domainHost(t, screen)); !slices.Contains(keys, terminalKey(f.loose)) {
		t.Fatalf("cold host inner tabs %v lost the first opened terminal", keys)
	}
}

func TestLivePanesAsyncPreviewKeepsOpenedSubTabs(t *testing.T) {
	t.Parallel()
	proto, _ := openAsyncPrototype(t)
	f := seedPanes(t, proto)
	shell, err := proto.UI().OpenShell(values.Route{View: "panes"})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(shell)
	settle := func(ev values.InputEvent) {
		t.Helper()
		screen = settleAsync(t, proto, screen, ev)
	}
	focus := func() values.Region {
		t.Helper()
		region, ok := screen.Top().Page().RegionByID("panes/focus")
		if !ok {
			t.Fatal("Live Panes has no focus region")
		}
		return region
	}
	selectPane := func(pane values.Record) {
		t.Helper()
		nav, _ := screen.Top().Page().RegionByID("panes/nav")
		rows := nav.Nav().VisibleItems().Items()
		target := slices.IndexFunc(rows, func(rec values.Record) bool { return rec.Ref() == pane.Ref() })
		for range len(rows) {
			nav, _ := screen.Top().Page().RegionByID("panes/nav")
			cursor := nav.Nav().Window().Cursor
			if target == cursor {
				return
			}
			key := "j"
			if cursor > target {
				key = "k"
			}
			settle(values.KeyEvent{Key: key, Text: key})
		}
		t.Fatalf("cursor did not reach %s", pane.Title())
	}

	settle(values.LayoutEvent{})
	selectPane(f.build)
	selectPane(f.review)
	if keys := innerRouteKeys(focus()); !slices.Equal(keys, []string{f.review.Route("pane-workspace").Key()}) || focus().IsLoading() {
		t.Fatalf("async cursor preview = %v (loading %t), want only Review's workspace", keys, focus().IsLoading())
	}
	settle(values.CommandEvent{Command: values.Command{Verb: "terminal.open", Args: values.Args{"ref": f.loose.Ref()}}})
	settle(values.LayoutEvent{})
	active, _ := focus().InnerTabs().ActivePage()
	if keys := innerRouteKeys(focus()); screen.Tabs().Len() != 1 || !slices.Equal(keys, []string{f.review.Route("pane-workspace").Key(), terminalKey(f.loose)}) || active.Route().Key() != terminalKey(f.loose) {
		t.Fatalf("async opened terminal: inner tabs %v active %s in %d top tabs", keys, active.Route().Key(), screen.Tabs().Len())
	}
	settle(values.CommandEvent{Command: values.Command{Verb: "page.focusLeft"}})
	selectPane(f.build)
	active, _ = focus().InnerTabs().ActivePage()
	if keys := innerRouteKeys(focus()); !slices.Equal(keys, []string{f.build.Route("pane-workspace").Key(), terminalKey(f.loose)}) || active.Route().Key() != f.build.Route("pane-workspace").Key() {
		t.Fatalf("async cursor on Build: inner tabs %v active %s, want its preview beside the opened Scratch", keys, active.Route().Key())
	}
}

func TestExplicitTopTabOpensBypassDomainSubTabs(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	origin := mountTasksIndex(t, proto)

	// page.openAsTab is an explicit top-tab open.
	screen := commandCollection(t, proto, origin, "page.openAsTab", values.Args{"page": "terminal", "ref": f.build.Ref()})
	if got := topViews(screen); !slices.Equal(got, []string{"index", "terminal"}) || screen.ActiveRoute().Key() != terminalKey(f.build) {
		t.Fatalf("page.openAsTab gave top tabs %v on %s, want the terminal in a top tab", got, screen.ActiveRoute().Key())
	}

	// terminal.zoom toggles a full-screen top tab from the inner terminal.
	zoom, _ := json.Marshal(mustLoad(t, proto.Config(), values.Ref{Kind: "verb", ID: "terminal.zoom"}).Raw())
	if !strings.Contains(string(zoom), `"topTab":true`) {
		t.Fatalf("terminal.zoom does not pass topTab: %s", zoom)
	}
	inner := commandCollection(t, proto, origin, "terminal.open", values.Args{"ref": f.review.Ref()})
	wantInnerTerminal(t, inner, "panes", 2, f.review)
	zoomArgs := values.Args{"view": "terminal", "ref": f.review.Ref(), "toggle": true, "topTab": true}
	zoomed := commandCollection(t, proto, inner, "route.open", zoomArgs)
	if got := topViews(zoomed); !slices.Equal(got, []string{"index", "panes", "terminal"}) || zoomed.ActiveRoute().Key() != terminalKey(f.review) {
		t.Fatalf("zoom gave top tabs %v on %s, want the terminal full screen", got, zoomed.ActiveRoute().Key())
	}
	if back := commandCollection(t, proto, zoomed, "route.open", zoomArgs); back.ActiveRoute().View != "panes" {
		t.Fatalf("zoom toggle returned to %s, want the panes host", back.ActiveRoute().View)
	}
}

func TestPreferClassicRoutesEveryMappedPage(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mountTasksIndex(t, proto)
	classic := map[string]string{
		"outline": "classic_outline", "index": "classic_noun_index", "portal": "classic_projects", "explorer": "classic_explorer",
		"work": "classic_work", "files": "classic_files", "queue": "classic_queue", "reminders": "classic_reminders", "refiner": "classic_refiner_review",
		"about": "classic_about", "arguments": "classic_arguments", "help": "classic_help", "inspect": "classic_inspect", "show": "classic_show",
		"confirm_quit": "classic_confirm_quit", "page_picker": "classic_page_picker", "ref_picker": "classic_ref_picker",
	}
	opened := func(verb string, args values.Args) values.Route {
		t.Helper()
		return commandCollection(t, proto, origin, verb, args).ActiveRoute()
	}

	// Off by default: every view opens its own page.
	for modern := range classic {
		if route, err := proto.Config().DefaultPageRoute(values.Route{View: modern}, nil); err != nil || route.View != modern {
			t.Errorf("pages.preferClassic=false: %s resolves to %s (%v)", modern, route.View, err)
		}
	}
	if view := opened("route.open", values.Args{"view": "work"}).View; view != "work" {
		t.Fatalf("pages.preferClassic=false: route.open work opened %s", view)
	}

	setSetting(t, proto, "pages.preferClassic", true)
	for modern, want := range classic {
		if route, err := proto.Config().DefaultPageRoute(values.Route{View: modern}, nil); err != nil || route.View != want {
			t.Errorf("pages.preferClassic=true: %s resolves to %s (%v), want %s", modern, route.View, err, want)
		}
	}
	if route, err := proto.Config().DefaultPageRoute(values.Route{View: "panes"}, nil); err != nil || route.View != "panes" {
		t.Errorf("pages.preferClassic=true: panes resolves to %s (%v), want Live Panes kept", route.View, err)
	}
	// route.open and route.push apply it to a page named by view.
	for _, modern := range []string{"work", "files", "queue", "reminders", "about"} {
		if view := opened("route.open", values.Args{"view": modern}).View; view != classic[modern] {
			t.Errorf("pages.preferClassic=true: route.open %s opened %s, want %s", modern, view, classic[modern])
		}
	}
	for _, modern := range []string{"confirm_quit", "page_picker", "help"} {
		pushed := commandCollection(t, proto, origin, "route.push", values.Args{"view": modern})
		if view := pushed.ActiveRoute().View; view != classic[modern] || pushed.Top().Z() == 0 {
			t.Errorf("pages.preferClassic=true: route.push %s opened %s at Z=%d, want %s in an overlay", modern, view, pushed.Top().Z(), classic[modern])
		}
	}
	// A caller that picked one exact page definition keeps it.
	if view := opened("page.openAsTab", values.Args{"page": "work"}).View; view != "work" {
		t.Errorf("pages.preferClassic=true: page.openAsTab work opened %s, want work", view)
	}
	if pushed := commandCollection(t, proto, origin, "page.openAsOverlay", values.Args{"page": "confirm_quit"}); pushed.ActiveRoute().View != "confirm_quit" {
		t.Errorf("pages.preferClassic=true: page.openAsOverlay confirm_quit opened %s", pushed.ActiveRoute().View)
	}
}
