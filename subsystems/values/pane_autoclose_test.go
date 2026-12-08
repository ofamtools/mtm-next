package values

import (
	"slices"
	"testing"
)

func TestCloseExitedPaneAcrossTabs(t *testing.T) {
	ref := Ref{Kind: "pane", ID: "ended"}
	terminal := NewPage(PageSpec{Route: Route{View: "terminal", Ref: &ref}})
	embedded := NewPage(PageSpec{
		Route:   Route{View: "custom"},
		Regions: []Region{NewRegion(RegionSpec{ID: "embedded", PaneID: ref.ID})},
	})
	home := NewPage(PageSpec{
		Route:   Route{View: "home", Ref: &ref},
		Regions: []Region{NewRegion(RegionSpec{ID: "home-main"})},
	}).withDefaultFocus()
	host := NewRegion(RegionSpec{ID: "tabs", InnerTabs: true})
	host = host.activateInnerTab(NewTabBar([]Page{home, terminal, embedded}, 1))
	portal := NewPage(PageSpec{Route: Route{View: "portal"}, Regions: []Region{host}})
	screen := NewScreen(portal, "", Size{}).OpenTab(terminal).
		OpenTab(NewPage(PageSpec{Route: Route{View: "screen", Ref: &ref}}))

	next, closed := screen.CloseExitedPane(ref.ID)
	if !closed || next.Tabs().Len() != 1 || next.ActiveRoute().View != "portal" {
		t.Fatalf("closed=%t, %d tabs, active route %s", closed, next.Tabs().Len(), next.ActiveRoute().View)
	}
	updated, _ := next.Top().Page().RegionByID(host.ID())
	if updated.InnerTabs().Len() != 1 {
		t.Fatalf("got %d inner tabs, want only Home", updated.InnerTabs().Len())
	}
	if page, leaf := next.Top().Page().FocusedLeaf(); page.Route().Key() != home.Route().Key() || leaf.ID() != "home-main" {
		t.Fatalf("closed terminal stranded focus on %q in %s", leaf.ID(), page.Route().Key())
	}
	prior, _ := screen.Tabs().Pages()[0].RegionByID(host.ID())
	if screen.Tabs().Len() != 3 || prior.InnerTabs().Len() != 3 {
		t.Fatal("closing panes mutated the original Screen")
	}
	if _, closed := next.CloseExitedPane(ref.ID); closed {
		t.Fatal("a second exit closed another tab")
	}
}

func TestCloseExitedPanePreservesSoleTerminal(t *testing.T) {
	ref := Ref{Kind: "pane", ID: "ended"}
	screen := NewScreen(NewPage(PageSpec{Route: Route{View: "terminal", Ref: &ref}}), "", Size{})
	next, closed := screen.CloseExitedPane(ref.ID)
	if closed || next.Tabs().Len() != 1 || next.ActiveRoute().Key() != screen.ActiveRoute().Key() {
		t.Fatalf("closed=%t, %d tabs, active route=%s", closed, next.Tabs().Len(), next.ActiveRoute().Key())
	}
}

func TestCloseExitedPaneClearsPortalCheckedTarget(t *testing.T) {
	ended := Ref{Kind: "pane", ID: "ended"}
	surviving := Ref{Kind: "pane", ID: "live"}
	project := Ref{Kind: "project", ID: "scope"}
	targets := []Ref{ended, surviving}
	overview := NewPage(PageSpec{
		Route:   Route{View: "portal_panes", Ref: &project},
		Regions: []Region{NewRegion(RegionSpec{ID: "targets", ViewParams: Map{"multiSelect": true}})},
	}).precheckRegions(targets)
	terminal := NewPage(PageSpec{Route: Route{View: "terminal", Ref: &ended}})
	terminal.tabSubject = ended
	live := NewPage(PageSpec{Route: Route{View: "terminal", Ref: &surviving}})
	live.tabSubject = surviving
	host := NewRegion(RegionSpec{ID: "tabs", InnerTabs: true})
	host.projectRef, host.targetPanes = project, targets
	host.projectTargetPanes = map[Ref][]Ref{project: targets}
	host = host.activateInnerTab(NewTabBar([]Page{overview, terminal, live}, 2))
	screen := NewScreen(NewPage(PageSpec{Regions: []Region{host}}), "", Size{})

	next, closed := screen.CloseExitedPane(ended.ID)
	updated, _ := next.Top().Page().RegionByID(host.ID())
	if !closed || updated.InnerTabs().Active() != 1 || !slices.Equal(updated.TargetPanes(), []Ref{surviving}) ||
		!slices.Equal(updated.projectTargetPanes[project], []Ref{surviving}) {
		t.Fatalf("closed=%t, active=%d, targets=%v, saved=%v", closed, updated.InnerTabs().Active(), updated.TargetPanes(), updated.projectTargetPanes[project])
	}
	oldNav := screen.Top().Page().Regions()[0].InnerTabs().Pages()[0].Regions()[0].Nav()
	newNav := updated.InnerTabs().Pages()[0].Regions()[0].Nav()
	if !oldNav.IsChecked(ended) || newNav.IsChecked(ended) || !newNav.IsChecked(surviving) {
		t.Fatal("checked targets did not update only on the new Screen")
	}
}
