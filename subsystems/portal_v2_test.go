package subsystems_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestPortalV2NavWidth(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	createPortalRecord(t, proto, "pane", values.Map{"title": "shell", "runStatus": "running"})
	index := values.Route{View: "index", Params: values.Map{"kind": "pane"}}

	wantSplit := func(route values.Route, want float64) {
		t.Helper()
		page, err := proto.UI().Open(route)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range proto.UI().Project(proto.UI().Mount(page)).Nodes() {
			if node.ID == "z0/regions" && node.Kind == "split" {
				if math.Abs(node.Ratio-want) > 1e-9 {
					t.Fatalf("%s split ratio = %g, want %g", route.View, node.Ratio, want)
				}
				return
			}
		}
		t.Fatalf("%s does not project a two-region split", route.View)
	}
	wantSplit(values.Route{View: "portal"}, .20)
	wantSplit(index, .55)

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "portal.navWidth"})
	mustSet(t, setting, "value", 31)
	wantSplit(values.Route{View: "portal"}, .20)
	wantSplit(index, .55)
	indexSetting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "index.listWidth"})
	mustSet(t, indexSetting, "value", 63)
	wantSplit(index, .63)
	mustSet(t, setting, "value", 16)
	wantSplit(values.Route{View: "portal"}, .16)
}

func TestPortalPaneNavDepthQueryAndInnerTabs(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	second := seedPortalPane(t, proto, "日本語")
	first := seedPortalPane(t, proto, "alpha")
	var turns []values.Record
	for i := range 5 {
		turns = append(turns, createPortalRecord(t, proto, "turn", values.Map{
			"title": fmt.Sprintf("Turn %d", i+1), "pane": first.pane.Ref(),
			"createdAt": fmt.Sprintf("2026-12-07T08:00:%02dZ", i),
		}))
	}
	otherTurn := createPortalRecord(t, proto, "turn", values.Map{"title": "Other turn", "pane": second.pane.Ref()})
	if _, err := turns[4].Relate("artifact", first.document.Ref()); err != nil {
		t.Fatal(err)
	}
	h := mountPortalV2(t, proto)
	h.wantInnerTabs(1, first.pane.Title(), first.pane.Ref())
	h.wantDepth(3)
	h.wantGroup("Turns", turns[4].Ref(), turns[3].Ref(), turns[2].Ref())
	h.wantGroup("Docs", first.document.Ref())
	h.wantGroup("Questions", first.question.Ref())
	h.wantGroup("Lanes", first.lane.Ref())
	h.wantSectionSpacing()
	if !strings.Contains(h.frame.String(), "TURNS (1–3 of 5 · p1/2)") {
		t.Fatalf("missing recent-items count:\n%s", h.frame.String())
	}
	if !strings.Contains(h.frame.String(), "Docs 1") {
		t.Fatalf("Home turn card is missing its document badge:\n%s", h.frame.String())
	}
	h.selectNavTitle("Nav depth")
	h.keys("2", "+", "h")
	h.wantDepth(2)
	h.wantGroup("Turns", turns[4].Ref(), turns[3].Ref())
	h.selectNavTitle("[ Filter ]")
	h.key("enter")
	draft := queryDraftAt(t, h.screen)
	if draft.Mode() != values.QueryShow || draft.VisibleCount() != 8 || !draft.Selected("Docs") {
		t.Fatalf("Filter did not open with eight visible sections: %+v", draft)
	}
	h.keys("ctrl+n", "l", "l", "l", "space", "ctrl+k", "enter", "enter")
	if slices.ContainsFunc(h.region("nav").Nav().Groups(), func(group values.Group) bool { return group.Label == "Docs" }) {
		t.Fatal("Docs still visible after applying query")
	}
	h.selectNavTitle("[ Filter ]")
	h.key("enter")
	if draft := queryDraftAt(t, h.screen); draft.VisibleCount() != 7 || draft.Selected("Docs") {
		t.Fatal("reopening the query did not preserve a hidden section")
	}
	h.keys("esc", "esc")
	h.keys("g", "s")
	h.step(values.KeyEvent{Key: "paste", Text: "title"})
	h.keys("ctrl+n", "space", "enter")
	home, _ := h.region("focus").InnerTabs().ActivePage()
	_, homeRegion := home.FocusedLeaf()
	if homeRegion.Nav().SortField() != "title" {
		t.Fatal("nav sort did not reach Home")
	}

	h.keys("tab", "+")
	h.screen = choosePropertyRow(t, proto, h.screen, second.pane.Title())
	h.step(values.LayoutEvent{})
	h.wantInnerTabs(2, second.pane.Title(), second.pane.Ref())
	h.wantPaneTabStrip("["+first.pane.Title()+"]", "["+second.pane.Title()+" *]")
	h.wantDepth(3)
	h.wantGroup("Docs", second.document.Ref())
	h.wantGroup("Turns", otherTurn.Ref())
	if h.region("nav").Nav().SortField() != "" {
		t.Fatal("nav sort leaked to the second pane")
	}
	h.focusNav()
	h.selectNavTitle("Nav depth")
	h.keys("0")
	h.wantDepth(0)
	h.wantGroup("Turns")

	h.selectNavTitle("● Live")
	wantPortalPTY(t, h.key("enter"), "pty.attach", second.pane.Ref())
	if h.screen.TerminalInputPane() != second.pane.Ref().ID {
		t.Fatal("Live did not enter interactive input")
	}
	h.focusNav()
	h.selectNavTitle("⌂ Home")
	wantPortalPTY(t, h.key("enter"), "pty.detach", second.pane.Ref())
	h.wantInnerTabs(2, second.pane.Title(), second.pane.Ref())

	h.key("alt+h")
	h.wantInnerTabs(2, first.pane.Title(), first.pane.Ref())
	h.wantDepth(2)
	if h.region("nav").Nav().SortField() != "title" {
		t.Fatal("pane lost its sort")
	}
	if !slices.Contains(h.region("nav").Nav().HiddenSections(), "Docs") {
		t.Fatal("pane lost its visibility setting")
	}
	h.focusNav()
	h.selectNavRef(first.lane.Ref())
	h.key("enter")
	h.wantInnerTabs(2, first.pane.Title(), first.lane.Ref())
	if h.screen.Top().Page().WorkspaceScope() != first.pane.Ref() {
		t.Fatal("opening a related item changed the pane scope")
	}
	h.key("alt+l")
	h.wantInnerTabs(2, second.pane.Title(), second.pane.Ref())
	h.wantDepth(0)
}

