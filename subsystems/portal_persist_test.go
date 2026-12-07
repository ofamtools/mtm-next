package subsystems_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func openPersistentPrototype(t *testing.T, dbPath, configDir string, createDB bool) (*data.Store, *subsystems.Prototype) {
	t.Helper()
	var (
		store *data.Store
		err   error
	)
	if createDB {
		store, err = data.OpenTestDB(dbPath)
	} else {
		store, err = data.Open(dbPath)
	}
	if err != nil {
		t.Fatalf("open db %s: %v", dbPath, err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New(configDir)
	if err != nil {
		t.Fatalf("config.New(%s): %v", configDir, err)
	}
	return store, subsystems.NewConfiguredPrototype(store, nil, cfg)
}

func TestPortalPersistScopeAndTargetPanesAcrossRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "mtm.db")
	configDir := filepath.Join(dir, "config")

	store1, proto1 := openPersistentPrototype(t, dbPath, configDir, true)
	projA := createPortalRecord(t, proto1, "project", values.Map{"title": "Persist Alpha"})
	projB := createPortalRecord(t, proto1, "project", values.Map{"title": "Persist Beta"})
	rootTask := createPortalRecord(t, proto1, "task", values.Map{"title": "Persist Root Task"})

	taskB := createPortalRecord(t, proto1, "task", values.Map{"title": "Beta task", "project": projB.Ref()})
	_ = createPortalRecord(t, proto1, "pane", values.Map{"title": "Beta pane", "task": taskB.Ref(), "runStatus": "running"})

	task1 := createPortalRecord(t, proto1, "task", values.Map{"title": "Alpha task 1", "project": projA.Ref()})
	task2 := createPortalRecord(t, proto1, "task", values.Map{"title": "Alpha task 2", "project": projA.Ref()})
	task3 := createPortalRecord(t, proto1, "task", values.Map{"title": "Alpha task 3", "project": projA.Ref()})
	rootChild := createPortalRecord(t, proto1, "task", values.Map{"title": "Root child task", "parent": rootTask.Ref()})

	pane1 := createPortalRecord(t, proto1, "pane", values.Map{"title": "Alpha pane 1", "task": task1.Ref(), "runStatus": "running", "promptedAt": "2026-12-07T09:00:00Z"})
	pane2 := createPortalRecord(t, proto1, "pane", values.Map{"title": "Alpha pane 2", "task": task2.Ref(), "runStatus": "running", "promptedAt": "2026-12-07T10:00:00Z"})
	pane3 := createPortalRecord(t, proto1, "pane", values.Map{"title": "Alpha pane 3", "task": task3.Ref(), "runStatus": "idle"})
	rootPane := createPortalRecord(t, proto1, "pane", values.Map{"title": "Root task pane", "task": rootChild.Ref(), "runStatus": "running"})

	turn1 := createPortalRecord(t, proto1, "turn", values.Map{"title": "Turn 1", "pane": pane1.Ref()})
	turn2 := createPortalRecord(t, proto1, "turn", values.Map{"title": "Turn 2", "pane": pane2.Ref()})
	turn3 := createPortalRecord(t, proto1, "turn", values.Map{"title": "Turn 3", "pane": pane3.Ref()})

	// Initially seeds the newer project (projB).
	h := mountPortalV2(t, proto1)
	h.wantInnerTabs(1, projB.Title(), projB.Ref())

	// Pick projA and select pane2 + pane1 in Target Panes.
	h.keys("g", "P")
	h.screen = choosePropertyRow(t, proto1, h.screen, projA.Title())
	h.step(values.LayoutEvent{})
	h.wantInnerTabs(1, projA.Title(), projA.Ref())

	moveToPortalPaneRow(t, h, pane2.Ref())
	h.key("space")
	moveToPortalPaneRow(t, h, pane1.Ref())
	h.key("space")
	h.key("enter")
	h.wantInnerTabs(3, projA.Title(), projA.Ref())
	h.wantPaneTabStrip("["+projA.Title()+" *]", "["+pane2.Title()+"]")
	if line := h.paneTabStripLine(); !strings.Contains(line, "["+pane1.Title()+"]") {
		t.Fatalf("missing %q in tab strip: %q", pane1.Title(), line)
	}

	// Verify settings.json on disk persisted portal.activeScope and portal.targetPanes.
	settingsRows := readRows(t, filepath.Join(configDir, "settings.json"))
	activeRow, ok := rowWith(settingsRows, "key", "portal.activeScope")
	if !ok || activeRow["value"] != projA.Ref().String() {
		t.Fatalf("settings.json portal.activeScope = %#v (ok=%v), want %q", activeRow, ok, projA.Ref().String())
	}
	targetsRow, ok := rowWith(settingsRows, "key", "portal.targetPanes")
	if !ok {
		t.Fatal("settings.json missing portal.targetPanes row")
	}
	targetsMap, _ := targetsRow["value"].(map[string]any)
	if got := anyStrings(targetsMap[projA.Ref().String()]); !slices.Equal(got, []string{pane2.Ref().String(), pane1.Ref().String()}) {
		t.Fatalf("settings.json portal.targetPanes[%s] = %v, want [%s, %s]", projA.Ref(), got, pane2.Ref(), pane1.Ref())
	}

	// Also seed a stale non-existent pane ref alongside the real ones to verify graceful filtering on restart.
	staleMap := map[string]any{
		projA.Ref().String(): []string{pane2.Ref().String(), "pane:deleted-pane", pane1.Ref().String()},
	}
	mustSet(t, mustLoad(t, proto1.Config(), values.Ref{Kind: "setting", ID: "portal.targetPanes"}), "value", staleMap)
	_ = store1.Close()

	// Reopen a brand-new Prototype against the same DB and configDir.
	store2, proto2 := openPersistentPrototype(t, dbPath, configDir, false)
	h2 := mountPortalV2(t, proto2)
	h2.wantInnerTabs(3, projA.Title(), projA.Ref())
	h2.wantPaneTabStrip("["+projA.Title()+" *]", "["+pane2.Title()+"]")
	if line := h2.paneTabStripLine(); !strings.Contains(line, "["+pane1.Title()+"]") {
		t.Fatalf("reopened tab strip missing %q: %q", pane1.Title(), line)
	}
	if checked := currentTargetPanesRegion(t, h2).Nav().CheckedRefs(); !slices.Equal(checked, []values.Ref{pane2.Ref(), pane1.Ref()}) {
		t.Fatalf("reopened Target Panes checked = %v, want [%s, %s]", checked, pane2.Ref(), pane1.Ref())
	}
	// portal/nav remains scoped to the restored target panes (turn3 from pane3 is excluded).
	h2.wantGroup("Panes", pane2.Ref(), pane1.Ref())
	h2.wantGroup("Turns", turn2.Ref(), turn1.Ref())
	if _, err := proto2.Records().Load(turn3.Ref()); err != nil {
		t.Fatal(err)
	}

	// Closing pane2 inner tab (Tab 1) updates portal.targetPanes on disk cleanly.
	h2.key("tab")
	h2.key("alt+l")
	h2.wantInnerTabs(3, pane2.Title(), pane2.Ref())
	h2.key("x")
	h2.wantInnerTabCount(2)
	h2.key("alt+h")
	h2.wantInnerTabs(2, projA.Title(), projA.Ref())
	if checked := currentTargetPanesRegion(t, h2).Nav().CheckedRefs(); !slices.Equal(checked, []values.Ref{pane1.Ref()}) {
		t.Fatalf("checked after closing pane2 tab = %v, want [%s]", checked, pane1.Ref())
	}
	_ = store2.Close()

	// Reopening after closing pane2 tab restores only pane1.
	store3, proto3 := openPersistentPrototype(t, dbPath, configDir, false)
	h3 := mountPortalV2(t, proto3)
	h3.wantInnerTabs(2, projA.Title(), projA.Ref())
	h3.wantPaneTabStrip("["+projA.Title()+" *]", "["+pane1.Title()+"]")

	// Picking a root task persists it as portal.activeScope and restores it across restart.
	h3.key("P")
	h3.screen = choosePropertyRow(t, proto3, h3.screen, rootTask.Title())
	h3.step(values.LayoutEvent{})
	h3.wantInnerTabs(1, rootTask.Title(), rootTask.Ref())
	moveToPortalPaneRow(t, h3, rootPane.Ref())
	h3.key("space")
	h3.key("enter")
	h3.wantInnerTabs(2, rootTask.Title(), rootTask.Ref())
	_ = store3.Close()

	_, proto4 := openPersistentPrototype(t, dbPath, configDir, false)
	h4 := mountPortalV2(t, proto4)
	h4.wantInnerTabs(2, rootTask.Title(), rootTask.Ref())
	h4.wantPaneTabStrip("["+rootTask.Title()+" *]", "["+rootPane.Title()+"]")
}

