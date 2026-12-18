package rendering

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

type borderGlyphSet struct {
	tl, tr, bl, br, hz, vt, left, ml, mr string
}

func cardBorderGlyphs(style string, focused bool) borderGlyphSet {
	switch style {
	case "double":
		return borderGlyphSet{tl: "╔", tr: "╗", bl: "╚", br: "╝", hz: "═", vt: "║", left: "║", ml: "╠", mr: "╣"}
	case "thick":
		return borderGlyphSet{tl: "┏", tr: "┓", bl: "┗", br: "┛", hz: "━", vt: "┃", left: "┃", ml: "┣", mr: "┫"}
	case "none":
		if focused {
			return borderGlyphSet{tl: " ", tr: " ", bl: " ", br: " ", hz: "─", vt: " ", left: "┃", ml: "─", mr: "─"}
		}
		return borderGlyphSet{tl: " ", tr: " ", bl: " ", br: " ", hz: "─", vt: " ", left: " ", ml: "─", mr: "─"}
	case "normal":
		if focused {
			return borderGlyphSet{tl: "┏", tr: "┓", bl: "┗", br: "┛", hz: "━", vt: "┃", left: "┃", ml: "┣", mr: "┫"}
		}
		return borderGlyphSet{tl: "┌", tr: "┐", bl: "└", br: "┘", hz: "─", vt: "│", left: "│", ml: "├", mr: "┤"}
	default: // rounded
		if focused {
			return borderGlyphSet{tl: "┏", tr: "┓", bl: "┗", br: "┛", hz: "━", vt: "┃", left: "┃", ml: "┣", mr: "┫"}
		}
		return borderGlyphSet{tl: "╭", tr: "╮", bl: "╰", br: "╯", hz: "─", vt: "│", left: "│", ml: "├", mr: "┤"}
	}
}

// renderCardLists transforms any KindScroll carrying a declarative "cardStyle"
// prop into pre-styled card units while preserving every card's exact ID, Ref,
// Focusable flag, and Facts so layout rects, scrolling, and focus stay native.
func (e *engine) renderCardLists(root ui.ViewNode, theme ui.Theme, focusID string, size values.Size, screen values.Screen, focusBgEnabled bool) ui.ViewNode {
	e.cardCache.beginPass()
	if !containsStyledCardList(root) {
		return root
	}
	innerRects, ok := styledCardScrollRects(root, screen, size)
	if !ok {
		_, geometry := e.render(root, theme, focusID, size.Width, size.Height)
		innerRects = geometry.InnerRects
	}
	cache := e.tonePaintCacheFor(theme)
	return e.paintStyledCardLists(root, theme, focusID, innerRects, focusBgEnabled, cache)
}

func containsStyledCardList(node ui.ViewNode) bool {
	if node.Kind == ui.KindScroll {
		if style, _ := node.Props["cardStyle"].(string); style != "" {
			return true
		}
	}
	return slices.ContainsFunc(node.Children, containsStyledCardList)
}

func styledCardScrollRects(root ui.ViewNode, screen values.Screen, size values.Size) (map[string]layout.Rect, bool) {
	if screen.Size() != size {
		return nil, false
	}
	solved := screen.Layout()
	if !solved.Solved() {
		return nil, false
	}
	rects := map[string]layout.Rect{}
	if !collectStyledCardScrollRects(root, solved, rects) || len(rects) == 0 {
		return nil, false
	}
	return rects, true
}

func collectStyledCardScrollRects(node ui.ViewNode, solved values.Layout, out map[string]layout.Rect) bool {
	if node.Kind == ui.KindScroll {
		if style, _ := node.Props["cardStyle"].(string); style != "" {
			r, ok := solved.InnerRectOf(node.ID)
			if !ok || r.W <= 0 {
				return false
			}
			out[node.ID] = layout.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
		}
	}
	for _, child := range node.Children {
		if !collectStyledCardScrollRects(child, solved, out) {
			return false
		}
	}
	return true
}

