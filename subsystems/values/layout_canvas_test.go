package values

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestLayoutCanvasSplitPreviewCycleAdjustCancel(t *testing.T) {
	src := Ref{Kind: "page", ID: "tasks"}
	draft := Ref{Kind: "page", ID: "tasks.draft"}
	c := DefaultLayoutCanvas(src, draft)

	if c.InSplitPreview() {
		t.Fatal("fresh canvas should not be in split preview")
	}
	// Cycle: none -> vertical -> horizontal -> none.
	v := c.CycleSplit()
	if !v.InSplitPreview() || v.SplitPreview.Direction != LayoutDirVertical || v.SplitPreview.Ratio != 50 {
		t.Fatalf("after 1st CycleSplit = %+v, want vertical 50", v.SplitPreview)
	}
	if c.InSplitPreview() {
		t.Fatal("CycleSplit mutated original canvas")
	}

	// Adjust ratio in 5% steps and clamp to 10..90.
	v45 := v.AdjustSplitPreview(-LayoutResizeStep)
	if v45.SplitPreview.Ratio != 45 {
		t.Fatalf("ratio = %d, want 45", v45.SplitPreview.Ratio)
	}
	if vMin := v45.AdjustSplitPreview(-100); vMin.SplitPreview.Ratio != MinLayoutPct {
		t.Fatalf("min clamped ratio = %d, want %d", vMin.SplitPreview.Ratio, MinLayoutPct)
	}
	if vMax := v45.AdjustSplitPreview(100); vMax.SplitPreview.Ratio != MaxLayoutPct {
		t.Fatalf("max clamped ratio = %d, want %d", vMax.SplitPreview.Ratio, MaxLayoutPct)
	}

	h := v45.CycleSplit()
	if !h.InSplitPreview() || h.SplitPreview.Direction != LayoutDirHorizontal || h.SplitPreview.Ratio != 50 {
		t.Fatalf("after 2nd CycleSplit = %+v, want horizontal 50", h.SplitPreview)
	}
	none := h.CycleSplit()
	if none.InSplitPreview() {
		t.Fatalf("after 3rd CycleSplit = %+v, want nil", none.SplitPreview)
	}

	// CancelSplit clears preview without mutating Root.
	cancelled := v45.CancelSplit()
	if cancelled.InSplitPreview() {
		t.Fatal("CancelSplit kept SplitPreview")
	}
	if !cancelled.Root.IsLeaf() || len(cancelled.LeafPaths()) != 1 {
		t.Fatalf("CancelSplit mutated Root: %+v", cancelled.Root)
	}
	if cancelled.SourceRef != src || cancelled.DraftRef != draft {
		t.Fatalf("refs changed: src=%v draft=%v", cancelled.SourceRef, cancelled.DraftRef)
	}
}

func TestLayoutCanvasApplySplitRecursive3And4Columns(t *testing.T) {
	c := DefaultLayoutCanvas(Ref{Kind: "page", ID: "origin"}, Ref{Kind: "page", ID: "draft"})

	// 1 -> 2 vertical columns at 45/55.
	c = c.CycleSplit().AdjustSplitPreview(-5).ApplySplit()
	if c.InSplitPreview() {
		t.Fatal("ApplySplit left SplitPreview active")
	}
	if c.Root.Direction != LayoutDirVertical || len(c.Root.Children) != 2 {
		t.Fatalf("expected 2 vertical columns, got dir=%q len=%d", c.Root.Direction, len(c.Root.Children))
	}
	if c.Root.Children[0].Pct != 45 || c.Root.Children[1].Pct != 55 {
		t.Fatalf("column pcts = [%d, %d], want [45, 55]", c.Root.Children[0].Pct, c.Root.Children[1].Pct)
	}
	if c.Root.Children[0].MinWidth != DefaultVerticalMinWidth || c.Root.Children[1].MinWidth != DefaultVerticalMinWidth {
		t.Fatalf("vertical split default minWidth not applied: %d, %d", c.Root.Children[0].MinWidth, c.Root.Children[1].MinWidth)
	}
	if !slices.Equal(c.FocusedPath(), []int{0}) {
		t.Fatalf("focus path = %v, want [0]", c.FocusedPath())
	}

	// Split column 1 vertically -> flattens into 3 columns summing to 100.
	c = c.NextLeaf().CycleSplit().ApplySplit()
	if len(c.Root.Children) != 3 {
		t.Fatalf("expected 3 flattened columns, got %d", len(c.Root.Children))
	}
	sum3 := c.Root.Children[0].Pct + c.Root.Children[1].Pct + c.Root.Children[2].Pct
	if sum3 != 100 {
		t.Fatalf("3-column sum = %d, want 100", sum3)
	}

	// Split column 0 vertically -> flattens into 4 columns summing to 100.
	c = c.FocusLeaf([]int{0}).CycleSplit().ApplySplit()
	if len(c.Root.Children) != 4 {
		t.Fatalf("expected 4 flattened columns, got %d", len(c.Root.Children))
	}
	sum4 := 0
	for i, ch := range c.Root.Children {
		if ch.Pct < MinLayoutPct {
			t.Fatalf("col %d pct=%d < min %d", i, ch.Pct, MinLayoutPct)
		}
		sum4 += ch.Pct
	}
	if sum4 != 100 {
		t.Fatalf("4-column sum = %d, want 100", sum4)
	}

	// Split column 0 horizontally -> nested horizontal container inside column 0.
	c = c.FocusLeaf([]int{0}).CycleSplit().CycleSplit().ApplySplit()
	if c.Root.Children[0].Direction != LayoutDirHorizontal || len(c.Root.Children[0].Children) != 2 {
		t.Fatalf("expected nested horizontal split inside col 0, got %+v", c.Root.Children[0])
	}
	if !slices.Equal(c.FocusedPath(), []int{0, 0}) {
		t.Fatalf("focus path after nested split = %v, want [0 0]", c.FocusedPath())
	}
	if len(c.LeafPaths()) != 5 {
		t.Fatalf("leaf count = %d, want 5", len(c.LeafPaths()))
	}
}

