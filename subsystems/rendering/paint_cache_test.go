package rendering

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

func cachedStyledCardsTree(style, border, focusID string, count int, withKeys bool, screen values.Screen) viewtree.ViewTree {
	children := make([]ui.ViewNode, count)
	kinds := []string{"task", "lane", "pane"}
	for i := range count {
		kind := kinds[i%len(kinds)]
		id := fmt.Sprintf("cards/%d", i)
		title := fmt.Sprintf("Item %d %s", i, kind)
		var key uint64
		if withKeys {
			key = uint64(1000 + i)
		}
		children[i] = ui.ViewNode{
			ID:        id,
			Kind:      ui.KindCard,
			CacheKey:  key,
			Title:     title,
			Focusable: true,
			Facts:     map[string]any{"active": id == focusID, "nounKind": kind},
			Props: map[string]any{
				"cardAccent": "noun." + kind,
				"cardBg":     "noun." + kind + ".bg",
				"cardIndex":  i,
				"titleRuns": []ui.InlineRun{
					{Text: "☐ ", Tone: "noun." + kind},
					{Kind: "badge", Label: " " + kind + " ", Tone: "noun." + kind + ".badge"},
					{Text: " "},
					{Text: title, Tone: "title"},
				},
			},
			Children: []ui.ViewNode{
				{ID: id + "/l2", Kind: ui.KindText, Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": fmt.Sprintf("  meta %d", i)}},
				{ID: id + "/l3", Kind: ui.KindText, Box: layout.Constraints{FixedH: 1}, Tone: "muted", Props: map[string]any{"text": fmt.Sprintf("  detail %d", i)}},
			},
		}
	}
	scroll := ui.ViewNode{
		ID:       "cards",
		Kind:     ui.KindScroll,
		Traits:   []string{"scroll"},
		Gap:      1,
		Props:    map[string]any{"cardStyle": style, "cardBorder": border, "focusTarget": focusID},
		Children: children,
	}
	return viewtree.New(scroll, focusID, nil, nil, screen)
}

func TestRecordToneCacheCachesCompositeSubtreesAndCards(t *testing.T) {
	glyphs := values.Map{"running": "+"}
	settings := statusThemeSettings{"status.glyphs": glyphs}
	r := NewWithSettings(settings)
	var themes []values.Record
	for name, color := range map[string]string{"default": "#abcdef", "nested": "#123456", "explicit": "#fedcba"} {
		themes = append(themes, values.NewRecord(
			values.Ref{Kind: "theme", ID: name},
			values.Schema{Kind: "theme"},
			values.Map{"name": name, "roles": values.Map{"text": color, "accent": "#82aaff", "border": "#4a5278", "surface": "#1e2030"}},
			nil, nil,
		))
	}
	if err := r.SetThemes(themes, nil); err != nil {
		t.Fatal(err)
	}

	buildTree := func(stackKey, cardKey uint64) viewtree.ViewTree {
		card := ui.ViewNode{
			ID:       "card-1",
			Kind:     ui.KindCard,
			CacheKey: cardKey,
			Title:    "Worker",
			Badges:   []ui.Badge{{Text: "running", Tone: "status.running"}},
			Props:    map[string]any{"recordTheme": "nested"},
			Children: []ui.ViewNode{
				{ID: "card-nested", Kind: ui.KindText, Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": "Nested text"}},
				{ID: "card-status", Kind: ui.KindText, Box: layout.Constraints{FixedH: 1}, Tone: "status.running", Props: map[string]any{"text": "running"}},
				{ID: "card-global", Kind: ui.KindText, Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": "Global text", "recordTheme": ""}},
			},
		}
		root := ui.ViewNode{
			ID:       "stack",
			Kind:     ui.KindVStack,
			CacheKey: stackKey,
			Children: []ui.ViewNode{card},
		}
		size := values.Size{Width: 48, Height: 10}
		screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "composite-test"}), "", size)
		return viewtree.New(root, "", nil, nil, screen)
	}

	hasColorInWidget := func(frame values.Frame, widgetID, hex string) bool {
		t.Helper()
		rect, ok := frame.Layout().RectOf(widgetID)
		if !ok {
			t.Fatalf("missing rect for %q", widgetID)
		}
		fg := rgbSGR(t, "38", hex)
		lines := frame.Lines()
		for y := rect.Y; y < rect.Y+rect.H && y < len(lines); y++ {
			if strings.Contains(lines[y], fg) {
				return true
			}
		}
		return false
	}

	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 48, Height: 10}}

	// First paint compiles the composite VStack and its KindCard child (cache misses).
	first, err := r.Paint(buildTree(10, 20), target)
	if err != nil {
		t.Fatal(err)
	}
	if r.engine.recordTones.lastHits != 0 || r.engine.recordTones.lastMisses != 2 {
		t.Fatalf("first paint tone cache stats = hits:%d misses:%d, want hits:0 misses:2",
			r.engine.recordTones.lastHits, r.engine.recordTones.lastMisses)
	}
	if !strings.Contains(StripEscapes(first.String()), "+ running") {
		t.Fatalf("first paint missing status glyph:\n%s", StripEscapes(first.String()))
	}
	if !hasColorInWidget(first, "card-nested", "#123456") {
		t.Fatal("first paint missing nested recordTheme color")
	}
	if !hasColorInWidget(first, "card-global", "#abcdef") {
		t.Fatal("first paint missing global fallback color")
	}

	// Second paint hits the composite VStack directly without recompiling children.
	second, err := r.Paint(buildTree(10, 20), target)
	if err != nil {
		t.Fatal(err)
	}
	if r.engine.recordTones.lastHits != 1 || r.engine.recordTones.lastMisses != 0 {
		t.Fatalf("second paint tone cache stats = hits:%d misses:%d, want hits:1 misses:0",
			r.engine.recordTones.lastHits, r.engine.recordTones.lastMisses)
	}
	if second.String() != first.String() {
		t.Fatal("cached composite subtree output differs from uncached compile")
	}
	if r.engine.renderer.Stats.CacheHits == 0 {
		t.Fatalf("expected ochazuke renderer cache hit on cached composite subtree, got %+v", r.engine.renderer.Stats)
	}

	// Changing parent stack CacheKey while keeping KindCard CacheKey hits the KindCard directly.
	third, err := r.Paint(buildTree(11, 20), target)
	if err != nil {
		t.Fatal(err)
	}
	if r.engine.recordTones.lastHits != 1 || r.engine.recordTones.lastMisses != 1 {
		t.Fatalf("third paint (card hit under new parent) tone cache stats = hits:%d misses:%d, want hits:1 misses:1",
			r.engine.recordTones.lastHits, r.engine.recordTones.lastMisses)
	}
	if third.String() != first.String() {
		t.Fatal("cached KindCard output differs from original")
	}

	// Switching target.Theme invalidates the cache so nested global fallback updates.
	explicitTarget := target
	explicitTarget.Theme = "explicit"
	fourth, err := r.Paint(buildTree(11, 20), explicitTarget)
	if err != nil {
		t.Fatal(err)
	}
	if !hasColorInWidget(fourth, "card-global", "#fedcba") {
		t.Fatal("theme change did not update nested global fallback color")
	}

	// Mutating status.glyphs invalidates cached composite subtrees.
	glyphs["running"] = ">"
	fifth, err := r.Paint(buildTree(11, 20), target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(StripEscapes(fifth.String()), "> running") {
		t.Fatalf("glyph mutation reused stale composite output:\n%s", StripEscapes(fifth.String()))
	}
}

