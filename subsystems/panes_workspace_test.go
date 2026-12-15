package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func workspaceRegion(t *testing.T, page values.Page, id string) values.Region {
	t.Helper()
	region, ok := page.RegionByID(page.Route().Key() + "/" + id)
	if !ok {
		t.Fatalf("page %s has no region %s", page.Route().Key(), id)
	}
	return region
}

func workspaceGroupTitles(region values.Region, label string) []string {
	var titles []string
	for _, group := range region.Nav().Groups() {
		if group.Label == label {
			for _, rec := range group.Items.Items() {
				titles = append(titles, rec.Title())
			}
		}
	}
	return titles
}

func requireWorkspaceGroup(t *testing.T, region values.Region, label string, want ...string) {
	t.Helper()
	if got := workspaceGroupTitles(region, label); !slices.Equal(got, want) {
		t.Fatalf("%s group %q: got %v, want %v", region.ID(), label, got, want)
	}
}

func TestPanesWorkspaceProjectSectionsAndOptOut(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	createPortalRecord(t, proto, "note", values.Map{"title": "Old note", "project": f.alpha.Ref()})
	createPortalRecord(t, proto, "note", values.Map{"title": "New note", "project": f.alpha.Ref()})
	other := createPortalRecord(t, proto, "attachment", values.Map{"title": "Custom linked item", "project": f.alpha.Ref()})
	setSetting(t, proto, "panes.projectSectionLimit", 1)
	setSetting(t, proto, "panes.selectableProjects", true)
	h := mountPanes(t, proto)
	h.selectRow("Alpha")
	h.key("x")
	h.wantGroup("Alpha", "Alpha", "Build")
	if text := h.frame.String(); strings.Count(text, "◈ ALPHA (1)") != 1 {
		t.Fatalf("expected one selectable project heading: %s", text)
	}
	h.key("enter")
	page := h.focusPage()
	if page.Route().Key() != f.alpha.Route("project-live").Key() {
		t.Fatal(page.Route().Key())
	}
	list := workspaceRegion(t, page, "sections")
	requireWorkspaceGroup(t, list, "Tasks", "Ship it")
	requireWorkspaceGroup(t, list, "Notes", "New note")
	if !slices.ContainsFunc(list.Nav().VisibleItems().Items(), func(rec values.Record) bool { return rec.Ref() == other.Ref() }) {
		t.Fatal("missing related noun outside the explicit groups")
	}
	setSetting(t, proto, "panes.projectSectionLimit", 0)
	h.step(values.LayoutEvent{})
	requireWorkspaceGroup(t, workspaceRegion(t, h.focusPage(), "sections"), "Notes", "New note", "Old note")
	setSetting(t, proto, "panes.selectableProjects", false)
	off := mountPanes(t, proto)
	off.wantGroup("Alpha", "Build")
	if strings.Contains(off.frame.String(), "◈ ALPHA") {
		t.Fatal("selectable heading drawn after opt-out")
	}
}

func TestPanesWorkspaceTabsAndOptOut(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	h := mountPanes(t, proto)
	h.selectRow("Build")
	h.key("l")
	tabs := func() values.TabBar { return workspaceRegion(t, h.focusPage(), "workspace").InnerTabs() }
	var titles []string
	for _, page := range tabs().Pages() {
		titles = append(titles, page.TabTitle())
	}
	if want := []string{"● Live", "Recent", "Turn Summaries", "Subagents & Jobs", "Artifacts", "Context"}; !slices.Equal(titles, want) {
		t.Fatalf("tabs = %v, want %v", titles, want)
	}
	if page, _ := tabs().ActivePage(); page.Route().View != "terminal" || page.Route().Ref == nil || *page.Route().Ref != f.build.Ref() {
		t.Fatalf("initial tab = %s", page.Route().Key())
	}
	for index, key := range []string{"1", "2", "3", "4", "5", "6"} {
		h.key(key)
		if got := tabs().Active(); got != index {
			t.Fatalf("%s activated tab %d, want %d", key, got, index)
		}
	}
	h.key("(")
	if tabs().Active() != 4 {
		t.Fatal("previous tab did not work")
	}
	h.key(")")
	if tabs().Active() != 5 {
		t.Fatal("next tab did not work")
	}
	h.key("x")
	if tabs().Len() != 6 || tabs().Active() != 5 {
		t.Fatal("a fixed tab closed")
	}
	createPortalRecord(t, proto, "context", values.Map{"title": "Fresh context", "pane": f.build.Ref()})
	h.step(values.LayoutEvent{})
	if tabs().Active() != 5 {
		t.Fatal("refresh lost active tab")
	}

	setSetting(t, proto, "panes.paneDefaultTab", "jobs")
	h = mountPanes(t, proto)
	h.selectRow("Build")
	if tabs().Active() != 3 {
		t.Fatal("paneDefaultTab did not select Jobs")
	}
	setSetting(t, proto, "panes.paneView", "terminal")
	h = mountPanes(t, proto)
	h.selectRow("Build")
	if got := h.focusPage().Route().View; got != "terminal" {
		t.Fatalf("opt-out view = %s", got)
	}
}

