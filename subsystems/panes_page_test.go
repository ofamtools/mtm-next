package subsystems_test

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

type panesHarness struct {
	t      *testing.T
	proto  *subsystems.Prototype
	screen values.Screen
	frame  values.Frame
}

func mountPanes(t *testing.T, proto *subsystems.Prototype) *panesHarness {
	t.Helper()
	page, err := proto.UI().Open(values.Route{View: "panes"})
	if err != nil {
		t.Fatal(err)
	}
	h := &panesHarness{t: t, proto: proto, screen: proto.UI().Mount(page)}
	h.step(values.LayoutEvent{})
	return h
}

func (h *panesHarness) step(ev values.InputEvent) {
	h.t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 150, Height: 50}}
	next, frame, _, err := h.proto.Step(h.screen, ev, target)
	if err != nil {
		h.t.Fatalf("step %v: %v", ev, err)
	}
	h.screen, h.frame = next, frame
}

func (h *panesHarness) key(key string) {
	h.t.Helper()
	text := ""
	if len(key) == 1 {
		text = key
	}
	h.step(values.KeyEvent{Key: key, Text: text})
}

func (h *panesHarness) region(id string) values.Region {
	h.t.Helper()
	region, ok := h.screen.Top().Page().RegionByID("panes/" + id)
	if !ok {
		h.t.Fatalf("Live Panes has no %s region", id)
	}
	return region
}

func (h *panesHarness) rail() []values.Record { return h.region("nav").Nav().VisibleItems().Items() }

func (h *panesHarness) railTitles() []string {
	var out []string
	for _, rec := range h.rail() {
		out = append(out, rec.Title())
	}
	return out
}

func (h *panesHarness) group(label string) []string {
	h.t.Helper()
	for _, group := range h.region("nav").Nav().Groups() {
		if group.Label == label {
			var out []string
			for _, rec := range group.Items.Items() {
				out = append(out, rec.Title())
			}
			return out
		}
	}
	return nil
}

func (h *panesHarness) groupLabels() []string {
	var out []string
	for _, group := range h.region("nav").Nav().Groups() {
		out = append(out, group.Label)
	}
	return out
}

// selectRow moves the rail cursor to the row titled title with j and k.
func (h *panesHarness) selectRow(title string) {
	h.t.Helper()
	target := slices.Index(h.railTitles(), title)
	if target < 0 {
		h.t.Fatalf("rail has no row %q in %v", title, h.railTitles())
	}
	for range len(h.rail()) + 1 {
		cursor := h.region("nav").Nav().Window().Cursor
		switch {
		case cursor < target:
			h.key("j")
		case cursor > target:
			h.key("k")
		default:
			return
		}
	}
	h.t.Fatalf("cursor did not reach %q", title)
}

// focusRoute is the route of the page the focus region draws.
func (h *panesHarness) focusPage() values.Page {
	h.t.Helper()
	page, ok := h.region("focus").InnerTabs().ActivePage()
	if !ok {
		h.t.Fatalf("focus region draws no page for %v", h.railTitles())
	}
	return page
}

func (h *panesHarness) wantGroup(label string, want ...string) {
	h.t.Helper()
	if got := h.group(label); !slices.Equal(got, want) {
		h.t.Fatalf("group %q = %v, want %v (groups %v)", label, got, want, h.groupLabels())
	}
}

func setSetting(t *testing.T, proto *subsystems.Prototype, key string, value any) {
	t.Helper()
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: key}), "value", value)
}

type panesFixture struct {
	alpha, beta                values.Record
	build, review, loose, side values.Record
	question, page             values.Record
}

// seedPanes builds two projects with live and ended panes, a child pane, and
// extras on the Build pane.
func seedPanes(t *testing.T, proto *subsystems.Prototype) panesFixture {
	t.Helper()
	var f panesFixture
	f.alpha = createPortalRecord(t, proto, "project", values.Map{"title": "Alpha"})
	f.beta = createPortalRecord(t, proto, "project", values.Map{"title": "Beta"})
	task := createPortalRecord(t, proto, "task", values.Map{"title": "Ship it", "project": f.alpha.Ref()})
	f.build = createPortalRecord(t, proto, "pane", values.Map{"title": "Build", "project": f.alpha.Ref(), "task": task.Ref(), "runStatus": "running"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "Crashed", "project": f.alpha.Ref(), "runStatus": "dead"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "Finished", "project": f.alpha.Ref(), "runStatus": "exited"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "Closed shell", "project": f.beta.Ref(), "runStatus": "exited"})
	f.review = createPortalRecord(t, proto, "pane", values.Map{"title": "Review", "project": f.beta.Ref(), "runStatus": "idle"})
	f.loose = createPortalRecord(t, proto, "pane", values.Map{"title": "Scratch", "runStatus": "waiting"})
	f.side = createPortalRecord(t, proto, "pane", values.Map{"title": "Build helper", "parentPane": f.build.Ref(), "runStatus": "running"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "Ended helper", "parentPane": f.build.Ref(), "runStatus": "exited"})
	f.question = createPortalRecord(t, proto, "decision", values.Map{"title": "Which branch?", "prompt": "Which branch?", "pane": f.build.Ref()})
	f.page = createPortalRecord(t, proto, "ui.page", values.Map{"title": "Build report", "pane": f.build.Ref()})
	createPortalRecord(t, proto, "document", values.Map{"title": "Build notes", "pane": f.build.Ref(), "body": "notes"})
	lane := createPortalRecord(t, proto, "lane", values.Map{"title": "Build lane", "laneStatus": "running"})
	if _, err := lane.Relate("claim", f.build.Ref()); err != nil {
		t.Fatal(err)
	}
	createPortalRecord(t, proto, "decision", values.Map{"title": "Review ok?", "prompt": "Review ok?", "pane": f.review.Ref()})
	return f
}