func TestPaintCardListSinglePassAndCacheReuse(t *testing.T) {
	r := engineWithNounPalette(t)
	size := values.Size{Width: 64, Height: 24}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: size}

	// Frame 1: no solved layout on Screen yet -> fallback measure pass + final paint pass.
	screen1 := values.NewScreen(values.NewPage(values.PageSpec{ID: "cards-cache"}), "", size)
	tree1 := cachedStyledCardsTree("bordered", "rounded", "cards/1", 3, true, screen1)
	frame1, err := r.Paint(tree1, target)
	if err != nil {
		t.Fatal(err)
	}
	if r.engine.lastRenderPasses != 2 {
		t.Fatalf("cold paint render passes = %d, want 2", r.engine.lastRenderPasses)
	}
	if r.engine.cardCache.lastHits != 0 || r.engine.cardCache.lastMisses != 3 {
		t.Fatalf("cold paint card cache = hits:%d misses:%d, want 0/3",
			r.engine.cardCache.lastHits, r.engine.cardCache.lastMisses)
	}

	// Frame 2: Screen carries solved Layout from Frame 1 -> single e.renderer.Render pass,
	// full cardCache hit, and ochazuke.Renderer cache hits on emitted KindRaw nodes.
	screen2 := screen1.WithLayout(frame1.Layout())
	tree2 := cachedStyledCardsTree("bordered", "rounded", "cards/1", 3, true, screen2)
	frame2, err := r.Paint(tree2, target)
	if err != nil {
		t.Fatal(err)
	}
	if r.engine.lastRenderPasses != 1 {
		t.Fatalf("warm paint render passes = %d, want 1", r.engine.lastRenderPasses)
	}
	if r.engine.cardCache.lastHits != 3 || r.engine.cardCache.lastMisses != 0 {
		t.Fatalf("warm paint card cache = hits:%d misses:%d, want 3/0",
			r.engine.cardCache.lastHits, r.engine.cardCache.lastMisses)
	}
	if r.engine.renderer.Stats.CacheHits != 3 || r.engine.renderer.Stats.CacheMisses != 0 {
		t.Fatalf("warm paint ochazuke renderer stats = %+v, want 3 hits / 0 misses", r.engine.renderer.Stats)
	}
	if frame2.String() != frame1.String() {
		t.Fatal("warm single-pass frame differs from cold frame")
	}

	// Inspect emitted KindRaw nodes directly to verify deterministic non-zero CacheKey.
	theme := r.Resolve("default")
	transformed := r.engine.renderCardLists(tree2.Root(), theme, "cards/1", size, screen2, false)
	for i, child := range transformed.Children {
		if child.Kind != ui.KindRaw || child.CacheKey == 0 {
			t.Fatalf("card %d emitted Kind=%s CacheKey=%d, want raw with non-zero CacheKey", i, child.Kind, child.CacheKey)
		}
	}

	// Moving focus on bordered cards reuses untouched card 0 and stays pixel-identical to uncached paint.
	tree3 := cachedStyledCardsTree("bordered", "rounded", "cards/2", 3, true, screen2)
	frame3, err := r.Paint(tree3, target)
	if err != nil {
		t.Fatal(err)
	}
	if r.engine.lastRenderPasses != 1 {
		t.Fatalf("focus-move render passes = %d, want 1", r.engine.lastRenderPasses)
	}
	if r.engine.cardCache.lastHits != 1 || r.engine.cardCache.lastMisses != 2 {
		t.Fatalf("focus-move card cache = hits:%d misses:%d, want 1/2",
			r.engine.cardCache.lastHits, r.engine.cardCache.lastMisses)
	}

	fresh := engineWithNounPalette(t)
	uncachedTree := cachedStyledCardsTree("bordered", "rounded", "cards/2", 3, false, screen1)
	wantFrame, err := fresh.Paint(uncachedTree, target)
	if err != nil {
		t.Fatal(err)
	}
	if frame3.String() != wantFrame.String() {
		t.Fatal("cached focus-move output differs from fresh uncached render")
	}
}

