package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

// registerStudioCanvasSteps wires all declarative canvas.* verbs from
// subsystems/catalog/verbs.json into the Prototype step table.
func (p *Prototype) registerStudioCanvasSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	for _, action := range []string{
		"cycleSplit", "adjustSplit", "adjustSplitCount", "applySplit", "cancelSplit",
		"resizeEdge", "toggleBorder", "assignView", "removeRegion",
		"nextRegion", "prevRegion", "setMinWidth", "toggleWireframe",
		"addLine", "editLine", "removeLine", "moveLine",
	} {
		act := action
		steps["canvas."+act] = func(rs values.RunState, a values.Args) values.RunState {
			return p.runStudioCanvas(rs, act, a)
		}
	}
}

func (p *Prototype) runStudioCanvas(rs values.RunState, action string, a values.Args) values.RunState {
	page := rs.Screen().Top().Page()
	d, found := findDesignerOnPage(page)
	if !found || len(d.tabs) == 0 {
		return rs.Fail(fmt.Errorf("open Builder Studio first"))
	}
	d.syncSelectionFromPage(page)
	d.notice, d.noticeTone = "", ""

	rec, err := d.ensureCanvasTarget()
	if err != nil {
		return rs.Fail(err)
	}
	canvas := d.ensureCanvasFor(rec)
	mutated := false

	switch action {
	case "cycleSplit":
		if dir := strings.ToLower(strings.TrimSpace(a.String("direction", ""))); dir != "" {
			if dir != values.LayoutDirVertical && dir != values.LayoutDirHorizontal {
				return rs.Fail(fmt.Errorf("unknown split direction %q (want vertical or horizontal)", dir))
			}
			canvas = canvas.Clone()
			canvas.SplitPreview = &values.SplitPreview{Direction: dir, Ratio: values.DefaultLayoutSplitRatio}
		} else {
			canvas = canvas.CycleSplit()
		}
		if canvas.InSplitPreview() {
			d.notice = fmt.Sprintf("Split preview: %s %d/%d", canvas.SplitPreview.Direction, canvas.SplitPreview.Ratio, 100-canvas.SplitPreview.Ratio)
			d.noticeTone = "info"
		} else {
			d.notice, d.noticeTone = "Split preview cleared", "info"
		}

	case "adjustSplit":
		if !canvas.InSplitPreview() {
			return d.show(p, rs)
		}
		if ratio, ok := a["ratio"]; ok {
			if r := (values.Args{"ratio": ratio}).Int("ratio", 0); r > 0 {
				canvas = canvas.Clone()
				canvas.SplitPreview.Ratio = max(values.MinLayoutPct, min(r, values.MaxLayoutPct))
			}
		} else {
			delta := firstNonZeroInt(a.Int("delta", 0), a.Int("dx", 0), a.Int("dy", 0))
			if delta == 0 {
				delta = values.LayoutResizeStep
			}
			canvas = canvas.AdjustSplitPreview(delta)
		}
		pcts := canvas.SplitPreview.Pcts()
		d.notice = fmt.Sprintf("Split ratio %s", formatPcts(pcts))
		d.noticeTone = "info"

	case "adjustSplitCount":
		if !canvas.InSplitPreview() {
			return d.show(p, rs)
		}
		delta := a.Int("delta", 1)
		canvas = canvas.AdjustSplitCount(delta)
		pcts := canvas.SplitPreview.Pcts()
		d.notice = fmt.Sprintf("Split %s (%d): %s", canvas.SplitPreview.Direction, len(pcts), formatPcts(pcts))
		d.noticeTone = "info"

	case "applySplit":
		if !canvas.InSplitPreview() {
			// When not previewing a split, focus the Inspector on the highlighted region.
			d.canvas, d.hasCanvas, d.canvasRef = canvas, true, rec.Ref()
			if d.inspectorID != "" {
				rs = rs.WithScreen(rs.Screen().UpdateRegion(d.innerHostID, func(host values.Region) values.Region {
					if child, ok := host.InnerTabs().ActivePage(); ok {
						pages := host.InnerTabs().Pages()
						active := host.InnerTabs().Active()
						pages[active] = child.Focus(d.inspectorID)
						return host.WithInnerTabs(values.NewTabBar(pages, active))
					}
					return host
				}))
			}
			d.notice, d.noticeTone = "Focused Inspector on canvas region", "info"
			d.refreshWithSize(p, rs.Screen().Size())
			return d.show(p, rs)
		}
		canvas = canvas.ApplySplit()
		mutated = true
		d.notice, d.noticeTone = fmt.Sprintf("Split applied (%d regions)", len(canvas.LeafPaths())), "success"

	case "cancelSplit":
		canvas = canvas.CancelSplit()
		d.notice, d.noticeTone = "Split cancelled", "info"

	case "resizeEdge":
		axis, edge, delta := parseCanvasResizeArgs(a)
		if delta == 0 {
			return d.show(p, rs)
		}
		canvas = canvas.ResizeEdge(axis, edge, delta)
		mutated = true
		if leaf, ok := canvas.FocusedNode(); ok {
			d.notice, d.noticeTone = fmt.Sprintf("Resized %s to %d%%", cmp.Or(leaf.Title, leaf.ID), leaf.Pct), "info"
		}

	case "toggleBorder":
		if explicit := strings.TrimSpace(a.String("border", "")); explicit != "" {
			canvas = canvas.SetBorder(explicit)
		} else {
			canvas = canvas.ToggleBorder()
		}
		mutated = true
		if leaf, ok := canvas.FocusedNode(); ok {
			d.notice, d.noticeTone = fmt.Sprintf("Border %s on %s", leaf.Border, cmp.Or(leaf.Title, leaf.ID)), "info"
		}

	case "toggleWireframe":
		d.canvasWireframe = !d.canvasWireframe
		if d.canvasWireframe {
			d.notice, d.noticeTone = "Canvas: wireframe view (w to show live)", "info"
		} else {
			d.notice, d.noticeTone = "Canvas: unified live view (w for wireframe)", "info"
		}

	case "setMinWidth":
		minW := max(0, a.Int("minWidth", a.Int("value", 0)))
		canvas = canvas.SetMinWidth(minW)
		mutated = true
		if leaf, ok := canvas.FocusedNode(); ok {
			d.notice, d.noticeTone = fmt.Sprintf("MinWidth %d on %s", leaf.MinWidth, cmp.Or(leaf.Title, leaf.ID)), "info"
		}

	case "addLine", "editLine", "removeLine", "moveLine":
		return p.runStudioCanvasContent(rs, &d, rec, canvas, action, a)

	case "assignView":
		viewKey := strings.TrimSpace(a.String("viewKey", ""))
		viewRef := refIDArg(a, "viewRef")
		templateRef := refIDArg(a, "templateRef")
		scopeRef := refIDArg(a, "scopeRef")
		title := strings.TrimSpace(a.String("title", ""))
		if viewKey == "" && viewRef == "" && templateRef == "" && scopeRef == "" {
			d.canvas, d.hasCanvas, d.canvasRef = canvas, true, rec.Ref()
			rs = d.show(p, rs)
			return p.openCanvasViewPicker(rs, &d)
		}
		if leaf, ok := canvas.FocusedNode(); ok {
			if viewKey == "" && viewRef == "" && templateRef == "" {
				viewKey, viewRef, templateRef = leaf.ViewKey, leaf.ViewRef, leaf.TemplateRef
			}
			if scopeRef == "" {
				scopeRef = leaf.ScopeRef
			}
		}
		canvas = canvas.AssignView(viewKey, viewRef, templateRef, scopeRef)
		if values.IsContentViewKey(viewKey) {
			canvas = seedPrimitiveView(canvas, viewKey)
		}
		if title != "" {
			canvas = canvas.SetTitle(title)
		}
		mutated = true
		label := cmp.Or(viewKey, viewRef, templateRef, scopeRef)
		d.notice, d.noticeTone = "Assigned "+label, "success"

	case "removeRegion":
		before := len(canvas.LeafPaths())
		canvas = canvas.RemoveFocused()
		if len(canvas.LeafPaths()) == before {
			d.notice, d.noticeTone = "Cannot remove the only region", "warning"
		} else {
			mutated = true
			d.notice, d.noticeTone = fmt.Sprintf("Region removed (%d left)", len(canvas.LeafPaths())), "info"
		}

	case "nextRegion":
		if dir := strings.TrimSpace(a.String("direction", "")); dir != "" {
			canvas = canvas.MoveFocus(dir)
		} else {
			canvas = canvas.NextLeaf()
		}

	case "prevRegion":
		if dir := strings.TrimSpace(a.String("direction", "")); dir != "" {
			canvas = canvas.MoveFocus(dir)
		} else {
			canvas = canvas.PrevLeaf()
		}
	}

	d.canvas, d.hasCanvas, d.canvasRef = canvas, true, rec.Ref()
	if mutated {
		updated, patchErr := d.writeCanvasToSandbox(rec, canvas)
		if patchErr != nil {
			return rs.Fail(patchErr)
		}
		d.current = updated
		d.canvasRef = updated.Ref()
		d.canvas.DraftRef = updated.Ref()
	}

	d.refreshWithSize(p, rs.Screen().Size())
	return d.show(p, rs)
}

