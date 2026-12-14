package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestBuilderSuiteEightTabStudioDefaultActivePages(t *testing.T) {
	t.Parallel()
	p, _ := openConfiguredPrototype(t, t.TempDir())
	origin := mountPickerOrigin(t, p)

	// Open Builder Studio via the global g D binding (route.open -> designer.open).
	s := listKeys(t, p, origin, "g", "D")
	page := s.Top().Page()
	hostID := page.InnerTabHostID()
	if hostID == "" {
		t.Fatal("designer page missing inner tab host")
	}
	host, ok := page.RegionByID(hostID)
	if !ok {
		t.Fatalf("inner tab host %q not found", hostID)
	}
	tabs := host.InnerTabs()
	wantTitles := []string{"Pages", "Views", "Scopes", "Templates", "Verbs", "Bindings", "Nouns", "Records"}
	if tabs.Len() != len(wantTitles) {
		t.Fatalf("inner tab count = %d, want %d", tabs.Len(), len(wantTitles))
	}
	if tabs.Active() != 0 {
		t.Fatalf("default active Studio inner tab = %d, want 0 (Pages)", tabs.Active())
	}
	for i, want := range wantTitles {
		if got := tabs.Pages()[i].Title(); got != want {
			t.Errorf("tab[%d].Title() = %q, want %q", i, got, want)
		}
	}

	// Numeric keys 1..8 switch tabs cleanly.
	s = listKeys(t, p, s, "5")
	host, _ = s.Top().Page().RegionByID(hostID)
	if host.InnerTabs().Active() != 4 {
		t.Fatalf("after pressing 5, active tab = %d, want 4 (Verbs)", host.InnerTabs().Active())
	}
	s = listKeys(t, p, s, "1")
	host, _ = s.Top().Page().RegionByID(hostID)
	if host.InnerTabs().Active() != 0 {
		t.Fatalf("after pressing 1, active tab = %d, want 0 (Pages)", host.InnerTabs().Active())
	}

	// Shift+Tab (or Tab twice) focuses the right-hand Visual Layout Canvas
	// (mode=studio-canvas) so keyboard s/h/j/k/l/b/n/enter work directly.
	activeRegionMode := func(page values.Page) string {
		r, ok := page.FocusedRegion()
		if !ok {
			return ""
		}
		if child, ok := r.InnerTabs().ActivePage(); ok {
			if cr, ok := child.FocusedRegion(); ok {
				return cr.LocalMode()
			}
		}
		return r.LocalMode()
	}
	s = listKeys(t, p, s, "shift+tab")
	if got := activeRegionMode(s.Top().Page()); got != "studio-canvas" {
		t.Fatalf("after shift+tab, focused region mode = %q, want studio-canvas", got)
	}
	s = listKeys(t, p, s, "s")
	if c, ok := subsystems.StudioCanvasSnapshot(s.Top().Page()); !ok || !c.InSplitPreview() {
		t.Fatalf("pressing s on focused canvas did not enter split preview: ok=%v split=%+v", ok, c.SplitPreview)
	}
	s = listKeys(t, p, s, "esc")
	// Default preview mode is single unified view (no duplicated canvas-and-sample stack);
	// pressing w toggles between wireframe and unified live canvas cleanly.
	previewRegion, ok := s.Top().Page().RegionByID(s.Top().Page().ID() + "/preview")
	if !ok {
		t.Fatal("preview region not found")
	}
	if pnode, _ := previewRegion.ViewParams()["previewNode"].(map[string]any); pnode != nil {
		if id, _ := pnode["id"].(string); id == "studio-preview/canvas-and-sample" {
			t.Fatalf("default canvasPreviewMode should be unified, got stacked %q", id)
		}
	}
	if wf, _ := previewRegion.ViewParams()["canvasWireframe"].(bool); wf {
		t.Fatal("expected unified live view by default, got wireframe=true")
	}
	s = listKeys(t, p, s, "w")
	previewRegion, _ = s.Top().Page().RegionByID(s.Top().Page().ID() + "/preview")
	if wf, _ := previewRegion.ViewParams()["canvasWireframe"].(bool); !wf {
		t.Fatal("pressing w did not toggle canvas to wireframe view")
	}
	s = listKeys(t, p, s, "w", "tab")
	if got := activeRegionMode(s.Top().Page()); got != "studio-catalog" {
		t.Fatalf("after tab from canvas, focused region mode = %q, want studio-catalog", got)
	}

	// Pressing n directly in studio-catalog must stage a brand-new blank page
	// (1 single 100% box, NEVER shadowed by list.nextMatch!).
	s = listKeys(t, p, s, "n")
	c, ok := subsystems.StudioCanvasSnapshot(s.Top().Page())
	if !ok {
		t.Fatal("pressing n in studio-catalog did not stage a new blank canvas")
	}
	if leaves := c.LeafPaths(); len(leaves) != 1 {
		t.Fatalf("new blank page from pressing n has %d regions, want 1 single blank box", len(leaves))
	}
	if !strings.Contains(c.DraftRef.ID, "new-page") && c.DraftRef.Kind != "page" {
		t.Fatalf("new blank page draft ref = %s, want new page record", c.DraftRef)
	}

	// Pressing n in studio-catalog stages a new blank page AND auto-focuses the right Canvas,
	// so s / + / - / enter flows immediately with zero Shift+Tab required!
	if got := activeRegionMode(s.Top().Page()); got != "studio-canvas" {
		t.Fatalf("after pressing n for blank page, focused region mode = %q, want studio-canvas", got)
	}
	s = listKeys(t, p, s, "s", "+", "+")
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if c.SplitPreview == nil || c.SplitPreview.EffectiveCount() != 4 {
		t.Fatalf("after s + +, split count = %+v, want 4", c.SplitPreview)
	}
	s = listKeys(t, p, s, "-", "-", "-")
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if c.SplitPreview == nil || c.SplitPreview.EffectiveCount() != 2 {
		t.Fatalf("after - - -, split count should clamp at min 2, got %+v", c.SplitPreview)
	}
	s = listKeys(t, p, s, "=", "enter")
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if leaves := c.LeafPaths(); len(leaves) != 3 {
		t.Fatalf("after = and enter, expected 3 applied columns, got %d", len(leaves))
	}
}