func TestPaintCardListOverflowAvoidsDoublePassAndRecoversWidth(t *testing.T) {
	size := values.Size{Width: 64, Height: 12}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: size}

	for _, style := range []string{"bordered", "joined", "stacked-bg", "borderless", "divider"} {
		t.Run(style, func(t *testing.T) {
			r := engineWithNounPalette(t)
			screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "overflow"}), "", size)

			// Paint 1: 6 cards overflow height=12.
			f1, err := r.Paint(cachedStyledCardsTree(style, "rounded", "cards/1", 6, true, screen), target)
			if err != nil {
				t.Fatal(err)
			}
			screenWithLayout := screen.WithLayout(f1.Layout())

			// Paint 2: unchanged overflowing list starts directly at width-1 in 1 render pass and hits every card.
			f2, err := r.Paint(cachedStyledCardsTree(style, "rounded", "cards/1", 6, true, screenWithLayout), target)
			if err != nil {
				t.Fatal(err)
			}
			if r.engine.lastRenderPasses != 1 {
				t.Fatalf("%s: warm overflowing render passes = %d, want 1", style, r.engine.lastRenderPasses)
			}
			if r.engine.cardCache.lastHits != 6 || r.engine.cardCache.lastMisses != 0 {
				t.Fatalf("%s: warm overflowing card cache = hits:%d misses:%d, want 6/0",
					style, r.engine.cardCache.lastHits, r.engine.cardCache.lastMisses)
			}
			if f2.String() != f1.String() {
				t.Fatalf("%s: warm overflowing frame differs from cold frame", style)
			}

			// Verify pixel parity against a fresh uncached engine.
			fresh := engineWithNounPalette(t)
			wantOverflow, err := fresh.Paint(cachedStyledCardsTree(style, "rounded", "cards/1", 6, false, screen), target)
			if err != nil {
				t.Fatal(err)
			}
			if f2.String() != wantOverflow.String() {
				t.Fatalf("%s: cached overflowing frame differs from uncached baseline", style)
			}

			// Paint 3: shrink list to 1 card so it no longer overflows -> recovers full width!
			f3, err := r.Paint(cachedStyledCardsTree(style, "rounded", "cards/0", 1, true, screenWithLayout), target)
			if err != nil {
				t.Fatal(err)
			}
			freshSmall := engineWithNounPalette(t)
			wantSmall, err := freshSmall.Paint(cachedStyledCardsTree(style, "rounded", "cards/0", 1, false, screen), target)
			if err != nil {
				t.Fatal(err)
			}
			if f3.String() != wantSmall.String() {
				t.Fatalf("%s: shrunk card list did not recover full width identically", style)
			}
		})
	}
}