func (p *Prototype) openCanvasViewPicker(rs values.RunState, d *designer) values.RunState {
	var rows []values.Record
	addChoice := func(id, title, desc, viewKey, viewRef, templateRef, scopeRef string) {
		fields := values.Map{
			"id":          id,
			"title":       title,
			"description": desc,
			"viewKey":     viewKey,
			"viewRef":     viewRef,
			"templateRef": templateRef,
			"scopeRef":    scopeRef,
		}
		rows = append(rows, values.NewRecord(values.Ref{Kind: "choice", ID: id}, values.Schema{}, fields, nil, nil))
	}
	for _, spec := range []struct{ key, title, desc string }{
		{values.ContentKindText, "Label / Text", "Static text or {{field}} line primitive"},
		{values.ContentKindBadge, "Badge / Pill", "Styled pill badge primitive ({{priority}})"},
		{values.ContentKindField, "Record Field", "Labeled record field value primitive"},
		{values.ContentKindDivider, "Divider", "Horizontal rule / section divider (───)"},
		{values.ViewKeyContentStack, "Content Stack", "Line-by-line stack of labels, badges, fields & dividers"},
		{"table", "Table", "Built-in table view adapter"},
		{"tree", "Tree", "Built-in hierarchical tree adapter"},
		{"show", "Show", "Built-in record detail dossier adapter"},
		{"edit", "Edit", "Built-in record property editor adapter"},
		{"cards", "Cards", "Built-in polymorphic card grid adapter"},
		{"chips", "Chips", "Built-in polymorphic chip strip adapter"},
		{"swatch-strip", "Swatch Strip", "Horizontal row of solid-colored 2-space status squares for sub-items"},
		{"markdown", "Markdown", "Built-in markdown viewer adapter"},
		{"terminal", "Terminal", "Built-in live terminal adapter"},
	} {
		addChoice("adapter:"+spec.key, spec.title, spec.desc, spec.key, "", "", "")
	}
	if set, err := d.sandbox.Query(values.QuerySpec{Kind: "view"}); err == nil {
		for _, rec := range set.Items() {
			addChoice("view:"+rec.Ref().ID, "View: "+cmp.Or(rec.Title(), rec.Ref().ID), rec.Ref().String(), "", rec.Ref().ID, "", "")
		}
	}
	if set, err := d.sandbox.Query(values.QuerySpec{Kind: "template"}); err == nil {
		for _, rec := range set.Items() {
			addChoice("template:"+rec.Ref().ID, "Template: "+cmp.Or(rec.Title(), rec.Ref().ID), rec.Ref().String(), "", "", rec.Ref().ID, "")
		}
	}
	if set, err := d.sandbox.Query(values.QuerySpec{Kind: "view.scope"}); err == nil {
		for _, rec := range set.Items() {
			addChoice("scope:"+rec.Ref().ID, "Scope: "+cmp.Or(rec.Title(), rec.Ref().ID), rec.Ref().String(), "", "", "", rec.Ref().ID)
		}
	}
	return rs.Invoke(values.Command{
		Verb: "ui.pick",
		Args: values.Args{
			"title":  "Assign View / Component to Region",
			"items":  values.NewRecordSet(rows, nil),
			"onPick": "canvas.assignView",
			"onPickArgs": values.Map{
				"viewKey":     "$picked.viewKey",
				"viewRef":     "$picked.viewRef",
				"templateRef": "$picked.templateRef",
				"scopeRef":    "$picked.scopeRef",
			},
		},
	})
}