func TestLayoutCanvasResizeEdgeNColumnsAndRows(t *testing.T) {
	threeCols := NewLayoutCanvas(LayoutNode{
		ID:        "split1",
		Direction: LayoutDirVertical,
		Pct:       100,
		Children: []LayoutNode{
			{ID: "c0", Title: "Left", Pct: 30, MinWidth: 20, Border: LayoutBorderRounded},
			{ID: "c1", Title: "Center", Pct: 40, MinWidth: 20, Border: LayoutBorderRounded},
			{ID: "c2", Title: "Right", Pct: 30, MinWidth: 20, Border: LayoutBorderRounded},
		},
	}, Ref{}, Ref{})

	pcts := func(c LayoutCanvas) []int {
		out := make([]int, len(c.Root.Children))
		for i, ch := range c.Root.Children {
			out[i] = ch.Pct
		}
		return out
	}

	// Middle column (index 1): trailing (h/l) adjusts right border with index 2.
	mid := threeCols.FocusLeaf([]int{1})
	if got := pcts(mid.ResizeEdge(ResizeAxisX, ResizeEdgeTrailing, 5)); !slices.Equal(got, []int{30, 45, 25}) {
		t.Fatalf("middle trailing +5 = %v, want [30 45 25]", got)
	}
	if got := pcts(mid.ResizeEdge(ResizeAxisX, ResizeEdgeTrailing, -5)); !slices.Equal(got, []int{30, 35, 35}) {
		t.Fatalf("middle trailing -5 = %v, want [30 35 35]", got)
	}

	// Middle column (index 1): leading (H/L) adjusts left border with index 0.
	if got := pcts(mid.ResizeEdge(ResizeAxisX, ResizeEdgeLeading, 5)); !slices.Equal(got, []int{25, 45, 30}) {
		t.Fatalf("middle leading +5 = %v, want [25 45 30]", got)
	}
	if got := pcts(mid.ResizeEdge(ResizeAxisX, ResizeEdgeLeading, -5)); !slices.Equal(got, []int{35, 35, 30}) {
		t.Fatalf("middle leading -5 = %v, want [35 35 30]", got)
	}

	// Last column (index 2): trailing gracefully falls back to leading peer (index 1).
	last := threeCols.FocusLeaf([]int{2})
	if got := pcts(last.ResizeEdge(ResizeAxisX, ResizeEdgeTrailing, 5)); !slices.Equal(got, []int{30, 35, 35}) {
		t.Fatalf("last trailing +5 fallback = %v, want [30 35 35]", got)
	}

	// First column (index 0): leading gracefully falls back to trailing peer (index 1).
	first := threeCols.FocusLeaf([]int{0})
	if got := pcts(first.ResizeEdge(ResizeAxisX, ResizeEdgeLeading, 5)); !slices.Equal(got, []int{35, 35, 30}) {
		t.Fatalf("first leading +5 fallback = %v, want [35 35 30]", got)
	}

	// 10% minimum clamp on both grow and shrink.
	if got := pcts(mid.ResizeEdge(ResizeAxisX, ResizeEdgeTrailing, 100)); !slices.Equal(got, []int{30, 60, 10}) {
		t.Fatalf("grow clamp = %v, want [30 60 10]", got)
	}
	if got := pcts(mid.ResizeEdge(ResizeAxisX, ResizeEdgeTrailing, -100)); !slices.Equal(got, []int{30, 10, 60}) {
		t.Fatalf("shrink clamp = %v, want [30 10 60]", got)
	}

	// Vertical rows (k/j vs K/J) + ancestor traversal inside nested split.
	nested := threeCols.FocusLeaf([]int{1}).CycleSplit().CycleSplit().ApplySplit() // col 1 split horizontally 50/50
	nested = nested.ResizeVertical(ResizeEdgeTrailing, 10)
	if nested.Root.Children[1].Children[0].Pct != 60 || nested.Root.Children[1].Children[1].Pct != 40 {
		t.Fatalf("vertical row resize = [%d, %d], want [60, 40]",
			nested.Root.Children[1].Children[0].Pct, nested.Root.Children[1].Children[1].Pct)
	}
	// Horizontal resize from nested row walks up to enclosing column container.
	nested = nested.ResizeHorizontal(ResizeEdgeLeading, 10)
	if got := pcts(nested); !slices.Equal(got, []int{20, 50, 30}) {
		t.Fatalf("ancestor horizontal resize = %v, want [20 50 30]", got)
	}
}

