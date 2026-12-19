package subsystems_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestTerminalSpawnFocusesNewTerminal(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		domain    bool
		autoEnter bool
	}{
		{"inner tab with default input", true, true},
		{"top tab with default input", false, true},
		{"inner tab with input disabled", true, false},
		{"top tab with input disabled", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, proto := openPrototypeStore(t)
			if !tc.domain {
				setSetting(t, proto, "tabs.domainSubTabs", false)
			}
			if !tc.autoEnter {
				setSetting(t, proto, "terminal.autoEnterLiveOnSpawn", false)
			}
			pane := createPortalRecord(t, proto, "pane", values.Map{"title": "New shell", "runStatus": "running"})
			screen := mountTasksIndex(t, proto)
			screen, _ = collectionEvent(t, proto, screen, values.NewTerminalSpawnEvent(pane.Ref(), ""))
			if tc.domain {
				wantInnerTerminal(t, screen, "panes", 2, pane)
			} else if screen.ActiveRoute().Key() != terminalKey(pane) {
				t.Fatalf("active route = %s, want %s", screen.ActiveRoute().Key(), terminalKey(pane))
			}
			_, focus := screen.Top().Page().FocusedLeaf()
			wantMode := values.TerminalBrowseMode
			if tc.autoEnter {
				wantMode = values.TerminalInputMode
			}
			if focus.LocalMode() != wantMode {
				t.Fatalf("focused %s in %s, want %s", focus.ID(), focus.LocalMode(), wantMode)
			}
			_, effects := collectionEvent(t, proto, screen, values.KeyEvent{Key: "x", Text: "x"})
			sent := slices.ContainsFunc(effects, func(effect values.Effect) bool {
				return effect.Kind == "pty.send" && effect.PaneID == pane.Ref().ID && effect.Key.Text == "x"
			})
			if sent != tc.autoEnter {
				t.Fatalf("first key sent to new pane = %v, want %v (effects %v)", sent, tc.autoEnter, effects)
			}
		})
	}
}

func TestTerminalSpawnActivatesExplicitHost(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "New shell", "runStatus": "running"})
	screen := commandCollection(t, proto, mountTasksIndex(t, proto), "route.open", values.Args{"view": "panes"})
	host := domainHost(t, screen)
	event := values.NewTerminalSpawnEvent(pane.Ref(), "").WithTabTarget(host.ID()).WithFocusedHost()
	screen, _ = collectionEvent(t, proto, screen.PrevTab(), event)
	wantInnerTerminal(t, screen, "panes", 2, pane)
	if screen.TerminalInputPane() != pane.Ref().ID {
		t.Fatalf("input pane = %q, want %q", screen.TerminalInputPane(), pane.Ref().ID)
	}
}

func TestTerminalSpawnAcceptsInputBeforePageLoad(t *testing.T) {
	t.Parallel()
	for _, domain := range []bool{true, false} {
		proto, _ := openAsyncPrototype(t)
		setSetting(t, proto, "tabs.domainSubTabs", domain)
		pane := createPortalRecord(t, proto, "pane", values.Map{"title": "New shell", "runStatus": "running"})
		screen := mountTasksIndex(t, proto)
		screen, _ = collectionEvent(t, proto, screen, values.NewTerminalSpawnEvent(pane.Ref(), ""))
		page, _ := screen.Top().Page().FocusedLeaf()
		if !page.IsLoading() || screen.TerminalInputPane() != pane.Ref().ID {
			t.Fatalf("domain tabs %v: loading = %v, input pane = %q", domain, page.IsLoading(), screen.TerminalInputPane())
		}
		_, effects := collectionEvent(t, proto, screen, values.KeyEvent{Key: "x", Text: "x"})
		if !slices.ContainsFunc(effects, func(effect values.Effect) bool {
			return effect.Kind == "pty.send" && effect.PaneID == pane.Ref().ID && effect.Key.Text == "x"
		}) {
			t.Fatalf("domain tabs %v: first key wasn't forwarded while loading: %v", domain, effects)
		}
	}
}