func TestBuilderSuiteVisualCanvasSplitResizeBorderAssignSyncAndUndoRedo(t *testing.T) {
	t.Parallel()
	p, _ := openConfiguredPrototype(t, t.TempDir())
	s := commandCollection(t, p, mountPickerOrigin(t, p), "designer.open", nil)

	// Stage a blank page inside the Studio sandbox.
	s = commandCollection(t, p, s, "designer.new", values.Args{
		"kind":  "page",
		"id":    "canvas_blank",
		"title": "Canvas Blank",
	})

	// 1. Cycle split preview -> vertical 50/50, adjust to 45/55, verify preview renders ghost split.
	s = commandCollection(t, p, s, "canvas.cycleSplit", nil)
	c, ok := subsystems.StudioCanvasSnapshot(s.Top().Page())
	if !ok || !c.InSplitPreview() || c.SplitPreview.Direction != values.LayoutDirVertical || c.SplitPreview.Ratio != 50 {
		t.Fatalf("after cycleSplit: ok=%v preview=%+v", ok, c.SplitPreview)
	}
	s = commandCollection(t, p, s, "canvas.adjustSplit", values.Args{"delta": -5})
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if !c.InSplitPreview() || c.SplitPreview.Ratio != 45 {
		t.Fatalf("after adjustSplit -5: ratio=%+v, want 45", c.SplitPreview)
	}
	if out := designText(t, p, s); !strings.Contains(out, "Split vertical: 45%") {
		t.Fatalf("ghost split overlay missing 45%%:\n%s", out)
	}

	// Cancel split leaves single region untouched.
	s = commandCollection(t, p, s, "canvas.cancelSplit", nil)
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if c.InSplitPreview() || len(c.LeafPaths()) != 1 {
		t.Fatalf("cancelSplit left preview=%v leaves=%d", c.InSplitPreview(), len(c.LeafPaths()))
	}

	// Re-open vertical split at 45/55 and apply -> 2 focusable columns [45, 55].
	s = commandCollection(t, p, s, "canvas.cycleSplit", nil)
	s = commandCollection(t, p, s, "canvas.adjustSplit", values.Args{"delta": -5})
	s = commandCollection(t, p, s, "canvas.applySplit", nil)
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if c.InSplitPreview() || len(c.Root.Children) != 2 || c.Root.Children[0].Pct != 45 || c.Root.Children[1].Pct != 55 {
		t.Fatalf("after applySplit: root=%+v", c.Root)
	}

	// 2. Focus second column and split again -> 3 flattened columns summing to 100%.
	s = commandCollection(t, p, s, "canvas.nextRegion", nil)
	s = commandCollection(t, p, s, "canvas.cycleSplit", nil)
	s = commandCollection(t, p, s, "canvas.applySplit", nil)
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if len(c.Root.Children) != 3 {
		t.Fatalf("expected 3 columns, got %d", len(c.Root.Children))
	}
	colPcts := func(c values.LayoutCanvas) []int {
		return []int{c.Root.Children[0].Pct, c.Root.Children[1].Pct, c.Root.Children[2].Pct}
	}
	beforeResize := colPcts(c)
	if !slices.Equal(c.FocusedPath(), []int{1}) {
		t.Fatalf("expected focus on middle column [1], got %v", c.FocusedPath())
	}

	// 3. Trailing edge resize (right) adjusts middle vs right column; leading edge (left) adjusts middle vs left column.
	s = commandCollection(t, p, s, "canvas.resizeEdge", values.Args{"edge": "right", "delta": 5})
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	wantTrailing := []int{beforeResize[0], beforeResize[1] + 5, beforeResize[2] - 5}
	if got := colPcts(c); !slices.Equal(got, wantTrailing) {
		t.Fatalf("trailing resize +5 = %v, want %v", got, wantTrailing)
	}
	s = commandCollection(t, p, s, "canvas.resizeEdge", values.Args{"edge": "left", "delta": 5})
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	wantLeading := []int{wantTrailing[0] - 5, wantTrailing[1] + 5, wantTrailing[2]}
	if got := colPcts(c); !slices.Equal(got, wantLeading) {
		t.Fatalf("leading resize +5 = %v, want %v", got, wantLeading)
	}

	// 4. Toggle border -> focused middle region becomes borderless and renders badge.
	s = commandCollection(t, p, s, "canvas.toggleBorder", nil)
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if leaf, ok := c.FocusedNode(); !ok || leaf.Border != values.LayoutBorderNone {
		t.Fatalf("toggleBorder did not set border=none: %+v", leaf)
	}
	if out := designText(t, p, s); !strings.Contains(out, "▸ Region 2") || !strings.Contains(out, "Border none on Region 2") {
		t.Fatalf("visual canvas output missing borderless focus bar:\n%s", out)
	}

	// 5. Assign view programmatically AND via generic ui.pick overlay (zero bespoke modals).
	s = commandCollection(t, p, s, "canvas.assignView", values.Args{"viewKey": "table", "title": "Tasks Col"})
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if leaf, ok := c.FocusedNode(); !ok || leaf.ViewKey != "table" || leaf.Title != "Tasks Col" {
		t.Fatalf("assignView programmatic failed: %+v", leaf)
	}

	// Move to first region and invoke canvas.assignView with no args -> opens generic modal.picker.
	s = commandCollection(t, p, s, "canvas.prevRegion", nil)
	s = commandCollection(t, p, s, "canvas.assignView", nil)
	if s.Top().Z() == 0 || s.Top().Page().Route().View != "modal.picker" {
		t.Fatalf("canvas.assignView without args should push generic modal.picker, got Z=%d view=%q", s.Top().Z(), s.Top().Page().Route().View)
	}
	// Select "Table" (index 5 after the 5 content primitives at the top of the picker) -> assigns viewKey:"table".
	s = listKeys(t, p, s, "j", "j", "j", "j", "j", "enter")
	if s.Top().Z() != 0 {
		t.Fatalf("picker overlay stayed open after enter: Z=%d", s.Top().Z())
	}
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if leaf, ok := c.FocusedNode(); !ok || leaf.ViewKey != "table" {
		t.Fatalf("generic picker assignView did not set viewKey=table: %+v", leaf)
	}

	// 6. Verify canvas edits synced into *studioSandbox (visible in code JSON + live preview) and Undo/Redo work.
	s = commandCollection(t, p, s, "designer.panel", values.Args{"view": "code"})
	if out := designText(t, p, s); !strings.Contains(out, `"layoutTree"`) || !strings.Contains(out, `"border": "none"`) || !strings.Contains(out, "Tasks Col") {
		t.Fatalf("Inspector code JSON / preview missing synced canvas state:\n%s", out)
	}
	s = commandCollection(t, p, s, "designer.undo", nil)
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if leaf, _ := c.FocusedNode(); leaf.ViewKey == "table" {
		t.Fatalf("designer.undo did not revert first region viewKey assignment: %+v", leaf)
	}
	s = commandCollection(t, p, s, "designer.redo", nil)
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if leaf, _ := c.FocusedNode(); leaf.ViewKey != "table" {
		t.Fatalf("designer.redo did not restore first region viewKey assignment: %+v", leaf)
	}

	// 7. Remove region collapses 3 columns back to 2 summing to 100%.
	s = commandCollection(t, p, s, "canvas.removeRegion", nil)
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	if len(c.Root.Children) != 2 || c.Root.Children[0].Pct+c.Root.Children[1].Pct != 100 {
		t.Fatalf("removeRegion failed: %+v", c.Root.Children)
	}

	// 8. Opt-out setting designer.visualCanvas=false disables visual canvas overlay in Studio Preview.
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "designer.visualCanvas"}), "value", false)
	s = commandCollection(t, p, s, "designer.refresh", nil)
	if out := designText(t, p, s); strings.Contains(out, "min:20") || strings.Contains(out, "▸ Region 2") {
		t.Fatalf("designer.visualCanvas=false still rendered visual canvas:\n%s", out)
	}
}

