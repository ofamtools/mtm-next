package ui

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/expr"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// ---- responsive weighted column rollover -----------------------------------

// PackResponsiveColumns arranges weighted horizontal columns with optional
// minWidth thresholds into a single HStack, a native equal-width KindGrid, or
// greedy wrapped KindHStack rows inside a KindVStack when minWidths exceed availW.
func PackResponsiveColumns(children []ochazukeui.ViewNode, pcts, minWidths []int, availW, gap int) ochazukeui.ViewNode {
	return packResponsiveColumns(children, pcts, minWidths, availW, gap)
}

func packResponsiveColumns(children []ochazukeui.ViewNode, pcts, minWidths []int, availW, gap int) ochazukeui.ViewNode {
	gap = max(0, gap)
	n := len(children)
	if n == 0 {
		return ochazukeui.ViewNode{Kind: ochazukeui.KindHStack, Gap: gap, Box: layout.Constraints{Flex: 1}}
	}
	kids := slices.Clone(children)
	effPcts := make([]int, n)
	effMins := make([]int, n)
	fallbackPct := max(1, 100/n)
	anyMin := false
	equalWeights := true
	sharedMinW := -1
	totalMin := 0
	for i := range n {
		w := fallbackPct
		if i < len(pcts) && pcts[i] > 0 {
			w = pcts[i]
		}
		effPcts[i] = w
		kids[i].Box.Flex = w
		if i > 0 && w != effPcts[0] {
			equalWeights = false
		}
		mw := 0
		if i < len(minWidths) && minWidths[i] > 0 {
			mw = minWidths[i]
			anyMin = true
		}
		effMins[i] = mw
		totalMin += mw
		if i == 0 {
			sharedMinW = mw
		} else if mw != sharedMinW {
			sharedMinW = 0
		}
	}
	if n > 1 {
		totalMin += gap * (n - 1)
	}
	if n == 1 || !anyMin {
		return ochazukeui.ViewNode{
			Kind:     ochazukeui.KindHStack,
			Gap:      gap,
			Box:      layout.Constraints{Flex: 1},
			Children: kids,
		}
	}
	if equalWeights && sharedMinW > 0 {
		return ochazukeui.ViewNode{
			Kind:     ochazukeui.KindGrid,
			Props:    values.Map{"columnOrder": "horizontal"},
			MinColW:  sharedMinW,
			Gap:      gap,
			Box:      layout.Constraints{Flex: 1},
			Children: kids,
		}
	}
	if availW <= 0 || totalMin <= availW {
		return ochazukeui.ViewNode{
			Kind:     ochazukeui.KindHStack,
			Gap:      gap,
			Box:      layout.Constraints{Flex: 1},
			Children: kids,
		}
	}

	// Greedily pack weighted columns into HStack rows so overflow columns roll smoothly.
	rows := [][]int{{0}}
	rowW := effMins[0]
	for i := 1; i < n; i++ {
		need := effMins[i]
		if rowW+gap+need <= availW {
			rows[len(rows)-1] = append(rows[len(rows)-1], i)
			rowW += gap + need
		} else {
			rows = append(rows, []int{i})
			rowW = need
		}
	}
	if len(rows) == 1 {
		return ochazukeui.ViewNode{
			Kind:     ochazukeui.KindHStack,
			Gap:      gap,
			Box:      layout.Constraints{Flex: 1},
			Children: kids,
		}
	}
	rowNodes := make([]ochazukeui.ViewNode, 0, len(rows))
	for rIdx, indices := range rows {
		rowKids := make([]ochazukeui.ViewNode, 0, len(indices))
		for _, idx := range indices {
			rowKids = append(rowKids, kids[idx])
		}
		rowNodes = append(rowNodes, ochazukeui.ViewNode{
			ID:       fmt.Sprintf("row/%d", rIdx),
			Kind:     ochazukeui.KindHStack,
			Gap:      gap,
			Box:      layout.Constraints{Flex: 1},
			Children: rowKids,
		})
	}
	return ochazukeui.ViewNode{
		Kind:     ochazukeui.KindVStack,
		Gap:      gap,
		Box:      layout.Constraints{Flex: 1},
		Facts:    map[string]any{"rolledOver": true, "rowCount": len(rowNodes)},
		Children: rowNodes,
	}
}