func (d *designer) ensureCanvasTarget() (values.Record, error) {
	ref := d.current.Ref()
	if ref.IsZero() && !d.preview.IsZero() {
		ref = d.preview
	}
	if ref.IsZero() {
		return values.Record{}, fmt.Errorf("select a page, view, or template to edit on the canvas")
	}
	rec, err := d.sandbox.Load(d.sandbox.origin(ref))
	if err != nil {
		return values.Record{}, err
	}
	if !isCanvasEditableKind(rec.Kind()) {
		return values.Record{}, fmt.Errorf("layout canvas edits page, view, or template records (got %s)", rec.Kind())
	}
	d.current = rec
	return rec, nil
}

func isCanvasEditableKind(kind string) bool {
	return kind == "page" || kind == "view" || kind == "template"
}

// ensureCanvasFor compiles a LayoutCanvas from rec while preserving the user's
// active focus path and split preview when still editing the same record.
func (d *designer) ensureCanvasFor(rec values.Record) values.LayoutCanvas {
	originRef, _ := d.sandbox.OriginOfCopy(rec.Ref())
	if originRef.IsZero() {
		originRef = d.sandbox.origin(rec.Ref())
	}
	compiled := compileCanvasFromRecord(rec, originRef)
	if d.hasCanvas && d.canvasRef == rec.Ref() {
		compiled = compiled.FocusLeaf(d.canvas.FocusedPath())
		if d.canvas.InSplitPreview() {
			compiled.SplitPreview = d.canvas.SplitPreview.Clone()
		}
	}
	d.canvas, d.hasCanvas, d.canvasRef = compiled, true, rec.Ref()
	return compiled
}