func TestPortalTargetPanesLiveFirstSortFilterAndDeadToggle(t *testing.T) {
	t.Parallel()
	configDir := t.TempDir()
	store, proto := openPersistentPrototype(t, filepath.Join(t.TempDir(), "mtm.db"), configDir, true)
	_ = store

	proj := createPortalRecord(t, proto, "project", values.Map{"title": "Live Panes Project"})
	task := createPortalRecord(t, proto, "task", values.Map{"title": "Live Panes Task", "project": proj.Ref()})

	// Create panes in mixed states and timestamps.
	idleUnprompted := createPortalRecord(t, proto, "pane", values.Map{
		"title": "Idle unprompted", "task": task.Ref(), "runStatus": "idle", "updatedAt": "2026-12-07T11:30:00Z",
	})
	runningUnprompted := createPortalRecord(t, proto, "pane", values.Map{
		"title": "Running unprompted", "task": task.Ref(), "runStatus": "running", "updatedAt": "2026-12-07T11:00:00Z",
	})
	runningPromptedOlder := createPortalRecord(t, proto, "pane", values.Map{
		"title": "Running prompted older", "task": task.Ref(), "runStatus": "running", "promptedAt": "2026-12-07T09:00:00Z", "updatedAt": "2026-12-07T09:05:00Z",
	})
	idlePromptedNewer := createPortalRecord(t, proto, "pane", values.Map{
		"title": "Idle prompted newer", "task": task.Ref(), "runStatus": "idle", "promptedAt": "2026-12-07T10:00:00Z", "updatedAt": "2026-12-07T10:05:00Z",
	})
	deadPane := createPortalRecord(t, proto, "pane", values.Map{
		"title": "Dead subagent", "task": task.Ref(), "runStatus": "dead", "promptedAt": "2026-12-07T12:00:00Z", "updatedAt": "2026-12-07T12:00:00Z",
	})
	donePane := createPortalRecord(t, proto, "pane", values.Map{
		"title": "Done subagent", "task": task.Ref(), "runStatus": "done", "updatedAt": "2026-12-07T12:05:00Z",
	})
	archivedPane := createPortalRecord(t, proto, "pane", values.Map{
		"title": "Archived pane", "task": task.Ref(), "runStatus": "running", "archiveStatus": "archived", "updatedAt": "2026-12-07T12:10:00Z",
	})

	h := mountPortalV2(t, proto)
	h.key("S")
	region := currentTargetPanesRegion(t, h)
	if !strings.Contains(region.Title(), "[Dead panes: OFF · f:toggle]") {
		t.Fatalf("Target Panes title = %q, want [Dead panes: OFF · f:toggle]", region.Title())
	}
	gotRefs := portalRefs(region.Nav().VisibleItems().Items())
	wantLiveOrder := []values.Ref{
		idlePromptedNewer.Ref(),
		runningPromptedOlder.Ref(),
		runningUnprompted.Ref(),
		idleUnprompted.Ref(),
	}
	if !slices.Equal(gotRefs, wantLiveOrder) {
		t.Fatalf("live Target Panes order = %v, want %v", gotRefs, wantLiveOrder)
	}

	// Filtering with '/' and saving checks ONLY visible checked rows (never hidden checked rows).
	moveToPortalPaneRow(t, h, idleUnprompted.Ref())
	h.key("space")
	h.keys("/", "ctrl+u")
	h.step(values.KeyEvent{Key: "paste", Text: "Idle prompted"})
	h.key("enter")
	h.key("space")
	h.key("enter")
	// Only idlePromptedNewer was visible when Enter saved, so idleUnprompted must NOT be saved!
	h.wantInnerTabs(2, proj.Title(), proj.Ref())
	h.wantPaneTabStrip("["+proj.Title()+" *]", "["+idlePromptedNewer.Title()+"]")
	if line := h.paneTabStripLine(); strings.Contains(line, idleUnprompted.Title()) {
		t.Fatalf("filtered save leaked hidden checked pane into tabs: %q", line)
	}

	// Reopen Target Panes, clear '/' filter, and press 'f' to reveal dead/done/archived panes (sorted AFTER live panes).
	h.key("S")
	h.keys("/", "ctrl+u", "enter")
	h.key("f")
	region = currentTargetPanesRegion(t, h)
	if !strings.Contains(region.Title(), "[Dead panes: ON · f:toggle]") {
		t.Fatalf("title after f = %q, want [Dead panes: ON · f:toggle]", region.Title())
	}
	allRefs := portalRefs(region.Nav().VisibleItems().Items())
	if len(allRefs) != 7 {
		t.Fatalf("visible panes with Dead panes ON = %d (%v), want 7", len(allRefs), allRefs)
	}
	// All 4 live panes must appear before dead, done, and archived panes.
	if !slices.Equal(allRefs[:4], wantLiveOrder) {
		t.Fatalf("live panes not sorted first when Dead panes ON: got %v, want prefix %v", allRefs, wantLiveOrder)
	}
	for _, hiddenRef := range []values.Ref{deadPane.Ref(), donePane.Ref(), archivedPane.Ref()} {
		if !slices.Contains(allRefs[4:], hiddenRef) {
			t.Fatalf("expected %s in dead/archived tail %v", hiddenRef, allRefs[4:])
		}
	}

	// Pressing 'f' again hides dead/done/archived panes.
	h.key("f")
	region = currentTargetPanesRegion(t, h)
	if !strings.Contains(region.Title(), "[Dead panes: OFF · f:toggle]") {
		t.Fatalf("title after second f = %q, want [Dead panes: OFF · f:toggle]", region.Title())
	}
	if got := portalRefs(region.Nav().VisibleItems().Items()); !slices.Equal(got, wantLiveOrder) {
		t.Fatalf("panes after second f = %v, want %v", got, wantLiveOrder)
	}

	// When ALL panes in scope are dead, keep them visible even when portal.showDeadPanes=false.
	_, deadOnlyProto := openPrototypeStore(t)
	deadOnlyProj := createPortalRecord(t, deadOnlyProto, "project", values.Map{"title": "Dead Only"})
	onlyDead := createPortalRecord(t, deadOnlyProto, "pane", values.Map{"title": "Only dead", "project": deadOnlyProj.Ref(), "runStatus": "dead"})
	deadH := mountPortalV2(t, deadOnlyProto)
	if got := portalRefs(currentTargetPanesRegion(t, deadH).Nav().VisibleItems().Items()); !slices.Equal(got, []values.Ref{onlyDead.Ref()}) {
		t.Fatalf("dead-only project Target Panes = %v, want [%s]", got, onlyDead.Ref())
	}
}