func TestPaintThemeVersionStableAcrossRepeatedPaints(t *testing.T) {
	settings := statusThemeSettings{
		"theme":           "default",
		"focus.color":     "theme",
		"cards.focusBg":   false,
		"status.colors":   values.Map{"running": "#38bdf8"},
		"status.glyphs":   values.Map{"running": "+"},
		"ui.style":        "workbench",
		"ui.dimUnfocused": true,
	}
	r, _ := bundledThemes(t, settings)
	size := values.Size{Width: 64, Height: 16}
	screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "theme-version"}), "", size)
	root := ui.ViewNode{
		ID:       "root",
		Kind:     ui.KindPanel,
		Title:    "Stable",
		Children: []ui.ViewNode{{ID: "row", Kind: ui.KindText, CacheKey: 7, Tone: "status.running", Props: map[string]any{"text": "running"}}},
	}
	tree := viewtree.New(root, "row", nil, nil, screen)
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: size}

	if _, err := r.Paint(tree, target); err != nil {
		t.Fatal(err)
	}
	v1 := r.engine.lastThemeVersion
	cacheCount := len(r.engine.resolvedThemes)

	for i := range 5 {
		if _, err := r.Paint(tree, target); err != nil {
			t.Fatal(err)
		}
		if r.engine.lastThemeVersion != v1 {
			t.Fatalf("paint %d changed theme version from %d to %d", i+2, v1, r.engine.lastThemeVersion)
		}
		if len(r.engine.resolvedThemes) != cacheCount {
			t.Fatalf("paint %d grew resolvedThemes cache from %d to %d", i+2, cacheCount, len(r.engine.resolvedThemes))
		}
	}

	// Toggling cards.focusBg produces a distinct deterministic version.
	settings["cards.focusBg"] = true
	if _, err := r.Paint(tree, target); err != nil {
		t.Fatal(err)
	}
	vFocusBg := r.engine.lastThemeVersion
	if vFocusBg == v1 {
		t.Fatal("toggling cards.focusBg kept the same theme version")
	}

	// Returning cards.focusBg to false restores the exact original version.
	settings["cards.focusBg"] = false
	if _, err := r.Paint(tree, target); err != nil {
		t.Fatal(err)
	}
	if r.engine.lastThemeVersion != v1 {
		t.Fatalf("restored theme version = %d, want %d", r.engine.lastThemeVersion, v1)
	}
}