func (h *portalV2Harness) wantDepth(want int) {
	h.t.Helper()
	if got := h.region("nav").Nav().SectionDepth(); got != want {
		h.t.Fatalf("nav depth = %d, want %d", got, want)
	}
}

func (h *portalV2Harness) wantSectionSpacing() {
	h.t.Helper()
	for _, n := range h.proto.UI().Project(h.screen).Nodes() {
		if n.ID != "z0/portal/nav/view" {
			continue
		}
		if n.Kind != "scroll" {
			h.t.Fatalf("nav draws %s instead of whitespace sections", n.Kind)
		}
		if len(n.Children) < 10 {
			h.t.Fatalf("missing leading rows: %+v", n.Children)
		}
		var labels []string
		for _, row := range n.Children[:9] {
			label, _ := row.Props["text"].(string)
			labels = append(labels, label)
		}
		want := []string{"Depth [██░░░░░░] 3", "[ Filter ]", "Pick project", "Target panes", "", "● Live", "", "⌂ Home", ""}
		if !slices.Equal(labels, want) {
			h.t.Fatalf("leading rows = %q, want %q", labels, want)
		}
		panel, ok := h.frame.Layout().RectOf("z0/portal/nav")
		viewRect, okView := h.frame.Layout().InnerRectOf("z0/portal/nav/view")
		lines := h.frame.Lines()
		if !ok || !okView || panel.Y < 0 || viewRect.Y <= panel.Y+1 || viewRect.Y >= len(lines) {
			h.t.Fatalf("invalid Portal nav geometry: panel=%+v view=%+v", panel, viewRect)
		}
		panelSlice := func(row int) string {
			rs := []rune(lines[row])
			end := min(len(rs), panel.X+panel.W)
			start := min(len(rs), max(0, panel.X))
			return string(rs[start:end])
		}
		borderRow := panelSlice(panel.Y)
		padRow := panelSlice(panel.Y + 1)
		sliderRow := panelSlice(viewRect.Y)
		if !strings.Contains(borderRow, "Portal") || strings.Contains(borderRow, "Depth") || strings.Contains(borderRow, "█") {
			h.t.Fatalf("Portal title border row overlapped slider: %q", borderRow)
		}
		if strings.TrimSpace(strings.Trim(padRow, "│┃ ")) != "" {
			h.t.Fatalf("expected blank padding row below Portal title, got %q", padRow)
		}
		if !strings.Contains(sliderRow, "Depth [██░░░░░░] 3") {
			h.t.Fatalf("slider row clipped or missing: %q", sliderRow)
		}
		return
	}
	h.t.Fatal("nav was not projected")
}