func TestBuilderSuiteResponsiveMinWidthRollover(t *testing.T) {
	t.Parallel()
	p, _ := openConfiguredPrototype(t, t.TempDir())
	s := commandCollection(t, p, mountPickerOrigin(t, p), "designer.open", nil)
	s = commandCollection(t, p, s, "designer.new", values.Args{"kind": "page", "id": "responsive_cols", "title": "Responsive"})

	// Build 3 asymmetric columns (30/40/30) each with minWidth: 30.
	s = commandCollection(t, p, s, "canvas.cycleSplit", nil)
	s = commandCollection(t, p, s, "canvas.adjustSplit", values.Args{"ratio": 30})
	s = commandCollection(t, p, s, "canvas.applySplit", nil)
	s = commandCollection(t, p, s, "canvas.setMinWidth", values.Args{"minWidth": 30})

	s = commandCollection(t, p, s, "canvas.nextRegion", nil)
	s = commandCollection(t, p, s, "canvas.cycleSplit", nil)
	s = commandCollection(t, p, s, "canvas.adjustSplit", values.Args{"ratio": 57}) // ~40 / 30 of remaining 70
	s = commandCollection(t, p, s, "canvas.applySplit", nil)
	s = commandCollection(t, p, s, "canvas.setMinWidth", values.Args{"minWidth": 30})

	s = commandCollection(t, p, s, "canvas.nextRegion", nil)
	s = commandCollection(t, p, s, "canvas.setMinWidth", values.Args{"minWidth": 30})

	canvas, ok := subsystems.StudioCanvasSnapshot(s.Top().Page())
	if !ok || len(canvas.Root.Children) != 3 {
		t.Fatalf("expected 3-column canvas, got ok=%v root=%+v", ok, canvas.Root)
	}

	// At width 110 (30+30+30+2 gaps = 92 <= 110): single side-by-side HStack row.
	wide := ui.ProjectLayoutCanvas("resp", canvas, 110, 1)
	wideRoot := wide.Children[0]
	if string(wideRoot.Kind) != "hstack" || len(wideRoot.Children) != 3 {
		t.Fatalf("width=110 expected single HStack of 3 columns, got kind=%q children=%d", wideRoot.Kind, len(wideRoot.Children))
	}
	if wideRoot.Facts["rolledOver"] == true {
		t.Fatalf("width=110 unexpectedly rolled over: %+v", wideRoot.Facts)
	}

	// At width 70 (30+1+30 = 61 <= 70, +1+30 = 92 > 70): rolls 3rd column onto row 2!
	narrow := ui.ProjectLayoutCanvas("resp", canvas, 70, 1)
	narrowRoot := narrow.Children[0]
	if string(narrowRoot.Kind) != "vstack" || narrowRoot.Facts["rolledOver"] != true || narrowRoot.Facts["rowCount"] != 2 {
		t.Fatalf("width=70 expected rolled-over VStack with 2 rows, got kind=%q facts=%+v", narrowRoot.Kind, narrowRoot.Facts)
	}
	if len(narrowRoot.Children) != 2 || len(narrowRoot.Children[0].Children) != 2 || len(narrowRoot.Children[1].Children) != 1 {
		t.Fatalf("width=70 row packing = [%d, %d], want [2, 1]", len(narrowRoot.Children[0].Children), len(narrowRoot.Children[1].Children))
	}
}

