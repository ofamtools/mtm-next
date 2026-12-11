package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestPortalProjectFirstPickAndTargetPanesSync(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)

	// Project A with 3 panes, tasks, turns, docs, questions, lanes, and context.
	projA := createPortalRecord(t, proto, "project", values.Map{"title": "Project Alpha"})
	projB := createPortalRecord(t, proto, "project", values.Map{"title": "Project Beta"})

	task1 := createPortalRecord(t, proto, "task", values.Map{"title": "Alpha task 1", "project": projA.Ref()})
	task2 := createPortalRecord(t, proto, "task", values.Map{"title": "Alpha task 2", "project": projA.Ref()})
	task3 := createPortalRecord(t, proto, "task", values.Map{"title": "Alpha task 3", "project": projA.Ref()})
	taskB := createPortalRecord(t, proto, "task", values.Map{"title": "Beta task", "project": projB.Ref()})

	pane1 := createPortalRecord(t, proto, "pane", values.Map{"title": "Alpha pane 1", "task": task1.Ref(), "runStatus": "running"})
	pane2 := createPortalRecord(t, proto, "pane", values.Map{"title": "Alpha pane 2", "task": task2.Ref(), "runStatus": "running"})
	pane3 := createPortalRecord(t, proto, "pane", values.Map{"title": "Alpha pane 3", "task": task3.Ref(), "runStatus": "idle"})
	paneB := createPortalRecord(t, proto, "pane", values.Map{"title": "Beta pane", "task": taskB.Ref(), "runStatus": "running"})

	turn1 := createPortalRecord(t, proto, "turn", values.Map{"title": "Turn 1", "pane": pane1.Ref()})
	turn2 := createPortalRecord(t, proto, "turn", values.Map{"title": "Turn 2", "pane": pane2.Ref()})
	turn3 := createPortalRecord(t, proto, "turn", values.Map{"title": "Turn 3", "pane": pane3.Ref()})
	turnB := createPortalRecord(t, proto, "turn", values.Map{"title": "Beta turn", "pane": paneB.Ref()})

	doc1 := createPortalRecord(t, proto, "document", values.Map{"title": "Doc 1", "task": task1.Ref(), "pane": pane1.Ref(), "body": "doc 1 body"})
	doc2 := createPortalRecord(t, proto, "document", values.Map{"title": "Doc 2", "task": task2.Ref(), "pane": pane2.Ref(), "body": "doc 2 body"})
	doc3 := createPortalRecord(t, proto, "document", values.Map{"title": "Doc 3", "task": task3.Ref(), "body": "doc 3 body"})
	docB := createPortalRecord(t, proto, "document", values.Map{"title": "Beta doc", "task": taskB.Ref(), "body": "beta body"})

	lane1 := createPortalRecord(t, proto, "lane", values.Map{"title": "Lane 1", "task": task1.Ref(), "laneStatus": "running"})
	if _, err := lane1.Relate("claim", pane1.Ref()); err != nil {
		t.Fatal(err)
	}
	lane3 := createPortalRecord(t, proto, "lane", values.Map{"title": "Lane 3", "task": task3.Ref(), "laneStatus": "planned"})
	if _, err := lane3.Relate("claim", pane3.Ref()); err != nil {
		t.Fatal(err)
	}

	// Ensure Portal does not load Links / Context.
	createPortalRecord(t, proto, "context", values.Map{"title": "Ignored context", "task": task1.Ref(), "contextKind": "url"})

	// 1. Opening Portal starts on the most recently updated Project (Tab 0 = Target Panes by default).
	h := mountPortalV2(t, proto)
	h.wantInnerTabs(1, projB.Title(), projB.Ref())
	if got := h.screen.Top().Page().WorkspaceScope(); got != projB.Ref() {
		t.Fatalf("initial WorkspaceScope = %s, want %s", got, projB.Ref())
	}
	if activeTab, ok := h.region("focus").InnerTabs().ActivePage(); !ok || activeTab.Route().View != "portal_panes" {
		t.Fatalf("Tab 0 route = %+v, want portal_panes", activeTab.Route())
	}
	h.wantGroup("Panes", paneB.Ref())
	h.wantGroup("Tasks", taskB.Ref())
	h.wantGroup("Turns", turnB.Ref())
	h.wantGroup("Docs", docB.Ref())
	for _, g := range h.region("nav").Nav().Groups() {
		if g.Label == "Links / Context" {
			t.Fatal("Portal nav must not include Links / Context group")
		}
	}
	// On a Project tab, ● Live is omitted so it cannot attach a non-pane as a PTY.
	for _, row := range h.region("nav").Nav().LeadingItems().Items() {
		if row.Title() == "● Live" {
			t.Fatal("● Live should not appear when active tab is a project")
		}
	}

	// 2. Switching projects via Pick project (g P) updates Tab 0 and nav to Project Alpha.
	h.keys("g", "P")
	if h.screen.Top().Z() != 1 {
		t.Fatalf("g P did not open project picker (Z=%d)", h.screen.Top().Z())
	}
	h.screen = choosePropertyRow(t, proto, h.screen, projA.Title())
	h.step(values.LayoutEvent{})
	h.wantInnerTabs(1, projA.Title(), projA.Ref())
	if got := h.screen.Top().Page().WorkspaceScope(); got != projA.Ref() {
		t.Fatalf("WorkspaceScope after Pick project = %s, want %s", got, projA.Ref())
	}
	h.wantGroup("Panes", pane3.Ref(), pane2.Ref(), pane1.Ref())
	h.wantGroup("Tasks", task3.Ref(), task2.Ref(), task1.Ref())
	h.wantGroup("Turns", turn3.Ref(), turn2.Ref(), turn1.Ref())
	h.wantGroup("Docs", doc3.Ref(), doc2.Ref(), doc1.Ref())

	// Clicking ⌂ Home on Project Overview opens portal_panes cleanly without erroring.
	h.focusNav()
	h.selectNavTitle("⌂ Home")
	h.key("enter")
	if activeTab, ok := h.region("focus").InnerTabs().ActivePage(); !ok || activeTab.Route().View != "portal_panes" || h.screen.Top().Z() != 0 {
		t.Fatalf("⌂ Home on project tab failed: view=%s z=%d", activeTab.Route().View, h.screen.Top().Z())
	}

	// 3. Opening "Target panes" in nav renders the multi-select pane list in the MAIN focus area (Z=0).
	h.focusNav()
	h.selectNavTitle("Target panes")
	h.key("enter")
	if h.screen.Top().Z() != 0 {
		t.Fatalf("Target panes must open in main area (Z=0), got Z=%d", h.screen.Top().Z())
	}
	panesPage, ok := h.region("focus").InnerTabs().ActivePage()
	if !ok || panesPage.Route().View != "portal_panes" {
		t.Fatalf("focus did not open portal_panes: %+v", panesPage.Route())
	}
	_, panesRegion := panesPage.FocusedLeaf()
	listed := panesRegion.Nav().VisibleItems().Items()
	if len(listed) != 3 {
		t.Fatalf("portal_panes listed %d panes (%v), want 3 project panes", len(listed), portalRefs(listed))
	}

	// Filter with '/' works, and toggling 2 of 3 panes with Space + saving with Enter syncs nav and tabs.
	// Listed order is updatedAt desc: pane3, pane2, pane1.
	// Verify 'a' toggles all/none, then select pane1 and pane2.
	h.key("a")
	if checked := currentTargetPanesRegion(t, h).Nav().CheckedRefs(); len(checked) != 3 {
		t.Fatalf("'a' should check all 3 panes, got %d", len(checked))
	}
	h.key("a")
	if checked := currentTargetPanesRegion(t, h).Nav().CheckedRefs(); len(checked) != 0 {
		t.Fatalf("second 'a' should uncheck all panes, got %d", len(checked))
	}

	// Filter to "Alpha pane 1" with '/' and toggle with Space.
	h.keys("/", "ctrl+u")
	h.step(values.KeyEvent{Key: "paste", Text: "Alpha pane 1"})
	h.key("enter")
	h.key("space")
	// Clear filter, move to Alpha pane 2, toggle with Space, and save with Enter.
	h.keys("/", "ctrl+u", "enter")
	moveToPortalPaneRow(t, h, pane2.Ref())
	h.key("space")
	if !strings.Contains(h.frame.String(), "[x]") || !strings.Contains(h.frame.String(), "[ ]") {
		t.Fatalf("Target panes did not render [x] and [ ] checkboxes:\n%s", h.frame.String())
	}
	h.key("enter")

	// After saving Target panes:
	// (a) Tab 0 stays Project Overview, and Tabs 1..2 match table order (pane2, then pane1).
	h.wantInnerTabs(3, projA.Title(), projA.Ref())
	h.wantPaneTabStrip("["+projA.Title()+" *]", "["+pane2.Title()+"]")
	if line := h.paneTabStripLine(); !strings.Contains(line, "["+pane1.Title()+"]") {
		t.Fatalf("inner tab strip missing %q: %q", pane1.Title(), line)
	}
	// (b) Project Overview nav now ONLY shows items from pane1 and pane2 (pane3's items are hidden).
	h.wantGroup("Panes", pane2.Ref(), pane1.Ref())
	h.wantGroup("Turns", turn2.Ref(), turn1.Ref())
	h.wantGroup("Docs", doc2.Ref(), doc1.Ref())
	h.wantGroup("Tasks", task2.Ref(), task1.Ref())
	h.wantGroup("Lanes", lane1.Ref())

	// 4. Switching to a Pane Tab (alt+l) scopes Portal nav and main view (pane-home / ● Live) strictly to that pane.
	h.key("alt+l")
	h.wantInnerTabs(3, pane2.Title(), pane2.Ref())
	if got := h.screen.Top().Page().WorkspaceScope(); got != pane2.Ref() {
		t.Fatalf("WorkspaceScope on Pane Tab = %s, want %s", got, pane2.Ref())
	}
	if activeTab, ok := h.region("focus").InnerTabs().ActivePage(); !ok || activeTab.Route().View != "pane-home" {
		t.Fatalf("Pane tab view = %+v, want pane-home", activeTab.Route())
	}
	h.wantGroup("Turns", turn2.Ref())
	h.wantGroup("Docs", doc2.Ref())
	h.wantGroup("Tasks", task2.Ref())
	h.wantGroup("Panes")
	var hasLive bool
	for _, row := range h.region("nav").Nav().LeadingItems().Items() {
		if row.Title() == "● Live" {
			hasLive = true
		}
	}
	if !hasLive {
		t.Fatal("● Live missing when switched to a Pane Tab")
	}

	// Switching to pane1 Tab (alt+l) shows ONLY pane1's turns/docs/lanes (no sibling leakage).
	h.key("alt+l")
	h.wantInnerTabs(3, pane1.Title(), pane1.Ref())
	h.wantGroup("Turns", turn1.Ref())
	h.wantGroup("Docs", doc1.Ref())
	h.wantGroup("Lanes", lane1.Ref())

	// Switching back to Tab 0 (alt+h twice) scopes back to Project Alpha (still filtered to pane1 + pane2).
	h.keys("alt+h", "alt+h")
	h.wantInnerTabs(3, projA.Title(), projA.Ref())
	h.wantGroup("Turns", turn2.Ref(), turn1.Ref())

	// 5. Updating Target panes via 'S': uncheck pane2 and save -> removes pane2's tab and pane2's items.
	h.key("S")
	panesPage, ok = h.region("focus").InnerTabs().ActivePage()
	if !ok || panesPage.Route().View != "portal_panes" {
		t.Fatalf("S did not open portal_panes: %+v", panesPage.Route())
	}
	// Existing selections are pre-checked.
	if checked := currentTargetPanesRegion(t, h).Nav().CheckedRefs(); len(checked) != 2 {
		t.Fatalf("reopened Target panes checked = %v, want 2", checked)
	}
	moveToPortalPaneRow(t, h, pane2.Ref())
	h.key("space")
	h.key("enter")

	h.wantInnerTabs(2, projA.Title(), projA.Ref())
	if line := h.paneTabStripLine(); strings.Contains(line, pane2.Title()) || !strings.Contains(line, "["+pane1.Title()+"]") {
		t.Fatalf("tab strip after unchecking pane2 = %q, want only %q", line, pane1.Title())
	}
	h.wantGroup("Panes", pane1.Ref())
	h.wantGroup("Turns", turn1.Ref())
	h.wantGroup("Docs", doc1.Ref())
}