func TestPortalOpenPanePickerSeedAndSliderGeometry(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	active := seedPortalPane(t, proto, "active")
	createPortalRecord(t, proto, "turn", values.Map{"title": "Active turn", "pane": active.pane.Ref()})
	scratch := createPortalRecord(t, proto, "pane", values.Map{"title": "Scratch terminal", "runStatus": "idle"})

	h := mountPortalV2(t, proto)
	h.wantInnerTabs(1, active.pane.Title(), active.pane.Ref())

	// At 120x34 (standard terminal size), the slider stays unclipped on its own line below Portal title.
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 34}}
	var err error
	h.screen, h.frame, _, err = proto.Step(h.screen, values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	h.wantSectionSpacing()

	// Pressing '+' in inner-tabs opens modal.picker sorted newest-first (Scratch terminal before active).
	h.keys("tab", "+")
	if h.screen.Top().Z() != 1 {
		t.Fatalf("'+' in inner-tabs did not open modal.picker (Z=%d)", h.screen.Top().Z())
	}
	pickedRows := collectionRegion(t, h.screen).Nav().VisibleItems().Items()
	if len(pickedRows) != 2 || pickedRows[0].Ref() != scratch.Ref() || pickedRows[1].Ref() != active.pane.Ref() {
		t.Fatalf("pane picker order = %v, want [%s, %s]", portalRefs(pickedRows), scratch.Ref(), active.pane.Ref())
	}
	h.screen = choosePropertyRow(t, proto, h.screen, scratch.Title())
	h.step(values.LayoutEvent{})
	h.wantInnerTabs(2, scratch.Title(), scratch.Ref())

	// In inner-tabs focus, '+' opens the pane picker and switches back to the active pane tab.
	h.key("+")
	if h.screen.Top().Z() != 1 {
		t.Fatalf("'+' in inner-tabs did not open pane picker (Z=%d)", h.screen.Top().Z())
	}
	h.screen = choosePropertyRow(t, proto, h.screen, active.pane.Title())
	h.step(values.LayoutEvent{})
	h.wantInnerTabs(2, active.pane.Title(), active.pane.Ref())

	// When all panes lack related records, initial seed falls back to the most recently updated pane.
	_, emptyProto := openPrototypeStore(t)
	createPortalRecord(t, emptyProto, "pane", values.Map{"title": "Older empty", "runStatus": "idle"})
	newestEmpty := createPortalRecord(t, emptyProto, "pane", values.Map{"title": "Newest empty", "runStatus": "idle"})
	emptyH := mountPortalV2(t, emptyProto)
	emptyH.wantInnerTabs(1, newestEmpty.Title(), newestEmpty.Ref())
}