func TestLayoutCanvasBorderViewAssignRemoveFocusAndRoundTrip(t *testing.T) {
	c := DefaultLayoutCanvas(Ref{Kind: "template", ID: "dash"}, Ref{Kind: "template", ID: "dash.draft"})
	c = c.AssignView("cards", "record.card", "task.card", "tasks").
		SetTitle("Tasks").
		SetMinWidth(0).
		ToggleBorder()

	focused, ok := c.FocusedNode()
	if !ok {
		t.Fatal("missing focused node")
	}
	if focused.Border != LayoutBorderNone || focused.ViewKey != "cards" || focused.ViewRef != "record.card" ||
		focused.TemplateRef != "task.card" || focused.ScopeRef != "tasks" || focused.Title != "Tasks" || focused.MinWidth != 0 {
		t.Fatalf("unexpected focused node: %+v", focused)
	}
	// Toggle border back to rounded.
	c = c.ToggleBorder()
	focused, _ = c.FocusedNode()
	if focused.Border != LayoutBorderRounded {
		t.Fatalf("border after 2nd toggle = %q, want rounded", focused.Border)
	}

	// Split into 3 columns, test directional focus, then remove & redistribute.
	c = c.CycleSplit().ApplySplit().NextLeaf().CycleSplit().ApplySplit()
	if len(c.Root.Children) != 3 {
		t.Fatalf("expected 3 columns, got %d", len(c.Root.Children))
	}
	c = c.FocusLeaf([]int{0}).MoveFocus("right")
	if !slices.Equal(c.FocusedPath(), []int{1}) {
		t.Fatalf("MoveFocus(right) = %v, want [1]", c.FocusedPath())
	}
	c = c.MoveFocus("left")
	if !slices.Equal(c.FocusedPath(), []int{0}) {
		t.Fatalf("MoveFocus(left) = %v, want [0]", c.FocusedPath())
	}

	// Remove middle column -> 2 columns summing to 100.
	c = c.FocusLeaf([]int{1}).RemoveFocused()
	if len(c.Root.Children) != 2 {
		t.Fatalf("after remove expected 2 columns, got %d", len(c.Root.Children))
	}
	if sum := c.Root.Children[0].Pct + c.Root.Children[1].Pct; sum != 100 {
		t.Fatalf("redistributed sum = %d, want 100", sum)
	}

	// Pure-data JSON / Map round-trip preserves full structure, focus, preview, and refs.
	cWithPreview := c.CycleSplit().AdjustSplitPreview(-5)
	encodedMap := cWithPreview.ToMap()
	rawJSON, err := json.Marshal(encodedMap)
	if err != nil {
		t.Fatal(err)
	}
	var decodedMap Map
	if err := json.Unmarshal(rawJSON, &decodedMap); err != nil {
		t.Fatal(err)
	}
	roundTripped, err := LayoutCanvasFromMap(decodedMap)
	if err != nil {
		t.Fatal(err)
	}
	if roundTripped.SourceRef != cWithPreview.SourceRef || roundTripped.DraftRef != cWithPreview.DraftRef {
		t.Fatalf("round-trip refs mismatch: %+v vs %+v", roundTripped, cWithPreview)
	}
	if !slices.Equal(roundTripped.FocusedPath(), cWithPreview.FocusedPath()) {
		t.Fatalf("round-trip focusPath = %v, want %v", roundTripped.FocusedPath(), cWithPreview.FocusedPath())
	}
	if !roundTripped.InSplitPreview() || roundTripped.SplitPreview.Ratio != 45 {
		t.Fatalf("round-trip splitPreview = %+v, want ratio 45", roundTripped.SplitPreview)
	}
	if len(roundTripped.Root.Children) != 2 {
		t.Fatalf("round-trip children = %d, want 2", len(roundTripped.Root.Children))
	}

	// Template.root map round-trip.
	tplMap := c.Root.ToTemplateMap()
	fromTpl := LayoutNodeFromTemplateMap(tplMap)
	if fromTpl.Direction != LayoutDirVertical || len(fromTpl.Children) != 2 {
		t.Fatalf("template map round-trip = %+v", fromTpl)
	}

	// Removing one of 2 remaining columns collapses the 1-child container cleanly.
	collapsed := c.RemoveFocused()
	if !collapsed.Root.IsLeaf() || collapsed.Root.Pct != 100 {
		t.Fatalf("expected 1-child collapse to leaf with 100%%, got %+v", collapsed.Root)
	}
	// Removing the sole remaining leaf is a safe no-op.
	if same := collapsed.RemoveFocused(); !same.Root.IsLeaf() || same.Root.ID != collapsed.Root.ID {
		t.Fatalf("removing last leaf altered root: %+v", same.Root)
	}
}
