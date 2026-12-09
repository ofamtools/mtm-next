package ui

import (
	"fmt"
	"strings"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// BuildRelationGraph renders a precomputed values.RelationGraph into a pure,
// theme-tokenized 2D Mermaid-style ViewNode tree with zero store I/O.
func BuildRelationGraph(in values.ViewInput) (ochazukeui.ViewNode, error) {
	graph, err := resolveRelationGraph(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}

	id := nodeID(in, "relation-graph")
	args := values.Args(in.Params)
	width := args.Int("width", 0)
	if width <= 0 {
		width = 96
	}
	panelFocused := args.Bool("focused", true)
	scrollable := args.Bool("scroll", false)

	flatOrder := graph.FlatOrder()
	focusedPath := args.String("focusedPath", "")
	if focusedPath == "" {
		if len(graph.Nodes) > 0 {
			focusedPath = graph.Nodes[0].PathKey
		}
	} else if _, ok := graph.FindNode(focusedPath); !ok && len(graph.Nodes) > 0 {
		focusedPath = graph.Nodes[0].PathKey
	}

	empty := len(graph.Nodes) == 0 || len(graph.Nodes[0].Children) == 0
	var children []ochazukeui.ViewNode
	if trail := args.Strings("graphTrail"); len(trail) > 0 {
		children = append(children, graphHeaderNode(id, trail, graph.MaxDepth, args.Int("graphHistoryCount", 0), width))
	}
	if empty {
		emptyLine := ochazukeui.ViewNode{
			ID:   id + "/empty",
			Kind: ochazukeui.KindText,
			Tone: "muted",
			Box:  layout.Constraints{FixedH: 1},
			Props: map[string]any{
				"text": "No linked records yet",
				"runs": []ochazukeui.InlineRun{{Text: "No linked records yet", Tone: "muted"}},
			},
		}
		children = append(children, emptyLine)
	} else {
		children = append(children, renderRelationGraphRows(id, graph, focusedPath, panelFocused, width)...)
	}

	facts := map[string]any{
		"empty":       empty,
		"focusedPath": focusedPath,
		"maxDepth":    graph.MaxDepth,
		"nodeCount":   len(flatOrder),
		"origin":      graph.Origin.String(),
	}
	props := map[string]any{
		"nodes":       flatOrder,
		"focusedPath": focusedPath,
		"mermaid":     graph.ToMermaid(),
	}

	rootKind := ochazukeui.KindVStack
	var traits []string
	if scrollable {
		rootKind = ochazukeui.KindScroll
		traits = []string{"scroll"}
	}
	root := ochazukeui.ViewNode{
		ID:        id,
		Kind:      rootKind,
		Title:     graph.OriginTitle,
		Traits:    traits,
		Focusable: true,
		Facts:     facts,
		Props:     props,
		Children:  children,
	}
	if !graph.Origin.IsZero() {
		root.Ref = coreRef(graph.Origin)
	}
	return root, nil
}

func resolveRelationGraph(in values.ViewInput) (values.RelationGraph, error) {
	if raw, ok := in.Params["relationGraph"]; ok && raw != nil {
		switch g := raw.(type) {
		case values.RelationGraph:
			return g, nil
		case *values.RelationGraph:
			if g != nil {
				return *g, nil
			}
		}
	}
	rec, err := inputRecord(in)
	if err != nil {
		return values.RelationGraph{}, err
	}
	args := values.Args(in.Params)
	maxDepth := args.Int("maxDepth", 2)
	focusRelations := args.Strings("focusRelations")
	// Always detach reader inside the UI adapter so rendering never performs I/O.
	return rec.WithReader(nil).BuildRelationGraph(maxDepth, nil, focusRelations), nil
}

// ---- 2D theme-tokenized canvas ---------------------------------------------

type graphCell struct {
	ch   rune
	tone string
	bg   string
	cont bool
}

type tokenGrid struct {
	w, h  int
	cells [][]graphCell
}

func newTokenGrid(w, h int) *tokenGrid {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	cells := make([][]graphCell, h)
	for y := 0; y < h; y++ {
		row := make([]graphCell, w)
		for x := range row {
			row[x] = graphCell{ch: ' '}
		}
		cells[y] = row
	}
	return &tokenGrid{w: w, h: h, cells: cells}
}

func (g *tokenGrid) ensure(minW, minH int) {
	if minW <= g.w && minH <= g.h {
		return
	}
	newW := max(g.w, minW)
	newH := max(g.h, minH)
	for y := 0; y < g.h; y++ {
		if newW > g.w {
			ext := make([]graphCell, newW-g.w)
			for i := range ext {
				ext[i] = graphCell{ch: ' '}
			}
			g.cells[y] = append(g.cells[y], ext...)
		}
	}
	for y := g.h; y < newH; y++ {
		row := make([]graphCell, newW)
		for x := range row {
			row[x] = graphCell{ch: ' '}
		}
		g.cells = append(g.cells, row)
	}
	g.w = newW
	g.h = newH
}

func (g *tokenGrid) set(x, y int, ch rune, tone, bg string) {
	if x < 0 || y < 0 {
		return
	}
	g.ensure(x+1, y+1)
	g.cells[y][x] = graphCell{ch: ch, tone: tone, bg: bg}
}

func (g *tokenGrid) putText(x, y int, text, tone, bg string) int {
	cx := x
	for _, r := range text {
		rw := graphRuneWidth(r)
		if rw == 0 {
			continue
		}
		if cx < 0 || y < 0 {
			cx += rw
			continue
		}
		g.ensure(cx+rw, y+1)
		g.cells[y][cx] = graphCell{ch: r, tone: tone, bg: bg}
		if rw == 2 {
			g.cells[y][cx+1] = graphCell{ch: 0, tone: tone, bg: bg, cont: true}
		}
		cx += rw
	}
	return cx
}

func (g *tokenGrid) drawBox(x, y, w, h int, borderTone, fillBg string) {
	if w < 2 || h < 2 {
		return
	}
	g.ensure(x+w, y+h)
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			g.set(xx, yy, ' ', "text", fillBg)
		}
	}
	g.set(x, y, '╭', borderTone, fillBg)
	g.set(x+w-1, y, '╮', borderTone, fillBg)
	g.set(x, y+h-1, '╰', borderTone, fillBg)
	g.set(x+w-1, y+h-1, '╯', borderTone, fillBg)
	for xx := x + 1; xx < x+w-1; xx++ {
		g.set(xx, y, '─', borderTone, fillBg)
		g.set(xx, y+h-1, '─', borderTone, fillBg)
	}
	for yy := y + 1; yy < y+h-1; yy++ {
		g.set(x, yy, '│', borderTone, fillBg)
		g.set(x+w-1, yy, '│', borderTone, fillBg)
	}
}