func TestPortalTargetPanesFallbackAndSeedSetting(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)

	// Project with no linked panes yet, while an unlinked workspace pane exists.
	proj := createPortalRecord(t, proto, "project", values.Map{"title": "Empty Project"})
	loosePane := createPortalRecord(t, proto, "pane", values.Map{"title": "Workspace Scratch", "runStatus": "idle"})

	h := mountPortalV2(t, proto)
	h.wantInnerTabs(1, proj.Title(), proj.Ref())

	// Opening Target panes via g j falls back to all workspace panes with a clear label.
	h.keys("g", "j")
	panesPage, ok := h.region("focus").InnerTabs().ActivePage()
	if !ok || panesPage.Route().View != "portal_panes" {
		t.Fatalf("g j did not open portal_panes: %+v", panesPage.Route())
	}
	panesRegion := currentTargetPanesRegion(t, h)
	if !strings.Contains(panesRegion.Title(), "all panes") {
		t.Fatalf("fallback Target panes title = %q, want clear fallback label", panesRegion.Title())
	}
	if rows := panesRegion.Nav().VisibleItems().Items(); len(rows) != 1 || rows[0].Ref() != loosePane.Ref() {
		t.Fatalf("fallback rows = %v, want [%s]", portalRefs(rows), loosePane.Ref())
	}

	// Selecting the fallback pane and saving opens its inner tab.
	h.key("space")
	h.key("enter")
	h.wantInnerTabs(2, proj.Title(), proj.Ref())
	h.key("alt+l")
	h.wantInnerTabs(2, loosePane.Title(), loosePane.Ref())

	// Opt-out setting portal.seedKind="pane" starts Portal on the pane instead of the project.
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "portal.seedKind"})
	mustSet(t, setting, "value", "pane")
	paneFirst := mountPortalV2(t, proto)
	paneFirst.wantInnerTabs(1, loosePane.Title(), loosePane.Ref())
}