func TestBuilderSuitePolymorphicCardAndChipKindOverloadingAndOptOut(t *testing.T) {
	t.Parallel()
	p, tasks := openConfiguredPrototype(t, t.TempDir())
	note, err := p.Records().Create("note", values.Map{"title": "Architecture Note"})
	if err != nil {
		t.Fatal(err)
	}

	// Define a custom task card template and register a forKind:"task" variant on view:record.card.
	if _, err := p.Config().Create("template", values.Map{
		"id":    "custom.task.card",
		"title": "Custom Task Card",
		"root":  values.Map{"leaf": "TASK-CARD :: {{title}}"},
	}); err != nil {
		t.Fatal(err)
	}
	cardView := mustLoad(t, p.Config(), values.Ref{Kind: "view", ID: "record.card"})
	mustSet(t, cardView, "variants", []any{
		values.Map{"forKind": "task", "templateRef": "custom.task.card"},
	})

	// Build a polymorphic cards page containing both a task and a note (zero caller changes!).
	renderCards := func() string {
		t.Helper()
		taskRec, err := p.Records().Load(tasks[0].Ref())
		if err != nil {
			t.Fatal(err)
		}
		noteRec, err := p.Records().Load(note.Ref())
		if err != nil {
			t.Fatal(err)
		}
		nav := values.NewNav("mixed", values.NewRecordSet([]values.Record{taskRec, noteRec}, p.Records().Reader()))
		page := values.NewPage(values.PageSpec{
			ID:       "poly_cards",
			Title:    "Poly Cards",
			Reader:   p.Records().Reader(),
			Settings: p.Config().Settings(),
			Regions: []values.Region{
				values.NewRegion(values.RegionSpec{
					ID:         "cards",
					Title:      "Cards",
					Kind:       values.RegionList,
					ViewKey:    "cards",
					Nav:        nav,
					ViewParams: values.Map{"reader": p.Config().Over(p.Records().Reader())},
				}),
			},
		})
		return designText(t, p, p.UI().Mount(page))
	}

	// With ui.customTemplates=true (default): task renders custom TASK-CARD while note uses default card.
	withCustom := renderCards()
	if !strings.Contains(withCustom, "TASK-CARD :: "+tasks[0].Title()) {
		t.Fatalf("task did not use custom polymorphic record.card template:\n%s", withCustom)
	}
	if strings.Contains(withCustom, "TASK-CARD :: Architecture Note") || !strings.Contains(withCustom, "Architecture Note") {
		t.Fatalf("note should keep default record.card template:\n%s", withCustom)
	}

	// Opt-out via setting:ui.customTemplates = false falls back cleanly to built-in card.
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "ui.customTemplates"}), "value", false)
	optedOut := renderCards()
	if strings.Contains(optedOut, "TASK-CARD ::") || !strings.Contains(optedOut, tasks[0].Title()) {
		t.Fatalf("ui.customTemplates=false did not opt out of custom task card:\n%s", optedOut)
	}
}