func (g *tokenGrid) drawHArrow(x1, x2, y int, edgeLabel, subBadge, arrowTone, badgeTone string) {
	if x2 <= x1+2 {
		return
	}
	span := x2 - x1
	for xx := x1; xx < x2-1; xx++ {
		g.set(xx, y, '─', arrowTone, "")
	}
	g.set(x2-1, y, '▶', arrowTone, "")

	lbl := truncDisplay(edgeLabel, max(1, span-3))
	lblW := displayWidth(lbl)
	startLbl := x1 + max(1, (span-1-lblW)/2)
	g.putText(startLbl, y, lbl, arrowTone, "")

	if subBadge != "" {
		subW := displayWidth(subBadge)
		subX := x1 + max(0, (span-subW)/2)
		g.putText(subX, y+1, subBadge, badgeTone, "")
	}
}

func (g *tokenGrid) toRowNodes(id string, maxWidth int) []ochazukeui.ViewNode {
	if maxWidth < 1 {
		maxWidth = 1
	}
	lastRow := -1
	for y := 0; y < g.h; y++ {
		if rowLastUsed(g.cells[y]) >= 0 {
			lastRow = y
		}
	}
	if lastRow < 0 {
		return nil
	}

	nodes := make([]ochazukeui.ViewNode, 0, lastRow+1)
	for y := 0; y <= lastRow; y++ {
		runs, plain := rowToInlineRuns(g.cells[y], maxWidth)
		nodes = append(nodes, ochazukeui.ViewNode{
			ID:   fmt.Sprintf("%s/row/%d", id, y),
			Kind: ochazukeui.KindText,
			Box:  layout.Constraints{FixedH: 1},
			Props: map[string]any{
				"text": plain,
				"runs": runs,
			},
		})
	}
	return nodes
}