func TestScopedContextCollectionPagingFilterAndPins(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "context shell", "runStatus": "running"})
	project := createPortalRecord(t, proto, "task", values.Map{"title": "context project"})
	task := createPortalRecord(t, proto, "task", values.Map{"title": "context task", "parent": project.Ref()})
	pane = mustSet(t, pane, "task", task.Ref())
	foreignTask := createPortalRecord(t, proto, "task", values.Map{"title": "other task"})
	foreign := createPortalRecord(t, proto, "context", values.Map{
		"title": "outside scope", "task": foreignTask.Ref(), "contextKind": "file", "pinStatus": "pinned",
	})
	const total = 54
	want := make(map[values.Ref]bool, total)
	for i := range total {
		kind := "file"
		if i%2 == 1 {
			kind = "url"
		}
		fields := values.Map{
			"title": fmt.Sprintf("portal-item-%02d", i), "contextKind": kind, "pinStatus": "unpinned",
			"value": fmt.Sprintf("https://example.test/context/%d", i),
		}
		if i%2 == 0 {
			fields["pane"] = pane.Ref()
		} else {
			fields["task"] = task.Ref()
		}
		record := createPortalRecord(t, proto, "context", fields)
		want[record.Ref()] = true
	}

	ref := pane.Ref()
	page, err := proto.UI().Open(values.Route{View: "workspace-collection", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	h := &portalV2Harness{t: t, proto: proto, screen: proto.UI().Mount(page)}
	h.step(values.LayoutEvent{})
	first := h.wantContextPage(1, 50, total)
	window := h.contextRegion().Viewport()
	if rect, ok := h.frame.Layout().RectOf(h.contextRegion().ID()); !ok || window.Height != rect.H {
		t.Fatalf("Context Items viewport height = %d, rendered height = %d", window.Height, rect.H)
	}
	h.key("ctrl+d")
	if got := h.contextRegion().Viewport().Cursor; got != window.Cursor+window.Height/2 {
		t.Fatalf("Context Items Ctrl+D selected row %d from %+v", got, window)
	}
	h.key("ctrl+u")
	h.key("pgdown")
	last := h.wantContextPage(2, total-50, total)
	for _, rs := range []values.RecordSet{first, last} {
		for _, item := range rs.Items() {
			if !want[item.Ref()] {
				t.Fatalf("context pages included an out-of-scope or duplicate ref: %s", item.Ref())
			}
			delete(want, item.Ref())
		}
	}
	if len(want) != 0 {
		t.Fatalf("context items missing from both pages: %v", want)
	}

	h.key("pgup")
	h.wantContextPage(1, 50, total)
	late, _ := last.First()
	h.filterContext(late.Title())
	match, _ := h.wantContextPage(1, 1, 1).First()
	if match.Ref() != late.Ref() {
		t.Fatalf("filter returned %s, want second-page item %s", match.Ref(), late.Ref())
	}
	h.filterContext("")
	h.wantContextPage(1, 50, total)

	file := h.selectContextKind("file")
	h.key("p")
	h.wantPin(file, "pinned")
	url := h.selectContextKind("url")
	h.key("p")
	h.wantPin(url, "pinned")
	h.selectContextRef(file.Ref())
	h.key("p")
	h.wantPin(file, "unpinned")
	h.selectContextRef(url.Ref())
	h.key("p")
	h.wantPin(url, "unpinned")
	h.wantPin(foreign, "pinned")
}

type portalPaneFixture struct {
	pane, lane, question, document, pin values.Record
}

func seedPortalPane(t *testing.T, proto *subsystems.Prototype, label string) portalPaneFixture {
	t.Helper()
	project := createPortalRecord(t, proto, "task", values.Map{"title": label + " project"})
	task := createPortalRecord(t, proto, "task", values.Map{"title": label + " task", "parent": project.Ref()})
	pane := createPortalRecord(t, proto, "pane", values.Map{
		"title": label + " shell", "task": task.Ref(), "runStatus": "running",
	})
	lane := createPortalRecord(t, proto, "lane", values.Map{"title": label + " lane", "laneStatus": "running"})
	if _, err := lane.Relate("claim", pane.Ref()); err != nil {
		t.Fatal(err)
	}
	question := createPortalRecord(t, proto, "question", values.Map{
		"title": label + " question", "prompt": label + " question", "task": task.Ref(), "pane": pane.Ref(),
	})
	document := createPortalRecord(t, proto, "document", values.Map{
		"title": label + " document", "task": project.Ref(), "pane": pane.Ref(), "body": label + " document body",
	})
	pin := createPortalRecord(t, proto, "context", values.Map{
		"title": label + " pin", "task": task.Ref(), "contextKind": "pr", "pinStatus": "pinned",
	})
	createPortalRecord(t, proto, "context", values.Map{
		"title": label + " unpinned", "pane": pane.Ref(), "contextKind": "url", "pinStatus": "unpinned",
	})
	return portalPaneFixture{pane: pane, lane: lane, question: question, document: document, pin: pin}
}

func createPortalRecord(t *testing.T, proto *subsystems.Prototype, kind string, fields values.Map) values.Record {
	t.Helper()
	rec, err := proto.Records().Create(kind, fields)
	if err != nil {
		t.Fatalf("create %s: %v", kind, err)
	}
	return rec
}

type portalV2Harness struct {
	t      *testing.T
	proto  *subsystems.Prototype
	screen values.Screen
	frame  values.Frame
}

func mountPortalV2(t *testing.T, proto *subsystems.Prototype) *portalV2Harness {
	t.Helper()
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "portal.navStyle"}), "value", "sections")
	page, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	h := &portalV2Harness{t: t, proto: proto, screen: proto.UI().Mount(page)}
	h.step(values.LayoutEvent{})
	return h
}