// ---- interactive visual layout canvas adapter ("layout-canvas") ------------

// ProjectLayoutCanvas projects a LayoutCanvas value object into a real ochazuke
// ViewNode tree with focus highlighting, live split preview overlays, borderless
// containers, and responsive minWidth column rollover.
func ProjectLayoutCanvas(id string, canvas values.LayoutCanvas, availW, gap int) ochazukeui.ViewNode {
	if id == "" {
		id = "layout-canvas"
	}
	gap = max(0, gap)
	focusPath := canvas.FocusedPath()
	var focusTarget string
	body := projectCanvasNode(id, canvas.Root, nil, focusPath, canvas.SplitPreview, availW, gap, &focusTarget)
	if body.ID == "" {
		body.ID = id + "/root"
	}
	facts := map[string]any{
		"view":         "layout-canvas",
		"focusPath":    focusPath,
		"leafCount":    len(canvas.LeafPaths()),
		"splitPreview": canvas.InSplitPreview(),
	}
	if canvas.InSplitPreview() {
		facts["splitDirection"] = canvas.SplitPreview.Direction
		facts["splitRatio"] = canvas.SplitPreview.Ratio
	}
	if !canvas.SourceRef.IsZero() {
		facts["sourceRef"] = canvas.SourceRef.String()
	}
	if !canvas.DraftRef.IsZero() {
		facts["draftRef"] = canvas.DraftRef.String()
	}
	props := map[string]any{}
	if focusTarget != "" {
		props["focusTarget"] = focusTarget
	}
	return ochazukeui.ViewNode{
		ID:       id,
		Kind:     ochazukeui.KindVStack,
		Box:      layout.Constraints{Flex: 1},
		Facts:    facts,
		Props:    props,
		Children: []ochazukeui.ViewNode{body},
	}
}

func (r *ViewRegistry) buildLayoutCanvas(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "layout-canvas")
	canvas, err := canvasFromViewInput(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	args := values.Args(in.Params)
	availW := args.Int("width", 0)
	if availW <= 0 && in.TerminalSize.Width > 0 {
		availW = in.TerminalSize.Width
	}
	gap := args.Int("gap", 1)
	node := ProjectLayoutCanvas(id, canvas, availW, gap)
	if in.Record != nil && !in.Record.Ref().IsZero() {
		node.Ref = coreRef(in.Record.Ref())
	}
	return node, nil
}

func canvasFromViewInput(in values.ViewInput) (values.LayoutCanvas, error) {
	if raw, ok := in.Params["canvas"]; ok && raw != nil {
		switch v := raw.(type) {
		case values.LayoutCanvas:
			return v.Clone(), nil
		case *values.LayoutCanvas:
			if v != nil {
				return v.Clone(), nil
			}
		case values.Map:
			return values.LayoutCanvasFromMap(v)
		}
	}
	for _, key := range []string{"layoutTree", "root"} {
		if raw, ok := in.Params[key]; ok && raw != nil {
			root, ok, err := layoutNodeFromRaw(raw)
			if err != nil {
				return values.LayoutCanvas{}, err
			}
			if ok {
				return hydrateCanvasParams(root, in.Params), nil
			}
		}
	}
	if in.Record != nil {
		raw := in.Record.Raw()
		for _, key := range []string{"layoutTree", "root"} {
			if field, ok := raw[key].(values.Map); ok && len(field) > 0 {
				if _, isTemplate := field["split"]; isTemplate {
					return hydrateCanvasParams(values.LayoutNodeFromTemplateMap(field), in.Params), nil
				}
				if _, isTemplate := field["stack"]; isTemplate {
					return hydrateCanvasParams(values.LayoutNodeFromTemplateMap(field), in.Params), nil
				}
				root, err := values.LayoutNodeFromMap(field)
				if err == nil {
					return hydrateCanvasParams(root, in.Params), nil
				}
			}
		}
	}
	return values.DefaultLayoutCanvas(values.Ref{}, values.Ref{}), nil
}

func layoutNodeFromRaw(raw any) (values.LayoutNode, bool, error) {
	switch v := raw.(type) {
	case values.LayoutNode:
		return v.Clone(), true, nil
	case *values.LayoutNode:
		if v == nil {
			return values.LayoutNode{}, false, nil
		}
		return v.Clone(), true, nil
	case values.Map:
		n, err := values.LayoutNodeFromMap(v)
		return n, err == nil, err
	}
	return values.LayoutNode{}, false, nil
}