func rowLastUsed(row []graphCell) int {
	for x := len(row) - 1; x >= 0; x-- {
		c := row[x]
		if c.cont || c.ch != ' ' || c.bg != "" {
			return x
		}
	}
	return -1
}

func rowToInlineRuns(row []graphCell, maxWidth int) ([]ochazukeui.InlineRun, string) {
	last := rowLastUsed(row)
	if last < 0 {
		return []ochazukeui.InlineRun{{Text: " ", Tone: "text"}}, " "
	}

	clipped := last >= maxWidth
	limit := last + 1
	if clipped {
		limit = maxWidth - 1
		if limit < 0 {
			limit = 0
		}
		// Avoid leaving half of a 2-column rune before the ellipsis.
		if limit > 0 && limit < len(row) && row[limit].cont {
			limit--
		}
	}

	var runs []ochazukeui.InlineRun
	var plain strings.Builder
	appendCell := func(ch rune, tone, bg string) {
		plain.WriteRune(ch)
		if len(runs) > 0 && runs[len(runs)-1].Tone == tone && runs[len(runs)-1].Bg == bg {
			runs[len(runs)-1].Text += string(ch)
			return
		}
		runs = append(runs, ochazukeui.InlineRun{Text: string(ch), Tone: tone, Bg: bg})
	}

	for x := 0; x < limit && x < len(row); x++ {
		c := row[x]
		if c.cont {
			continue
		}
		ch := c.ch
		if ch == 0 {
			ch = ' '
		}
		appendCell(ch, c.tone, c.bg)
	}
	if clipped {
		appendCell('…', "muted", "")
	}
	return runs, plain.String()
}

// ---- Mermaid-style 2D layout ------------------------------------------------

type graphRect struct {
	x, y, w, h int
}

type occBox struct {
	x1, y1, x2, y2 int
}

type spineEntry struct {
	node *values.RelationGraphNode
	rect graphRect
}

type graphLayoutCtx struct {
	grid         *tokenGrid
	graph        values.RelationGraph
	focusedPath  string
	panelFocused bool
	activeSet    map[string]bool
	occupied     []occBox
}