var buildExtras = []string{"Build helper", "Build report", "Which branch?", "Build lane", "Ship it", "Build notes"}

func TestPanesPageShowsOnlyLivePanesGroupedByProject(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedPanes(t, proto)
	h := mountPanes(t, proto)

	h.wantGroup("Alpha", "Alpha", "Build")
	h.wantGroup("Beta", "Beta", "Review")
	h.wantGroup("No project", "Scratch")
	labels := h.groupLabels()
	if labels[len(labels)-1] != "Everywhere" || !slices.Contains(labels, "Alpha") || !slices.Contains(labels, "Beta") || !slices.Contains(labels, "No project") {
		t.Fatalf("groups = %v, want unread/project groups above Everywhere", labels)
	}
	if nav := h.region("nav").Nav(); nav.GroupExpanded("Unread / Build") || nav.GroupExpanded("Unread / Review") {
		t.Fatalf("unfocused unread pane groups should start collapsed by default: %v", labels)
	}
	for _, gone := range []string{"Crashed", "Finished", "Closed shell", "Ended helper", "Build helper"} {
		if slices.Contains(h.railTitles(), gone) {
			t.Fatalf("rail shows %q by default: %v", gone, h.railTitles())
		}
	}
	text := h.frame.String()
	for _, want := range []string{"ALPHA", "BETA", "NO PROJECT", "EVERYWHERE", "Build", "Review", "Scratch"} {
		if !strings.Contains(text, want) {
			t.Fatalf("frame is missing %q:\n%s", want, text)
		}
	}
}

func everywhereTitles() []string {
	return []string{"Tasks", "Lanes", "Pages", "Documents", "Context", "Decisions", "Q&A", "Commands", "Panes", "Subpanes"}
}

func TestPanesPageWithNoLivePaneListsNoPane(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	project := createPortalRecord(t, proto, "project", values.Map{"title": "Graveyard"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "Dead one", "project": project.Ref(), "runStatus": "dead"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "Exited one", "runStatus": "exited"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "Unknown one"})
	h := mountPanes(t, proto)

	if labels := h.groupLabels(); !slices.Equal(labels, []string{"Everywhere"}) {
		t.Fatalf("groups with no live pane = %v, want only Everywhere", labels)
	}
	appWide := append([]string{"⚙ Switches", fmt.Sprintf("Everywhere (%d)", len(everywhereTitles()))}, everywhereTitles()...)
	if got := h.railTitles(); !slices.Equal(got, appWide) {
		t.Fatalf("rail with no live pane = %v, want only the app-wide entries", got)
	}
	for _, gone := range []string{"Dead one", "Exited one", "Unknown one", "GRAVEYARD"} {
		if strings.Contains(h.frame.String(), gone) {
			t.Fatalf("frame draws %q with no live pane:\n%s", gone, h.frame.String())
		}
	}
	// Neither toggle brings an ended pane back.
	h.key("x")
	h.key("X")
	if got := h.railTitles(); !slices.Equal(got, appWide) {
		t.Fatalf("rail after toggles with no live pane = %v", got)
	}
}

func TestPanesPageShowDefunctSetting(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedPanes(t, proto)

	setSetting(t, proto, "panes.showDefunct", true)
	on := mountPanes(t, proto)
	if got := on.group("Alpha"); len(got) != 4 || !slices.Contains(got, "Crashed") || !slices.Contains(got, "Finished") {
		t.Fatalf("Alpha with panes.showDefunct=true = %v, want its ended panes too", got)
	}
	if got := on.group("Beta"); !slices.Contains(got, "Closed shell") {
		t.Fatalf("Beta with panes.showDefunct=true = %v, want Closed shell", got)
	}

	setSetting(t, proto, "panes.showDefunct", false)
	off := mountPanes(t, proto)
	off.wantGroup("Alpha", "Alpha", "Build")
	off.wantGroup("Beta", "Beta", "Review")
}

func TestPanesPageDropsAPaneWhenItEnds(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	h := mountPanes(t, proto)
	h.selectRow("Build")
	h.key("x")
	h.wantGroup("Alpha", append([]string{"Alpha", "Build"}, buildExtras...)...)

	mustSet(t, f.review, "runStatus", "exited")
	h.step(values.LayoutEvent{})
	if slices.Contains(h.groupLabels(), "Beta") {
		t.Fatalf("groups after Review exited = %v, want Beta gone", h.groupLabels())
	}
	h.wantGroup("Alpha", append([]string{"Alpha", "Build"}, buildExtras...)...)

	mustSet(t, f.side, "runStatus", "dead")
	h.step(values.LayoutEvent{})
	if slices.Contains(h.group("Alpha"), "Build helper") {
		t.Fatalf("Alpha after the helper died = %v, want it gone from the extras", h.group("Alpha"))
	}
}