func hydrateCanvasParams(root values.LayoutNode, params values.Map) values.LayoutCanvas {
	args := values.Args(params)
	src, _ := args.Ref("sourceRef")
	draft, _ := args.Ref("draftRef")
	c := values.NewLayoutCanvas(root, src, draft)
	if fp, ok := params["focusPath"].([]int); ok {
		c = c.FocusLeaf(fp)
	}
	if sp, ok := params["splitPreview"].(*values.SplitPreview); ok && sp != nil {
		c.SplitPreview = sp.Clone()
	} else if sp, ok := params["splitPreview"].(values.SplitPreview); ok && sp.Direction != "" {
		c.SplitPreview = sp.Clone()
	}
	return c
}

func projectCanvasNode(
	rootID string,
	node values.LayoutNode,
	path []int,
	focusPath []int,
	splitPreview *values.SplitPreview,
	availW, gap int,
	focusTarget *string,
) ochazukeui.ViewNode {
	nid := canvasNodeID(rootID, node, path)
	if node.IsLeaf() {
		isFocused := slices.Equal(path, focusPath)
		if isFocused {
			*focusTarget = nid
		}
		return projectCanvasLeaf(nid, node, path, isFocused, splitPreview)
	}
	n := len(node.Children)
	children := make([]ochazukeui.ViewNode, 0, n)
	pcts := make([]int, 0, n)
	minWidths := make([]int, 0, n)
	totalPct := 0
	for _, ch := range node.Children {
		if ch.Pct > 0 {
			totalPct += ch.Pct
		}
	}
	if totalPct <= 0 {
		totalPct = 100
	}
	for i, ch := range node.Children {
		childPath := append(slices.Clone(path), i)
		childAvailW := availW
		if node.Direction == values.LayoutDirVertical && availW > 0 {
			p := ch.Pct
			if p <= 0 {
				p = max(1, 100/n)
			}
			childAvailW = max(1, (availW-gap*(n-1))*p/totalPct)
		}
		proj := projectCanvasNode(rootID, ch, childPath, focusPath, splitPreview, childAvailW, gap, focusTarget)
		children = append(children, proj)
		pcts = append(pcts, ch.Pct)
		minWidths = append(minWidths, ch.MinWidth)
	}
	var container ochazukeui.ViewNode
	if node.Direction == values.LayoutDirVertical {
		container = packResponsiveColumns(children, pcts, minWidths, availW, gap)
		container.ID = nid
		for i := range container.Children {
			if strings.HasPrefix(container.Children[i].ID, "row/") {
				container.Children[i].ID = nid + "/" + container.Children[i].ID
			}
		}
	} else {
		for i := range children {
			w := pcts[i]
			if w <= 0 {
				w = max(1, 100/n)
			}
			children[i].Box.Flex = w
		}
		container = ochazukeui.ViewNode{
			ID:       nid,
			Kind:     ochazukeui.KindVStack,
			Gap:      gap,
			Box:      layout.Constraints{Flex: max(1, node.Pct)},
			Children: children,
		}
	}
	if node.Pct > 0 {
		container.Box.Flex = node.Pct
	}
	return container
}