func compileCanvasFromRecord(rec values.Record, sourceRef values.Ref) values.LayoutCanvas {
	draftRef := rec.Ref()
	raw := rec.Raw()
	if rawTree, ok := raw["layoutTree"].(values.Map); ok && len(rawTree) > 0 {
		if root, err := values.LayoutNodeFromMap(rawTree); err == nil {
			return values.NewLayoutCanvas(root, sourceRef, draftRef)
		}
	}
	switch rec.Kind() {
	case "template":
		if rootMap, ok := raw["root"].(values.Map); ok && len(rootMap) > 0 {
			return values.NewLayoutCanvas(values.LayoutNodeFromTemplateMap(rootMap), sourceRef, draftRef)
		}
		return values.DefaultLayoutCanvas(sourceRef, draftRef)
	case "view":
		leaf := values.LayoutNode{
			ID:          "r1",
			Title:       cmp.Or(rec.Title(), rec.Ref().ID, "View"),
			Pct:         100,
			Border:      values.LayoutBorderRounded,
			ViewRef:     rec.Ref().ID,
			TemplateRef: values.Args(raw).String("templateRef", ""),
		}
		return values.NewLayoutCanvas(leaf, sourceRef, draftRef)
	case "page":
		cfg, err := values.DecodePageConfig(rec)
		if err != nil || len(cfg.Regions) == 0 {
			return values.DefaultLayoutCanvas(sourceRef, draftRef)
		}
		return canvasFromPageConfig(cfg, raw, sourceRef, draftRef)
	default:
		return values.DefaultLayoutCanvas(sourceRef, draftRef)
	}
}

