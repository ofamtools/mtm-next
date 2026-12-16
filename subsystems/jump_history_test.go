package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func wantJumpLocation(t *testing.T, screen values.Screen, base string, inner ...string) {
	t.Helper()
	got := screen.CurrentLocation()
	if got.Base.Key() != base || len(got.Inner) != len(inner) {
		t.Fatalf("location = %+v, want %s with inner routes %v", got, base, inner)
	}
	for i, key := range inner {
		if got.Inner[i].Route.Key() != key {
			t.Fatalf("location = %+v, want %s with inner routes %v", got, base, inner)
		}
	}
}

func TestJumpPanesWorkspaceTabs(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	h := mountPanes(t, proto)
	h.selectRow("Build")
	h.key("l")
	workspace := f.build.Route("pane-workspace").Key()
	want := func(view string) {
		t.Helper()
		wantJumpLocation(t, h.screen, "panes", workspace, f.build.Route(view).Key())
	}
	want("terminal")
	for i, key := range []string{"2", "3", "5"} {
		h.key(key)
		want([]string{"pane-recent", "pane-turns", "pane-artifacts"}[i])
	}
	for _, view := range []string{"pane-turns", "pane-recent", "terminal"} {
		h.key("ctrl+o")
		want(view)
	}
	for _, view := range []string{"pane-recent", "pane-turns", "pane-artifacts"} {
		h.key("ctrl+i")
		want(view)
	}
	h.key("ctrl+i")
	want("pane-artifacts")
}

func TestJumpPanesRailAndTerminalLeader(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	// Adjacent pane rows: no project or group heading rows between them.
	setSetting(t, proto, "panes.selectableProjects", false)
	setSetting(t, proto, "panes.focusableGroupHeaders", false)
	h := mountPanes(t, proto)
	h.selectRow("Build")
	h.key("l")
	h.key("3")
	h.key("h")
	wantJumpLocation(t, h.screen, "panes", f.build.Route("pane-workspace").Key(), f.build.Route("pane-turns").Key())
	h.selectRow("Review")
	wantJumpLocation(t, h.screen, "panes", f.review.Route("pane-workspace").Key(), terminalKey(f.review))
	h.key("ctrl+o")
	wantJumpLocation(t, h.screen, "panes", f.build.Route("pane-workspace").Key(), f.build.Route("pane-turns").Key())
	h.key("ctrl+i")
	wantJumpLocation(t, h.screen, "panes", f.review.Route("pane-workspace").Key(), terminalKey(f.review))

	h.key("l")
	h.key("i")
	h.key("ctrl+a")
	_, term := h.screen.Top().Page().FocusedLeaf()
	if term.LocalMode() != values.TerminalLeaderMode {
		t.Fatalf("expected live terminal leader, got %s", term.LocalMode())
	}
	h.key("ctrl+o")
	wantJumpLocation(t, h.screen, "panes", f.build.Route("pane-workspace").Key(), f.build.Route("pane-turns").Key())
}

func TestJumpProjectOverviewAndAsyncRail(t *testing.T) {
	proto, _ := openAsyncPrototype(t)
	project := createPortalRecord(t, proto, "project", values.Map{"title": "Project"})
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Pane", "project": project.Ref(), "runStatus": "running"})
	setSetting(t, proto, "panes.selectableProjects", true)
	page, err := proto.UI().OpenShell(values.Route{View: "panes"})
	if err != nil {
		t.Fatal(err)
	}
	h := &panesHarness{t: t, proto: proto, screen: settleAsync(t, proto, proto.UI().Mount(page), values.LayoutEvent{})}
	key := func(key string) {
		h.screen = settleAsync(t, proto, h.screen, values.KeyEvent{Key: key})
	}
	// Move from the project heading to its pane and back through an
	// asynchronous follower. Both locations must be navigable by Ctrl+O/I.
	for range len(h.rail()) {
		selected, _ := h.region("nav").Selected()
		if selected.Ref() == project.Ref() {
			break
		}
		key("k")
	}
	wantJumpLocation(t, h.screen, "panes", project.Route("project-live").Key())
	key("j")
	wantJumpLocation(t, h.screen, "panes", pane.Route("pane-workspace").Key(), terminalKey(pane))
	key("ctrl+o")
	wantJumpLocation(t, h.screen, "panes", project.Route("project-live").Key())
	key("l")
	key("ctrl+i")
	wantJumpLocation(t, h.screen, "panes", pane.Route("pane-workspace").Key(), terminalKey(pane))
}