func TestPanesWorkspaceRelatedTabs(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	// These kinds can arrive from a registered extension, with the same page definitions.
	for _, kind := range []string{"artifact", "ai_run"} {
		if _, ok := store.Registry().Get(kind); !ok {
			store.Registry().Register(data.NormalizeSchema(data.Schema{Kind: kind, Title: kind}))
		}
	}
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Workspace", "runStatus": "running"})
	older := createPortalRecord(t, proto, "turn", values.Map{"title": "First turn", "pane": pane.Ref()})
	newer := createPortalRecord(t, proto, "turn", values.Map{"title": "Latest turn", "pane": pane.Ref(), "topic": "Build UI", "summary": "Implemented the workspace", "summaryProvider": "test-provider", "summaryModel": "test-model"})
	item := func(kind, title string, props values.Map) values.Record {
		t.Helper()
		props["title"] = title
		return createPortalRecord(t, proto, kind, props)
	}
	firstDoc := item("document", "Earlier result", values.Map{"turn": older.Ref()})
	latestDoc := item("document", "Latest result", values.Map{"turn": newer.Ref()})
	item("note", "Loose note", values.Map{"pane": pane.Ref()})
	item("pane", "Helper", values.Map{"parentPane": pane.Ref(), "runStatus": "running"})
	item("run", "Subagent execution", values.Map{"turn": newer.Ref(), "runKind": "subagent"})
	item("run", "Build job", values.Map{"pane": pane.Ref(), "runKind": "bg_job"})
	item("ai_run", "Model run", values.Map{"turn": newer.Ref()})
	item("service", "Preview server", values.Map{"pane": pane.Ref()})
	item("artifact", "Build artifact", values.Map{"turn": newer.Ref()})
	item("ui.page", "Result page", values.Map{"turn": newer.Ref()})
	item("attachment", "Build attachment", values.Map{"turn": newer.Ref()})
	item("context", "Source file", values.Map{"turn": newer.Ref(), "contextKind": "file", "value": "main.go"})
	item("context", "Reference URL", values.Map{"pane": pane.Ref(), "contextKind": "url", "value": "https://example.test"})

	h := mountPanes(t, proto)
	h.selectRow("Workspace")
	h.key("l")
	tab := func(key, id string) values.Region {
		t.Helper()
		h.key(key)
		page, _ := h.screen.Top().Page().FocusedLeaf()
		return workspaceRegion(t, page, id)
	}
	recent := tab("2", "recent")
	groups := recent.Nav().Groups()
	if len(groups) != 3 || groups[0].Header().Ref() != newer.Ref() || groups[1].Header().Ref() != older.Ref() || groups[2].Label != "Other pane items" {
		t.Fatalf("recent feed groups: %v", groups)
	}
	rows := recent.Nav().VisibleItems().Items()
	for _, ref := range []values.Ref{firstDoc.Ref(), latestDoc.Ref()} {
		if !slices.ContainsFunc(rows, func(rec values.Record) bool { return rec.Ref() == ref }) {
			t.Fatalf("recent feed misses %s", ref)
		}
	}
	if !strings.Contains(h.frame.String(), "Latest turn") || !strings.Contains(h.frame.String(), "Other pane items") {
		t.Fatal("missing rendered recent headers")
	}

	turns := tab("3", "turns")
	if turns.ViewKey() != "cards" {
		t.Fatal(turns.ViewKey())
	}
	requireWorkspaceGroup(t, turns, "Turns (Recent → Oldest)", "Latest turn", "First turn")
	for _, token := range []string{"Build UI", "Implemented the workspace", "test-provider", "test-model"} {
		if !strings.Contains(h.frame.String(), token) {
			t.Fatalf("Turn Summaries missing %q:\n%s", token, h.frame.String())
		}
	}
	h.key("T")
	page, _ := h.screen.Top().Page().FocusedLeaf()
	turns = workspaceRegion(t, page, "turns")
	if turns.ViewKey() != "cards" {
		setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "panes.turnsGroupBy"})
		t.Fatalf("after T view=%s, setting=%s", turns.ViewKey(), setting.Field("value").DisplayText())
	}
	requireWorkspaceGroup(t, turns, "Build UI", "Latest turn")
	requireWorkspaceGroup(t, turns, "Untagged", "First turn")
	h.key("T")
	page, _ = h.screen.Top().Page().FocusedLeaf()
	if view := workspaceRegion(t, page, "turns").ViewKey(); view != "cards" {
		t.Fatalf("second T view=%s", view)
	}

	jobs := tab("4", "jobs")
	requireWorkspaceGroup(t, jobs, "Subagent Panes", "Helper")
	requireWorkspaceGroup(t, jobs, "Subagent Runs", "Subagent execution")
	requireWorkspaceGroup(t, jobs, "Background Jobs", "Build job")
	requireWorkspaceGroup(t, jobs, "AI Runs", "Model run")
	requireWorkspaceGroup(t, jobs, "Services", "Preview server")
	artifacts := tab("5", "artifacts")
	requireWorkspaceGroup(t, artifacts, "Artifacts", "Build artifact")
	requireWorkspaceGroup(t, artifacts, "Documents", "Latest result", "Earlier result")
	requireWorkspaceGroup(t, artifacts, "Pages", "Result page")
	requireWorkspaceGroup(t, artifacts, "Attachments", "Build attachment")
	requireWorkspaceGroup(t, artifacts, "Files", "Source file")
	context := tab("6", "context")
	requireWorkspaceGroup(t, context, "file", "Source file")
	requireWorkspaceGroup(t, context, "url", "Reference URL")

	recent = tab("2", "recent")
	for i := 0; i < recent.Nav().VisibleItems().Len(); i++ {
		page, _ = h.screen.Top().Page().FocusedLeaf()
		selected, _ := workspaceRegion(t, page, "recent").Selected()
		if selected.Ref() == latestDoc.Ref() {
			break
		}
		h.key("j")
	}
	page, _ = h.screen.Top().Page().FocusedLeaf()
	if selected, _ := workspaceRegion(t, page, "recent").Selected(); selected.Ref() != latestDoc.Ref() {
		t.Fatal("could not select recent document")
	}
	h.key("enter")
	if got := h.focusPage().Route(); got.Ref == nil || *got.Ref != latestDoc.Ref() || h.screen.Tabs().Len() != 1 || h.region("focus").InnerTabs().Len() != 2 {
		t.Fatalf("recent document opened in wrong host: %s, top tabs %d, inner tabs %d", got.Key(), h.screen.Tabs().Len(), h.region("focus").InnerTabs().Len())
	}
}