func canvasFromPageConfig(cfg values.PageConfig, raw values.Map, sourceRef, draftRef values.Ref) values.LayoutCanvas {
	rawRegions := rawRegionMaps(raw["regions"])
	leaves := make([]values.LayoutNode, 0, len(cfg.Regions))
	for i, rc := range cfg.Regions {
		var rmap values.Map
		if i < len(rawRegions) {
			rmap = rawRegions[i]
		}
		border := values.LayoutBorderRounded
		if rmap != nil {
			if b := values.Args(rmap).String("border", ""); b != "" {
				border = b
			} else if values.Args(rmap).Bool("borderless", false) {
				border = values.LayoutBorderNone
			}
		}
		pct := 0
		if rmap != nil {
			pct = firstNonZeroInt(values.Args(rmap).Int("pct", 0), rc.HeightPct)
		} else {
			pct = rc.HeightPct
		}
		minW := 0
		if rmap != nil {
			minW = values.Args(rmap).Int("minWidth", 0)
		}
		leaf := values.LayoutNode{
			ID:          cmp.Or(rc.ID, fmt.Sprintf("r%d", i+1)),
			Title:       cmp.Or(rc.Title, rc.ID, fmt.Sprintf("Region %d", i+1)),
			Pct:         pct,
			MinWidth:    minW,
			Border:      border,
			ViewKey:     rc.ViewKey,
			ViewRef:     rc.ViewRef,
			TemplateRef: rc.TemplateRef,
			ScopeRef:    rc.ScopeRef,
			ViewParams:  values.CopyJSONMap(rc.ViewParams),
		}
		values.HydrateNodeContentItems(&leaf)
		leaves = append(leaves, leaf)
	}
	if len(leaves) == 1 {
		leaves[0].Pct = 100
		return values.NewLayoutCanvas(leaves[0], sourceRef, draftRef)
	}
	dir := values.LayoutDirVertical
	if cfg.Layout == "rows" || cfg.Layout == "stack" {
		dir = values.LayoutDirHorizontal
	}
	if splitRatio := values.Args(raw).Int("splitRatio", 0); len(leaves) == 2 && leaves[0].Pct == 0 && leaves[1].Pct == 0 && splitRatio > 0 && splitRatio < 100 {
		leaves[0].Pct = splitRatio
		leaves[1].Pct = 100 - splitRatio
	}
	root := values.LayoutNode{
		ID:        "split1",
		Direction: dir,
		Pct:       100,
		Children:  leaves,
	}
	return values.NewLayoutCanvas(root, sourceRef, draftRef)
}

func rawRegionMaps(raw any) []values.Map {
	switch list := raw.(type) {
	case []values.Map:
		return list
	case []any:
		out := make([]values.Map, len(list))
		for i, item := range list {
			if m, ok := item.(values.Map); ok {
				out[i] = m
			} else if m, ok := item.(map[string]any); ok {
				out[i] = values.Map(m)
			}
		}
		return out
	default:
		return nil
	}
}

// writeCanvasToSandbox writes the updated LayoutCanvas back into rec in
// *studioSandbox so Inspector, Diff, JSON, Undo/Redo, and Live Preview stay in sync.
func (d *designer) writeCanvasToSandbox(rec values.Record, canvas values.LayoutCanvas) (values.Record, error) {
	patch := values.Map{}
	switch rec.Kind() {
	case "template":
		patch["root"] = canvas.Root.ToTemplateMap()
	case "view":
		patch["layoutTree"] = canvas.Root.ToMap()
		if canvas.Root.IsLeaf() {
			if canvas.Root.TemplateRef != "" {
				patch["templateRef"] = canvas.Root.TemplateRef
			}
		}
	case "page":
		patch["layoutTree"] = canvas.Root.ToMap()
		patch["regions"] = compileCanvasRegions(canvas.Root, rawRegionMaps(rec.Raw()["regions"]))
		switch canvas.Root.Direction {
		case values.LayoutDirVertical:
			patch["layout"] = "columns"
			if len(canvas.Root.Children) == 2 && canvas.Root.Children[0].Pct > 0 {
				patch["splitRatio"] = canvas.Root.Children[0].Pct
			}
		case values.LayoutDirHorizontal:
			patch["layout"] = "rows"
		default:
			patch["layout"] = ""
		}
	default:
		return rec, fmt.Errorf("cannot write layout canvas to %s", rec.Kind())
	}
	saved, err := d.sandbox.Patch(rec.Ref(), patch)
	if err != nil {
		return values.Record{}, err
	}
	return saved.Record(), nil
}