func TestBuilderSuiteCopyOnStartSideBySideSaveAndExplicitPromoteOverlay(t *testing.T) {
	t.Parallel()
	p, _ := openConfiguredPrototype(t, t.TempDir())
	originRef := values.Ref{Kind: "template", ID: "record.title"}
	origTitle := mustLoad(t, p.Config(), originRef).Title()

	s := commandCollection(t, p, mountPickerOrigin(t, p), "designer.open", values.Args{"definition": originRef})

	// 1. Copy-on-start: edit working copy and verify live original is untouched.
	s = commandCollection(t, p, s, "designer.copyDraft", nil)
	s = commandCollection(t, p, s, "designer.set", values.Args{"field": "title", "value": "Side-By-Side Copy"})
	if live := mustLoad(t, p.Config(), originRef); live.Title() != origTitle {
		t.Fatalf("copyDraft edit mutated live original: got %q, want %q", live.Title(), origTitle)
	}

	// 2. Side-by-side save persists the working copy while preserving the original untouched.
	s = commandCollection(t, p, s, "designer.save", nil)
	if live := mustLoad(t, p.Config(), originRef); live.Title() != origTitle {
		t.Fatalf("side-by-side save mutated live original: got %q, want %q", live.Title(), origTitle)
	}
	savedCopy := mustLoad(t, p.Config(), values.Ref{Kind: "template", ID: "record.title-draft"})
	if savedCopy.Title() != "Side-By-Side Copy" {
		t.Fatalf("side-by-side copy title = %q, want Side-By-Side Copy", savedCopy.Title())
	}

	// 3. Explicit Promote via confirm_promote overlay (g P) replaces the live original.
	s = commandCollection(t, p, s, "designer.select", values.Args{"definition": originRef})
	s = commandCollection(t, p, s, "designer.copyDraft", nil)
	s = commandCollection(t, p, s, "designer.set", values.Args{"field": "title", "value": "Explicitly Promoted Title"})
	if live := mustLoad(t, p.Config(), originRef); live.Title() != origTitle {
		t.Fatalf("live original mutated before explicit promote: %q", live.Title())
	}

	// Press g P to open confirm_promote overlay, choose "Promote live", and confirm.
	s = listKeys(t, p, s, "g", "P")
	if s.Top().Z() == 0 || s.Top().Page().Route().View != "confirm_promote" {
		t.Fatalf("g P did not open confirm_promote overlay: Z=%d view=%q", s.Top().Z(), s.Top().Page().Route().View)
	}
	s = prototypeKey(t, p, s, "down", "")
	s = prototypeKey(t, p, s, "enter", "")
	if s.Top().Z() != 0 {
		t.Fatalf("confirm_promote overlay did not close after confirm: Z=%d", s.Top().Z())
	}
	if live := mustLoad(t, p.Config(), originRef); live.Title() != "Explicitly Promoted Title" {
		t.Fatalf("live original after explicit promote = %q, want Explicitly Promoted Title", live.Title())
	}
}