func TestPanesWorkspaceShellPreservesSelectedTabOnLoad(t *testing.T) {
	t.Parallel()
	proto, _ := openAsyncPrototype(t)
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Shell workspace", "runStatus": "running"})
	shell, err := proto.UI().OpenShell(pane.Route("pane-workspace"))
	if err != nil {
		t.Fatal(err)
	}
	workspace := workspaceRegion(t, shell, "workspace")
	if !shell.IsLoading() || workspace.InnerTabs().Len() != 6 {
		t.Fatal("workspace shell did not mount all six tabs")
	}
	for _, tab := range workspace.InnerTabs().Pages() {
		if !tab.IsLoading() {
			t.Fatalf("shell eagerly loaded %s", tab.Route().View)
		}
	}
	shell = shell.UpdateRegion(workspace.ID(), func(region values.Region) values.Region { return region.SelectInnerTab(4) })
	screen := settleAsync(t, proto, proto.UI().Mount(shell), values.LayoutEvent{})
	loaded := workspaceRegion(t, screen.Top().Page(), "workspace").InnerTabs()
	active, ok := loaded.ActivePage()
	if !ok || loaded.Active() != 4 || active.IsLoading() || active.Route().View != "pane-artifacts" {
		t.Fatalf("hydrated workspace selected index %d on %s", loaded.Active(), active.Route().View)
	}
}

func TestPanesUnreadCollapsedRowShowsLivePaneNotShow(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	doc := createPortalRecord(t, proto, "document", values.Map{"title": "Unread doc", "body": "hello"})
	if _, err := proto.Records().RelateEdge(f.build.Ref(), data.RelCreated, doc.Ref(), ""); err != nil {
		t.Fatal(err)
	}
	h := mountPanes(t, proto)
	nav := h.region("nav")
	selected, ok := nav.Selected()
	if !ok || !values.IsCollapsedGroupRow(selected) {
		for i := 0; i < nav.Nav().VisibleItems().Len(); i++ {
			if cur, has := h.region("nav").Selected(); has && values.IsCollapsedGroupRow(cur) {
				selected, ok = cur, true
				break
			}
			h.key("j")
		}
	}
	if !ok || !values.IsCollapsedGroupRow(selected) {
		t.Fatalf("expected collapsed unread pane row in Live Panes nav")
	}
	got := h.focusPage().Route()
	if got.View != "pane-workspace" || got.Ref == nil || *got.Ref != f.build.Ref() {
		t.Fatalf("focus on collapsed unread pane row opened %+v, want pane-workspace for %s (never show)", got, f.build.Ref())
	}
}