func compileCanvasRegions(root values.LayoutNode, existing []values.Map) []any {
	byID := map[string]values.Map{}
	for _, m := range existing {
		if id := values.Args(m).String("id", ""); id != "" {
			byID[id] = m
		}
	}
	var leaves []values.LayoutNode
	collectCanvasLeaves(root, &leaves)
	out := make([]any, 0, len(leaves))
	for i, leaf := range leaves {
		id := cmp.Or(leaf.ID, fmt.Sprintf("r%d", i+1))
		rmap := values.Map{}
		if prev, ok := byID[id]; ok {
			maps.Copy(rmap, values.CopyJSONMap(prev))
		}
		rmap["id"] = id
		rmap["title"] = cmp.Or(leaf.Title, id)
		rmap["kind"] = inferRegionKindForLeaf(leaf, values.Args(rmap).String("kind", ""))
		if leaf.ViewKey != "" {
			rmap["viewKey"] = leaf.ViewKey
		} else {
			delete(rmap, "viewKey")
		}
		if leaf.ViewRef != "" {
			rmap["viewRef"] = leaf.ViewRef
		} else {
			delete(rmap, "viewRef")
		}
		if leaf.TemplateRef != "" {
			rmap["templateRef"] = leaf.TemplateRef
		} else {
			delete(rmap, "templateRef")
		}
		if leaf.ScopeRef != "" {
			rmap["scopeRef"] = leaf.ScopeRef
		} else {
			delete(rmap, "scopeRef")
		}
		if len(leaf.ViewParams) > 0 {
			rmap["viewParams"] = values.CopyJSONMap(leaf.ViewParams)
		} else {
			delete(rmap, "viewParams")
		}
		if leaf.Pct > 0 {
			rmap["pct"] = leaf.Pct
		}
		if leaf.MinWidth > 0 {
			rmap["minWidth"] = leaf.MinWidth
		} else {
			delete(rmap, "minWidth")
		}
		border := cmp.Or(leaf.Border, values.LayoutBorderRounded)
		rmap["border"] = border
		rmap["borderless"] = border == values.LayoutBorderNone
		ensureLeafDefaultSource(rmap, leaf)
		out = append(out, rmap)
	}
	return out
}

func collectCanvasLeaves(n values.LayoutNode, out *[]values.LayoutNode) {
	if n.IsLeaf() {
		*out = append(*out, n)
		return
	}
	for _, ch := range n.Children {
		collectCanvasLeaves(ch, out)
	}
}

func inferRegionKindForLeaf(leaf values.LayoutNode, fallback string) string {
	switch leaf.ViewKey {
	case "table", "tree", "cards", "chips", "list", "picker":
		return string(values.RegionList)
	case "edit", "form":
		return string(values.RegionForm)
	case "show", "markdown", "terminal", "code", "diff",
		values.ContentKindText, values.ContentKindBadge, values.ContentKindField, values.ContentKindDivider, values.ViewKeyContentStack:
		return string(values.RegionDetail)
	}
	if leaf.ScopeRef != "" || leaf.ViewRef != "" || leaf.TemplateRef != "" {
		return string(values.RegionList)
	}
	if fallback != "" {
		return fallback
	}
	return string(values.RegionDetail)
}