func TestBuilderSuiteLineByLineContentPrimitivesKeyboardAndUndoRedo(t *testing.T) {
	t.Parallel()
	p, tasks := openConfiguredPrototype(t, t.TempDir())
	mustSet(t, tasks[0], "priority", "P1")
	mustSet(t, tasks[0], "workStatus", "active")

	// Open Studio (g D) -> press n to stage a brand-new blank page (auto-focused on Canvas).
	s := listKeys(t, p, mountPickerOrigin(t, p), "g", "D", "n")
	c, ok := subsystems.StudioCanvasSnapshot(s.Top().Page())
	if !ok || len(c.LeafPaths()) != 1 {
		t.Fatalf("expected 1-region blank canvas, got ok=%v leaves=%d", ok, len(c.LeafPaths()))
	}

	// 1. Press a -> opens generic modal.picker for content lines -> Enter picks "Label / Text" -> inline prompt -> type "Sprint Header" + Enter.
	s = listKeys(t, p, s, "a")
	if s.Top().Z() == 0 || s.Top().Page().Route().View != "modal.picker" {
		t.Fatalf("pressing a on canvas should push generic modal.picker, got Z=%d view=%q", s.Top().Z(), s.Top().Page().Route().View)
	}
	s = prototypeKey(t, p, s, "enter", "")
	if s.Top().Z() != 0 {
		t.Fatalf("picker stayed open after choosing Label / Text: Z=%d", s.Top().Z())
	}
	for _, r := range "Sprint Header" {
		s = prototypeKey(t, p, s, string(r), string(r))
	}
	s = prototypeKey(t, p, s, "enter", "")

	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	leaf, _ := c.FocusedNode()
	if leaf.ViewKey != values.ViewKeyContentStack || len(leaf.Items) != 1 || leaf.Items[0].Text != "Sprint Header" {
		t.Fatalf("after adding Label / Text: leaf=%+v", leaf)
	}

	// 2. Press a -> pick "Badge / Pill ({{priority}})" (index 3) -> appends immediately!
	s = listKeys(t, p, s, "a", "j", "j", "j", "enter")
	// 3. Press a -> pick "Divider (───)" (index 7) -> appends immediately!
	s = listKeys(t, p, s, "a", "j", "j", "j", "j", "j", "j", "j", "enter")

	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	leaf, _ = c.FocusedNode()
	if len(leaf.Items) != 3 {
		t.Fatalf("expected 3 content lines, got %d: %+v", len(leaf.Items), leaf.Items)
	}
	rendered := designText(t, p, s)
	if !strings.Contains(rendered, "Sprint Header") || !strings.Contains(rendered, "P1") || !strings.Contains(rendered, "───") {
		t.Fatalf("live unified box missing rendered lines (Sprint Header / P1 / ───):\n%s", rendered)
	}

	// 4. Press e -> edit last line (divider) -> type "Details" + Enter -> renders "─── Details ───".
	s = listKeys(t, p, s, "e")
	for _, r := range "Details" {
		s = prototypeKey(t, p, s, string(r), string(r))
	}
	s = prototypeKey(t, p, s, "enter", "")
	if out := designText(t, p, s); !strings.Contains(out, "─── Details ───") {
		t.Fatalf("edited divider missing in live preview:\n%s", out)
	}

	// 5. Press X -> removes last line -> Undo (u) restores it -> Redo (ctrl+r) removes it again.
	s = listKeys(t, p, s, "X")
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	leaf, _ = c.FocusedNode()
	if len(leaf.Items) != 2 {
		t.Fatalf("after X removeLine, expected 2 lines, got %d", len(leaf.Items))
	}
	s = listKeys(t, p, s, "u")
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	leaf, _ = c.FocusedNode()
	if len(leaf.Items) != 3 || leaf.Items[2].Label != "Details" {
		t.Fatalf("after u undo, expected 3 lines with Details divider, got %+v", leaf.Items)
	}
	s = listKeys(t, p, s, "ctrl+r")
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	leaf, _ = c.FocusedNode()
	if len(leaf.Items) != 2 {
		t.Fatalf("after ctrl+r redo, expected 2 lines, got %d", len(leaf.Items))
	}

	// 6. Identical pipeline on Templates (Cards/Chips): tab back to workbench -> Templates tab (4) -> n (new blank template) -> add Inline Row (Badge + Title).
	s = listKeys(t, p, s, "tab", "4", "n")
	s = listKeys(t, p, s, "a", "j", "j", "j", "j", "j", "j", "enter")
	c, _ = subsystems.StudioCanvasSnapshot(s.Top().Page())
	leaf, _ = c.FocusedNode()
	if c.DraftRef.Kind != "template" || len(leaf.Items) != 1 || leaf.Items[0].Kind != values.ContentKindRow {
		t.Fatalf("template canvas expected inline row item on template, got ref=%s items=%+v", c.DraftRef, leaf.Items)
	}
	if out := designText(t, p, s); !strings.Contains(out, "P1") || !strings.Contains(out, tasks[0].Title()) {
		t.Fatalf("template live preview missing interpolated row (P1 + %s):\n%s", tasks[0].Title(), out)
	}
}