func TestExitedTerminalClosesAndReturnsFocus(t *testing.T) {
	t.Parallel()
	for _, topTab := range []bool{false, true} {
		name := "inner tab"
		if topTab {
			name = "top tab"
		}
		t.Run(name, func(t *testing.T) {
			_, proto := openPrototypeStore(t)
			setSetting(t, proto, "tabs.domainSubTabs", !topTab)
			pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Shell", "runStatus": "running"})
			screen := mountPanes(t, proto).screen
			navID := screen.Top().Page().FocusID()
			screen, _ = collectionEvent(t, proto, screen, values.NewTerminalSpawnEvent(pane.Ref(), ""))
			if got := screen.TerminalInputPane(); got != pane.Ref().ID {
				t.Fatalf("input pane before exit = %q, want %q", got, pane.Ref().ID)
			}

			frame := values.NewTerminalBuffer(pane.Ref().ID, nil, nil, nil, values.Size{}).
				WithStatus("Shell", false, "", "")
			unknown := frame.WithStatus("Shell", false, "", "daemon unavailable")
			screen, _ = collectionEvent(t, proto, screen, values.NewTerminalFrameEvent(unknown))
			if screen.TerminalInputPane() != pane.Ref().ID {
				t.Fatal("an unavailable daemon was treated as a confirmed process exit")
			}
			screen, effects := collectionEvent(t, proto, screen, values.NewTerminalFrameEvent(frame))
			if screen.TerminalInputPane() != "" || screen.Top().Page().FocusID() != navID {
				t.Fatalf("after exit input pane = %q, focus = %q", screen.TerminalInputPane(), screen.Top().Page().FocusID())
			}
			if got := innerRouteKeys(domainHost(t, screen)); slices.Contains(got, terminalKey(pane)) || slices.Contains(topViews(screen), "terminal") {
				t.Fatalf("dead terminal remains open: top %v, inner %v", topViews(screen), got)
			}
			if !slices.ContainsFunc(effects, func(effect values.Effect) bool {
				return effect.Kind == "pty.detach" && effect.PaneID == pane.Ref().ID
			}) {
				t.Fatalf("exit did not detach %s: %v", pane.Ref(), effects)
			}
		})
	}
}

func TestLivePanesAsyncRefreshAtGraceExpiry(t *testing.T) {
	t.Parallel()
	host := &paneHost{panes: map[string]bool{}}
	proto := subsystems.NewPrototype(openTestStore(t, "async-panes.db"), nil,
		subsystems.WithAsyncHost(), subsystems.WithPaneHost(host))
	setSetting(t, proto, "panes.deadGraceSeconds", 10)
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Shell", "runStatus": "running"})
	stale := createPortalRecord(t, proto, "pane", values.Map{"title": "Stale shell", "runStatus": "running"})
	child := createPortalRecord(t, proto, "pane", values.Map{"title": "Child", "parentPane": pane.Ref(), "runStatus": "running"})
	deadChild := createPortalRecord(t, proto, "pane", values.Map{"title": "Dead child", "parentPane": pane.Ref(), "runStatus": "running"})
	host.panes[pane.Ref().ID] = true
	host.panes[child.Ref().ID] = true
	shell, err := proto.UI().OpenShell(values.Route{View: "panes"})
	if err != nil {
		t.Fatal(err)
	}
	screen := settleAsync(t, proto, proto.UI().Mount(shell), values.LayoutEvent{})
	rail := func() values.Nav {
		nav, _ := screen.Top().Page().RegionByID("panes/nav")
		return nav.Nav()
	}
	hasRow := func(pane values.Record) bool {
		return slices.ContainsFunc(rail().Items().Items(), func(row values.Record) bool { return row.Ref() == pane.Ref() })
	}
	if !hasRow(pane) || hasRow(stale) || !screen.PaneExpiry().IsZero() {
		t.Fatalf("initial rail live = %t, stale = %t, expiry = %v", hasRow(pane), hasRow(stale), screen.PaneExpiry())
	}
	screen = settleAsync(t, proto, screen, values.KeyEvent{Key: "X", Text: "X"})
	if !hasRow(child) || hasRow(deadChild) {
		t.Fatalf("expanded rail live child = %t, dead child = %t", hasRow(child), hasRow(deadChild))
	}

	at := time.Unix(100, 0)
	delete(host.panes, pane.Ref().ID)
	screen = settleAsync(t, proto, screen, values.PaneLivenessEvent{At: at, Running: map[string]bool{pane.Ref().ID: false}})
	expiry := at.Add(10 * time.Second)
	if !screen.PaneExpiry().Equal(expiry) {
		t.Fatalf("grace expiry = %v, want %v", screen.PaneExpiry(), expiry)
	}
	screen = settleAsync(t, proto, screen, values.PaneLivenessEvent{At: expiry.Add(-time.Millisecond)})
	if !hasRow(pane) || !slices.ContainsFunc(rail().RowGutter(pane), func(mark values.ChoiceOption) bool {
		return mark.Label == "exited" && mark.Tone == "muted"
	}) {
		t.Fatal("async rail lost the muted pane before grace expiry")
	}
	screen = settleAsync(t, proto, screen, values.PaneLivenessEvent{At: expiry})
	if hasRow(pane) {
		t.Fatal("async refresh did not remove the expired row")
	}
}