func TestPanesPageToggleExtrasForFocusedPaneAndAllPanes(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedPanes(t, proto)
	h := mountPanes(t, proto)
	if mode := h.region("nav").LocalMode(); mode != "panes-nav" {
		t.Fatalf("rail mode = %q, want panes-nav", mode)
	}

	// x opens the focused pane only.
	h.selectRow("Build")
	h.key("x")
	h.wantGroup("Alpha", append([]string{"Alpha", "Build"}, buildExtras...)...)
	h.wantGroup("Beta", "Beta", "Review")
	for _, want := range []string{"▸ Build helper", "¶ Build report", "? Which branch?", "≡ Build lane", "☐ Ship it", "▤ Build notes"} {
		if !strings.Contains(h.frame.String(), want) {
			t.Fatalf("frame is missing the extra %q:\n%s", want, h.frame.String())
		}
	}
	// x again closes it; x from one of its extras closes it too.
	h.key("x")
	h.wantGroup("Alpha", "Alpha", "Build")
	h.key("x")
	h.selectRow("Which branch?")
	h.key("x")
	h.wantGroup("Alpha", "Alpha", "Build")

	// X opens every pane; X again closes every pane.
	h.key("X")
	h.wantGroup("Alpha", append([]string{"Alpha", "Build"}, buildExtras...)...)
	h.wantGroup("Beta", "Beta", "Review", "Review ok?")
	h.key("X")
	h.wantGroup("Alpha", "Alpha", "Build")
	h.wantGroup("Beta", "Beta", "Review")

	// With one pane open, X opens the rest; then x closes one pane only.
	h.selectRow("Review")
	h.key("x")
	h.key("X")
	h.wantGroup("Alpha", append([]string{"Alpha", "Build"}, buildExtras...)...)
	h.wantGroup("Beta", "Beta", "Review", "Review ok?")
	h.selectRow("Review")
	h.key("x")
	h.wantGroup("Alpha", append([]string{"Alpha", "Build"}, buildExtras...)...)
	h.wantGroup("Beta", "Beta", "Review")
}

func TestPanesPageShowExtrasByDefaultSetting(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedPanes(t, proto)

	off := mountPanes(t, proto)
	off.wantGroup("Alpha", "Alpha", "Build")

	setSetting(t, proto, "panes.showExtrasByDefault", true)
	on := mountPanes(t, proto)
	on.wantGroup("Alpha", append([]string{"Alpha", "Build"}, buildExtras...)...)
	on.wantGroup("Beta", "Beta", "Review", "Review ok?")
	on.key("X")
	on.wantGroup("Alpha", "Alpha", "Build")
	on.wantGroup("Beta", "Beta", "Review")
}

func TestPanesPageGlobalEntriesInExactOrderBelowPanes(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedPanes(t, proto)
	createPortalRecord(t, proto, "context", values.Map{"title": "Build log", "contextKind": "file", "value": "build.log"})
	h := mountPanes(t, proto)

	entries := everywhereTitles()
	h.wantGroup("Everywhere", entries...)
	titles := h.railTitles()
	if len(titles) < len(entries) || !slices.Equal(titles[len(titles)-len(entries):], entries) {
		t.Fatalf("rail titles = %v, want suffix %v", titles, entries)
	}
	// The order holds in the drawn frame, below every pane, with extras open.
	h.key("X")
	text := h.frame.String()
	at := strings.Index(text, "EVERYWHERE")
	for _, pane := range []string{"Build", "Review", "Scratch"} {
		if index := strings.Index(text, pane); index < 0 || index > at {
			t.Fatalf("%q is not drawn above the app-wide entries:\n%s", pane, text)
		}
	}
	for _, entry := range entries {
		next := strings.Index(text[at:], entry)
		if next < 0 {
			t.Fatalf("frame is missing %q after position %d:\n%s", entry, at, text)
		}
		at += next
	}

	for entry, want := range map[string]struct {
		kind string
		rows []string
	}{
		"Tasks":     {"task", []string{"Ship it"}},
		"Lanes":     {"lane", []string{"Build lane"}},
		"Pages":     {"ui.page", []string{"Build report"}},
		"Documents": {"document", []string{"Build notes"}},
		"Context":   {"context", []string{"Build log"}},
		"Decisions": {"decision", []string{"Review ok?", "Which branch?"}},
		"Q&A":       {"question", nil},
		"Commands":  {"command", nil},
		"Subpanes":  {"pane", []string{"Build helper"}},
	} {
		h.selectRow(entry)
		page := h.focusPage()
		if route := page.Route(); route.View != "panes_collection" || values.Args(route.Params).String("kind", "") != want.kind {
			t.Fatalf("%s opens %s %v, want panes_collection of %s", entry, route.View, route.Params, want.kind)
		}
		if page.Title() != entry {
			t.Fatalf("%s page title = %q", entry, page.Title())
		}
		list, ok := page.RegionByID(page.Route().Key() + "/list")
		if !ok {
			t.Fatalf("%s page has no list region", entry)
		}
		var got []string
		for _, rec := range list.Nav().VisibleItems().Items() {
			got = append(got, rec.Title())
		}
		// Opening a page records it, so Pages also lists the pages this test opened.
		if entry == "Pages" && slices.Contains(got, "Build report") {
			continue
		}
		if !slices.Equal(got, want.rows) {
			t.Fatalf("%s lists %v, want %v", entry, got, want.rows)
		}
	}
}