func TestPortalPickerIncludesRootTasksAndWithPanesToggle(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)

	proj := createPortalRecord(t, proto, "project", values.Map{"title": "Matomeru"})
	projPane := createPortalRecord(t, proto, "pane", values.Map{"title": "Matomeru pane", "project": proj.Ref(), "runStatus": "running"})

	rootWithPane := createPortalRecord(t, proto, "task", values.Map{"title": "Daily"})
	rootNoPane := createPortalRecord(t, proto, "task", values.Map{"title": "Backlog"})
	childTask := createPortalRecord(t, proto, "task", values.Map{"title": "Daily subtask", "parent": rootWithPane.Ref()})

	rootPane := createPortalRecord(t, proto, "pane", values.Map{"title": "Daily shell", "task": rootWithPane.Ref(), "runStatus": "running"})
	childPane := createPortalRecord(t, proto, "pane", values.Map{"title": "Subtask shell", "task": childTask.Ref(), "runStatus": "idle"})
	rootDoc := createPortalRecord(t, proto, "document", values.Map{"title": "Daily notes", "task": rootWithPane.Ref(), "body": "daily"})
	rootLane := createPortalRecord(t, proto, "lane", values.Map{"title": "Daily lane", "task": rootWithPane.Ref(), "laneStatus": "running"})
	if _, err := rootLane.Relate("claim", rootPane.Ref()); err != nil {
		t.Fatal(err)
	}

	h := mountPortalV2(t, proto)
	h.wantInnerTabs(1, proj.Title(), proj.Ref())

	// Open Pick project via 'P' -> shows project + both root tasks, excludes childTask, labels pane counts and OFF toggle.
	h.key("P")
	if h.screen.Top().Z() != 1 || h.screen.Top().Page().Route().View != "modal.picker" {
		t.Fatalf("P did not open modal.picker: z=%d id=%s", h.screen.Top().Z(), h.screen.Top().Page().ID())
	}
	if title := h.screen.Top().Page().Title(); !strings.Contains(title, "Pick project") || !strings.Contains(title, "[With panes: OFF · f:toggle]") {
		t.Fatalf("picker title = %q, want OFF toggle badge", title)
	}
	rows := collectionRegion(t, h.screen).Nav().VisibleItems().Items()
	gotRefs := portalRefs(rows)
	if len(gotRefs) != 3 || gotRefs[0] != proj.Ref() || !slices.Contains(gotRefs, rootWithPane.Ref()) || !slices.Contains(gotRefs, rootNoPane.Ref()) {
		t.Fatalf("Pick project rows = %v, want [%s, %s, %s]", gotRefs, proj.Ref(), rootWithPane.Ref(), rootNoPane.Ref())
	}
	if slices.Contains(gotRefs, childTask.Ref()) {
		t.Fatalf("Pick project must exclude child task %s: %v", childTask.Ref(), gotRefs)
	}
	for _, rec := range rows {
		if rec.Ref() == rootWithPane.Ref() && !strings.Contains(rec.Field("description").DisplayText(), "2 panes") {
			t.Fatalf("rootWithPane description = %q, want 2 panes", rec.Field("description").DisplayText())
		}
		if rec.Ref() == rootNoPane.Ref() && !strings.Contains(rec.Field("description").DisplayText(), "0 panes") {
			t.Fatalf("rootNoPane description = %q, want 0 panes", rec.Field("description").DisplayText())
		}
	}

	// Pressing 'f' toggles With panes ON and immediately hides rootNoPane (0 panes).
	h.key("f")
	if title := h.screen.Top().Page().Title(); !strings.Contains(title, "[With panes: ON · f:toggle]") {
		t.Fatalf("picker title after f = %q, want ON toggle badge", title)
	}
	filteredRefs := portalRefs(collectionRegion(t, h.screen).Nav().VisibleItems().Items())
	if len(filteredRefs) != 2 || !slices.Contains(filteredRefs, proj.Ref()) || !slices.Contains(filteredRefs, rootWithPane.Ref()) {
		t.Fatalf("filtered Pick project rows = %v, want [%s, %s]", filteredRefs, proj.Ref(), rootWithPane.Ref())
	}

	// Pressing 'f' again toggles With panes OFF and restores rootNoPane.
	h.key("f")
	if title := h.screen.Top().Page().Title(); !strings.Contains(title, "[With panes: OFF · f:toggle]") {
		t.Fatalf("picker title after second f = %q, want OFF toggle badge", title)
	}
	restoredRefs := portalRefs(collectionRegion(t, h.screen).Nav().VisibleItems().Items())
	if len(restoredRefs) != 3 || !slices.Contains(restoredRefs, rootNoPane.Ref()) {
		t.Fatalf("restored Pick project rows = %v, want %s restored", restoredRefs, rootNoPane.Ref())
	}

	// Picking rootWithPane replaces Tab 0, scopes nav + Target panes to rootWithPane.
	h.screen = choosePropertyRow(t, proto, h.screen, rootWithPane.Title())
	h.step(values.LayoutEvent{})
	h.wantInnerTabs(1, rootWithPane.Title(), rootWithPane.Ref())
	if got := h.screen.Top().Page().WorkspaceScope(); got != rootWithPane.Ref() {
		t.Fatalf("WorkspaceScope after picking root task = %s, want %s", got, rootWithPane.Ref())
	}
	h.wantGroup("Panes", childPane.Ref(), rootPane.Ref())
	h.wantGroup("Tasks", childTask.Ref())
	h.wantGroup("Docs", rootDoc.Ref())
	h.wantGroup("Lanes", rootLane.Ref())

	panesPage, ok := h.region("focus").InnerTabs().ActivePage()
	if !ok || panesPage.Route().View != "portal_panes" {
		t.Fatalf("root task Tab 0 view = %+v, want portal_panes", panesPage.Route())
	}
	listed := currentTargetPanesRegion(t, h).Nav().VisibleItems().Items()
	listedRefs := portalRefs(listed)
	if len(listedRefs) != 2 || !slices.Contains(listedRefs, rootPane.Ref()) || !slices.Contains(listedRefs, childPane.Ref()) || slices.Contains(listedRefs, projPane.Ref()) {
		t.Fatalf("root task Target panes = %v, want [%s, %s] without %s", listedRefs, rootPane.Ref(), childPane.Ref(), projPane.Ref())
	}

	// Selecting rootPane in Target panes and saving syncs Tab 1, keeps Tab 0 on portal_panes, and filters nav.
	moveToPortalPaneRow(t, h, rootPane.Ref())
	h.key("space")
	h.key("enter")
	h.wantInnerTabs(2, rootWithPane.Title(), rootWithPane.Ref())
	h.wantPaneTabStrip("["+rootWithPane.Title()+" *]", "["+rootPane.Title()+"]")
	h.wantGroup("Panes", rootPane.Ref())
	h.wantGroup("Lanes", rootLane.Ref())
	if checked := currentTargetPanesRegion(t, h).Nav().CheckedRefs(); !slices.Equal(checked, []values.Ref{rootPane.Ref()}) {
		t.Fatalf("Tab 0 checked target panes = %v, want [%s]", checked, rootPane.Ref())
	}

	// Picking proj via g P switches Tab 0 back to proj cleanly.
	h.keys("g", "P")
	h.screen = choosePropertyRow(t, proto, h.screen, proj.Title())
	h.step(values.LayoutEvent{})
	h.wantInnerTabs(1, proj.Title(), proj.Ref())
	h.wantGroup("Panes", projPane.Ref())
}