func renderRelationGraphRows(id string, graph values.RelationGraph, focusedPath string, panelFocused bool, viewportWidth int) []ochazukeui.ViewNode {
	root := graph.Nodes[0]
	cardW, arrowW, maxSpine := spineGeometry(viewportWidth)
	const cardH = 4
	const spineY = 0

	// 1. Identify primary horizontal spine (fitting within viewportWidth).
	var spine []spineEntry
	spineKeys := map[string]bool{}
	cur := &root
	curX := 0
	for cur != nil && len(spine) < maxSpine {
		if len(spine) > 0 && curX+cardW > viewportWidth {
			break
		}
		spine = append(spine, spineEntry{
			node: cur,
			rect: graphRect{x: curX, y: spineY, w: cardW, h: cardH},
		})
		spineKeys[cur.PathKey] = true

		var next *values.RelationGraphNode
		for i := range cur.Children {
			if cur.Children[i].IsConcrete() {
				next = &cur.Children[i]
				break
			}
		}
		cur = next
		curX += cardW + arrowW
	}

	ctx := &graphLayoutCtx{
		grid:         newTokenGrid(max(viewportWidth, cardW), cardH+2),
		graph:        graph,
		focusedPath:  focusedPath,
		panelFocused: panelFocused,
		activeSet:    graph.ActivePath(focusedPath),
	}

	// 2. Draw horizontal spine cards + labeled arrows.
	for i, entry := range spine {
		r := entry.rect
		ctx.occupied = append(ctx.occupied, occBox{x1: r.x, y1: r.y, x2: r.x + r.w - 1, y2: r.y + r.h - 1})
		ctx.drawSpineCard(*entry.node, r)

		if i > 0 {
			prev := spine[i-1]
			ax1 := prev.rect.x + prev.rect.w
			ax2 := r.x
			onAct := ctx.activeSet[entry.node.PathKey]
			isFoc := entry.node.PathKey == ctx.focusedPath
			arrowTone := ctx.edgeTone(isFoc, onAct)
			sub := " 1 "
			if entry.node.Kind == values.RelationEdgePinned {
				sub = "pin"
			}
			ctx.grid.drawHArrow(ax1, ax2, spineY+1, entry.node.EdgeName, sub, arrowTone, "success")
		}
	}

	// 3. Draw vertical branch trunks underneath spine cards (right-to-left for
	// clean overlap-free stacking).
	for i := len(spine) - 1; i >= 0; i-- {
		entry := spine[i]
		var branches []values.RelationGraphNode
		for _, c := range entry.node.Children {
			if !spineKeys[c.PathKey] {
				branches = append(branches, c)
			}
		}
		if len(branches) == 0 {
			continue
		}

		trunkX := entry.rect.x + 3
		maxW := 18
		totalH := 0
		for _, br := range branches {
			bw, bh := measureCompactSubtree(br)
			needW := branchArrowWidth(br) + bw + 2
			if needW > maxW {
				maxW = needW
			}
			totalH += bh
		}

		startY := spineY + cardH
		for !ctx.isAreaFree(trunkX, startY, trunkX+maxW, startY+totalH-1) {
			startY++
		}

		trunkActive := false
		for _, br := range branches {
			if ctx.activeSet[br.PathKey] {
				trunkActive = true
				break
			}
		}
		trunkTone := "muted"
		if trunkActive {
			trunkTone = "accent"
		}
		for yy := spineY + cardH; yy < startY; yy++ {
			ctx.grid.set(trunkX, yy, '│', trunkTone, "")
		}
		if startY > spineY+cardH {
			ctx.occupied = append(ctx.occupied, occBox{
				x1: trunkX,
				y1: spineY + cardH,
				x2: trunkX,
				y2: startY - 1,
			})
		}

		curY := startY
		for bi, br := range branches {
			isLast := bi == len(branches)-1
			belowActive := false
			for bj := bi + 1; bj < len(branches); bj++ {
				if ctx.activeSet[branches[bj].PathKey] {
					belowActive = true
					break
				}
			}
			curY = ctx.drawCompactBranch(br, trunkX, curY, isLast, belowActive)
		}

		ctx.occupied = append(ctx.occupied, occBox{
			x1: trunkX,
			y1: startY,
			x2: trunkX + maxW,
			y2: curY - 1,
		})
	}

	return ctx.grid.toRowNodes(id, viewportWidth)
}

func spineGeometry(viewportWidth int) (cardW, arrowW, maxSpine int) {
	switch {
	case viewportWidth >= 90:
		return 22, 10, 3
	case viewportWidth >= 78:
		return 20, 9, 3
	case viewportWidth >= 50:
		return 18, 8, 2
	default:
		return max(14, min(20, viewportWidth)), 7, 1
	}
}

func (c *graphLayoutCtx) isAreaFree(x1, y1, x2, y2 int) bool {
	for _, b := range c.occupied {
		if x1 <= b.x2 && x2 >= b.x1 && y1 <= b.y2 && y2 >= b.y1 {
			return false
		}
	}
	return true
}

func (c *graphLayoutCtx) edgeTone(isFocused, onActive bool) string {
	if isFocused && c.panelFocused {
		return "focus"
	}
	if onActive {
		return "accent"
	}
	return "muted"
}