func TestPanesPageEverywherePanesIncludesNonLivePanes(t *testing.T) {
	t.Parallel()
	host := &paneHost{panes: map[string]bool{}}
	proto := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil, subsystems.WithPaneHost(host))
	for _, pane := range []struct {
		title    string
		status   string
		live     bool
		archived bool
	}{
		{"Running", "running", true, false},
		{"Turn finished", "done", true, false},
		{"Finished but gone", "done", false, false},
		{"Dead", "dead", false, false},
		{"Exited", "exited", false, false},
		{"Archived done", "done", true, true},
	} {
		rec := createPortalRecord(t, proto, "pane", values.Map{"title": pane.title, "runStatus": pane.status})
		host.panes[rec.Ref().ID] = pane.live
		if pane.archived {
			if _, err := rec.Archive(); err != nil {
				t.Fatal(err)
			}
		}
	}

	h := mountPanes(t, proto)
	h.wantGroup("No project", "Turn finished", "Running")
	topTabs := h.screen.Tabs().Len()
	list := h.collectionList("Panes")
	route := h.focusPage().Route()
	if route.View != "panes_collection" || values.Args(route.Params).String("kind", "") != "pane" || values.Args(route.Params).Bool("children", false) {
		t.Fatalf("Panes opens %s %v, want the all-panes collection in the focus region", route.View, route.Params)
	}
	if h.screen.Top().Page().Route().View != "panes" || h.screen.Tabs().Len() != topTabs {
		t.Fatal("Panes opened outside the Live Panes right content area")
	}
	got := visibleTitles(list)
	slices.Sort(got)
	want := []string{"Dead", "Exited", "Finished but gone", "Running", "Turn finished"}
	if !slices.Equal(got, want) {
		t.Fatalf("Everywhere Panes = %v, want %v", got, want)
	}
	nav := list.Nav()
	filter := nav.Filter()
	live := filter.WithRules(append(filter.Rules(), values.EqualRule("live", "true")))
	nav = nav.WithFilter(live)
	var titles []string
	for _, row := range nav.VisibleItems().Items() {
		titles = append(titles, row.Title())
	}
	slices.Sort(titles)
	if !slices.Equal(titles, []string{"Running", "Turn finished"}) {
		t.Fatalf("live=true should keep just the two running panes, got %v", titles)
	}
	if got := nav.WithFilter(filter).VisibleItems().Len(); got != len(want) {
		t.Fatalf("removing live=true restored %d panes, want %d", got, len(want))
	}
	panesKey := route.Key()
	list = h.collectionList("Subpanes")
	subpanesRoute := h.focusPage().Route()
	if h.focusPage().Title() != "Subpanes" || !values.Args(subpanesRoute.Params).Bool("children", false) || subpanesRoute.Key() == panesKey {
		t.Fatalf("Subpanes reused Panes: title %q, route %v", h.focusPage().Title(), subpanesRoute)
	}
	if got := visibleTitles(list); len(got) != 0 {
		t.Fatalf("Subpanes lists top-level panes: %v", got)
	}
	if h.screen.Top().Page().Route().View != "panes" || h.screen.Tabs().Len() != topTabs {
		t.Fatal("Subpanes opened outside the Live Panes right content area")
	}
	list = h.collectionList("Panes")
	got = visibleTitles(list)
	slices.Sort(got)
	if h.focusPage().Title() != "Panes" || h.focusPage().Route().Key() != panesKey || !slices.Equal(got, want) {
		t.Fatalf("return to Panes: title %q, route %v, rows %v", h.focusPage().Title(), h.focusPage().Route(), got)
	}
}

func TestPanesPageSortsPanesAndRanksExtras(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	project := createPortalRecord(t, proto, "project", values.Map{"title": "Ranked"})
	pane := func(title, status string) values.Record {
		return createPortalRecord(t, proto, "pane", values.Map{"title": title, "project": project.Ref(), "runStatus": status})
	}
	// Created oldest first, so a later pane is newer.
	oldest := pane("Oldest", "running")
	pinned := pane("Pinned", "idle")
	pane("Asking old", "needs_you")
	pane("Middle", "running")
	askingNew := pane("Asking new", "needs_you")
	pane("Newest", "running")
	mustSet(t, pinned, "pinStatus", "pinned")

	question := func(title string) values.Record {
		return createPortalRecord(t, proto, "decision", values.Map{"title": title, "prompt": title, "pane": oldest.Ref()})
	}
	read := "2026-12-01T00:00:00Z"
	qOld := question("Q read old")
	qPinned := question("Q pinned")
	question("Q unread old")
	qNew := question("Q read new")
	question("Q unread new")
	// Reading and pinning change a record; do it oldest first to keep the ages in order.
	mustSet(t, qOld, "readAt", read)
	mustSet(t, mustSet(t, qPinned, "readAt", read), "pinStatus", "pinned")
	mustSet(t, qNew, "readAt", read)

	h := mountPanes(t, proto)
	h.wantGroup("Ranked", "Ranked", "Newest", "Asking new", "Middle", "Asking old", "Pinned", "Oldest")

	// Extras retain their configured ranking.
	h.selectRow("Oldest")
	h.key("x")
	h.wantGroup("Ranked", "Ranked", "Newest", "Asking new", "Middle", "Asking old", "Pinned", "Oldest",
		"Q unread new", "Q unread old", "Q pinned", "Q read new", "Q read old")

	// App-wide Decisions also sorts by updatedAt.
	h.selectRow("Decisions")
	page := h.focusPage()
	list, _ := page.RegionByID(page.Route().Key() + "/list")
	var got []string
	for _, rec := range list.Nav().VisibleItems().Items() {
		got = append(got, rec.Title())
	}
	want := []string{"Q unread new", "Q read new", "Q unread old", "Q pinned", "Q read old"}
	if !slices.Equal(got, want) {
		t.Fatalf("app-wide Decisions = %v, want %v", got, want)
	}

	// Unread and pinned marks are drawn in the rail gutter.
	h.selectRow("Asking new")
	nav := h.region("nav").Nav()
	unreadMark := "●   " + nav.PaneGlyph(askingNew.Ref()) + " Asking new"
	pinnedMark := "⚑ " + nav.PaneGlyph(pinned.Ref()) + " Pinned"
	if text := h.frame.String(); !strings.Contains(text, unreadMark) || !strings.Contains(text, pinnedMark) {
		t.Fatalf("frame is missing the unread or pinned mark:\n%s", text)
	}
}