func (h *portalV2Harness) step(ev values.InputEvent) []values.Effect {
	h.t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 150, Height: 40}}
	next, frame, effects, err := h.proto.Step(h.screen, ev, target)
	if err != nil {
		h.t.Fatalf("step %v: %v", ev, err)
	}
	h.screen = next
	h.frame = frame
	return effects
}

func (h *portalV2Harness) key(key string) []values.Effect {
	h.t.Helper()
	text := ""
	if len(key) == 1 {
		text = key
	}
	return h.step(values.KeyEvent{Key: key, Text: text})
}

func (h *portalV2Harness) region(id string) values.Region {
	h.t.Helper()
	region, ok := h.screen.Top().Page().RegionByID("portal/" + id)
	if !ok {
		h.t.Fatalf("Portal has no %s region", id)
	}
	return region
}

func (h *portalV2Harness) focusNav() {
	h.t.Helper()
	if h.screen.Top().Page().FocusID() == h.region("nav").ID() {
		return
	}
	if h.screen.TerminalInputPane() != "" {
		h.keys("ctrl+a", "h")
	} else {
		h.key("tab")
	}
	if got := h.screen.Top().Page().FocusID(); got != h.region("nav").ID() {
		h.t.Fatalf("tab focused %q, want the Portal nav", got)
	}
}

func (h *portalV2Harness) selectNavRef(ref values.Ref) {
	h.t.Helper()
	h.selectNav(ref.String(), func(item values.Record) bool { return item.Ref() == ref })
}

func (h *portalV2Harness) selectNavTitle(title string) {
	h.t.Helper()
	h.selectNav(title, func(item values.Record) bool { return item.Title() == title })
}

func (h *portalV2Harness) selectNav(label string, matches func(values.Record) bool) {
	h.t.Helper()
	region := h.region("nav")
	if got := h.screen.Top().Page().FocusID(); got != region.ID() {
		h.t.Fatalf("select %s with nav out of focus: %s", label, got)
	}
	rows := region.Nav().VisibleItems().Items()
	index := slices.IndexFunc(rows, matches)
	if index < 0 {
		h.t.Fatalf("nav item %s missing from %v", label, portalRefs(rows))
	}
	h.moveCursor(region.Nav().Window().Cursor, index)
	selected, ok := h.region("nav").Selected()
	if !ok || !matches(selected) {
		h.t.Fatalf("nav selected %s, want %s", selected.Ref(), label)
	}
}