func projectCanvasLeaf(nid string, leaf values.LayoutNode, path []int, focused bool, splitPreview *values.SplitPreview) ochazukeui.ViewNode {
	title := leaf.Title
	if title == "" {
		title = leaf.ID
	}
	if title == "" {
		title = "Region"
	}
	border := leaf.Border
	if border == "" {
		border = values.LayoutBorderRounded
	}
	borderless := border == values.LayoutBorderNone

	badges := canvasLeafBadges(leaf, borderless, focused)
	facts := map[string]any{
		"canvasRegion": true,
		"regionID":     leaf.ID,
		"focused":      focused,
		"pct":          leaf.Pct,
		"minWidth":     leaf.MinWidth,
		"border":       border,
		"borderless":   borderless,
		"path":         slices.Clone(path),
	}
	if leaf.ViewKey != "" {
		facts["viewKey"] = leaf.ViewKey
	}
	if leaf.ViewRef != "" {
		facts["viewRef"] = leaf.ViewRef
	}
	if leaf.TemplateRef != "" {
		facts["templateRef"] = leaf.TemplateRef
	}
	if leaf.ScopeRef != "" {
		facts["scopeRef"] = leaf.ScopeRef
	}

	var children []ochazukeui.ViewNode
	if borderless && focused {
		// Subtle focus indicator bar only on the active borderless region in canvas mode.
		indicator := canvasBorderlessFocusHeader(nid+"/focus-bar", title, badges)
		children = append(children, indicator)
	}
	if focused && splitPreview != nil && splitPreview.Direction != "" {
		facts["splitPreview"] = true
		facts["splitDirection"] = splitPreview.Direction
		facts["splitRatio"] = splitPreview.Ratio
		children = append(children, buildGhostSplitOverlay(nid+"/split-preview", *splitPreview)...)
	} else {
		children = append(children, buildCanvasLeafBody(nid+"/body", title, leaf, borderless, focused)...)
	}

	flex := leaf.Pct
	if flex <= 0 {
		flex = 100
	}
	if borderless {
		node := ochazukeui.ViewNode{
			ID:        nid,
			Kind:      ochazukeui.KindVStack,
			Focusable: true,
			Border:    false,
			Box:       layout.Constraints{Flex: flex},
			Facts:     facts,
			Props:     map[string]any{"borderStyle": values.LayoutBorderNone},
			Children:  children,
		}
		if focused {
			node.Tone = "focus"
		}
		return node
	}

	props := map[string]any{"borderStyle": border}
	tone := ""
	if focused {
		tone = "focus"
		props["borderToken"] = "focus.border"
	}
	return ochazukeui.ViewNode{
		ID:        nid,
		Kind:      ochazukeui.KindPanel,
		Title:     title,
		Tone:      tone,
		Focusable: true,
		Border:    true,
		Badges:    badges,
		Box:       layout.Constraints{Flex: flex},
		Facts:     facts,
		Props:     props,
		Children:  children,
	}
}

func canvasLeafBadges(leaf values.LayoutNode, borderless, focused bool) []ochazukeui.Badge {
	var badges []ochazukeui.Badge
	pct := leaf.Pct
	if pct <= 0 {
		pct = 100
	}
	pctTone := "muted"
	if focused {
		pctTone = "focus"
	}
	badges = append(badges, ochazukeui.Badge{Text: fmt.Sprintf("%d%%", pct), Tone: pctTone})
	if leaf.MinWidth > 0 {
		badges = append(badges, ochazukeui.Badge{Text: fmt.Sprintf("min:%d", leaf.MinWidth), Tone: "info"})
	}
	if borderless {
		badges = append(badges, ochazukeui.Badge{Text: "borderless", Tone: "warning"})
	}
	if target := canvasViewSummary(leaf); target != "" {
		badges = append(badges, ochazukeui.Badge{Text: target, Tone: "accent"})
	}
	return badges
}

func canvasViewSummary(leaf values.LayoutNode) string {
	if len(leaf.Items) > 0 {
		return fmt.Sprintf("content-stack (%d)", len(leaf.Items))
	}
	switch {
	case leaf.ViewKey != "":
		return leaf.ViewKey
	case leaf.ViewRef != "":
		return "view:" + leaf.ViewRef
	case leaf.TemplateRef != "":
		return "tpl:" + leaf.TemplateRef
	case leaf.ScopeRef != "":
		return "scope:" + leaf.ScopeRef
	default:
		return ""
	}
}

func canvasBorderlessFocusHeader(id, title string, badges []ochazukeui.Badge) ochazukeui.ViewNode {
	runs := []ochazukeui.InlineRun{
		{Text: "▸ ", Tone: "focus"},
		{Text: title, Tone: "focus"},
	}
	plain := "▸ " + title
	for _, b := range badges {
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " " + b.Text + " ", Tone: b.Tone},
		)
		plain += " [" + b.Text + "]"
	}
	return ochazukeui.ViewNode{
		ID:    id,
		Kind:  ochazukeui.KindText,
		Tone:  "focus",
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": plain, "runs": runs},
		Facts: map[string]any{"focusIndicator": true},
	}
}