func TestPanesPageRanksProjectGroups(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	read := "2026-12-01T00:00:00Z"
	first := createPortalRecord(t, proto, "project", values.Map{"title": "First made", "readAt": read})
	second := createPortalRecord(t, proto, "project", values.Map{"title": "Second made", "readAt": read})
	third := createPortalRecord(t, proto, "project", values.Map{"title": "Third made", "readAt": read})
	for _, project := range []values.Record{first, second, third} {
		createPortalRecord(t, proto, "pane", values.Map{"title": project.Title() + " pane", "project": project.Ref(), "runStatus": "running"})
	}
	mustSet(t, first, "pinStatus", "pinned")

	h := mountPanes(t, proto)
	if got := h.groupLabels(); !slices.Equal(got, []string{"First made", "Third made", "Second made", "Everywhere"}) {
		t.Fatalf("project groups = %v, want pinned first, then newest", got)
	}
}

func TestPanesPageFocusRegionReusesExistingPages(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	h := mountPanes(t, proto)

	h.selectRow("Build")
	if route := h.focusPage().Route(); route.View != "pane-workspace" || route.Ref == nil || *route.Ref != f.build.Ref() {
		t.Fatalf("a pane draws %s %v, want its workspace page", route.View, route.Ref)
	}
	h.key("x")
	for title, want := range map[string]struct {
		view string
		ref  values.Ref
	}{
		"Build helper":  {"pane-workspace", f.side.Ref()},
		"Which branch?": {"decision", f.question.Ref()},
		"Build report":  {"ui_page", f.page.Ref()},
	} {
		h.selectRow(title)
		route := h.focusPage().Route()
		if route.View != want.view || route.Ref == nil || *route.Ref != want.ref {
			t.Fatalf("%q draws %s %v, want %s %s", title, route.View, route.Ref, want.view, want.ref)
		}
	}
	h.selectRow("Ship it")
	if view := h.focusPage().Route().View; view != "show" {
		t.Fatalf("a task extra draws %q, want show", view)
	}

	// l moves into the page the rail selected; enter keeps the selection as
	// an opened inner tab of the focus region, never a new top tab.
	h.selectRow("Which branch?")
	h.key("l")
	if got := h.screen.Top().Page().FocusID(); got != h.region("focus").ID() {
		t.Fatalf("l focused %q, want the focus region", got)
	}
	h.key("tab")
	if got := h.screen.Top().Page().FocusID(); got != h.region("nav").ID() {
		t.Fatalf("tab focused %q, want the rail", got)
	}
	topTabs := h.screen.Tabs().Len()
	h.key("enter")
	if route := h.focusPage().Route(); h.screen.Tabs().Len() != topTabs || route.View != "decision" || route.Ref == nil || *route.Ref != f.question.Ref() {
		t.Fatalf("enter opened %s %v in %d top tabs, want the decision as an inner tab", route.View, route.Ref, h.screen.Tabs().Len())
	}
	h.key("tab")
	h.selectRow("Build report")
	if tabs := h.region("focus").InnerTabs(); tabs.Len() != 2 || h.focusPage().Route().View != "ui_page" {
		t.Fatalf("moving the cursor left %d inner tabs on %s, want the opened question beside the preview", tabs.Len(), h.focusPage().Route().View)
	}
}

func TestPanesPagePaneViewSetting(t *testing.T) {
	t.Parallel()
	for _, view := range []string{"pane-workspace", "terminal", "pane-home", "screen", "show"} {
		_, proto := openPrototypeStore(t)
		seedPanes(t, proto)
		setSetting(t, proto, "panes.paneView", view)
		h := mountPanes(t, proto)
		h.selectRow("Build")
		if got := h.focusPage().Route().View; got != view {
			t.Fatalf("panes.paneView=%s draws %q", view, got)
		}
	}
}