func TestJumpDomainSubTabs(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedWork(t, proto)
	// Work ships without an open-ended tab host in this revision. Exercise
	// its task routes with a host declared through the public page schema.
	work := mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: "work"})
	regions := work.Raw()["regions"].([]any)
	for _, raw := range regions {
		region := raw.(map[string]any)
		if region["id"] == "tasks" {
			region["tabTarget"] = "details"
		}
	}
	regions = append(regions, values.Map{"id": "details", "kind": "nav", "innerTabs": true})
	mustSet(t, work, "regions", regions)
	screen := openWork(t, proto, nil)
	before := screen.CurrentLocation()
	screen = commandCollection(t, proto, screen, "route.open", values.Args{"ref": f.root.Ref()})
	first := screen.CurrentLocation()
	screen = commandCollection(t, proto, screen, "route.open", values.Args{"ref": f.child.Ref(), "tabTarget": screen.Top().Page().DomainTabHostID()})
	second := screen.CurrentLocation()
	if first.Base.Key() != before.Base.Key() || second.Base.Key() != before.Base.Key() ||
		len(first.Inner) == 0 || len(second.Inner) == 0 ||
		first.Inner[len(first.Inner)-1].Route.Ref == nil || *first.Inner[len(first.Inner)-1].Route.Ref != f.root.Ref() ||
		second.Inner[len(second.Inner)-1].Route.Ref == nil || *second.Inner[len(second.Inner)-1].Route.Ref != f.child.Ref() {
		t.Fatalf("record opens should land in Work tabs: start=%+v first=%+v second=%+v", before, first, second)
	}
	for i, key := range []string{"ctrl+o", "ctrl+o", "ctrl+i", "ctrl+i"} {
		screen = listKeys(t, proto, screen, key)
		want := []values.JumpLocation{first, before, first, second}[i]
		if got := screen.CurrentLocation(); got.Key() != want.Key() || got.FocusID != want.FocusID {
			t.Fatalf("%s produced %+v, want %+v", key, got, want)
		}
	}
}

func TestJumpBaseTabSwitch(t *testing.T) {
	_, proto := openPrototypeStore(t)
	screen := mountTasksIndex(t, proto)
	screen = commandCollection(t, proto, screen, "route.open", values.Args{"view": "about"})
	screen = listKeys(t, proto, screen, "[")
	wantJumpLocation(t, screen, "index:task")
	screen = listKeys(t, proto, screen, "ctrl+o")
	wantJumpLocation(t, screen, "about")
	screen = listKeys(t, proto, screen, "ctrl+i")
	wantJumpLocation(t, screen, "index:task")
	screen = listKeys(t, proto, screen, "]", "ctrl+o")
	wantJumpLocation(t, screen, "index:task")
}

func TestJumpInnerTabsOptOut(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	setSetting(t, proto, "navigation.jumpInnerTabs", false)
	h := mountPanes(t, proto)
	h.screen = commandCollection(t, proto, h.screen, "route.open", values.Args{"view": "about"})
	h.screen = h.screen.PrevTab()
	h.selectRow("Build")
	h.key("l")
	h.key("3")
	h.key("ctrl+o")
	wantJumpLocation(t, h.screen, "about")
	h.key("ctrl+i")
	wantJumpLocation(t, h.screen, "panes", f.build.Route("pane-workspace").Key(), f.build.Route("pane-turns").Key())
}