func buildCanvasLeafBody(id, title string, leaf values.LayoutNode, borderless, focused bool) []ochazukeui.ViewNode {
	summary := canvasViewSummary(leaf)
	if summary == "" {
		summary = "Empty region · press a to add line · n to assign view · s to split"
		if !focused {
			summary = "Empty region"
		}
	} else if leaf.ScopeRef != "" && leaf.ViewKey != "" {
		summary = fmt.Sprintf("%s (%s)", summary, leaf.ScopeRef)
	}
	var out []ochazukeui.ViewNode
	if borderless && !focused {
		head := textNode(id+"/title", title, "muted")
		head.Box = layout.Constraints{FixedH: 1}
		out = append(out, head)
	}
	tone := "muted"
	if canvasViewSummary(leaf) != "" {
		tone = "text"
	}
	body := textNode(id+"/summary", summary, tone)
	body.Box = layout.Constraints{FixedH: 1}
	out = append(out, body)
	return out
}

func buildGhostSplitOverlay(id string, preview values.SplitPreview) []ochazukeui.ViewNode {
	pcts := preview.Pcts()
	sep, keys := "│", "h/l"
	containerKind := ochazukeui.KindHStack
	if preview.Direction == values.LayoutDirHorizontal {
		sep, keys = "─", "k/j"
		containerKind = ochazukeui.KindVStack
	}
	parts := make([]string, len(pcts))
	panes := make([]ochazukeui.ViewNode, len(pcts))
	for i, pct := range pcts {
		parts[i] = fmt.Sprintf("%d%%", pct)
		letter := string(rune('A' + i))
		tone := "accent"
		var props map[string]any
		if i == 0 {
			tone = "focus"
			props = map[string]any{"borderToken": "focus.border"}
		}
		panes[i] = ochazukeui.ViewNode{
			ID:     fmt.Sprintf("%s/%d", id, i),
			Kind:   ochazukeui.KindPanel,
			Title:  fmt.Sprintf("%d%%", pct),
			Tone:   tone,
			Border: true,
			Box:    layout.Constraints{Flex: pct},
			Props:  props,
			Children: []ochazukeui.ViewNode{
				textNode(fmt.Sprintf("%s/%d/label", id, i), fmt.Sprintf("Region %s · %d%%", letter, pct), tone),
			},
		}
	}
	prefix := fmt.Sprintf("Split %s", preview.Direction)
	if len(pcts) > values.MinSplitCount {
		prefix = fmt.Sprintf("Split %s (%d)", preview.Direction, len(pcts))
	}
	bannerText := fmt.Sprintf("%s: %s (+/- · %s · enter · esc)", prefix, strings.Join(parts, " "+sep+" "), keys)
	banner := textNode(id+"/banner", bannerText, "focus")
	banner.Box = layout.Constraints{FixedH: 1}
	banner.Facts = map[string]any{
		"splitPreview":   true,
		"splitDirection": preview.Direction,
		"splitRatio":     pcts[0],
		"splitCount":     len(pcts),
	}
	ghost := ochazukeui.ViewNode{
		ID:       id + "/ghost",
		Kind:     containerKind,
		Gap:      1,
		Box:      layout.Constraints{Flex: 1},
		Facts:    map[string]any{"ghostSplit": true, "splitDirection": preview.Direction, "splitRatio": pcts[0], "splitCount": len(pcts)},
		Children: panes,
	}
	return []ochazukeui.ViewNode{banner, ghost}
}

func canvasNodeID(rootID string, node values.LayoutNode, path []int) string {
	if node.ID != "" {
		return rootID + "/node/" + node.ID
	}
	if len(path) == 0 {
		return rootID + "/node/root"
	}
	parts := make([]string, len(path))
	for i, idx := range path {
		parts[i] = strconv.Itoa(idx)
	}
	return rootID + "/node/" + strings.Join(parts, ".")
}

// ---- polymorphic surface template helpers (record.card / record.chip) ------

func defaultSurfaceTemplateRef(viewID string) string {
	switch viewID {
	case "record.card":
		return "record.card.default"
	case "record.chip":
		return "record.chip.default"
	case "record.row":
		return "record.row.default"
	default:
		return ""
	}
}

func customTemplatesEnabled(reader values.GraphReader, params values.Map) bool {
	if params != nil {
		if b, ok := params["customTemplates"].(bool); ok {
			return b
		}
		if b, ok := params["ui.customTemplates"].(bool); ok {
			return b
		}
	}
	if reader != nil {
		if rec, err := reader.Load(values.Ref{Kind: "setting", ID: "ui.customTemplates"}); err == nil {
			if b, ok := rec.Field("value").AsBool(); ok {
				return b
			}
		}
	}
	return true
}

