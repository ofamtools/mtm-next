package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
)

func findTreeCacheKey(tree viewtree.ViewTree, id string) (uint64, bool) {
	for _, n := range tree.Nodes() {
		if n.ID == id {
			return n.CacheKey, true
		}
	}
	return 0, false
}

func TestReactiveCacheEndToEndStepPaintAndTargetedInvalidation(t *testing.T) {
	store := openTestStore(t, "reactive-cache-e2e.db")
	proto := subsystems.NewPrototype(store, nil)
	size := values.Size{Width: 100, Height: 30}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: size}

	paneA, err := proto.Records().Create("pane", values.Map{"title": "Pane Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	paneB, err := proto.Records().Create("pane", values.Map{"title": "Pane Beta"})
	if err != nil {
		t.Fatal(err)
	}
	taskA, err := proto.Records().Create("task", values.Map{"title": "Task Alpha", "pane": paneA.Ref()})
	if err != nil {
		t.Fatal(err)
	}
	taskB, err := proto.Records().Create("task", values.Map{"title": "Task Beta", "pane": paneB.Ref()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proto.Records().Create("task", values.Map{"title": "Task Gamma"}); err != nil {
		t.Fatal(err)
	}

	// 1. Real SQLite records.Patch + DependencyIndex invalidates ONLY subscribed
	// composite show views while keeping unrelated show views and their CacheKeys intact.
	t.Run("targeted-invalidation-via-records-patch", func(t *testing.T) {
		pageA, err := proto.UI().Open(values.Route{View: "show", Ref: &values.Ref{Kind: "task", ID: taskA.Ref().ID}})
		if err != nil {
			t.Fatal(err)
		}
		reader := pageA.Reader()
		recA, err := reader.Load(taskA.Ref())
		if err != nil {
			t.Fatal(err)
		}
		recB, err := reader.Load(taskB.Ref())
		if err != nil {
			t.Fatal(err)
		}
		split := values.NewPage(values.PageSpec{
			ID:     "split-show",
			Title:  "Split Show",
			Reader: reader,
			Regions: []values.Region{
				values.NewRegion(values.RegionSpec{ID: "left", Kind: values.RegionDetail, ViewKey: "show", Nav: values.NewNav("A", recA.AsSet())}),
				values.NewRegion(values.RegionSpec{ID: "right", Kind: values.RegionDetail, ViewKey: "show", Nav: values.NewNav("B", recB.AsSet())}),
			},
			FocusID: "left",
		})
		screen := proto.UI().Mount(split)
		leftID := values.RegionNodeID(0, "left") + "/view"
		rightID := values.RegionNodeID(0, "right") + "/view"

		// Cold step establishes solved layout; second step paints at solved layout;
		// third step is a warm unchanged frame hitting every cache layer.
		screen, frame1, _, err := proto.Step(screen, values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(rendering.StripEscapes(frame1.String()), "Pane Alpha") ||
			!strings.Contains(rendering.StripEscapes(frame1.String()), "Pane Beta") {
			t.Fatalf("cold paint missing referenced pane titles:\n%s", rendering.StripEscapes(frame1.String()))
		}
		screen, _, _, err = proto.Step(screen, values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		tree1 := proto.UI().Project(screen)
		left1Key, ok := findTreeCacheKey(tree1, leftID)
		if !ok || left1Key == 0 {
			t.Fatalf("left show missing non-zero CacheKey: ok=%v key=%d", ok, left1Key)
		}
		right1Key, ok := findTreeCacheKey(tree1, rightID)
		if !ok || right1Key == 0 {
			t.Fatalf("right show missing non-zero CacheKey: ok=%v key=%d", ok, right1Key)
		}

		// Warm unchanged step -> hits projection cache, recordToneCache, and ochazuke.Renderer.
		syncsBefore := proto.UI().Runtime().SyncCount()
		screen, _, _, err = proto.Step(screen, values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		stats := proto.Rendering().CacheStats()
		if stats.RecordToneHits == 0 || stats.RecordToneMisses != 0 || stats.RendererHits == 0 {
			t.Fatalf("warm show paint expected tone & renderer hits, got %+v", stats)
		}
		if proto.UI().Runtime().SyncCount() != syncsBefore {
			t.Fatalf("warm show step triggered Runtime.Sync materialization: %d -> %d", syncsBefore, proto.UI().Runtime().SyncCount())
		}

		// Patch paneA directly through records.Writer(): DependencyIndex must
		// invalidate ONLY left (taskA -> paneA), leaving right (taskB -> paneB)
		// with its exact CacheKey!
		if _, err := proto.Records().Writer().Patch(paneA.Ref(), values.Map{"title": "Pane Alpha Renamed"}); err != nil {
			t.Fatal(err)
		}
		screen, frame2, _, err := proto.Step(screen, values.StoreRevEvent{Rev: reader.Rev()}, target)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(rendering.StripEscapes(frame2.String()), "Pane Alpha Renamed") {
			t.Fatalf("left show did not reflect paneA patch:\n%s", rendering.StripEscapes(frame2.String()))
		}
		tree2 := proto.UI().Project(screen)
		left2Key, _ := findTreeCacheKey(tree2, leftID)
		right2Key, _ := findTreeCacheKey(tree2, rightID)
		if left2Key == left1Key {
			t.Fatalf("left show kept stale CacheKey %d after paneA patch", left2Key)
		}
		if right2Key != right1Key {
			t.Fatalf("unrelated right show rebuilt after paneA patch: key %d -> %d", right1Key, right2Key)
		}
	})

	// 2. End-to-end Prototype.Step + Paint on styled cards exercises Streams A+B+C+D:
	// projection cache + composite CacheKeys + cardCache + recordToneCache + ochazuke.Renderer + lazy Runtime.Sync.
	t.Run("cards-step-paint-full-cache-stack", func(t *testing.T) {
		indexViewSetting, err := proto.Config().Load(values.Ref{Kind: "setting", ID: "index.view"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := indexViewSetting.Set("value", "cards"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = indexViewSetting.Set("value", "table") })

		page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
		if err != nil {
			t.Fatal(err)
		}
		screen := proto.UI().Mount(page)

		// Cold step establishes solved layout; second step paints at solved layout.
		screen, _, _, err = proto.Step(screen, values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		screen, frame1, _, err := proto.Step(screen, values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(rendering.StripEscapes(frame1.String()), "Task Alpha") {
			t.Fatalf("cards cold frame missing Task Alpha:\n%s", rendering.StripEscapes(frame1.String()))
		}

		// Warm step at solved layout hits EVERY cache layer in 1 render pass with 0 Runtime materializations.
		syncsBefore := proto.UI().Runtime().SyncCount()
		screen, frame2, _, err := proto.Step(screen, values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		if frame2.String() != frame1.String() {
			t.Fatal("warm cards frame differs from cold frame")
		}
		stats := proto.Rendering().CacheStats()
		if stats.RenderPasses != 1 {
			t.Fatalf("warm cards render passes = %d, want 1 (%+v)", stats.RenderPasses, stats)
		}
		if stats.RecordToneHits == 0 || stats.RecordToneMisses != 0 {
			t.Fatalf("warm cards recordToneCache = hits:%d misses:%d, want >0 / 0", stats.RecordToneHits, stats.RecordToneMisses)
		}
		if stats.CardHits < 3 || stats.CardMisses != 0 {
			t.Fatalf("warm cards cardCache = hits:%d misses:%d, want >=3 / 0", stats.CardHits, stats.CardMisses)
		}
		if stats.RendererHits == 0 {
			t.Fatalf("warm cards ochazuke.Renderer hits = 0, want >0 (%+v)", stats)
		}
		if proto.UI().Runtime().SyncCount() != syncsBefore {
			t.Fatalf("warm cards step materialized Runtime.Sync: %d -> %d", syncsBefore, proto.UI().Runtime().SyncCount())
		}
	})

	// 3. Tab round-trip via Prototype.Step preserves LRU projection CacheKey verbatim.
	t.Run("tab-switch-lru-cache-hit", func(t *testing.T) {
		tab0, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
		if err != nil {
			t.Fatal(err)
		}
		tab1, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "pane"}})
		if err != nil {
			t.Fatal(err)
		}
		screen := proto.UI().Mount(tab0).OpenTab(tab1).PrevTab()
		viewID := values.RegionNodeID(0, tab0.Regions()[0].ID()) + "/view"

		screen, _, _, err = proto.Step(screen, values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		beforeKey, ok := findTreeCacheKey(proto.UI().Project(screen), viewID)
		if !ok || beforeKey == 0 {
			t.Fatalf("tab0 missing CacheKey: ok=%v key=%d", ok, beforeKey)
		}

		// Switch to tab 1 (`]`) and back to tab 0 (`[`).
		screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "]"}, target)
		if err != nil {
			t.Fatal(err)
		}
		screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "["}, target)
		if err != nil {
			t.Fatal(err)
		}
		afterKey, ok := findTreeCacheKey(proto.UI().Project(screen), viewID)
		if !ok || afterKey != beforeKey {
			t.Fatalf("tab0 CacheKey changed across ]/[ round-trip: %d -> %d", beforeKey, afterKey)
		}
	})
}