func ensureLeafDefaultSource(rmap values.Map, leaf values.LayoutNode) {
	if leaf.ScopeRef != "" {
		return
	}
	if _, has := rmap["source"]; has {
		return
	}
	switch rmap["kind"] {
	case string(values.RegionList):
		rmap["source"] = values.Map{"from": "query", "kind": "task"}
	default:
		if leaf.ViewKey == "" && leaf.ViewRef == "" && leaf.TemplateRef == "" {
			rmap["viewKey"] = "markdown"
			rmap["viewParams"] = values.Map{"markdown": fmt.Sprintf("Empty region `%s`", rmap["id"])}
		}
	}
}

// projectCanvasNodeMap compiles canvas into a JSON ViewNode map consumable by
// ui.buildStudioPreview's previewNode parameter.
func projectCanvasNodeMap(canvas values.LayoutCanvas, availW int) (map[string]any, bool) {
	node := ui.ProjectLayoutCanvas("studio-canvas", canvas, availW, 1)
	raw, err := json.Marshal(node)
	if err != nil {
		return nil, false
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, false
	}
	return out, true
}

// embedSampleRegionsIntoCanvas grafts each live projected region from sampleNode
// directly inside its matching editable canvas leaf box so unified mode renders
// N live editable boxes instead of duplicating wireframe and live preview vertically.
func embedSampleRegionsIntoCanvas(canvasNode, sampleNode map[string]any) map[string]any {
	if canvasNode == nil || sampleNode == nil {
		return canvasNode
	}
	byID := map[string]map[string]any{}
	collectSampleRegions(sampleNode, byID)
	if len(byID) == 0 {
		return canvasNode
	}
	leafCount := countCanvasLeaves(canvasNode)
	applyEmbeddedSamples(canvasNode, byID, sampleNode, leafCount == 1)
	return canvasNode
}

func countCanvasLeaves(node map[string]any) int {
	if node == nil {
		return 0
	}
	if facts, ok := node["facts"].(map[string]any); ok {
		if isLeaf, _ := facts["canvasRegion"].(bool); isLeaf {
			return 1
		}
	}
	total := 0
	if kids, ok := node["children"].([]any); ok {
		for _, item := range kids {
			if ch, ok := item.(map[string]any); ok {
				total += countCanvasLeaves(ch)
			}
		}
	}
	return total
}

func collectSampleRegions(node map[string]any, out map[string]map[string]any) {
	if node == nil {
		return
	}
	if id, _ := node["id"].(string); id != "" {
		clean := strings.TrimPrefix(id, "studio-sample/")
		if idx := strings.LastIndex(clean, "/"); idx >= 0 && idx+1 < len(clean) {
			leaf := clean[idx+1:]
			if _, exists := out[leaf]; !exists {
				out[leaf] = node
			}
		} else if clean != "" {
			if _, exists := out[clean]; !exists {
				out[clean] = node
			}
		}
	}
	if kids, ok := node["children"].([]any); ok {
		for _, item := range kids {
			if ch, ok := item.(map[string]any); ok {
				collectSampleRegions(ch, out)
			}
		}
	}
}

func applyEmbeddedSamples(node map[string]any, byID map[string]map[string]any, fallbackSample map[string]any, singleLeaf bool) {
	if node == nil {
		return
	}
	if facts, ok := node["facts"].(map[string]any); ok {
		isLeaf, _ := facts["canvasRegion"].(bool)
		splitting, _ := facts["splitPreview"].(bool)
		borderless, _ := facts["borderless"].(bool)
		if isLeaf && !splitting {
			regID, _ := facts["regionID"].(string)
			live, found := byID[regID]
			if !found && singleLeaf {
				if s, ok := byID["sample"]; ok {
					live, found = s, true
				} else if fallbackSample != nil {
					live, found = fallbackSample, true
				}
			}
			if found {
				embedded := cloneJSONMap(live)
				delete(embedded, "border")
				if !borderless {
					delete(embedded, "title")
				}
				embedded["box"] = map[string]any{"flex": 1}
				var kept []any
				if kids, ok := node["children"].([]any); ok {
					for _, item := range kids {
						if ch, ok := item.(map[string]any); ok {
							if cid, _ := ch["id"].(string); strings.HasSuffix(cid, "/focus-bar") {
								kept = append(kept, ch)
							}
						}
					}
				}
				node["children"] = append(kept, embedded)
				return
			}
		}
	}
	if kids, ok := node["children"].([]any); ok {
		for _, item := range kids {
			if ch, ok := item.(map[string]any); ok {
				applyEmbeddedSamples(ch, byID, fallbackSample, singleLeaf)
			}
		}
	}
}