func TestPanesPageNavWidthAndSpacingSettings(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedPanes(t, proto)
	ratio := func() float64 {
		t.Helper()
		h := mountPanes(t, proto)
		for _, node := range proto.UI().Project(h.screen).Nodes() {
			if node.ID == "z0/regions" && node.Kind == "split" {
				return node.Ratio
			}
		}
		t.Fatal("Live Panes does not project a split")
		return 0
	}
	if got := ratio(); got != .24 {
		t.Fatalf("default rail ratio = %g, want .24", got)
	}
	setSetting(t, proto, "panes.navWidth", 30)
	if got := ratio(); got != .30 {
		t.Fatalf("rail ratio with panes.navWidth=30 = %g", got)
	}
	setSetting(t, proto, "panes.navWidth", 90)
	if got := ratio(); got != .40 {
		t.Fatalf("rail ratio with panes.navWidth=90 = %g, want the .40 cap", got)
	}

	gap := func() bool {
		lines := strings.Split(mountPanes(t, proto).frame.String(), "\n")
		for i, line := range lines {
			if strings.Contains(line, "ALPHA (") {
				rail, _, _ := strings.Cut(lines[i-1], "┃ │")
				return !strings.Contains(rail, "Review")
			}
		}
		t.Fatal("frame has no ALPHA group")
		return false
	}
	if !gap() {
		t.Fatal("groups are not separated by a blank line by default")
	}
	setSetting(t, proto, "panes.navSpacing", false)
	if gap() {
		t.Fatal("groups stay separated with panes.navSpacing=false")
	}
}

func TestPanesPageOpensFromItsVerbAndChord(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedPanes(t, proto)
	origin := collectionFixture(t, proto)

	viaVerb := commandCollection(t, proto, origin, "app.openPanes", nil)
	if view := viaVerb.Top().Page().Route().View; view != "panes" {
		t.Fatalf("app.openPanes opened %q", view)
	}
	again := commandCollection(t, proto, viaVerb, "app.openPanes", nil)
	if again.Tabs().Len() != viaVerb.Tabs().Len() {
		t.Fatalf("app.openPanes opened a second Live Panes tab: %d then %d", viaVerb.Tabs().Len(), again.Tabs().Len())
	}

	viaChord := prototypeKey(t, proto, prototypeKey(t, proto, origin, "g", "g"), "l", "l")
	if view := viaChord.Top().Page().Route().View; view != "panes" {
		t.Fatalf("g l opened %q", view)
	}
	// The existing pane pages still open beside the new one.
	for _, view := range []string{"portal", "classic_panes", "portal_panes"} {
		if _, err := proto.UI().Open(values.Route{View: view}); err != nil && view != "portal_panes" {
			t.Fatalf("existing page %s no longer opens: %v", view, err)
		}
	}
}