func (e *engine) paintStyledCardLists(node ui.ViewNode, theme ui.Theme, focusID string, innerRects map[string]layout.Rect, focusBgEnabled bool, cache *tonePaintCache) ui.ViewNode {
	if node.Kind == ui.KindScroll {
		if style, _ := node.Props["cardStyle"].(string); style != "" {
			return e.styleCardScroll(node, style, theme, focusID, innerRects[node.ID], focusBgEnabled, cache)
		}
	}
	if len(node.Children) == 0 {
		return node
	}
	node.Children = slices.Clone(node.Children)
	for i, child := range node.Children {
		node.Children[i] = e.paintStyledCardLists(child, theme, focusID, innerRects, focusBgEnabled, cache)
	}
	return node
}

func (e *engine) styleCardScroll(scroll ui.ViewNode, style string, theme ui.Theme, focusID string, rect layout.Rect, focusBgEnabled bool, cache *tonePaintCache) ui.ViewNode {
	borderStyle, _ := scroll.Props["cardBorder"].(string)
	if borderStyle == "" {
		borderStyle = "rounded"
	}
	width := rect.W
	if width <= 0 {
		width = DefaultSize.Width
	}
	cardGap := scroll.Gap
	switch style {
	case "joined", "stacked-bg", "divider":
		cardGap = 0
	case "borderless":
		if cardGap < 1 {
			cardGap = 1
		}
	}

	themeFocus := theme.Color("focus")
	scrollMaxW := cardPropInt(scroll.Props, "cardMaxWidth")
	scrollAlign, _ := scroll.Props["cardAlign"].(string)
	renderPass := func(cardW int) ([]ui.ViewNode, int) {
		out := make([]ui.ViewNode, len(scroll.Children))
		totalH := 0
		prevBg := ""
		for i, child := range scroll.Children {
			if child.Kind != ui.KindCard {
				out[i] = child
				totalH++
				prevBg = ""
				continue
			}
			prevIsCard := i > 0 && scroll.Children[i-1].Kind == ui.KindCard
			nextIsCard := i+1 < len(scroll.Children) && scroll.Children[i+1].Kind == ui.KindCard
			prevFocused := prevIsCard && scroll.Children[i-1].ID == focusID
			isFocused := child.ID == focusID
			cardMaxWidth := scrollMaxW
			if m := cardPropInt(child.Props, "cardMaxWidth"); m > 0 {
				cardMaxWidth = m
			}
			cardAlign := scrollAlign
			if a, _ := child.Props["cardAlign"].(string); a != "" {
				cardAlign = a
			}
			cardBorder := borderStyle
			if override, ok := child.Props["cardBorder"].(string); ok && override != "" {
				cardBorder = override
			}
			cacheStyle := style
			if cardMaxWidth > 0 || cardAlign != "" {
				cacheStyle = fmt.Sprintf("%s|max=%d|align=%s", style, cardMaxWidth, cardAlign)
			}
			if fillBg, _ := child.Props["cardFillBg"].(string); fillBg != "" {
				cacheStyle += "|fill=" + fillBg
			}

			var ansi string
			var height int
			var rawKey uint64
			if child.CacheKey != 0 {
				var recordPaletteVersion uint64
				if palette, ok := child.Props["recordPalette"].(ui.Theme); ok {
					recordPaletteVersion = palette.Version
					if recordPaletteVersion == 0 {
						recordPaletteVersion = hashThemeIdentity(palette) | 1
					}
				}
				idx, _ := child.Props["cardIndex"].(int)
				key := cardCacheKey{
					cardCacheKey:         child.CacheKey,
					style:                cacheStyle,
					borderStyle:          cardBorder,
					cardW:                cardW,
					isFocused:            isFocused,
					prevIsCard:           prevIsCard,
					nextIsCard:           nextIsCard,
					prevFocused:          prevFocused,
					prevBg:               prevBg,
					themeName:            theme.Name,
					themeVersion:         theme.Version,
					focusColor:           themeFocus,
					focusBg:              focusBgEnabled,
					recordPaletteVersion: recordPaletteVersion,
					cardIndexOdd:         idx%2 == 1,
				}
				entry, hit := e.cardCache.get(key)
				if !hit {
					e.cardCache.lastMisses++
					lines, usedBg := renderSingleStyledCard(child, style, cardBorder, cardW, cardMaxWidth, cardAlign, isFocused, prevIsCard, nextIsCard, prevFocused, prevBg, theme, focusBgEnabled, cache)
					entry = cardCacheEntry{
						key:    key,
						ansi:   strings.Join(lines, "\n"),
						height: len(lines),
						usedBg: usedBg,
						rawKey: hashCardCacheKey(key),
					}
					e.cardCache.put(entry)
				}
				ansi, height, prevBg, rawKey = entry.ansi, entry.height, entry.usedBg, entry.rawKey
			} else {
				lines, usedBg := renderSingleStyledCard(child, style, cardBorder, cardW, cardMaxWidth, cardAlign, isFocused, prevIsCard, nextIsCard, prevFocused, prevBg, theme, focusBgEnabled, cache)
				ansi, height, prevBg = strings.Join(lines, "\n"), len(lines), usedBg
			}

			raw := ui.ViewNode{
				ID:        child.ID,
				Kind:      ui.KindRaw,
				CacheKey:  rawKey,
				Scope:     child.Scope,
				Ref:       child.Ref,
				Focusable: child.Focusable,
				Title:     child.Title,
				Facts:     child.Facts,
				Box:       layout.Constraints{FixedH: height},
				Props:     map[string]any{"ansi": ansi},
			}
			out[i] = raw
			totalH += height
		}
		if len(out) > 1 && cardGap > 0 {
			totalH += (len(out) - 1) * cardGap
		}
		return out, totalH
	}

	canShrink := rect.H > 0 && width > 8
	prevOverflow, hasPrev := e.cardScrollOverflow[scroll.ID]
	startNarrow := canShrink && hasPrev && prevOverflow.overflowing && prevOverflow.width == width && prevOverflow.height == rect.H

	var children []ui.ViewNode
	var totalH int
	var overflowing bool
	if startNarrow {
		children, totalH = renderPass(width - 1)
		if totalH <= rect.H {
			children, _ = renderPass(width)
			overflowing = false
		} else {
			overflowing = true
		}
	} else {
		children, totalH = renderPass(width)
		if canShrink && totalH > rect.H {
			// Leave room for KindScroll's 1-column scrollbar so right borders never clip.
			children, _ = renderPass(width - 1)
			overflowing = true
		}
	}
	if scroll.ID != "" && rect.H > 0 {
		if e.cardScrollOverflow == nil || len(e.cardScrollOverflow) >= maxCardScrollOverflowKeys {
			e.cardScrollOverflow = make(map[string]cardScrollOverflow, 8)
		}
		e.cardScrollOverflow[scroll.ID] = cardScrollOverflow{width: width, height: rect.H, overflowing: overflowing}
	}
	scroll.Gap = cardGap
	scroll.Children = children
	if line, ok := scroll.Props["cardScrollLine"].(int); ok {
		// The scroll view uses region coordinates. Translate the focused
		// card's line using the measured heights of preceding children.
		offset := 0
		for _, child := range children {
			h := max(1, child.Box.FixedH)
			if child.ID == focusID {
				scroll.Props = maps.Clone(scroll.Props)
				scroll.Props["offset"] = offset + min(line, max(0, h-rect.H))
				break
			}
			offset += h + cardGap
		}
	}
	return scroll
}