func (c *graphLayoutCtx) drawSpineCard(n values.RelationGraphNode, r graphRect) {
	isFocused := n.PathKey == c.focusedPath
	onActive := c.activeSet[n.PathKey]

	borderTone := "border"
	fillBg := ""
	if onActive || n.Kind == values.RelationEdgeOrigin {
		borderTone = "accent"
	}
	if isFocused {
		if c.panelFocused {
			borderTone = "focus"
			fillBg = "focus.bg"
		} else {
			borderTone = "accent"
		}
	}

	c.grid.drawBox(r.x, r.y, r.w, r.h, borderTone, fillBg)

	innerW := r.w - 4
	if innerW < 4 {
		return
	}

	hopTxt := fmt.Sprintf("H%d", n.Hop)
	hopTone := "muted"
	if n.Kind == values.RelationEdgePinned {
		hopTxt = fmt.Sprintf("P%d", n.Hop)
		hopTone = "success"
	}
	if n.HasHidden {
		hopTxt += "+"
	}
	hopW := displayWidth(hopTxt)

	glyph := singleCellIcon(n.Icon)
	kindTone := "info"
	if n.Kind == values.RelationEdgeOrigin {
		glyph = "●"
		kindTone = "accent"
	}
	if isFocused && c.panelFocused {
		kindTone = "focus"
	}

	headerMax := max(1, innerW-hopW-3)
	kindLabel := truncDisplay(n.TargetKind, headerMax)
	c.grid.putText(r.x+2, r.y+1, glyph, kindTone, fillBg)
	c.grid.putText(r.x+4, r.y+1, kindLabel, kindTone, fillBg)
	c.grid.putText(r.x+r.w-2-hopW, r.y+1, hopTxt, hopTone, fillBg)

	titleTone := "text"
	if isFocused && c.panelFocused {
		titleTone = "focus"
	} else if n.Kind == values.RelationEdgeOrigin {
		titleTone = "title"
	}
	title := truncDisplay(n.Title, innerW)
	c.grid.putText(r.x+2, r.y+2, title, titleTone, fillBg)
}

func (c *graphLayoutCtx) drawCompactBranch(
	n values.RelationGraphNode,
	trunkX, startY int,
	isLast, belowTrunkActive bool,
) int {
	onAct := c.activeSet[n.PathKey]
	isFoc := n.PathKey == c.focusedPath
	branchTone := c.edgeTone(isFoc, onAct)

	junc := '├'
	if isLast {
		junc = '└'
	}
	juncTone := branchTone
	if !onAct && belowTrunkActive {
		juncTone = "accent"
	}
	c.grid.set(trunkX, startY, junc, juncTone, "")

	edgeLbl := branchEdgeLabel(n)
	arrowLen := branchArrowWidth(n)
	nodeX := trunkX + 1 + arrowLen
	for xx := trunkX + 1; xx < nodeX-2; xx++ {
		c.grid.set(xx, startY, '─', branchTone, "")
	}
	c.grid.set(nodeX-2, startY, '▶', branchTone, "")
	c.grid.putText(trunkX+3, startY, edgeLbl, branchTone, "")

	type subBranch struct {
		subTrunkX int
		children  []values.RelationGraphNode
	}
	var subs []subBranch

	cur := &n
	cx := nodeX
	for cur != nil {
		nw := c.drawCompactNode(*cur, cx, startY)
		var firstConcrete *values.RelationGraphNode
		var others []values.RelationGraphNode
		for i := range cur.Children {
			ch := cur.Children[i]
			if ch.IsConcrete() && firstConcrete == nil {
				copied := ch
				firstConcrete = &copied
				continue
			}
			others = append(others, ch)
		}
		if len(others) > 0 {
			subs = append(subs, subBranch{subTrunkX: cx + 2, children: others})
		}
		if firstConcrete == nil {
			break
		}
		aw := inlineArrowWidth(firstConcrete.EdgeName)
		fcTone := c.edgeTone(firstConcrete.PathKey == c.focusedPath, c.activeSet[firstConcrete.PathKey])
		c.grid.drawHArrow(cx+nw, cx+nw+aw, startY, firstConcrete.EdgeName, "", fcTone, fcTone)
		cx += nw + aw
		cur = firstConcrete
	}

	nextY := startY + 1
	for si := len(subs) - 1; si >= 0; si-- {
		sb := subs[si]
		sbAct := false
		for _, ch := range sb.children {
			if c.activeSet[ch.PathKey] {
				sbAct = true
				break
			}
		}
		sbTone := "muted"
		if sbAct {
			sbTone = "accent"
		}
		for yy := startY + 1; yy < nextY; yy++ {
			c.grid.set(sb.subTrunkX, yy, '│', sbTone, "")
		}
		for ci, child := range sb.children {
			childLast := ci == len(sb.children)-1
			childBelowAct := false
			for cj := ci + 1; cj < len(sb.children); cj++ {
				if c.activeSet[sb.children[cj].PathKey] {
					childBelowAct = true
					break
				}
			}
			nextY = c.drawCompactBranch(child, sb.subTrunkX, nextY, childLast, childBelowAct)
		}
	}

	if !isLast {
		oc := "muted"
		if belowTrunkActive {
			oc = "accent"
		}
		for yy := startY + 1; yy < nextY; yy++ {
			c.grid.set(trunkX, yy, '│', oc, "")
		}
	}
	return nextY
}

