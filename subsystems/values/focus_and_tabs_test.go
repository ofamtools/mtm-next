package values

import "testing"

func TestPageFocusTraversalSkipsNonFocusableRegions(t *testing.T) {
	t.Parallel()

	catalog := NewRegion(RegionSpec{ID: "catalog", Kind: RegionList})
	inspector := NewRegion(RegionSpec{ID: "inspector", Kind: RegionDetail})
	preview := NewRegion(RegionSpec{ID: "preview", Kind: RegionDetail, NonFocusable: true})

	if !catalog.Focusable() || !inspector.Focusable() || preview.Focusable() {
		t.Fatalf("focusable flags = catalog:%v inspector:%v preview:%v", catalog.Focusable(), inspector.Focusable(), preview.Focusable())
	}

	page := NewPage(PageSpec{
		ID:      "builder",
		Regions: []Region{catalog, inspector, preview},
	}).withDefaultFocus()
	if got := page.FocusID(); got != "catalog" {
		t.Fatalf("initial focus = %q, want catalog", got)
	}

	// Forward Tab cycles strictly catalog -> inspector -> catalog, never preview.
	page = page.FocusNextRegion()
	if got := page.FocusID(); got != "inspector" {
		t.Fatalf("after 1st tab: focus = %q, want inspector", got)
	}
	page = page.FocusNextRegion()
	if got := page.FocusID(); got != "catalog" {
		t.Fatalf("after 2nd tab: focus = %q, want catalog (skipping preview)", got)
	}

	// Shift+Tab cycles strictly catalog -> inspector -> catalog, never preview.
	page = page.FocusPrevRegion()
	if got := page.FocusID(); got != "inspector" {
		t.Fatalf("after 1st shift+tab: focus = %q, want inspector (skipping preview)", got)
	}
	page = page.FocusPrevRegion()
	if got := page.FocusID(); got != "catalog" {
		t.Fatalf("after 2nd shift+tab: focus = %q, want catalog", got)
	}

	// focusEdge(1) and focusEdge(-1) land strictly on focusable edges.
	if got := page.focusEdge(1).FocusID(); got != "catalog" {
		t.Fatalf("focusEdge(+1) = %q, want catalog", got)
	}
	if got := page.focusEdge(-1).FocusID(); got != "inspector" {
		t.Fatalf("focusEdge(-1) = %q, want inspector", got)
	}

	// Spatial FocusNeighbor skips preview even when preview sits to the right.
	layout := NewLayout(map[string]Rect{
		"catalog":   {X: 0, Y: 0, W: 30, H: 20},
		"inspector": {X: 30, Y: 0, W: 30, H: 20},
		"preview":   {X: 60, Y: 0, W: 40, H: 20},
	})
	page = page.Focus("inspector")
	if got := page.FocusNeighbor(layout, DirRight).FocusID(); got != "inspector" {
		t.Fatalf("spatial DirRight from inspector landed on %q, want inspector (preview skipped)", got)
	}
	if got := page.FocusNeighbor(layout, DirLeft).FocusID(); got != "catalog" {
		t.Fatalf("spatial DirLeft from inspector = %q, want catalog", got)
	}

	// Unmeasured linear fallback skips non-focusable regions in the middle too.
	middle := NewPage(PageSpec{
		ID:      "middle",
		Regions: []Region{catalog, preview, inspector},
		FocusID: "catalog",
	})
	if got := middle.FocusNeighbor(Layout{}, DirRight).FocusID(); got != "inspector" {
		t.Fatalf("linear DirRight across preview = %q, want inspector", got)
	}
	if got := middle.Focus("inspector").FocusNeighbor(Layout{}, DirLeft).FocusID(); got != "catalog" {
		t.Fatalf("linear DirLeft across preview = %q, want catalog", got)
	}

	// Leading non-focusable region is skipped by withDefaultFocus and FocusedRegion.
	leading := NewPage(PageSpec{
		ID:      "leading",
		Regions: []Region{preview, catalog, inspector},
		FocusID: "preview",
	})
	if focused, ok := leading.FocusedRegion(); !ok || focused.ID() != "catalog" {
		t.Fatalf("FocusedRegion on non-focusable FocusID = %q (%v), want catalog", focused.ID(), ok)
	}
	if got := leading.withDefaultFocus().FocusID(); got != "catalog" {
		t.Fatalf("withDefaultFocus on non-focusable FocusID = %q, want catalog", got)
	}
}