func renderSingleStyledCard(
	card ui.ViewNode,
	style, borderStyle string,
	cardW, cardMaxWidth int,
	cardAlign string,
	isFocused, prevIsCard, nextIsCard, prevFocused bool,
	prevBg string,
	theme ui.Theme,
	focusBgEnabled bool,
	cache *tonePaintCache,
) ([]string, string) {
	if palette, ok := card.Props["recordPalette"].(ui.Theme); ok {
		theme = palette
		cache = &tonePaintCache{theme: palette, entries: map[string][2]string{}}
	}
	accentSpec, _ := card.Props["cardAccent"].(string)
	bgSpec, _ := card.Props["cardBg"].(string)

	effectiveW := cardW
	if cardMaxWidth > 0 && effectiveW > cardMaxWidth {
		effectiveW = cardMaxWidth
	}
	innerW := max(1, effectiveW-2)
	if style == "stacked-bg" {
		innerW = max(1, effectiveW-1)
	}

	// Pick interior background tone according to style & focus.
	bgTone := ""
	switch style {
	case "stacked-bg":
		if isFocused {
			bgTone = "card.focus"
			if resolveBgColor(theme, bgTone) == "" {
				bgTone = "surface.focus"
			}
		} else {
			bgTone = resolveStackedCardBg(theme, bgSpec, prevBg, card.Props["cardIndex"])
		}
	default:
		if isFocused && focusBgEnabled {
			bgTone = "focus.bg"
		} else if fillBg, _ := card.Props["cardFillBg"].(string); fillBg != "" {
			bgTone = fillBg
		}
	}

	innerTheme := themeForCardInterior(theme, bgTone)
	innerLines := renderCardInterior(card, innerTheme, innerW, isFocused)

	borderTone := "border"
	if _, ok := theme.Tones["unfocused.border"]; ok {
		borderTone = "unfocused.border"
	}
	if accentSpec != "" {
		borderTone = accentSpec
	}
	if isFocused {
		borderTone = "focus.border"
	}
	cardBorder := borderStyle
	if override, ok := card.Props["cardBorder"].(string); ok && override != "" {
		cardBorder = override
	}
	g := cardBorderGlyphs(cardBorder, isFocused)

	var lines []string
	switch style {
	case "joined":
		lines = wrapJoinedCard(innerLines, g, cardBorder, innerW, isFocused, prevIsCard, nextIsCard, prevFocused, borderTone, cache)
	case "stacked-bg":
		lines = wrapStackedBgCard(innerLines, isFocused, accentSpec, bgTone, theme, cache)
	case "borderless":
		lines = wrapBorderlessCard(innerLines, isFocused, accentSpec, bgTone, theme, cache)
	case "divider":
		lines = wrapDividerCard(innerLines, effectiveW, isFocused, prevIsCard, prevFocused, accentSpec, bgTone, theme, cache)
	default: // bordered
		lines = wrapBorderedCard(innerLines, g, cardBorder, innerW, isFocused, borderTone, cache)
	}
	return alignCardLines(lines, cardW, effectiveW, cardAlign), bgTone
}