func cloneJSONMap(in map[string]any) map[string]any {
	raw, err := json.Marshal(in)
	if err != nil {
		return maps.Clone(in)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return maps.Clone(in)
	}
	return out
}

func parseCanvasResizeArgs(a values.Args) (axis, edge string, delta int) {
	rawEdge := strings.ToLower(strings.TrimSpace(a.String("edge", "")))
	rawAxis := strings.ToLower(strings.TrimSpace(a.String("axis", "")))
	dx := a.Int("dx", 0)
	dy := a.Int("dy", 0)
	delta = firstNonZeroInt(a.Int("delta", 0), dx, dy)
	switch rawEdge {
	case "right":
		return values.ResizeAxisX, values.ResizeEdgeTrailing, delta
	case "left":
		return values.ResizeAxisX, values.ResizeEdgeLeading, delta
	case "bottom":
		return values.ResizeAxisY, values.ResizeEdgeTrailing, delta
	case "top":
		return values.ResizeAxisY, values.ResizeEdgeLeading, delta
	case values.ResizeEdgeLeading, values.ResizeEdgeTrailing:
		axis = rawAxis
		if axis == "" {
			if dy != 0 && dx == 0 {
				axis = values.ResizeAxisY
			} else {
				axis = values.ResizeAxisX
			}
		}
		return axis, rawEdge, delta
	default:
		axis = rawAxis
		if axis == "" {
			if dy != 0 && dx == 0 {
				axis = values.ResizeAxisY
			} else {
				axis = values.ResizeAxisX
			}
		}
		return axis, values.ResizeEdgeTrailing, delta
	}
}

func formatPcts(pcts []int) string {
	parts := make([]string, len(pcts))
	for i, p := range pcts {
		parts[i] = fmt.Sprintf("%d", p)
	}
	return strings.Join(parts, "/")
}

func refIDArg(a values.Args, key string) string {
	if ref, ok := a.Ref(key); ok {
		return ref.ID
	}
	s := strings.TrimSpace(a.String(key, ""))
	if _, id, cut := strings.Cut(s, ":"); cut && id != "" {
		return id
	}
	return s
}

func firstNonZeroInt(vals ...int) int {
	for _, v := range vals {
		if v != 0 {
			return v
		}
	}
	return 0
}

// isVisualCanvasEnabled checks the opt-out setting designer.visualCanvas (default true).
func (d *designer) isVisualCanvasEnabled(p *Prototype) bool {
	if p != nil && p.hostSettings != nil {
		if !p.hostSettings.Bool("designer.visualCanvas", true) {
			return false
		}
	}
	if d.sandbox != nil {
		if rec, err := d.sandbox.Load(values.Ref{Kind: "setting", ID: "designer.visualCanvas"}); err == nil {
			if b, ok := rec.Field("value").AsBool(); ok {
				return b
			}
		}
	}
	return true
}

// StudioCanvasSnapshot returns the current LayoutCanvas held by the mounted
// Builder Studio on page, for testing and inspection.
func StudioCanvasSnapshot(page values.Page) (values.LayoutCanvas, bool) {
	d, ok := findDesignerOnPage(page)
	if !ok || !d.hasCanvas {
		return values.LayoutCanvas{}, false
	}
	return d.canvas.Clone(), true
}

// studioTabIndexForKind returns the tab index matching kind, or -1 if none.
func (d *designer) studioTabIndexForKind(kind string) int {
	return slices.IndexFunc(d.tabs, func(t designTab) bool { return t.Kind == kind })
}