func TestRegionSelectInnerTab(t *testing.T) {
	t.Parallel()

	tab0 := NewPage(PageSpec{
		ID:    "layout",
		Route: Route{View: "builder_layout"},
		Regions: []Region{
			NewRegion(RegionSpec{ID: "preview", Kind: RegionDetail, NonFocusable: true}),
			NewRegion(RegionSpec{ID: "layout_fields", Kind: RegionList}),
		},
	})
	tab1 := NewPage(PageSpec{
		ID:      "style",
		Route:   Route{View: "builder_style"},
		Regions: []Region{NewRegion(RegionSpec{ID: "style_fields", Kind: RegionList})},
	})
	tab2 := NewPage(PageSpec{
		ID:      "data",
		Route:   Route{View: "builder_data"},
		Regions: []Region{NewRegion(RegionSpec{ID: "data_fields", Kind: RegionList})},
	})

	host := NewRegion(RegionSpec{ID: "inspector", Kind: RegionDetail, InnerTabs: true})
	host = host.activateInnerTab(NewTabBar([]Page{tab0, tab1, tab2}, 0))
	sidebar := NewRegion(RegionSpec{ID: "catalog", Kind: RegionList, TabTarget: "inspector"})
	root := NewPage(PageSpec{
		ID:      "builder",
		Regions: []Region{sidebar, host},
		FocusID: "inspector",
	})
	screen := NewScreen(root, "", Size{Width: 100, Height: 30})

	findSelectCap := func(s Screen) Capability {
		for _, capOwner := range s.Top().Page().FocusedPath() {
			for _, cap := range capOwner.Capabilities() {
				if cap.Name == "region.selectInnerTab" {
					return cap
				}
			}
		}
		t.Fatal("missing region.selectInnerTab capability")
		return Capability{}
	}

	// Jump directly by 0-based index 0..N-1.
	for _, wantIdx := range []int{2, 1, 0} {
		rs := findSelectCap(screen).Apply(NewRunState(screen, nil), Args{"index": wantIdx})
		if rs.Err() != nil {
			t.Fatalf("selectInnerTab index=%d err=%v", wantIdx, rs.Err())
		}
		screen = rs.Screen()
		gotHost, _ := screen.Top().Page().RegionByID("inspector")
		if got := gotHost.InnerTabs().Active(); got != wantIdx {
			t.Fatalf("active inner tab = %d, want %d", got, wantIdx)
		}
		activePage, ok := gotHost.InnerTabs().ActivePage()
		if !ok {
			t.Fatalf("missing active page for index %d", wantIdx)
		}
		if wantIdx == 0 && activePage.FocusID() != "layout_fields" {
			t.Fatalf("tab 0 focus = %q, want layout_fields (non-focusable preview skipped)", activePage.FocusID())
		}
		if wantIdx == 1 && activePage.FocusID() != "style_fields" {
			t.Fatalf("tab 1 focus = %q, want style_fields", activePage.FocusID())
		}
		if wantIdx == 2 && activePage.FocusID() != "data_fields" {
			t.Fatalf("tab 2 focus = %q, want data_fields", activePage.FocusID())
		}
	}

	// Jump by id (matching page ID and route view).
	rs := findSelectCap(screen).Apply(NewRunState(screen, nil), Args{"id": "style"})
	if rs.Err() != nil {
		t.Fatalf("selectInnerTab id=style err=%v", rs.Err())
	}
	screen = rs.Screen()
	if gotHost, _ := screen.Top().Page().RegionByID("inspector"); gotHost.InnerTabs().Active() != 1 {
		t.Fatalf("select by page id: active = %d, want 1", gotHost.InnerTabs().Active())
	}

	rs = findSelectCap(screen).Apply(NewRunState(screen, nil), Args{"id": "builder_data"})
	if rs.Err() != nil {
		t.Fatalf("selectInnerTab id=builder_data err=%v", rs.Err())
	}
	screen = rs.Screen()
	if gotHost, _ := screen.Top().Page().RegionByID("inspector"); gotHost.InnerTabs().Active() != 2 {
		t.Fatalf("select by route view: active = %d, want 2", gotHost.InnerTabs().Active())
	}

	// Out-of-bounds indices and unknown IDs are safe no-ops without erroring.
	for _, args := range []Args{{"index": -1}, {"index": 3}, {"index": 99}, {"id": "missing"}, {}} {
		rs := findSelectCap(screen).Apply(NewRunState(screen, nil), args)
		if rs.Err() != nil {
			t.Fatalf("selectInnerTab %v returned error: %v", args, rs.Err())
		}
		if gotHost, _ := rs.Screen().Top().Page().RegionByID("inspector"); gotHost.InnerTabs().Active() != 2 {
			t.Fatalf("out-of-bounds %v changed active tab to %d, want 2", args, gotHost.InnerTabs().Active())
		}
	}

	// Invoking from a sibling region with TabTarget also targets the host.
	sidebarScreen := screen.withTop(screen.Top().Page().Focus("catalog"))
	rs = findSelectCap(sidebarScreen).Apply(NewRunState(sidebarScreen, nil), Args{"index": 0})
	if rs.Err() != nil {
		t.Fatalf("sidebar selectInnerTab err=%v", rs.Err())
	}
	if gotHost, _ := rs.Screen().Top().Page().RegionByID("inspector"); gotHost.InnerTabs().Active() != 0 {
		t.Fatalf("sidebar selectInnerTab active = %d, want 0", gotHost.InnerTabs().Active())
	}
}