func TestMarkdownBlockOffsetsUsesFastCacheKeyWithoutMarshal(t *testing.T) {
	e := newEngine()
	theme := ui.DefaultDarkTheme()
	theme.Version = 42
	source := strings.Repeat("wrapped words ", 25) + "\n\n## Second\n\n" + strings.Repeat("tail ", 20)
	// Include an unmarshalable prop so any call to json.Marshal would fail to cache.
	node := ui.ViewNode{
		ID:       "doc",
		Kind:     ui.KindMarkdown,
		CacheKey: 77,
		Props:    map[string]any{"markdown": source, "unmarshalable": func() {}},
	}

	active := map[string]markdownGeometryEntry{}
	first := e.markdownBlockOffsets(node, 30, theme, active)
	if len(first) != 3 || e.markdownGeometryMisses != 1 || e.markdownGeometryHits != 0 {
		t.Fatalf("first measure = len:%d hits:%d misses:%d", len(first), e.markdownGeometryHits, e.markdownGeometryMisses)
	}
	entry, ok := active["doc"]
	if !ok || !entry.key.fast || entry.key.cacheKey != 77 || entry.key.width != 30 || entry.key.themeVersion != 42 {
		t.Fatalf("expected fast cache entry without marshal, got %+v ok=%v", entry, ok)
	}
	e.markdownGeometry = active

	// Second call hits fast cache key directly without marshaling.
	active = map[string]markdownGeometryEntry{}
	second := e.markdownBlockOffsets(node, 30, theme, active)
	if e.markdownGeometryHits != 1 || e.markdownGeometryMisses != 1 {
		t.Fatalf("second measure did not hit fast cache: hits=%d misses=%d", e.markdownGeometryHits, e.markdownGeometryMisses)
	}
	if len(second) != len(first) || second[1] != first[1] {
		t.Fatalf("cached blocks %v differ from %v", second, first)
	}

	// Changing theme.Version invalidates fast key cleanly.
	theme.Version = 43
	active = map[string]markdownGeometryEntry{}
	_ = e.markdownBlockOffsets(node, 30, theme, active)
	if e.markdownGeometryMisses != 2 {
		t.Fatalf("theme.Version change did not invalidate fast cache: misses=%d", e.markdownGeometryMisses)
	}

	// Changing node.CacheKey invalidates fast key cleanly.
	e.markdownGeometry = active
	node.CacheKey = 78
	active = map[string]markdownGeometryEntry{}
	_ = e.markdownBlockOffsets(node, 30, theme, active)
	if e.markdownGeometryMisses != 3 {
		t.Fatalf("node.CacheKey change did not invalidate fast cache: misses=%d", e.markdownGeometryMisses)
	}
}

func TestConcurrentSetThemesAndResolveRaceFree(t *testing.T) {
	r := engineWithNounPalette(t)
	recA := values.NewRecord(
		values.Ref{Kind: "theme", ID: "default"},
		values.Schema{Kind: "theme"},
		values.Map{"name": "default", "mode": "dark", "roles": values.Map{"text": "#c8d3f5", "focus": "#f59e0b", "surface": "#1e2030"}},
		nil, nil,
	)
	recB := values.NewRecord(
		values.Ref{Kind: "theme", ID: "default"},
		values.Schema{Kind: "theme"},
		values.Map{"name": "default", "mode": "dark", "roles": values.Map{"text": "#ffffff", "focus": "#22d3ee", "surface": "#101010"}},
		nil, nil,
	)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 50 {
			rec := recA
			if i%2 == 1 {
				rec = recB
			}
			if err := r.SetThemes([]values.Record{rec}, values.Map{"noun:task": "default"}); err != nil {
				t.Errorf("SetThemes: %v", err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for range 100 {
			th := r.Resolve("default")
			if th.Name == "" {
				t.Error("resolved empty theme name")
				return
			}
		}
	}()
	wg.Wait()
}