func (c *graphLayoutCtx) drawCompactNode(n values.RelationGraphNode, x, y int) int {
	isFocused := n.PathKey == c.focusedPath
	onActive := c.activeSet[n.PathKey]
	bg := ""
	if isFocused && c.panelFocused {
		bg = "focus.bg"
	}

	switch n.Kind {
	case values.RelationEdgeHasMany:
		lead := ""
		pillTone := "warning"
		if isFocused {
			lead = "▸ "
			if c.panelFocused {
				pillTone = "focus"
			} else {
				pillTone = "accent"
			}
		}
		name := n.EdgeName
		if name == "" {
			name = n.TargetKind
		}
		pill := fmt.Sprintf("%s%s (%d)", lead, name, len(n.Targets))
		cx := c.grid.putText(x, y, pill, pillTone, bg)
		cx = c.grid.putText(cx, y, " · pick 1", "muted", bg)
		return cx - x

	case values.RelationEdgeCycle:
		kindLbl := values.HumanizeLabel(n.TargetKind)
		if kindLbl == "" {
			kindLbl = "Record"
		}
		lbl := fmt.Sprintf("↩ %s: %s", kindLbl, truncDisplay(n.Title, 18))
		tone := "muted"
		if isFocused {
			if c.panelFocused {
				tone = "focus"
			} else {
				tone = "accent"
			}
		}
		cx := c.grid.putText(x, y, lbl, tone, bg)
		return cx - x

	default:
		lead := ""
		kindTone := "info"
		titleTone := "text"
		if isFocused {
			lead = "▸ "
			if c.panelFocused {
				kindTone = "focus"
				titleTone = "focus"
			} else {
				kindTone = "accent"
				titleTone = "accent"
			}
		} else if onActive {
			titleTone = "accent"
		}
		glyph := singleCellIcon(n.Icon)
		cx := c.grid.putText(x, y, lead+glyph+" ", kindTone, bg)
		if n.TargetKind != "" {
			cx = c.grid.putText(cx, y, n.TargetKind+": ", kindTone, bg)
		}
		cx = c.grid.putText(cx, y, truncDisplay(n.Title, 22), titleTone, bg)
		if n.Status != "" {
			stTone := sanitizeGraphTone(n.StatusTone, "muted")
			cx = c.grid.putText(cx, y, " · "+truncDisplay(n.Status, 12), stTone, bg)
		}
		if n.Kind == values.RelationEdgePinned {
			cx = c.grid.putText(cx, y, " pinned", "success", bg)
		} else {
			cx = c.grid.putText(cx, y, " 1", "success", bg)
		}
		if n.HasHidden {
			cx = c.grid.putText(cx, y, " +", "muted", bg)
		}
		return cx - x
	}
}

func branchEdgeLabel(n values.RelationGraphNode) string {
	if n.EdgeName != "" {
		return n.EdgeName
	}
	return n.TargetKind
}

func branchArrowWidth(n values.RelationGraphNode) int {
	return max(9, displayWidth(branchEdgeLabel(n))+5)
}

func inlineArrowWidth(edgeName string) int {
	return max(8, displayWidth(edgeName)+5)
}

func compactNodeWidth(n values.RelationGraphNode) int {
	switch n.Kind {
	case values.RelationEdgeHasMany:
		name := n.EdgeName
		if name == "" {
			name = n.TargetKind
		}
		return displayWidth(fmt.Sprintf("▸ %s (%d) · pick 1", name, len(n.Targets)))
	case values.RelationEdgeCycle:
		kindLbl := values.HumanizeLabel(n.TargetKind)
		if kindLbl == "" {
			kindLbl = "Record"
		}
		return displayWidth(fmt.Sprintf("↩ %s: %s", kindLbl, truncDisplay(n.Title, 18)))
	default:
		w := 4 + displayWidth(n.TargetKind) + 2 + displayWidth(truncDisplay(n.Title, 22)) + 7
		if n.Status != "" {
			w += displayWidth(truncDisplay(n.Status, 12)) + 3
		}
		return w
	}
}