func resolveSurfaceViewWithParams(reader values.GraphReader, viewID string, rec values.Record, params values.Map) (SurfaceView, bool) {
	if reader == nil || viewID == "" || !customTemplatesEnabled(reader, params) {
		return SurfaceView{}, false
	}
	var view struct {
		TemplateRef string
		Variants    []variation
	}
	if err := definition(reader, "view", viewID, &view); err != nil {
		return SurfaceView{}, false
	}
	stock := defaultSurfaceTemplateRef(viewID)
	raw := rec.Raw()
	for _, v := range view.Variants {
		if v.TemplateRef == "" {
			continue
		}
		if v.ForKind != "" && v.ForKind != rec.Kind() {
			continue
		}
		guard, err := expr.Parse(v.When)
		if err != nil {
			continue
		}
		if !guard.Eval(raw) {
			continue
		}
		if v.ForKind == "" && v.TemplateRef == stock {
			continue
		}
		return SurfaceView{
			ViewID:      viewID,
			TemplateRef: v.TemplateRef,
			ForKind:     v.ForKind,
			When:        v.When,
			Custom:      true,
		}, true
	}
	if view.TemplateRef != "" && view.TemplateRef != stock {
		return SurfaceView{
			ViewID:      viewID,
			TemplateRef: view.TemplateRef,
			Custom:      true,
		}, true
	}
	return SurfaceView{}, false
}

func (r *ViewRegistry) resolveSurfaceTemplate(reader values.GraphReader, viewID string, rec values.Record, params values.Map) (*composition, bool) {
	return resolveSurfaceTemplateWithRegistry(reader, r, viewID, rec, params)
}

func resolveSurfaceTemplateWithRegistry(reader values.GraphReader, views *ViewRegistry, viewID string, rec values.Record, params values.Map) (*composition, bool) {
	sv, ok := resolveSurfaceViewWithParams(reader, viewID, rec, params)
	if !ok {
		return nil, false
	}
	compile := func() (*composition, error) {
		c := &composition{views: views, templateRef: sv.TemplateRef, templates: make(map[string]*part)}
		if err := c.load(reader, sv.TemplateRef); err != nil {
			return nil, err
		}
		c.root = c.templates[sv.TemplateRef]
		return c, nil
	}
	if views != nil && reader.Rev() > 0 {
		key := compositionLookupKey(views.Revision(), reader.Rev(), "surface:"+viewID, sv.TemplateRef, nil)
		c, err := views.getOrCompileComposition(key, compile)
		if err != nil || c == nil || c.root == nil {
			return nil, false
		}
		return c, true
	}
	c, err := compile()
	if err != nil || c == nil || c.root == nil {
		return nil, false
	}
	return c, true
}

func applyPartChrome(node ochazukeui.ViewNode, p *part, rec values.Record) ochazukeui.ViewNode {
	if p == nil || node.Kind == "" {
		return node
	}
	if p.Title != "" && node.Title == "" {
		node.Title = interpolate(p.Title, rec)
	}
	if p.Pct > 0 && node.Box.Flex == 0 {
		node.Box.Flex = p.Pct
	}
	switch strings.ToLower(strings.TrimSpace(p.Border)) {
	case values.LayoutBorderNone:
		node.Border = false
	case values.LayoutBorderRounded, values.LayoutBorderNormal:
		node.Border = true
		if node.Props == nil {
			node.Props = map[string]any{}
		}
		node.Props["borderStyle"] = strings.ToLower(strings.TrimSpace(p.Border))
	}
	return node
}

// recordResolveReader adapts a Record's private reader via Record.Resolve so
// polymorphic surface views resolve with zero caller changes.
type recordResolveReader struct {
	rec values.Record
}

func (r recordResolveReader) Load(ref values.Ref) (values.Record, error) {
	return r.rec.Resolve(ref)
}
func (recordResolveReader) Query(values.QuerySpec) (values.RecordSet, error) {
	return values.RecordSet{}, fmt.Errorf("ui: surface reader does not support query")
}
func (recordResolveReader) Related(values.Ref, string) ([]values.Record, error) { return nil, nil }
func (recordResolveReader) Schema(string) (values.Schema, bool)                 { return values.Schema{}, false }
func (recordResolveReader) Rev() int64                                          { return 0 }