func TestLivePanesExitGraceExpiresWithoutKeysOrStoreChange(t *testing.T) {
	t.Parallel()
	for _, grace := range []time.Duration{10 * time.Second, 0} {
		t.Run(grace.String(), func(t *testing.T) {
			_, proto := openPrototypeStore(t)
			if grace > 0 {
				setSetting(t, proto, "panes.deadGraceSeconds", int(grace/time.Second))
			}
			createPortalRecord(t, proto, "pane", values.Map{"title": "Mounted", "runStatus": "running"})
			gone := createPortalRecord(t, proto, "pane", values.Map{"title": "Rail only", "runStatus": "running"})
			h := mountPanes(t, proto)
			h.selectRow("Mounted")
			id := gone.Ref().ID
			if !slices.Contains(h.screen.LivePaneIDs(), id) {
				t.Fatal("unmounted pane is missing from the host poll candidates")
			}
			for _, mount := range h.screen.MountedResources() {
				if mount.PaneID == id {
					t.Fatal("test pane should be polled through the rail only")
				}
			}
			now := time.Unix(100, 0)
			h.step(values.PaneLivenessEvent{At: now, Running: map[string]bool{id: false}})
			if grace > 0 {
				if !h.screen.PaneExpiry().Equal(now.Add(grace)) {
					t.Fatalf("refresh deadline = %v, want %v", h.screen.PaneExpiry(), now.Add(grace))
				}
				h.step(values.PaneLivenessEvent{At: now.Add(grace - time.Millisecond), Running: map[string]bool{id: false}})
				nav := h.region("nav").Nav()
				if !slices.Contains(h.railTitles(), gone.Title()) ||
					!slices.ContainsFunc(nav.RowGutter(gone), func(mark values.ChoiceOption) bool {
						return mark.Label == "exited" && mark.Tone == "muted"
					}) {
					t.Fatalf("exited pane should still be in the rail with a muted exit marker: %v", h.railTitles())
				}
				h.step(values.PaneLivenessEvent{At: now.Add(grace)})
			}
			if slices.Contains(h.railTitles(), gone.Title()) || !h.screen.PaneExpiry().IsZero() {
				t.Fatalf("expired pane still present in %v or scheduled at %v", h.railTitles(), h.screen.PaneExpiry())
			}
			saved, err := proto.Records().Reader().Load(gone.Ref())
			if err != nil {
				t.Fatal(err)
			}
			if got := saved.Field("runStatus").DisplayText(); got != "running" {
				t.Fatalf("persisted runStatus changed to %q", got)
			}
		})
	}
}

// TestLivePanesExitedUnreadPaneLeavesAtOnce exits a live pane that holds an
// unread document with no dead grace: panes.keepUnreadPanesListed keeps live
// panes only, so the pane leaves both Unread and the panes list immediately.
func TestLivePanesExitedUnreadPaneLeavesAtOnce(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	setSetting(t, proto, "panes.deadGraceSeconds", 0)
	setSetting(t, proto, "panes.keepUnreadPanesListed", true)
	createPortalRecord(t, proto, "pane", values.Map{"title": "Mounted", "runStatus": "running"})
	gone := createPortalRecord(t, proto, "pane", values.Map{"title": "Rail only", "runStatus": "idle"})
	createPortalRecord(t, proto, "document", values.Map{"title": "Unread notes", "pane": gone.Ref(), "unread": true})
	h := mountPanes(t, proto)
	h.selectRow("Mounted")
	unreadShown := func() bool {
		return slices.ContainsFunc(h.groupLabels(), func(label string) bool { return strings.HasPrefix(label, "Unread") })
	}
	if !unreadShown() || !slices.Contains(h.group("No project"), gone.Title()) {
		t.Fatalf("live pane should be in Unread and the panes list: groups %v, rail %v", h.groupLabels(), h.railTitles())
	}
	id := gone.Ref().ID
	h.step(values.PaneLivenessEvent{At: time.Unix(100, 0), Running: map[string]bool{id: false}})
	if unreadShown() || slices.Contains(h.railTitles(), gone.Title()) || !h.screen.PaneExpiry().IsZero() {
		t.Fatalf("exited pane still shown: groups %v, rail %v, expiry %v", h.groupLabels(), h.railTitles(), h.screen.PaneExpiry())
	}
	if marks := h.region("nav").Nav().RowGutter(gone); slices.ContainsFunc(marks, func(mark values.ChoiceOption) bool { return mark.Label == "exited" }) {
		t.Fatalf("exited pane left an exited gutter mark: %v", marks)
	}
}