func measureCompactSubtree(n values.RelationGraphNode) (int, int) {
	maxW := compactNodeWidth(n)
	totalH := 1

	type pending struct {
		offsetX int
		child   values.RelationGraphNode
	}
	var subs []pending

	cur := &n
	chainX := 0
	for cur != nil && len(cur.Children) > 0 {
		var firstConcrete *values.RelationGraphNode
		for i := range cur.Children {
			if cur.Children[i].IsConcrete() && firstConcrete == nil {
				copied := cur.Children[i]
				firstConcrete = &copied
				continue
			}
			subs = append(subs, pending{offsetX: chainX + 2, child: cur.Children[i]})
		}
		if firstConcrete == nil {
			break
		}
		chainX += compactNodeWidth(*cur) + inlineArrowWidth(firstConcrete.EdgeName)
		maxW = max(maxW, chainX+compactNodeWidth(*firstConcrete))
		cur = firstConcrete
	}

	for _, ps := range subs {
		cw, ch := measureCompactSubtree(ps.child)
		totalH += ch
		needW := ps.offsetX + branchArrowWidth(ps.child) + cw + 2
		if needW > maxW {
			maxW = needW
		}
	}
	return maxW, totalH
}

func singleCellIcon(icon string) string {
	trimmed := strings.TrimSpace(icon)
	if trimmed == "" {
		return "◆"
	}
	runes := []rune(trimmed)
	if len(runes) == 1 && graphRuneWidth(runes[0]) == 1 {
		return trimmed
	}
	return "◆"
}

func sanitizeGraphTone(tone, fallback string) string {
	switch tone {
	case "focus", "accent", "info", "success", "warning", "error", "muted", "text", "title":
		return tone
	default:
		return fallback
	}
}

func graphRuneWidth(r rune) int {
	if r == 0 || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	if r >= 0x1100 && (r <= 0x115F ||
		r == 0x2329 || r == 0x232A ||
		(r >= 0x2E80 && r <= 0xA4CF && r != 0x303F) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x1F300 && r <= 0x1FAFF) ||
		(r >= 0x20000 && r <= 0x3FFFD)) {
		return 2
	}
	return 1
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += graphRuneWidth(r)
	}
	return w
}

func truncDisplay(s string, maxW int) string {
	s = strings.Join(strings.Fields(s), " ")
	if maxW <= 0 {
		return ""
	}
	if displayWidth(s) <= maxW {
		return s
	}
	if maxW == 1 {
		return "…"
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		rw := graphRuneWidth(r)
		if used+rw > maxW-1 {
			break
		}
		b.WriteRune(r)
		used += rw
	}
	b.WriteRune('…')
	return b.String()
}

func graphHeaderNode(id string, trail []string, maxDepth, historyCount, width int) ochazukeui.ViewNode {
	var runs []ochazukeui.InlineRun
	var plain strings.Builder
	add := func(text, tone string) {
		runs = append(runs, ochazukeui.InlineRun{Text: text, Tone: tone})
		plain.WriteString(text)
	}
	depthBadge := fmt.Sprintf("Hop %d/4", maxDepth)
	add(depthBadge, "info")
	if historyCount > 0 {
		backBadge := fmt.Sprintf(" · ↩ %d", historyCount)
		add(backBadge, "muted")
	}
	trailText := strings.Join(trail, " › ")
	avail := max(12, width-displayWidth(plain.String())-3)
	add(" · ", "muted")
	add(truncDisplay(trailText, avail), "accent")
	return ochazukeui.ViewNode{
		ID:   id + "/trail",
		Kind: ochazukeui.KindText,
		Tone: "accent",
		Box:  layout.Constraints{FixedH: 1},
		Props: map[string]any{
			"text": plain.String(),
			"runs": runs,
		},
	}
}