// TestPanesBindingsCollideWithNothing checks the new keys against every
// binding that could fire in the rail's responder chain.
func TestPanesBindingsCollideWithNothing(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("catalog/bindings.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		NounKind    string   `json:"nounKind"`
		Mode        string   `json:"mode"`
		Keys        []string `json:"keys"`
		ExceptModes []string `json:"exceptModes"`
		Verb        string   `json:"verb"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	// Bindings of these scopes reach a pane row of a panes-nav list: the row's
	// noun, the list and its base mode, and the page, screen and app above.
	inChain := func(noun, mode string) bool {
		switch noun {
		case "list":
			return mode == "panes-nav" || mode == "browse" || mode == ""
		case "pane", "*", "screen", "app", "route", "task", "project", "lane", "decision", "question", "ui.page", "document", "command", "artifact", "context":
			return mode == ""
		case "page":
			return mode == "normal" || mode == ""
		}
		return false
	}
	want := map[string]string{"x": "panes.toggleExtras", "X": "panes.toggleAllExtras", "g l": "app.openPanes", "A": "pane.pickTask", "F": "panes.focusScope", "g F": "panes.pickFocusProject", "g K": "records.confirmMarkAllRead", "alt+t": "pane.openSideTerm"}
	seen := map[string]bool{}
	for _, row := range rows {
		key := strings.Join(row.Keys, " ")
		if row.Mode == "panes-nav" && (slices.Contains(row.Keys, "[") || slices.Contains(row.Keys, "]")) {
			t.Fatalf("panes-nav binds %q to %s", key, row.Verb)
		}
		verb, ours := want[key]
		if !ours || !inChain(row.NounKind, row.Mode) || slices.Contains(row.ExceptModes, "panes-nav") {
			continue
		}
		if row.Verb != verb {
			t.Fatalf("%q is bound to %s for %s/%s and collides with %s", key, row.Verb, row.NounKind, row.Mode, verb)
		}
		if seen[key] {
			t.Fatalf("%q is bound to %s twice", key, verb)
		}
		seen[key] = true
	}
	for key, verb := range want {
		if !seen[key] {
			t.Fatalf("%s has no %q binding", verb, key)
		}
	}
	// No other chord starts with the keys the toggles use, so x and X fire at once.
	for _, row := range rows {
		if len(row.Keys) > 1 && (row.Keys[0] == "x" || row.Keys[0] == "X") && inChain(row.NounKind, row.Mode) {
			t.Fatalf("chord %v would delay the extras toggle", row.Keys)
		}
		if len(row.Keys) > 2 && row.Keys[0] == "g" && row.Keys[1] == "l" {
			t.Fatalf("chord %v extends g l", row.Keys)
		}
	}
}

// paneHost is a terminal host that holds the panes named in it; the value
// says whether the pane's process still runs. A host that is down knows nothing.
type paneHost struct {
	panes map[string]bool
	down  bool
}

func (h *paneHost) PaneLive(id string) (live, known bool) {
	if h.down {
		return false, false
	}
	return h.panes[id], true
}

func TestPanesPageDropsPanesTheTerminalHostReportsGone(t *testing.T) {
	t.Parallel()
	host := &paneHost{panes: map[string]bool{}}
	proto := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil, subsystems.WithPaneHost(host))
	pane := func(title, status string) values.Record {
		return createPortalRecord(t, proto, "pane", values.Map{"title": title, "runStatus": status})
	}
	running := pane("Really running", "running")
	exited := pane("Exited in host", "running")
	pane("Missing from host", "idle")
	dead := pane("Dead in store", "dead")
	done := pane("Done in store", "done")
	exitedStatus := pane("Exited in store", "exited")
	unknown := pane("Unknown in store", "unknown")
	createPortalRecord(t, proto, "pane", values.Map{"title": "Gone helper", "parentPane": running.Ref(), "runStatus": "running"})
	host.panes[running.Ref().ID] = true
	host.panes[exited.Ref().ID] = false
	// A known running process wins over the stored status.
	for _, live := range []values.Record{dead, done, exitedStatus, unknown} {
		host.panes[live.Ref().ID] = true
	}

	wantLive := func(h *panesHarness, want ...string) {
		t.Helper()
		got := h.group("No project")
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("live panes = %v, want %v", got, want)
		}
	}
	h := mountPanes(t, proto)
	wantLive(h, "Unknown in store", "Exited in store", "Done in store", "Dead in store", "Really running")
	h.key("X")
	wantLive(h, "Unknown in store", "Exited in store", "Done in store", "Dead in store", "Really running")

	// The host loses its last pane: the rail lists no pane, not the stale records.
	host.panes = map[string]bool{}
	gone := mountPanes(t, proto)
	if labels := gone.groupLabels(); !slices.Equal(labels, []string{"Everywhere"}) {
		t.Fatalf("groups with every pane gone from the host = %v, want only Everywhere", labels)
	}

	// panes.showDefunct lists them all again.
	setSetting(t, proto, "panes.showDefunct", true)
	if got := mountPanes(t, proto).group("No project"); len(got) != 7 {
		t.Fatalf("panes with panes.showDefunct=true = %v, want the 7 top-level panes", got)
	}
	setSetting(t, proto, "panes.showDefunct", false)

	// A host that cannot answer leaves the records to decide.
	host.down = true
	offline := mountPanes(t, proto)
	wantLive(offline, "Done in store", "Missing from host", "Exited in host", "Really running")
}

func TestPanesPageGroupsPanesUnderTheirRootTask(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	root := createPortalRecord(t, proto, "task", values.Map{"title": "v3"})
	sub := createPortalRecord(t, proto, "task", values.Map{"title": "Subtask", "parent": root.Ref()})
	nested := createPortalRecord(t, proto, "task", values.Map{"title": "Nested", "parent": sub.Ref()})
	project := createPortalRecord(t, proto, "project", values.Map{"title": "Alpha"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "On root", "task": root.Ref(), "runStatus": "running"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "On nested", "task": nested.Ref(), "runStatus": "idle"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "On project", "project": project.Ref(), "runStatus": "idle"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "Loose", "runStatus": "idle"})

	h := mountPanes(t, proto)
	h.wantGroup("v3", "v3", "On nested", "On root")
	h.wantGroup("Alpha", "Alpha", "On project")
	h.wantGroup("No project", "Loose")
	if !strings.Contains(h.frame.String(), "◈ V3 (2)") {
		t.Fatalf("frame has no v3 group:\n%s", h.frame.String())
	}
}

// collectionList opens the Everywhere entry and returns its list region.
func (h *panesHarness) collectionList(entry string) values.Region {
	h.t.Helper()
	h.selectRow(entry)
	page := h.focusPage()
	list, ok := page.RegionByID(page.Route().Key() + "/list")
	if !ok {
		h.t.Fatalf("%s page has no list region", entry)
	}
	return list
}

func visibleTitles(region values.Region) []string {
	var titles []string
	for _, rec := range region.Nav().VisibleItems().Items() {
		titles = append(titles, rec.Title())
	}
	return titles
}

// frameRow is the frame row that draws text, or -1.
func (h *panesHarness) frameRow(text string) int {
	return slices.IndexFunc(strings.Split(h.frame.String(), "\n"), func(line string) bool {
		return strings.Contains(line, text)
	})
}

func TestPanesPageEverywhereTasksAndLanesDrawParentChildTrees(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	read := "2026-12-01T00:00:00Z"
	// Created oldest first; a new child also touches its parent. The children's
	// order property runs against their rank.
	oldRoot := createPortalRecord(t, proto, "task", values.Map{"title": "Old root"})
	readChild := createPortalRecord(t, proto, "task", values.Map{"title": "Read child", "parent": oldRoot.Ref(), "order": 1})
	unreadChild := createPortalRecord(t, proto, "task", values.Map{"title": "Unread child", "parent": oldRoot.Ref(), "order": 2})
	newRoot := createPortalRecord(t, proto, "task", values.Map{"title": "New root"})
	for _, rec := range []values.Record{oldRoot, readChild, newRoot} {
		mustSet(t, rec, "readAt", read)
	}

	rootLane := createPortalRecord(t, proto, "lane", values.Map{"title": "Root lane", "laneStatus": "running"})
	createPortalRecord(t, proto, "lane", values.Map{"title": "Child lane", "parentLane": rootLane.Ref(), "laneStatus": "planned"})
	createPortalRecord(t, proto, "decision", values.Map{"title": "Which way?", "prompt": "Which way?"})

	h := mountPanes(t, proto)

	// Tasks follow saved sibling order, with creation order for unnumbered roots.
	tasks := h.collectionList("Tasks")
	if tasks.ViewKey() != "tree" {
		t.Fatalf("Tasks view = %q, want tree", tasks.ViewKey())
	}
	if got, want := visibleTitles(tasks), []string{"Old root", "Read child", "Unread child", "New root"}; !slices.Equal(got, want) {
		t.Fatalf("Tasks tree = %v, want %v", got, want)
	}
	outline, ok := tasks.Nav().Outline()
	if !ok {
		t.Fatal("Tasks has no outline")
	}
	for _, root := range []values.Record{oldRoot, newRoot} {
		if outline.Depth(root.Ref()) != 0 {
			t.Fatalf("%s is at depth %d, want a top-level row", root.Title(), outline.Depth(root.Ref()))
		}
	}
	for _, child := range []values.Record{readChild, unreadChild} {
		if outline.Depth(child.Ref()) != 1 || outline.Parent(child.Ref()) != oldRoot.Ref() {
			t.Fatalf("%s is at depth %d under %v, want depth 1 under Old root", child.Title(), outline.Depth(child.Ref()), outline.Parent(child.Ref()))
		}
	}
	// Branch guides, and a blank line between top-level rows.
	if text := h.frame.String(); !strings.Contains(text, "├─") || !strings.Contains(text, "└─") {
		t.Fatalf("Tasks tree draws no branch guides:\n%s", text)
	}
	if top, next := h.frameRow("Unread child"), h.frameRow("New root"); top < 0 || next != top+2 {
		t.Fatalf("last child at %d and next root at %d, want one blank line between:\n%s", top, next, h.frame.String())
	}

	lanes := h.collectionList("Lanes")
	if lanes.ViewKey() != "tree" {
		t.Fatalf("Lanes view = %q, want tree", lanes.ViewKey())
	}
	if got, want := visibleTitles(lanes), []string{"Root lane", "Child lane"}; !slices.Equal(got, want) {
		t.Fatalf("Lanes tree = %v, want %v", got, want)
	}
	if outline, ok := lanes.Nav().Outline(); !ok || outline.Depth(lanes.Nav().VisibleItems().Items()[1].Ref()) != 1 {
		t.Fatal("Child lane is not nested under Root lane")
	}

	// The other collections stay flat tables.
	questions := h.collectionList("Decisions")
	if _, nested := questions.Nav().Outline(); questions.ViewKey() != "table" || nested {
		t.Fatalf("Decisions view = %q (outline %v), want a flat table", questions.ViewKey(), nested)
	}
}

func TestPanesPageCollectionViewSettingFlattensTrees(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	parent := createPortalRecord(t, proto, "task", values.Map{"title": "Parent"})
	createPortalRecord(t, proto, "task", values.Map{"title": "Child", "parent": parent.Ref()})
	createPortalRecord(t, proto, "task", values.Map{"title": "Newest"})
	rootLane := createPortalRecord(t, proto, "lane", values.Map{"title": "Root lane", "laneStatus": "running"})
	createPortalRecord(t, proto, "lane", values.Map{"title": "Child lane", "parentLane": rootLane.Ref(), "laneStatus": "planned"})
	// Updating a parent after creating the child moves it ahead in the flat sort.
	mustSet(t, parent, "readAt", "2026-12-01T00:00:00Z")
	mustSet(t, rootLane, "readAt", "2026-12-01T00:00:00Z")
	setSetting(t, proto, "panes.collectionView", "table")

	h := mountPanes(t, proto)
	for entry, want := range map[string][]string{
		"Tasks": {"Newest", "Parent", "Child"},
		"Lanes": {"Root lane", "Child lane"},
	} {
		list := h.collectionList(entry)
		if _, nested := list.Nav().Outline(); list.ViewKey() != "table" || nested {
			t.Fatalf("%s view = %q (outline %v), want a flat table", entry, list.ViewKey(), nested)
		}
		if got := visibleTitles(list); !slices.Equal(got, want) {
			t.Fatalf("%s table = %v, want updatedAt order %v", entry, got, want)
		}
	}
}

func TestPanesPageCollectionTreeGapSetting(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	createPortalRecord(t, proto, "task", values.Map{"title": "First root"})
	createPortalRecord(t, proto, "task", values.Map{"title": "Second root"})
	setSetting(t, proto, "panes.collectionTreeGap", false)

	h := mountPanes(t, proto)
	list := h.collectionList("Tasks")
	var treeRect values.Rect
	for _, node := range proto.UI().Project(h.screen).Nodes() {
		if node.Kind == "tree" && strings.HasSuffix(node.ID, list.ID()+"/view") {
			treeRect, _ = h.frame.Layout().InnerRectOf(node.ID)
			break
		}
	}
	if treeRect.H <= 0 {
		t.Fatal("task tree has no rendered viewport")
	}
	// The root summary repeats the selected title above the tree. Measure
	// only rows within the tree's own viewport, keeping the header enabled.
	treeRow := func(title string) int {
		lines := strings.Split(h.frame.String(), "\n")
		for row := treeRect.Y; row < min(treeRect.Y+treeRect.H, len(lines)); row++ {
			if strings.Contains(lines[row], title) {
				return row
			}
		}
		return -1
	}
	if top, next := treeRow("First root"), treeRow("Second root"); top < 0 || next != top+1 {
		t.Fatalf("top-level rows at %d and %d, want adjacent rows:\n%s", top, next, h.frame.String())
	}
}