func TestPortalPaneHomeScopedTurnsAndDedupeAndLiveToggle(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)

	proj := createPortalRecord(t, proto, "project", values.Map{"title": "Home Scope Project"})
	sharedTask := createPortalRecord(t, proto, "task", values.Map{"title": "Shared Task", "project": proj.Ref()})
	paneA := createPortalRecord(t, proto, "pane", values.Map{"title": "Pane Alpha", "task": sharedTask.Ref(), "runStatus": "running"})
	paneB := createPortalRecord(t, proto, "pane", values.Map{"title": "Pane Beta", "task": sharedTask.Ref(), "runStatus": "idle"})

	// Records linked only to sharedTask must NOT pollute paneA or paneB Home or pane nav.
	taskDoc := createPortalRecord(t, proto, "document", values.Map{"title": "Task Only Doc", "task": sharedTask.Ref(), "body": "shared"})
	taskQuestion := createPortalRecord(t, proto, "question", values.Map{"title": "Task Only Q", "prompt": "shared?", "task": sharedTask.Ref()})

	// Turns on paneA: consecutive duplicates (t3, t2) + distinct (t1) + non-consecutive same prompt (t0).
	t0 := createPortalRecord(t, proto, "turn", values.Map{
		"title": "Run tests", "prompt": "go test ./...", "pane": paneA.Ref(), "createdAt": "2026-12-07T09:59:00Z",
	})
	t1 := createPortalRecord(t, proto, "turn", values.Map{
		"title": "Check status", "prompt": "git status", "pane": paneA.Ref(), "createdAt": "2026-12-07T10:00:00Z",
	})
	t2 := createPortalRecord(t, proto, "turn", values.Map{
		"title": "Run tests", "prompt": "go test ./...", "pane": paneA.Ref(), "createdAt": "2026-12-07T10:01:00Z",
	})
	t3 := createPortalRecord(t, proto, "turn", values.Map{
		"title": "Run tests", "prompt": "go test ./...", "pane": paneA.Ref(), "createdAt": "2026-12-07T10:02:00Z",
	})

	h := mountPortalV2(t, proto)
	h.key("S")
	// Target both paneA and paneB.
	moveToPortalPaneRow(t, h, paneA.Ref())
	h.key("space")
	moveToPortalPaneRow(t, h, paneB.Ref())
	h.key("space")
	h.key("enter")
	h.wantInnerTabs(3, proj.Title(), proj.Ref())

	// Switch to Pane Alpha tab -> Home shows ONLY paneA's turns with consecutive duplicate t2 collapsed.
	h.key("alt+l")
	h.wantInnerTabs(3, paneA.Title(), paneA.Ref())
	homePage, ok := h.region("focus").InnerTabs().ActivePage()
	if !ok || homePage.Route().View != "pane-home" {
		t.Fatalf("paneA active view = %+v, want pane-home", homePage.Route())
	}
	_, homeRegion := homePage.FocusedLeaf()
	gotTurns := portalRefs(homeRegion.Nav().VisibleItems().Items())
	wantDeduped := []values.Ref{t3.Ref(), t1.Ref(), t0.Ref()}
	if !slices.Equal(gotTurns, wantDeduped) {
		t.Fatalf("paneA Home turns with dedupe=true = %v, want %v", gotTurns, wantDeduped)
	}
	// Pane nav must NOT pull taskDoc or taskQuestion from sharedTask.
	for _, group := range h.region("nav").Nav().Groups() {
		for _, rec := range group.Items.Items() {
			if rec.Ref() == taskDoc.Ref() || rec.Ref() == taskQuestion.Ref() {
				t.Fatalf("paneA nav leaked shared task record %s in group %q", rec.Ref(), group.Label)
			}
		}
	}

	// Switch to Pane Beta tab (0 turns) -> Home must be empty (0 cards), NOT showing paneA turns or task docs.
	h.key("alt+l")
	h.wantInnerTabs(3, paneB.Title(), paneB.Ref())
	paneBPage, _ := h.region("focus").InnerTabs().ActivePage()
	_, paneBRegion := paneBPage.FocusedLeaf()
	if got := paneBRegion.Nav().VisibleItems().Items(); len(got) != 0 {
		t.Fatalf("paneB (0 turns) Home showed %d unexpected items: %v", len(got), portalRefs(got))
	}

	// Opt-out setting portal.homeDedupeTurns=false shows all 4 turns including t2 on Pane Alpha.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "portal.homeDedupeTurns"}), "value", false)
	h.key("alt+h")
	h.wantInnerTabs(3, paneA.Title(), paneA.Ref())
	homePage, _ = h.region("focus").InnerTabs().ActivePage()
	_, homeRegion = homePage.FocusedLeaf()
	gotAll := portalRefs(homeRegion.Nav().VisibleItems().Items())
	wantAll := []values.Ref{t3.Ref(), t2.Ref(), t1.Ref(), t0.Ref()}
	if !slices.Equal(gotAll, wantAll) {
		t.Fatalf("paneA Home turns with dedupe=false = %v, want %v", gotAll, wantAll)
	}

	// 1-key 't' jumps from pane-home (with focus in pane-home) to ● Live (terminal input mode).
	h.key("tab") // move focus from portal/nav into pane-home
	wantPortalPTY(t, h.key("t"), "pty.attach", paneA.Ref())
	if h.screen.TerminalInputPane() != paneA.Ref().ID {
		t.Fatalf("'t' did not enter live terminal input mode (TerminalInputPane=%q)", h.screen.TerminalInputPane())
	}
	// Typing 't' inside terminal input forwards to PTY rather than toggling away from Live.
	fx := h.key("t")
	if h.screen.TerminalInputPane() != paneA.Ref().ID {
		t.Fatal("'t' in terminal input mode unexpectedly exited terminal")
	}
	var sentT bool
	for _, e := range fx {
		if e.Kind == "pty.send" && e.PaneID == paneA.Ref().ID && e.Key.Key == "t" {
			sentT = true
		}
	}
	if !sentT {
		t.Fatalf("'t' in terminal input mode did not forward pty.send: %+v", fx)
	}

	// Exiting terminal input to terminal-browse (ctrl+a q) and pressing 't' jumps back to ⌂ Home.
	h.keys("ctrl+a", "q")
	if h.screen.TerminalInputPane() != "" {
		t.Fatalf("ctrl+a q left TerminalInputPane=%q", h.screen.TerminalInputPane())
	}
	wantPortalPTY(t, h.key("t"), "pty.detach", paneA.Ref())
	if active, ok := h.region("focus").InnerTabs().ActivePage(); !ok || active.Route().View != "pane-home" {
		t.Fatalf("second 't' did not return to pane-home: %+v", active.Route())
	}

	// 't' from portal/nav also opens ● Live, and h -> ● Live -> Enter still works.
	h.focusNav()
	wantPortalPTY(t, h.key("t"), "pty.attach", paneA.Ref())
	h.focusNav()
	h.selectNavTitle("⌂ Home")
	wantPortalPTY(t, h.key("enter"), "pty.detach", paneA.Ref())
	h.focusNav()
	h.selectNavTitle("● Live")
	wantPortalPTY(t, h.key("enter"), "pty.attach", paneA.Ref())
}