func surfaceReaderFor(in values.ViewInput, rec values.Record) values.GraphReader {
	if reader, ok := in.Params["reader"].(values.GraphReader); ok && reader != nil {
		return reader
	}
	if provider, ok := any(rec).(interface{ Reader() values.GraphReader }); ok {
		if reader := provider.Reader(); reader != nil {
			return reader
		}
	}
	return recordResolveReader{rec: rec}
}

func (r *ViewRegistry) renderSurfaceCard(
	cid string,
	rec values.Record,
	index int,
	active bool,
	in values.ViewInput,
	opts cardRenderOptions,
	badges []ochazukeui.Badge,
) (ochazukeui.ViewNode, bool) {
	cardViewID := param(in, "cardViewRef", "record.card")
	reader := surfaceReaderFor(in, rec)
	comp, ok := r.resolveSurfaceTemplate(reader, cardViewID, rec, in.Params)
	if !ok {
		return ochazukeui.ViewNode{}, false
	}
	buildLeaf := func(leafKey string, leafIn values.ViewInput, _ bool) (ochazukeui.ViewNode, error) {
		return r.Build(leafKey, leafIn)
	}
	rendered, err := comp.render(comp.root, cid+"/custom", templateRecordInput(in, rec), buildLeaf, true)
	if err != nil || rendered.Kind == "" {
		return ochazukeui.ViewNode{}, false
	}
	cardBadges := slices.Clone(badges)
	if opts.focused && active {
		cardBadges = append(cardBadges, ochazukeui.Badge{Text: "▸", Tone: "focus"})
	}
	spec := cardSpecFor(rec)
	colorBy := opts.colorBy
	if comp.root != nil && comp.root.ColorBy != "" {
		colorBy = comp.root.ColorBy
	}
	accent, bg := cardAccentAndBg(rec, spec, colorBy)
	if comp.root != nil && comp.root.StatusField != "" {
		st := strings.ToLower(strings.TrimSpace(rec.Field(comp.root.StatusField).DisplayText()))
		if mapped := strings.TrimSpace(comp.root.ToneMap[st]); mapped != "" {
			accent = mapped
		} else if fTone := rec.Field(comp.root.StatusField).Tone; fTone != "" {
			accent = fTone
		}
	}
	cardTitle := cardAnchorTitle(rec)
	if comp.root != nil && comp.root.OwnTitle {
		cardTitle = ""
	}
	return ochazukeui.ViewNode{
		ID:        cid,
		Kind:      ochazukeui.KindCard,
		Title:     cardTitle,
		Ref:       coreRef(rec.Ref()),
		Focusable: true,
		Badges:    cardBadges,
		Facts: map[string]any{
			"active":         active,
			"nounKind":       rec.Kind(),
			"customTemplate": comp.templateRef,
			"cardViewRef":    cardViewID,
		},
		Props: map[string]any{
			"collapsed":      false,
			"seam":           "collapsed",
			"cardAccent":     accent,
			"cardBg":         bg,
			"cardIndex":      index,
			"customTemplate": comp.templateRef,
		},
		Children: []ochazukeui.ViewNode{rendered},
	}, true
}

func (r *ViewRegistry) renderSurfaceChip(
	cid string,
	rec values.Record,
	selected bool,
	in values.ViewInput,
) (ochazukeui.ViewNode, bool) {
	chipViewID := param(in, "chipViewRef", "record.chip")
	reader := surfaceReaderFor(in, rec)
	comp, ok := r.resolveSurfaceTemplate(reader, chipViewID, rec, in.Params)
	if !ok {
		return ochazukeui.ViewNode{}, false
	}
	buildLeaf := func(leafKey string, leafIn values.ViewInput, _ bool) (ochazukeui.ViewNode, error) {
		return r.Build(leafKey, leafIn)
	}
	rendered, err := comp.render(comp.root, cid, templateRecordInput(in, rec), buildLeaf, true)
	if err != nil || rendered.Kind == "" {
		return ochazukeui.ViewNode{}, false
	}
	rendered.ID = cid
	rendered.Ref = coreRef(rec.Ref())
	if rendered.Facts == nil {
		rendered.Facts = map[string]any{}
	} else {
		rendered.Facts = maps.Clone(rendered.Facts)
	}
	rendered.Facts["customTemplate"] = comp.templateRef
	rendered.Facts["chipViewRef"] = chipViewID
	if selected {
		rendered.Facts["selected"] = true
	}
	return rendered, true
}