func TestPortalProjectViewOptOutSetting(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)

	proj := createPortalRecord(t, proto, "project", values.Map{"title": "OptOut Project"})
	rootTask := createPortalRecord(t, proto, "task", values.Map{"title": "OptOut Root Task"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "Task pane", "task": rootTask.Ref(), "runStatus": "running"})

	viewSetting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "portal.projectView"})
	mustSet(t, viewSetting, "value", "show")

	h := mountPortalV2(t, proto)
	h.wantInnerTabs(1, proj.Title(), proj.Ref())
	if activeTab, ok := h.region("focus").InnerTabs().ActivePage(); !ok || activeTab.Route().View != "show" {
		t.Fatalf("Tab 0 view with portal.projectView=show = %+v, want show", activeTab.Route())
	}

	h.key("P")
	h.screen = choosePropertyRow(t, proto, h.screen, rootTask.Title())
	h.step(values.LayoutEvent{})
	h.wantInnerTabs(1, rootTask.Title(), rootTask.Ref())
	if activeTab, ok := h.region("focus").InnerTabs().ActivePage(); !ok || activeTab.Route().View != "show" {
		t.Fatalf("root task Tab 0 view with portal.projectView=show = %+v, want show", activeTab.Route())
	}

	// Opening Target panes and saving restores Tab 0 to show when portal.projectView=show.
	h.key("S")
	if activeTab, ok := h.region("focus").InnerTabs().ActivePage(); !ok || activeTab.Route().View != "portal_panes" {
		t.Fatalf("S did not open portal_panes: %+v", activeTab.Route())
	}
	h.key("space")
	h.key("enter")
	h.wantInnerTabs(2, rootTask.Title(), rootTask.Ref())
	if activeTab, ok := h.region("focus").InnerTabs().ActivePage(); !ok || activeTab.Route().View != "show" {
		t.Fatalf("Tab 0 after Target panes with portal.projectView=show = %+v, want show", activeTab.Route())
	}
}

func currentTargetPanesRegion(t *testing.T, h *portalV2Harness) values.Region {
	t.Helper()
	page, ok := h.region("focus").InnerTabs().ActivePage()
	if !ok {
		t.Fatal("focus has no active tab")
	}
	_, region := page.FocusedLeaf()
	return region
}

func moveToPortalPaneRow(t *testing.T, h *portalV2Harness, target values.Ref) {
	t.Helper()
	region := currentTargetPanesRegion(t, h)
	rows := region.Nav().VisibleItems().Items()
	idx := slices.IndexFunc(rows, func(rec values.Record) bool { return rec.Ref() == target })
	if idx < 0 {
		t.Fatalf("pane %s missing from %v", target, portalRefs(rows))
	}
	h.moveCursor(region.Nav().Window().Cursor, idx)
	if sel, ok := currentTargetPanesRegion(t, h).Selected(); !ok || sel.Ref() != target {
		t.Fatalf("selected %s, want %s", sel.Ref(), target)
	}
}