func TestLaneCardTemplateEndToEndANSIAndOptOut(t *testing.T) {
	t.Parallel()
	p, _ := openConfiguredPrototype(t, t.TempDir())

	parent, err := p.Records().Create("lane", values.Map{
		"title":      "Platform Overhaul",
		"laneStatus": "running",
	})
	if err != nil {
		t.Fatal(err)
	}
	statuses := []string{"planned", "running", "review", "merged", "done", "parked", "cancelled"}
	for _, st := range statuses {
		if _, err := p.Records().Create("lane", values.Map{
			"title":      "Sub " + st,
			"laneStatus": st,
			"parentLane": parent.Ref(),
		}); err != nil {
			t.Fatal(err)
		}
	}

	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "index.view"}), "value", "cards")
	page, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "lane"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)
	tree := p.UI().Project(screen)
	frame, err := p.Rendering().Paint(tree, values.RenderTarget{
		Surface: values.SurfaceTerminal,
		Size:    values.Size{Width: 90, Height: 30},
	})
	if err != nil {
		t.Fatalf("paint lane cards: %v", err)
	}
	ansi := frame.String()
	plain := rendering.StripEscapes(ansi)

	if !strings.Contains(plain, "Platform Overhaul") {
		t.Fatalf("rendered lane cards missing parent title:\n%s", plain)
	}

	// Find the line containing "Platform Overhaul" and inspect the very next line (swatch strip)
	// AND verify the card is compact (bottom border within 2 lines, NOT stretched to 16 lines!).
	plainLines := strings.Split(plain, "\n")
	ansiLines := strings.Split(ansi, "\n")
	titleRow := -1
	for i, line := range plainLines {
		if strings.Contains(line, "Platform Overhaul") {
			titleRow = i
			break
		}
	}
	if titleRow < 0 || titleRow+2 >= len(ansiLines) {
		t.Fatalf("could not locate Platform Overhaul title row in:\n%s", plain)
	}
	swatchANSI := ansiLines[titleRow+1]
	if count := strings.Count(swatchANSI, "\x1b[48;"); count < 7 {
		t.Fatalf("expected >=7 solid-background ANSI swatches right below title (row %d), got %d:\nansi: %q\nplain:\n%s", titleRow+1, count, swatchANSI, plain)
	}
	// Verify 7 distinct RGB background codes on 3-cell swatches (never blank/transparent),
	// with dark surface foreground (38;2;30;32;48) on active glyphs (▶, ◈, ‖) and plain
	// 3-space blocks for planned/merged/done/cancelled.
	distinctSwatches := func(line string) (distinctBg int, darkGlyphs int) {
		seen := map[string]bool{}
		for rest := line; ; {
			idx := strings.Index(rest, "\x1b[")
			if idx < 0 {
				break
			}
			rest = rest[idx+2:]
			end := strings.IndexByte(rest, 'm')
			if end < 0 {
				break
			}
			sgr := rest[:end]
			after := rest[end+1:]
			rest = after
			bgIdx := strings.Index(sgr, "48;2;")
			if bgIdx < 0 {
				continue
			}
			bgCode := sgr[bgIdx:]
			if semi := strings.IndexByte(bgCode, ';'); semi >= 0 {
				// 48;2;R;G;B spans 4 semicolons.
				parts := strings.Split(bgCode, ";")
				if len(parts) >= 5 {
					bgCode = strings.Join(parts[:5], ";")
				}
			}
			switch {
			case strings.HasPrefix(after, "   ") && !strings.HasPrefix(after, "    "):
				seen[bgCode] = true
			case strings.HasPrefix(after, " ▶ ") || strings.HasPrefix(after, " ◈ ") || strings.HasPrefix(after, " ‖ "):
				seen[bgCode] = true
				if strings.Contains(sgr, "38;2;30;32;48") {
					darkGlyphs++
				}
			}
		}
		return len(seen), darkGlyphs
	}
	nBg, nDarkGlyphs := distinctSwatches(swatchANSI)
	if nBg != 7 {
		t.Fatalf("expected 7 distinct 3-cell swatch background colors, got %d\nansi: %q", nBg, swatchANSI)
	}
	if nDarkGlyphs != 3 {
		t.Fatalf("expected 3 active swatches (▶, ◈, ‖) with dark surface fg (38;2;30;32;48), got %d\nansi: %q", nDarkGlyphs, swatchANSI)
	}
	// Next row after swatches must close the card (compact 2-line body, no empty spacer rows).
	if !strings.Contains(plainLines[titleRow+2], "╰") && !strings.Contains(plainLines[titleRow+2], "─") && !strings.Contains(plainLines[titleRow+2], "└") {
		t.Fatalf("expected compact 2-line lane card (border on row %d), got:\n%s", titleRow+2, strings.Join(plainLines[max(0, titleRow-1):min(len(plainLines), titleRow+6)], "\n"))
	}

	// Opt-out setting ui.customTemplates=false must bypass lane.card cleanly!
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "ui.customTemplates"}), "value", false)
	pageOff, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "lane"}})
	if err != nil {
		t.Fatal(err)
	}
	treeOff := p.UI().Project(p.UI().Mount(pageOff))
	frameOff, err := p.Rendering().Paint(treeOff, values.RenderTarget{
		Surface: values.SurfaceTerminal,
		Size:    values.Size{Width: 90, Height: 30},
	})
	if err != nil {
		t.Fatal(err)
	}
	offPlain := strings.Split(rendering.StripEscapes(frameOff.String()), "\n")
	offANSI := strings.Split(frameOff.String(), "\n")
	foundOff := false
	for i, line := range offPlain {
		if strings.Contains(line, "Platform Overhaul") {
			foundOff = true
			if i+1 < len(offANSI) {
				if offBg, _ := distinctSwatches(offANSI[i+1]); offBg >= 7 {
					t.Fatalf("ui.customTemplates=false still rendered 7-swatch lane.card strip")
				}
			}
			break
		}
	}
	if !foundOff {
		t.Fatalf("opted-out lane cards missing Platform Overhaul:\n%s", rendering.StripEscapes(frameOff.String()))
	}
}