// buildChips renders field value chips or record chips, implicitly honoring
// polymorphic kind-overloaded "record.chip" (or chipViewRef) templates.
func (r *ViewRegistry) buildChips(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "chips")
	set := inputSet(in)
	args := values.Args(in.Params)
	pillStyle := args.Bool("pillStyle", false)
	_, hasFocused := in.Params["focused"]
	regionFocused := !hasFocused || args.Bool("focused", false)
	var kids []ochazukeui.ViewNode
	if field := param(in, "field", ""); field != "" {
		for i, opt := range set.PossibleValues(field) {
			chip := textNode(fmt.Sprintf("%s/%d", id, i), opt.Label, opt.Tone)
			chip.Badges = []ochazukeui.Badge{{Text: fmt.Sprint(opt.Count), Tone: "muted"}}
			chip.Facts = map[string]any{"value": opt.Value}
			kids = append(kids, chip)
		}
	} else {
		for i, rec := range set.Items() {
			cid := fmt.Sprintf("%s/%d", id, i)
			cursorSelected := in.Nav != nil && in.Nav.Window().Cursor == i && (!pillStyle || regionFocused)
			if custom, ok := r.renderSurfaceChip(cid, rec, cursorSelected, in); ok {
				kids = append(kids, custom)
				continue
			}
			if pillStyle {
				chip := pillChipNodeWithOptions(cid, rec, cursorSelected, args.Bool("removablePills", false))
				if rg := strings.TrimSpace(rec.Field("rowGroup").DisplayText()); rg != "" {
					chip.Facts["rowGroup"] = rg
				}
				kids = append(kids, chip)
				continue
			}
			tone := rec.Field("tone").DisplayText()
			if tone == "" {
				tone = "accent"
			}
			label := rec.Title()
			if selected, _ := rec.Field("selected").AsBool(); selected {
				label = "✓ " + label
			}
			if cursorSelected {
				label = "▸ " + label
			}
			chip := textNode(cid, label, tone)
			chip.Ref = coreRef(rec.Ref())
			kids = append(kids, chip)
		}
	}
	perRow := args.Int("chipsPerRow", 0)
	if pillStyle {
		maxW := args.Int("contentWidth", 0)
		if w := args.Int("width", 0); w > 0 && (maxW <= 0 || w < maxW) {
			maxW = w
		}
		node := pillChipRows(id, kids, perRow, args.String("contentAlign", ""), maxW)
		if gap := max(0, args.Int("bottomGap", 0)); gap > 0 && len(node.Children) > 0 {
			for i := range gap {
				node.Children = append(node.Children, ochazukeui.ViewNode{
					ID:    fmt.Sprintf("%s/gap-%d", id, i),
					Kind:  ochazukeui.KindText,
					Box:   layout.Constraints{FixedH: 1},
					Props: map[string]any{"text": ""},
					Facts: map[string]any{"spacer": true},
				})
			}
			node.Box.FixedH += gap
		}
		return node, nil
	}
	if perRow > 0 {
		return chipRows(id, kids, perRow), nil
	}
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindHStack, Gap: 1, Children: kids}, nil
}

// chipRows lays chips out in reading order, perRow to a line, with the same
// column edges on every line.
func chipRows(id string, chips []ochazukeui.ViewNode, perRow int) ochazukeui.ViewNode {
	rows := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack}
	for line := range slices.Chunk(chips, perRow) {
		row := ochazukeui.ViewNode{ID: fmt.Sprintf("%s/row-%d", id, len(rows.Children)), Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1}}
		for i := range perRow {
			cell := ochazukeui.ViewNode{ID: fmt.Sprintf("%s/space-%d", row.ID, i), Kind: ochazukeui.KindVStack}
			if i < len(line) {
				cell = line[i]
			}
			cell.Box.Flex = 1
			row.Children = append(row.Children, cell)
		}
		rows.Children = append(rows.Children, row)
	}
	return rows
}