func (h *portalV2Harness) keys(keys ...string) {
	h.t.Helper()
	for _, key := range keys {
		h.key(key)
	}
}

func (h *portalV2Harness) moveCursor(from, to int) {
	h.t.Helper()
	for i := from; i < to; i++ {
		h.key("j")
	}
	for i := from; i > to; i-- {
		h.key("k")
	}
}

func (h *portalV2Harness) wantGroup(label string, want ...values.Ref) {
	h.t.Helper()
	groups := h.region("nav").Nav().Groups()
	for _, group := range groups {
		if group.Label == label {
			got := portalRefs(group.Items.Items())
			if len(got) != len(want) || slices.ContainsFunc(want, func(ref values.Ref) bool { return !slices.Contains(got, ref) }) {
				h.t.Fatalf("group %q contains %v, want %v", label, got, want)
			}
			return
		}
	}
	h.t.Fatalf("nav group %q is missing", label)
}

func portalRefs(records []values.Record) []values.Ref {
	refs := make([]values.Ref, 0, len(records))
	for _, record := range records {
		refs = append(refs, record.Ref())
	}
	return refs
}

func (h *portalV2Harness) wantInnerTabCount(count int) values.TabBar {
	h.t.Helper()
	if got := len(h.screen.Tabs().Pages()); got != 1 || h.screen.Tabs().Active() != 0 ||
		h.screen.Top().Page().Route().View != "portal" || h.screen.Top().Z() != 0 {
		h.t.Fatalf("expected the one outer Portal tab, got %d tabs, active=%d, route=%+v, z=%d",
			got, h.screen.Tabs().Active(), h.screen.Top().Page().Route(), h.screen.Top().Z())
	}
	tabs := h.region("focus").InnerTabs()
	if got := len(tabs.Pages()); got != count {
		h.t.Fatalf("Portal has %d inner tabs, want %d", got, count)
	}
	return tabs
}

func (h *portalV2Harness) wantInnerTabs(count int, title string, ref values.Ref) {
	h.t.Helper()
	tabs := h.wantInnerTabCount(count)
	page, ok := tabs.ActivePage()
	if !ok {
		h.t.Fatalf("invalid active inner tab index %d in %d tabs", tabs.Active(), count)
	}
	route := page.Route()
	if route.Ref == nil || *route.Ref != ref {
		h.t.Fatalf("active inner route = %+v, want %s", route, ref)
	}
	for _, node := range h.proto.UI().Project(h.screen).Nodes() {
		if node.ID != "z0/portal/focus/inner-tabs" {
			continue
		}
		if node.Facts["active"] != tabs.Active() || node.Facts["tabs"] != count {
			h.t.Fatalf("inner strip selection = %+v", node.Facts)
		}
		if line := h.paneTabStripLine(); !strings.Contains(line, "["+title+" *]") {
			h.t.Fatalf("inner strip = %q, want active tab %q", line, title)
		}
		return
	}
	h.t.Fatal("missing horizontal inner tab strip")
}

func (h *portalV2Harness) wantPaneTabStrip(first, second string) {
	h.t.Helper()
	if line := h.paneTabStripLine(); !strings.Contains(line, first+"  "+second) {
		h.t.Fatalf("pane tab strip = %q, want %q and %q together", line, first, second)
	}
}

func (h *portalV2Harness) paneTabStripLine() string {
	h.t.Helper()
	strip, ok := h.frame.Layout().RectOf("z0/portal/focus/inner-tabs")
	lines := h.frame.Lines()
	if !ok || strip.Y < 0 || strip.Y >= len(lines) || strip.H != 1 {
		h.t.Fatalf("invalid inner tab strip viewport: %+v", strip)
	}
	return lines[strip.Y]
}