func cardPropInt(props map[string]any, key string) int {
	if props == nil {
		return 0
	}
	switch v := props[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

func alignCardLines(lines []string, availW, cardW int, align string) []string {
	if cardW >= availW || len(lines) == 0 {
		return lines
	}
	var leftPad int
	switch align {
	case "center":
		leftPad = (availW - cardW) / 2
	case "right":
		leftPad = availW - cardW
	}
	if leftPad <= 0 {
		return lines
	}
	pad := strings.Repeat(" ", leftPad)
	out := make([]string, len(lines))
	for i, ln := range lines {
		out[i] = pad + ln
	}
	return out
}

func resolveStackedCardBg(theme ui.Theme, bgSpec, prevBg string, rawIndex any) string {
	idx, _ := rawIndex.(int)
	primary := bgSpec
	if primary == "" || ResolveColor(theme, primary) == "" {
		if idx%2 == 1 {
			primary = "card.bg.alt"
		} else {
			primary = "card.bg"
		}
	}
	// If two adjacent cards would paint the exact same background (e.g. a homogeneous
	// list of tasks), alternate to card.bg.alt / card.bg so every card boundary is clear.
	if primary != "" && primary == prevBg {
		if primary != "card.bg.alt" && ResolveColor(theme, "card.bg.alt") != "" {
			return "card.bg.alt"
		}
		if ResolveColor(theme, "card.bg") != "" {
			return "card.bg"
		}
	}
	return primary
}

func themeForCardInterior(base ui.Theme, bgTone string) ui.Theme {
	if bgTone == "" {
		return base
	}
	bgColor := resolveBgColor(base, bgTone)
	if bgColor == "" {
		return base
	}
	cp := base
	cp.Tones = maps.Clone(base.Tones)
	if cp.Tones == nil {
		cp.Tones = map[string]ui.ToneStyle{}
	}
	var canvas ui.ToneStyle
	if ts := base.Tone(bgTone); ts.Fg != "" {
		canvas.Fg = ts.Fg
	} else {
		canvas.Fg = base.Color("text")
	}
	canvas.Bg = bgColor
	cp.Tones["canvas"] = canvas
	cp.Version++
	return cp
}

func resolveBgColor(theme ui.Theme, spec string) string {
	norm := NormalizeColor(spec)
	if norm == "" {
		return ""
	}
	if ts, ok := theme.Tones[norm]; ok {
		if c := theme.Color(ts.Bg); c != "" {
			return c
		}
	}
	if ts := theme.Tone(norm); ts.Bg != "" {
		return ts.Bg
	}
	if c := theme.Color(norm); c != "" {
		return c
	}
	return ""
}

func renderCardInterior(card ui.ViewNode, theme ui.Theme, innerW int, isFocused bool) []string {
	var rows []ui.ViewNode

	if head := buildCardHeadRow(card, isFocused); head != nil {
		rows = append(rows, *head)
	}
	if badgeRow := buildCardBadgesRow(card); badgeRow != nil {
		rows = append(rows, *badgeRow)
	}
	rows = append(rows, card.Children...)
	if len(rows) == 0 {
		rows = append(rows, ui.ViewNode{ID: card.ID + "/empty", Kind: ui.KindText, Props: map[string]any{"text": ""}})
	}

	stack := ui.ViewNode{ID: card.ID + "/inner", Kind: ui.KindVStack, Children: rows}
	maxH := max(len(rows)*4+4, 16)
	for _, row := range rows {
		if text, ok := row.Props["text"].(string); ok && row.Kind == ui.KindText && row.Box.FixedH == 0 {
			maxH += utf8.RuneCountInString(text)/max(1, innerW/2) + 1
		}
	}
	frame, solved := ui.Render(stack, theme, "", innerW, maxH)
	contentH := 0
	for _, child := range rows {
		if r, ok := solved.Rects[child.ID]; ok && r.Y+r.H > contentH {
			contentH = r.Y + r.H
		}
	}
	all := strings.Split(frame.ANSI, "\n")
	if contentH <= 0 {
		contentH = min(len(rows), len(all))
	}
	if contentH > len(all) {
		contentH = len(all)
	}
	if contentH == 0 {
		return []string{""}
	}
	return all[:contentH]
}

func buildCardHeadRow(card ui.ViewNode, isFocused bool) *ui.ViewNode {
	markerText, markerTone := "  ", "muted"
	if isFocused {
		markerText, markerTone = "▸ ", "focus.title"
	}
	if rawRuns, ok := card.Props["titleRuns"]; ok {
		if runs, ok := ui.DecodeInlineRuns(rawRuns); ok && len(runs) > 0 {
			out := make([]ui.InlineRun, 0, len(runs)+1)
			out = append(out, ui.InlineRun{Text: markerText, Tone: markerTone})
			for _, run := range runs {
				if isFocused && run.Kind == "" && run.Tone == "title" {
					run.Tone = "focus.title"
				}
				out = append(out, run)
			}
			plain, _, _ := ui.CompileInlineRuns(out, -1)
			props := map[string]any{"text": plain, "runs": out}
			if source, ok := card.Props["titleSpans"].([]ui.ToneSpan); ok {
				spans := slices.Clone(source)
				markerRunes := len([]rune(markerText))
				for i := range spans {
					spans[i].From += markerRunes
					if spans[i].To > 0 {
						spans[i].To += markerRunes
					}
				}
				props["spans"] = spans
			}
			return &ui.ViewNode{
				ID:    card.ID + "/head",
				Kind:  ui.KindText,
				Box:   layout.Constraints{FixedH: 1},
				Props: props,
			}
		}
	}
	if card.Title == "" {
		return nil
	}
	titleTone := "title"
	if isFocused {
		titleTone = "focus.title"
	}
	runs := []ui.InlineRun{
		{Text: markerText, Tone: markerTone},
		{Text: card.Title, Tone: titleTone},
	}
	return &ui.ViewNode{
		ID:    card.ID + "/head",
		Kind:  ui.KindText,
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": markerText + card.Title, "runs": runs},
	}
}

func buildCardBadgesRow(card ui.ViewNode) *ui.ViewNode {
	if len(card.Badges) == 0 {
		return nil
	}
	runs := make([]ui.InlineRun, 0, len(card.Badges)*2+1)
	runs = append(runs, ui.InlineRun{Text: "  "})
	for i, b := range card.Badges {
		if i > 0 {
			runs = append(runs, ui.InlineRun{Text: " "})
		}
		runs = append(runs, ui.InlineRun{Kind: "badge", Label: " " + b.Text + " ", Tone: b.Tone})
	}
	plain, _, _ := ui.CompileInlineRuns(runs, -1)
	return &ui.ViewNode{
		ID:    card.ID + "/badges",
		Kind:  ui.KindText,
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": plain, "runs": runs},
	}
}

func wrapBorderedCard(lines []string, g borderGlyphSet, borderStyle string, innerW int, isFocused bool, borderTone string, cache *tonePaintCache) []string {
	if borderStyle == "none" {
		out := make([]string, len(lines))
		rail := cache.paint(borderTone, g.left)
		for i, ln := range lines {
			out[i] = rail + " " + ln
		}
		return out
	}
	out := make([]string, 0, len(lines)+2)
	out = append(out, cache.paint(borderTone, g.tl+strings.Repeat(g.hz, innerW)+g.tr))
	left := cache.paint(borderTone, g.left)
	right := cache.paint(borderTone, g.vt)
	for _, ln := range lines {
		out = append(out, left+ln+right)
	}
	out = append(out, cache.paint(borderTone, g.bl+strings.Repeat(g.hz, innerW)+g.br))
	return out
}

func wrapJoinedCard(lines []string, g borderGlyphSet, borderStyle string, innerW int, isFocused, prevIsCard, nextIsCard, prevFocused bool, borderTone string, cache *tonePaintCache) []string {
	out := make([]string, 0, len(lines)+2)
	if !prevIsCard {
		if borderStyle != "none" {
			out = append(out, cache.paint(borderTone, g.tl+strings.Repeat(g.hz, innerW)+g.tr))
		}
	} else {
		seamFocused := isFocused || prevFocused
		sg := cardBorderGlyphs(borderStyle, seamFocused)
		seamTone := "border"
		if seamFocused {
			seamTone = "focus.border"
		}
		out = append(out, cache.paint(seamTone, sg.ml+strings.Repeat(sg.hz, innerW)+sg.mr))
	}
	left := cache.paint(borderTone, g.left)
	right := cache.paint(borderTone, g.vt)
	if borderStyle == "none" {
		right = " "
	}
	for _, ln := range lines {
		out = append(out, left+ln+right)
	}
	if !nextIsCard && borderStyle != "none" {
		out = append(out, cache.paint(borderTone, g.bl+strings.Repeat(g.hz, innerW)+g.br))
	}
	return out
}

func wrapStackedBgCard(lines []string, isFocused bool, accentSpec, bgTone string, theme ui.Theme, cache *tonePaintCache) []string {
	barGlyph, barFg := "▎", accentSpec
	if barFg == "" {
		barFg = "accent"
	}
	if isFocused {
		barGlyph, barFg = "┃", "focus.border"
	}
	bar := paintBarWithBg(theme, barFg, bgTone, barGlyph)
	out := make([]string, len(lines))
	for i, ln := range lines {
		out[i] = bar + ln
	}
	return out
}

func wrapBorderlessCard(lines []string, isFocused bool, accentSpec, bgTone string, theme ui.Theme, cache *tonePaintCache) []string {
	barGlyph, barTone := "▎", accentSpec
	if barTone == "" {
		barTone = "accent"
	}
	if isFocused {
		barGlyph, barTone = "┃", "focus.border"
	}
	bar := paintBarWithBg(theme, barTone, bgTone, barGlyph)
	pad := " "
	if bgTone != "" {
		pad = paintBarWithBg(theme, barTone, bgTone, " ")
	}
	out := make([]string, len(lines))
	for i, ln := range lines {
		out[i] = bar + pad + ln
	}
	return out
}

func wrapDividerCard(lines []string, cardW int, isFocused, prevIsCard, prevFocused bool, accentSpec, bgTone string, theme ui.Theme, cache *tonePaintCache) []string {
	out := make([]string, 0, len(lines)+1)
	if prevIsCard {
		divTone := "card.divider"
		if ResolveColor(theme, divTone) == "" {
			divTone = "border"
		}
		if isFocused || prevFocused {
			divTone = "focus.border"
		}
		out = append(out, cache.paint(divTone, strings.Repeat("─", cardW)))
	}
	out = append(out, wrapBorderlessCard(lines, isFocused, accentSpec, bgTone, theme, cache)...)
	return out
}

func paintBarWithBg(theme ui.Theme, fgSpec, bgSpec, glyph string) string {
	fg := ResolveColor(theme, fgSpec)
	bg := resolveBgColor(theme, bgSpec)
	if fg == "" && bg == "" {
		return glyph
	}
	cp := theme
	cp.Tones = maps.Clone(theme.Tones)
	if cp.Tones == nil {
		cp.Tones = map[string]ui.ToneStyle{}
	}
	var ts ui.ToneStyle
	ts.Fg = fg
	ts.Bg = bg
	if fgSpec == "focus.border" {
		ts.Bold = true
	}
	probeTone := "card.bar.probe"
	cp.Tones[probeTone] = ts
	cp.Version++
	frame, _ := ui.Render(ui.ViewNode{ID: "bar", Kind: ui.KindText, Tone: probeTone, Props: map[string]any{"text": glyph}}, cp, "", 1, 1)
	return frame.ANSI
}

type tonePaintCache struct {
	themeName    string
	themeVersion uint64
	focusColor   string
	theme        ui.Theme
	entries      map[string][2]string
}

func (e *engine) tonePaintCacheFor(theme ui.Theme) *tonePaintCache {
	focusColor := theme.Color("focus")
	if e.tonePaint.entries == nil ||
		e.tonePaint.themeName != theme.Name ||
		e.tonePaint.themeVersion != theme.Version ||
		e.tonePaint.focusColor != focusColor {
		e.tonePaint = tonePaintCache{
			themeName:    theme.Name,
			themeVersion: theme.Version,
			focusColor:   focusColor,
			theme:        theme,
			entries:      map[string][2]string{},
		}
	}
	return &e.tonePaint
}

func (c *tonePaintCache) paint(toneSpec, text string) string {
	if text == "" || toneSpec == "" {
		return text
	}
	norm := NormalizeColor(toneSpec)
	pair, ok := c.entries[norm]
	if !ok {
		frame, _ := ui.Render(ui.ViewNode{ID: "probe", Kind: ui.KindText, Tone: norm, Props: map[string]any{"text": "X"}}, c.theme, "", 1, 1)
		if idx := strings.Index(frame.ANSI, "X"); idx >= 0 {
			pair = [2]string{frame.ANSI[:idx], frame.ANSI[idx+1:]}
		}
		c.entries[norm] = pair
	}
	if pair[0] == "" && pair[1] == "" {
		return text
	}
	return pair[0] + text + pair[1]
}