func (h *portalV2Harness) contextRegion() values.Region {
	h.t.Helper()
	_, region := h.screen.Top().Page().FocusedLeaf()
	if region.Kind() != values.RegionList {
		h.t.Fatal("expected the Context Items collection to have focus")
	}
	return region
}

func (h *portalV2Harness) wantContextPage(page, rows, total int) values.RecordSet {
	h.t.Helper()
	set := h.contextRegion().Nav().Items()
	if !set.IsPaged() || set.PageNumber() != page || set.PageSize() != 50 || set.Len() != rows ||
		set.TotalItems() != total || set.TotalPages() != (total+49)/50 {
		h.t.Fatalf("context set paged=%v, page=%d of %d, size=%d, rows=%d, total=%d; want page=%d, size=50, rows=%d, total=%d",
			set.IsPaged(), set.PageNumber(), set.TotalPages(), set.PageSize(), set.Len(), set.TotalItems(), page, rows, total)
	}
	tree := h.proto.UI().Project(h.screen)
	for _, node := range tree.Nodes() {
		if node.ID == tree.FocusID() && node.Kind == "table" {
			if node.Facts["pageNumber"] != page || node.Facts["totalItems"] != total {
				h.t.Fatalf("focused context table pagination = %+v", node.Facts)
			}
			return set
		}
	}
	h.t.Fatal("Context Items did not focus a projected table")
	return values.RecordSet{}
}

func (h *portalV2Harness) filterContext(text string) {
	h.t.Helper()
	if text == "" {
		h.keys("g", "F")
		return
	}
	h.key("/")
	h.step(values.KeyEvent{Key: "paste", Text: "#f:title"})
	h.keys("ctrl+n", "space", "ctrl+n", "l", "l", "space")
	h.step(values.KeyEvent{Key: "paste", Text: text})
	h.keys("enter", "enter")
}

func (h *portalV2Harness) selectContextKind(kind string) values.Record {
	h.t.Helper()
	return h.selectContext(kind, func(rec values.Record) bool {
		return rec.Field("contextKind").DisplayText() == kind
	})
}

func (h *portalV2Harness) selectContextRef(ref values.Ref) {
	h.t.Helper()
	h.selectContext(ref.String(), func(rec values.Record) bool { return rec.Ref() == ref })
}

func (h *portalV2Harness) selectContext(label string, matches func(values.Record) bool) values.Record {
	h.t.Helper()
	nav := h.contextRegion().Nav()
	rows := nav.VisibleItems().Items()
	index := slices.IndexFunc(rows, matches)
	if index < 0 {
		h.t.Fatalf("context page has no row matching %s", label)
	}
	h.moveCursor(nav.Window().Cursor, index)
	rec, ok := h.contextRegion().Selected()
	if !ok || rec.Ref() != rows[index].Ref() {
		h.t.Fatalf("context selected %s, want %s", rec.Ref(), rows[index].Ref())
	}
	return rec
}

func (h *portalV2Harness) wantPin(rec values.Record, want string) {
	h.t.Helper()
	current, err := h.proto.Records().Load(rec.Ref())
	if err != nil {
		h.t.Fatal(err)
	}
	if got := current.Field("pinStatus").DisplayText(); got != want {
		h.t.Fatalf("%s pinStatus = %q, want %q", rec.Ref(), got, want)
	}
}

func wantPortalPTY(t *testing.T, effects []values.Effect, kind string, pane values.Ref) {
	t.Helper()
	for _, effect := range effects {
		if effect.Kind == kind && effect.PaneID == pane.ID {
			if kind == "pty.attach" && (effect.Width <= 0 || effect.Height <= 0) {
				t.Fatalf("PTY attach lacks viewport dimensions: %+v", effect)
			}
			return
		}
	}
	t.Fatalf("no %s for %s in %+v", kind, pane, effects)
}
