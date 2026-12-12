package values

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	LayoutDirVertical   = "vertical"   // side-by-side columns (hstack)
	LayoutDirHorizontal = "horizontal" // stacked rows (vstack)

	LayoutBorderNone    = "none"
	LayoutBorderRounded = "rounded"
	LayoutBorderNormal  = "normal"

	ResizeAxisX        = "horizontal" // horizontal screen axis (columns; Direction=="vertical")
	ResizeAxisY        = "vertical"   // vertical screen axis (rows; Direction=="horizontal")
	ResizeEdgeTrailing = "trailing"   // right (X) or bottom (Y) border
	ResizeEdgeLeading  = "leading"    // left (X) or top (Y) border

	DefaultLayoutSplitRatio = 50
	MinLayoutPct            = 10
	MaxLayoutPct            = 90
	LayoutResizeStep        = 5
	DefaultVerticalMinWidth = 20
)

// LayoutNode is a pure-data recursive layout tree node used by the interactive
// Layout Canvas, template.root, and page.layoutTree definitions.
type LayoutNode struct {
	ID          string       `json:"id,omitempty"`
	Direction   string       `json:"direction,omitempty"`
	Pct         int          `json:"pct,omitempty"`
	MinWidth    int          `json:"minWidth,omitempty"`
	Border      string       `json:"border,omitempty"`
	Title       string       `json:"title,omitempty"`
	ViewKey     string       `json:"viewKey,omitempty"`
	ViewRef     string       `json:"viewRef,omitempty"`
	TemplateRef string       `json:"templateRef,omitempty"`
	ScopeRef    string       `json:"scopeRef,omitempty"`
	ViewParams  Map          `json:"viewParams,omitempty"`
	Children    []LayoutNode `json:"children,omitempty"`
}

// IsLeaf reports whether n has no child layout nodes.
func (n LayoutNode) IsLeaf() bool { return len(n.Children) == 0 }

// Clone returns a deep immutable copy of n.
func (n LayoutNode) Clone() LayoutNode {
	out := n
	if n.ViewParams != nil {
		out.ViewParams = CopyJSONMap(n.ViewParams)
	}
	if len(n.Children) > 0 {
		out.Children = make([]LayoutNode, len(n.Children))
		for i, ch := range n.Children {
			out.Children[i] = ch.Clone()
		}
	}
	return out
}

// ToMap serializes n into a pure JSON-compatible Map without Go struct smuggling.
func (n LayoutNode) ToMap() Map {
	out := Map{}
	for k, v := range map[string]string{
		"id": n.ID, "direction": n.Direction, "border": n.Border, "title": n.Title,
		"viewKey": n.ViewKey, "viewRef": n.ViewRef, "templateRef": n.TemplateRef, "scopeRef": n.ScopeRef,
	} {
		if v != "" {
			out[k] = v
		}
	}
	if n.Pct > 0 {
		out["pct"] = n.Pct
	}
	if n.MinWidth > 0 {
		out["minWidth"] = n.MinWidth
	}
	if len(n.ViewParams) > 0 {
		out["viewParams"] = CopyJSONMap(n.ViewParams)
	}
	if len(n.Children) > 0 {
		kids := make([]any, len(n.Children))
		for i, ch := range n.Children {
			kids[i] = ch.ToMap()
		}
		out["children"] = kids
	}
	return out
}

// LayoutNodeFromMap decodes a pure Map into a LayoutNode tree.
func LayoutNodeFromMap(m Map) (LayoutNode, error) {
	if m == nil {
		return LayoutNode{}, fmt.Errorf("values: nil layout node map")
	}
	args := Args(m)
	rawDir := args.String("direction", "")
	dir := normalizeLayoutDirection(rawDir)
	if rawDir != "" && dir == "" {
		return LayoutNode{}, fmt.Errorf("values: unknown layout direction %q", rawDir)
	}
	rawBorder := args.String("border", "")
	border := normalizeLayoutBorder(rawBorder)
	if rawBorder != "" && border == "" {
		return LayoutNode{}, fmt.Errorf("values: unknown layout border %q", rawBorder)
	}
	node := LayoutNode{
		ID:          args.String("id", ""),
		Direction:   dir,
		Pct:         max(0, args.Int("pct", 0)),
		MinWidth:    max(0, args.Int("minWidth", 0)),
		Border:      border,
		Title:       args.String("title", ""),
		ViewKey:     args.String("viewKey", ""),
		ViewRef:     args.String("viewRef", ""),
		TemplateRef: args.String("templateRef", ""),
		ScopeRef:    args.String("scopeRef", ""),
	}
	if vp, ok := m["viewParams"].(Map); ok && len(vp) > 0 {
		node.ViewParams = CopyJSONMap(vp)
	}
	if rawKids, ok := m["children"]; ok && rawKids != nil {
		kids, err := decodeLayoutChildren(rawKids)
		if err != nil {
			return LayoutNode{}, err
		}
		node.Children = kids
	}
	return node, nil
}

// ToTemplateMap converts n into a template.root pure Map using split/stack/leaf/templateRef.
func (n LayoutNode) ToTemplateMap() Map {
	out := Map{}
	if n.Pct > 0 {
		out["pct"] = n.Pct
	}
	if n.MinWidth > 0 {
		out["minWidth"] = n.MinWidth
	}
	if n.Border != "" {
		out["border"] = n.Border
	}
	if n.Title != "" {
		out["title"] = n.Title
	}
	if len(n.Children) > 0 {
		kids := make([]any, len(n.Children))
		for i, ch := range n.Children {
			kids[i] = ch.ToTemplateMap()
		}
		if n.Direction == LayoutDirVertical {
			out["split"] = kids
		} else {
			out["stack"] = kids
		}
		return out
	}
	if n.TemplateRef != "" {
		out["templateRef"] = n.TemplateRef
		return out
	}
	if n.ViewKey != "" {
		leaf := Map{"viewKey": n.ViewKey}
		if len(n.ViewParams) > 0 {
			leaf["viewParams"] = CopyJSONMap(n.ViewParams)
		}
		out["leaf"] = leaf
		return out
	}
	if n.Title != "" {
		out["leaf"] = n.Title
	} else {
		out["leaf"] = "{{title}}"
	}
	return out
}

// LayoutNodeFromTemplateMap decodes a template.root Map (split/stack/leaf/templateRef)
// into a LayoutNode tree for visual editing.
func LayoutNodeFromTemplateMap(m Map) LayoutNode {
	if m == nil {
		return LayoutNode{ID: "r1", Title: "Main", Pct: 100, Border: LayoutBorderRounded}
	}
	var seq int
	return decodeTemplatePart(m, &seq)
}

func decodeTemplatePart(m Map, seq *int) LayoutNode {
	*seq++
	args := Args(m)
	node := LayoutNode{
		ID:          args.String("id", fmt.Sprintf("r%d", *seq)),
		Pct:         max(0, args.Int("pct", 0)),
		MinWidth:    max(0, args.Int("minWidth", 0)),
		Border:      normalizeLayoutBorder(args.String("border", "")),
		Title:       args.String("title", ""),
		TemplateRef: args.String("templateRef", ""),
		ViewRef:     args.String("viewRef", ""),
		ScopeRef:    args.String("scopeRef", ""),
	}
	for _, spec := range []struct{ key, dir string }{{"split", LayoutDirVertical}, {"stack", LayoutDirHorizontal}} {
		if raw, ok := m[spec.key]; ok && raw != nil {
			node.Direction = spec.dir
			node.Children = decodeTemplateChildren(raw, seq)
			normalizeChildPcts(node.Children)
			return node
		}
	}
	if leaf, ok := m["leaf"].(Map); ok {
		node.ViewKey = Args(leaf).String("viewKey", "")
		if vp, ok := leaf["viewParams"].(Map); ok && len(vp) > 0 {
			node.ViewParams = CopyJSONMap(vp)
		}
	} else if text, ok := m["leaf"].(string); ok && node.Title == "" {
		node.Title = text
	}
	return node
}

var (
	validLayoutDirs    = map[string]string{LayoutDirVertical: LayoutDirVertical, LayoutDirHorizontal: LayoutDirHorizontal}
	validLayoutBorders = map[string]string{LayoutBorderNone: LayoutBorderNone, LayoutBorderRounded: LayoutBorderRounded, LayoutBorderNormal: LayoutBorderNormal}
)

func normalizeLayoutDirection(raw string) string {
	return validLayoutDirs[strings.ToLower(strings.TrimSpace(raw))]
}

func normalizeLayoutBorder(raw string) string {
	return validLayoutBorders[strings.ToLower(strings.TrimSpace(raw))]
}

func decodeTemplateChildren(raw any, seq *int) []LayoutNode {
	var mapsList []Map
	switch list := raw.(type) {
	case []Map:
		mapsList = list
	case []any:
		for _, item := range list {
			if cm, ok := item.(Map); ok {
				mapsList = append(mapsList, cm)
			}
		}
	}
	out := make([]LayoutNode, 0, len(mapsList))
	for _, cm := range mapsList {
		out = append(out, decodeTemplatePart(cm, seq))
	}
	return out
}

func decodeLayoutChildren(raw any) ([]LayoutNode, error) {
	switch list := raw.(type) {
	case []LayoutNode:
		out := make([]LayoutNode, len(list))
		for i, ch := range list {
			out[i] = ch.Clone()
		}
		return out, nil
	case []Map:
		out := make([]LayoutNode, 0, len(list))
		for _, item := range list {
			ch, err := LayoutNodeFromMap(item)
			if err != nil {
				return nil, err
			}
			out = append(out, ch)
		}
		return out, nil
	case []any:
		out := make([]LayoutNode, 0, len(list))
		for _, item := range list {
			if typed, ok := item.(LayoutNode); ok {
				out = append(out, typed.Clone())
				continue
			}
			cm, ok := item.(Map)
			if !ok {
				return nil, fmt.Errorf("values: layout child must be an object, got %T", item)
			}
			ch, err := LayoutNodeFromMap(cm)
			if err != nil {
				return nil, err
			}
			out = append(out, ch)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("values: layout children must be a list, got %T", raw)
	}
}

// SplitPreview holds the uncommitted live split preview on the focused region.
type SplitPreview struct {
	Direction string `json:"direction"`
	Ratio     int    `json:"ratio"`
}

// Clone returns a copy of p, or nil when p is nil.
func (p *SplitPreview) Clone() *SplitPreview {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

// LayoutCanvas is an immutable value object for interactive visual layout
// editing. SourceRef records the copied origin (never mutated directly);
// DraftRef names the active working copy.
type LayoutCanvas struct {
	Root         LayoutNode    `json:"root"`
	FocusPath    []int         `json:"focusPath,omitempty"`
	SplitPreview *SplitPreview `json:"splitPreview,omitempty"`
	SourceRef    Ref           `json:"sourceRef,omitempty"`
	DraftRef     Ref           `json:"draftRef,omitempty"`
}

// NewLayoutCanvas initializes a normalized LayoutCanvas with a valid leaf focus.
func NewLayoutCanvas(root LayoutNode, sourceRef, draftRef Ref) LayoutCanvas {
	r := root.Clone()
	if r.ID == "" {
		r.ID = "r1"
	}
	if r.Pct <= 0 {
		r.Pct = 100
	}
	if r.IsLeaf() && r.Border == "" {
		r.Border = LayoutBorderRounded
	}
	normalizeTreePcts(&r)
	return LayoutCanvas{Root: r, FocusPath: firstLeafPath(r), SourceRef: sourceRef, DraftRef: draftRef}
}

// DefaultLayoutCanvas returns a fresh single-region canvas for editing.
func DefaultLayoutCanvas(sourceRef, draftRef Ref) LayoutCanvas {
	return NewLayoutCanvas(LayoutNode{ID: "r1", Title: "Main", Pct: 100, Border: LayoutBorderRounded}, sourceRef, draftRef)
}

// Clone returns an independent deep copy of c.
func (c LayoutCanvas) Clone() LayoutCanvas {
	return LayoutCanvas{
		Root:         c.Root.Clone(),
		FocusPath:    slices.Clone(c.FocusPath),
		SplitPreview: c.SplitPreview.Clone(),
		SourceRef:    c.SourceRef,
		DraftRef:     c.DraftRef,
	}
}

// ToMap serializes c into a pure JSON-compatible Map.
func (c LayoutCanvas) ToMap() Map {
	out := Map{"root": c.Root.ToMap()}
	if len(c.FocusPath) > 0 {
		fp := make([]any, len(c.FocusPath))
		for i, idx := range c.FocusPath {
			fp[i] = idx
		}
		out["focusPath"] = fp
	}
	if c.InSplitPreview() {
		out["splitPreview"] = Map{"direction": c.SplitPreview.Direction, "ratio": clampSplitRatio(c.SplitPreview.Ratio)}
	}
	if !c.SourceRef.IsZero() {
		out["sourceRef"] = c.SourceRef.String()
	}
	if !c.DraftRef.IsZero() {
		out["draftRef"] = c.DraftRef.String()
	}
	return out
}

// LayoutCanvasFromMap decodes a pure Map back into a LayoutCanvas.
func LayoutCanvasFromMap(m Map) (LayoutCanvas, error) {
	if m == nil {
		return LayoutCanvas{}, fmt.Errorf("values: nil layout canvas map")
	}
	rawRoot, ok := m["root"].(Map)
	if !ok {
		return LayoutCanvas{}, fmt.Errorf("values: layout canvas needs a root object")
	}
	root, err := LayoutNodeFromMap(rawRoot)
	if err != nil {
		return LayoutCanvas{}, err
	}
	args := Args(m)
	src, _ := args.Ref("sourceRef")
	draft, _ := args.Ref("draftRef")
	canvas := NewLayoutCanvas(root, src, draft)
	if fp, ok := decodeIntSlice(m["focusPath"]); ok {
		if target, valid := nodeAtPath(canvas.Root, fp); valid && target.IsLeaf() {
			canvas.FocusPath = fp
		}
	}
	if rawPreview, ok := m["splitPreview"].(Map); ok && len(rawPreview) > 0 {
		if dir := normalizeLayoutDirection(Args(rawPreview).String("direction", "")); dir != "" {
			canvas.SplitPreview = &SplitPreview{Direction: dir, Ratio: clampSplitRatio(Args(rawPreview).Int("ratio", DefaultLayoutSplitRatio))}
		}
	}
	return canvas, nil
}

// InSplitPreview reports whether a live split preview is currently active.
func (c LayoutCanvas) InSplitPreview() bool {
	return c.SplitPreview != nil && c.SplitPreview.Direction != ""
}

// FocusedPath returns a copy of the validated focus path to a leaf node.
func (c LayoutCanvas) FocusedPath() []int {
	if node, ok := nodeAtPath(c.Root, c.FocusPath); ok && node.IsLeaf() {
		return slices.Clone(c.FocusPath)
	}
	return firstLeafPath(c.Root)
}

// FocusedNode returns the currently highlighted leaf region.
func (c LayoutCanvas) FocusedNode() (LayoutNode, bool) {
	node, ok := nodeAtPath(c.Root, c.FocusedPath())
	if !ok {
		return LayoutNode{}, false
	}
	return node.Clone(), true
}

// LeafPaths returns every leaf region path in left-to-right / top-to-bottom DFS order.
func (c LayoutCanvas) LeafPaths() [][]int {
	var out [][]int
	collectLeafPaths(c.Root, nil, &out)
	return out
}

// CycleSplit cycles the live split preview on the focused region:
// none -> vertical (side-by-side columns) -> horizontal (stacked rows) -> none.
func (c LayoutCanvas) CycleSplit() LayoutCanvas {
	next := c.Clone()
	next.FocusPath = next.FocusedPath()
	switch {
	case !next.InSplitPreview():
		next.SplitPreview = &SplitPreview{Direction: LayoutDirVertical, Ratio: DefaultLayoutSplitRatio}
	case next.SplitPreview.Direction == LayoutDirVertical:
		next.SplitPreview = &SplitPreview{Direction: LayoutDirHorizontal, Ratio: DefaultLayoutSplitRatio}
	default:
		next.SplitPreview = nil
	}
	return next
}

// AdjustSplitPreview shifts the active split preview ratio by delta (clamped 10..90).
func (c LayoutCanvas) AdjustSplitPreview(delta int) LayoutCanvas {
	next := c.Clone()
	if !next.InSplitPreview() || delta == 0 {
		return next
	}
	base := clampSplitRatio(next.SplitPreview.Ratio)
	next.SplitPreview.Ratio = max(MinLayoutPct, min(base+delta, MaxLayoutPct))
	return next
}

// CancelSplit clears any active split preview without mutating Root.
func (c LayoutCanvas) CancelSplit() LayoutCanvas {
	next := c.Clone()
	next.SplitPreview = nil
	return next
}

// ApplySplit commits the active split preview into real focusable child regions.
// When splitting a leaf in the same direction as its parent container, it flattens
// into N siblings so multi-column and multi-row edge resizing stays direct.
func (c LayoutCanvas) ApplySplit() LayoutCanvas {
	next := c.Clone()
	if !next.InSplitPreview() {
		return next
	}
	dir := normalizeLayoutDirection(next.SplitPreview.Direction)
	next.SplitPreview = nil
	path := next.FocusedPath()
	target := nodePtrAtPath(&next.Root, path)
	if dir == "" || target == nil || !target.IsLeaf() {
		return next
	}
	ratio := clampSplitRatio(c.SplitPreview.Ratio)
	border := target.Border
	if border == "" {
		border = LayoutBorderRounded
	}
	newLeaf := func(pct int) LayoutNode {
		leaf := LayoutNode{ID: nextPrefixedID(next.Root, "r"), Title: nextRegionTitle(next.Root), Pct: pct, Border: border}
		if dir == LayoutDirVertical {
			leaf.MinWidth = DefaultVerticalMinWidth
		}
		return leaf
	}
	if len(path) > 0 {
		parent := nodePtrAtPath(&next.Root, path[:len(path)-1])
		idx := path[len(path)-1]
		if parent != nil && parent.Direction == dir && len(parent.Children)+1 <= 100/MinLayoutPct {
			firstPct, secondPct := splitSiblingBudget(parent.Children, idx, ratio)
			first := parent.Children[idx].Clone()
			first.Pct = firstPct
			if dir == LayoutDirVertical && first.MinWidth == 0 {
				first.MinWidth = DefaultVerticalMinWidth
			}
			second := newLeaf(secondPct)
			updated := make([]LayoutNode, 0, len(parent.Children)+1)
			updated = append(updated, parent.Children[:idx]...)
			updated = append(updated, first, second)
			updated = append(updated, parent.Children[idx+1:]...)
			parent.Children = updated
			next.FocusPath = slices.Clone(path)
			return next
		}
	}
	first := target.Clone()
	first.Direction, first.Children, first.Pct = "", nil, ratio
	if first.Border == "" {
		first.Border = border
	}
	if dir == LayoutDirVertical && first.MinWidth == 0 {
		first.MinWidth = DefaultVerticalMinWidth
	}
	containerPct := max(100, target.Pct)
	if target.Pct > 0 {
		containerPct = target.Pct
	}
	*target = LayoutNode{
		ID:        nextPrefixedID(next.Root, "split"),
		Direction: dir,
		Pct:       containerPct,
		MinWidth:  target.MinWidth,
		Children:  []LayoutNode{first, newLeaf(100 - ratio)},
	}
	next.FocusPath = append(slices.Clone(path), 0)
	return next
}

// ResizeHorizontal adjusts the focused region's left ("leading") or right ("trailing")
// border inside the nearest vertical-split (column) ancestor.
func (c LayoutCanvas) ResizeHorizontal(edge string, delta int) LayoutCanvas {
	return c.ResizeEdge(ResizeAxisX, edge, delta)
}

// ResizeVertical adjusts the focused region's top ("leading") or bottom ("trailing")
// border inside the nearest horizontal-split (row) ancestor.
func (c LayoutCanvas) ResizeVertical(edge string, delta int) LayoutCanvas {
	return c.ResizeEdge(ResizeAxisY, edge, delta)
}

// ResizeEdge adjusts the focused region's border along axis ("horizontal"/"x" for
// columns, "vertical"/"y" for rows) on edge ("trailing" or "leading") by delta%,
// clamping both affected siblings to >= 10%. Edge boundaries degrade gracefully:
// trailing on the last sibling adjusts its leading peer, and leading on the first
// sibling adjusts its trailing peer.
func (c LayoutCanvas) ResizeEdge(axis, edge string, delta int) LayoutCanvas {
	next := c.Clone()
	targetDir, ok := resizeAxisContainerDir(axis)
	edge = strings.ToLower(strings.TrimSpace(edge))
	if delta == 0 || !ok || (edge != ResizeEdgeTrailing && edge != ResizeEdgeLeading) {
		return next
	}
	path := next.FocusedPath()
	for depth := len(path); depth > 0; depth-- {
		parent := nodePtrAtPath(&next.Root, path[:depth-1])
		idx := path[depth-1]
		if parent == nil || parent.Direction != targetDir || len(parent.Children) < 2 {
			continue
		}
		normalizeChildPcts(parent.Children)
		peer := siblingResizePeer(idx, len(parent.Children), edge)
		if peer < 0 {
			return next
		}
		oldSelf, oldPeer := parent.Children[idx].Pct, parent.Children[peer].Pct
		actual := max(-max(0, oldSelf-MinLayoutPct), min(delta, max(0, oldPeer-MinLayoutPct)))
		parent.Children[idx].Pct = oldSelf + actual
		parent.Children[peer].Pct = oldPeer - actual
		return next
	}
	return next
}

func (c LayoutCanvas) updateFocusedLeaf(fn func(*LayoutNode)) LayoutCanvas {
	next := c.Clone()
	if target := nodePtrAtPath(&next.Root, next.FocusedPath()); target != nil && target.IsLeaf() {
		fn(target)
	}
	return next
}

// ToggleBorder toggles the focused leaf between "none" (borderless) and "rounded".
func (c LayoutCanvas) ToggleBorder() LayoutCanvas {
	return c.updateFocusedLeaf(func(n *LayoutNode) {
		if n.Border == LayoutBorderNone {
			n.Border = LayoutBorderRounded
		} else {
			n.Border = LayoutBorderNone
		}
	})
}

// SetBorder explicitly sets the focused leaf's border style ("none", "rounded", "normal").
func (c LayoutCanvas) SetBorder(border string) LayoutCanvas {
	norm := normalizeLayoutBorder(border)
	if norm == "" {
		return c.Clone()
	}
	return c.updateFocusedLeaf(func(n *LayoutNode) { n.Border = norm })
}

// SetMinWidth sets the minimum column width for rollover on the focused leaf (0 opts out).
func (c LayoutCanvas) SetMinWidth(minW int) LayoutCanvas {
	return c.updateFocusedLeaf(func(n *LayoutNode) { n.MinWidth = max(0, minW) })
}

// AssignView attaches a view/template/scope to the focused leaf region.
func (c LayoutCanvas) AssignView(viewKey, viewRef, templateRef, scopeRef string) LayoutCanvas {
	return c.updateFocusedLeaf(func(n *LayoutNode) {
		n.ViewKey = strings.TrimSpace(viewKey)
		n.ViewRef = strings.TrimSpace(viewRef)
		n.TemplateRef = strings.TrimSpace(templateRef)
		n.ScopeRef = strings.TrimSpace(scopeRef)
	})
}

// SetTitle sets the display title on the focused leaf region.
func (c LayoutCanvas) SetTitle(title string) LayoutCanvas {
	return c.updateFocusedLeaf(func(n *LayoutNode) { n.Title = title })
}

// SetViewParams replaces ViewParams on the focused leaf region with a cloned map.
func (c LayoutCanvas) SetViewParams(params Map) LayoutCanvas {
	return c.updateFocusedLeaf(func(n *LayoutNode) {
		if len(params) == 0 {
			n.ViewParams = nil
		} else {
			n.ViewParams = CopyJSONMap(params)
		}
	})
}

// RemoveFocused deletes the focused leaf, redistributes its percentage back to
// remaining siblings, and collapses any resulting 1-child container cleanly.
func (c LayoutCanvas) RemoveFocused() LayoutCanvas {
	next := c.Clone()
	path := next.FocusedPath()
	if len(path) == 0 {
		return next
	}
	parentPath, idx := path[:len(path)-1], path[len(path)-1]
	parent := nodePtrAtPath(&next.Root, parentPath)
	if parent == nil || idx < 0 || idx >= len(parent.Children) {
		return next
	}
	removedPct := parent.Children[idx].Pct
	remaining := append(slices.Clone(parent.Children[:idx]), parent.Children[idx+1:]...)
	if len(remaining) == 0 {
		return next
	}
	redistributePct(remaining, removedPct, min(idx, len(remaining)-1))
	next.SplitPreview = nil
	if len(remaining) == 1 {
		sole := remaining[0].Clone()
		sole.Pct = parent.Pct
		if sole.Pct <= 0 {
			sole.Pct = 100
		}
		if sole.MinWidth == 0 && parent.MinWidth > 0 {
			sole.MinWidth = parent.MinWidth
		}
		*parent = sole
		next.FocusPath = append(slices.Clone(parentPath), firstLeafPath(*parent)...)
		return next
	}
	parent.Children = remaining
	nextIdx := min(idx, len(remaining)-1)
	next.FocusPath = append(append(slices.Clone(parentPath), nextIdx), firstLeafPath(remaining[nextIdx])...)
	return next
}

// FocusLeaf focuses path when it addresses a valid leaf region.
func (c LayoutCanvas) FocusLeaf(path []int) LayoutCanvas {
	next := c.Clone()
	if node, ok := nodeAtPath(next.Root, path); !ok || !node.IsLeaf() {
		return next
	}
	if !slices.Equal(next.FocusPath, path) {
		next.SplitPreview = nil
	}
	next.FocusPath = slices.Clone(path)
	return next
}

// NextLeaf advances focus to the next leaf region in DFS order (wrapping around).
func (c LayoutCanvas) NextLeaf() LayoutCanvas { return c.stepLeaf(1) }

// PrevLeaf moves focus to the previous leaf region in DFS order (wrapping around).
func (c LayoutCanvas) PrevLeaf() LayoutCanvas { return c.stepLeaf(-1) }

func (c LayoutCanvas) stepLeaf(delta int) LayoutCanvas {
	leaves := c.LeafPaths()
	if len(leaves) <= 1 {
		return c.Clone()
	}
	cur, pos := c.FocusedPath(), 0
	for i, leaf := range leaves {
		if slices.Equal(leaf, cur) {
			pos = i
			break
		}
	}
	return c.FocusLeaf(leaves[(pos+delta%len(leaves)+len(leaves))%len(leaves)])
}

// MoveFocus moves focus spatially between regions ("left"/"h", "right"/"l", "up"/"k", "down"/"j").
func (c LayoutCanvas) MoveFocus(dir string) LayoutCanvas {
	var matchDir string
	var step int
	switch strings.ToLower(strings.TrimSpace(dir)) {
	case "left", "h":
		matchDir, step = LayoutDirVertical, -1
	case "right", "l":
		matchDir, step = LayoutDirVertical, +1
	case "up", "k":
		matchDir, step = LayoutDirHorizontal, -1
	case "down", "j":
		matchDir, step = LayoutDirHorizontal, +1
	default:
		return c.Clone()
	}
	cur := c.FocusedPath()
	for depth := len(cur); depth > 0; depth-- {
		parentPath := cur[:depth-1]
		parent, ok := nodeAtPath(c.Root, parentPath)
		if !ok || parent.Direction != matchDir {
			continue
		}
		nextIdx := cur[depth-1] + step
		if nextIdx < 0 || nextIdx >= len(parent.Children) {
			continue
		}
		tail := firstLeafPath(parent.Children[nextIdx])
		if step < 0 {
			tail = lastLeafPath(parent.Children[nextIdx])
		}
		return c.FocusLeaf(append(append(slices.Clone(parentPath), nextIdx), tail...))
	}
	return c.Clone()
}

// ---- internal tree & math helpers ------------------------------------------

func clampSplitRatio(ratio int) int {
	if ratio <= 0 {
		return DefaultLayoutSplitRatio
	}
	return max(MinLayoutPct, min(ratio, MaxLayoutPct))
}

func resizeAxisContainerDir(axis string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(axis)) {
	case "x", "horizontal", "width", "col", "cols", "columns":
		return LayoutDirVertical, true
	case "y", "vertical", "height", "row", "rows":
		return LayoutDirHorizontal, true
	default:
		return "", false
	}
}

func siblingResizePeer(idx, n int, edge string) int {
	if edge == ResizeEdgeTrailing {
		if idx+1 < n {
			return idx + 1
		}
		return idx - 1
	}
	if idx-1 >= 0 {
		return idx - 1
	}
	if idx+1 < n {
		return idx + 1
	}
	return -1
}

func splitSiblingBudget(children []LayoutNode, idx, ratio int) (int, int) {
	normalizeChildPcts(children)
	w := children[idx].Pct
	if w >= 2*MinLayoutPct {
		first := max(MinLayoutPct, min((w*ratio+50)/100, w-MinLayoutPct))
		return first, w - first
	}
	for need := 2*MinLayoutPct - w; need > 0; {
		borrowed := false
		for i := range children {
			if i == idx || children[i].Pct <= MinLayoutPct {
				continue
			}
			children[i].Pct--
			w++
			need--
			borrowed = true
			if need == 0 {
				break
			}
		}
		if !borrowed {
			break
		}
	}
	first := max(MinLayoutPct, w/2)
	return first, max(1, w-first)
}

func distributeEvenPct(nodes []LayoutNode, remIdx int) {
	even := 100 / len(nodes)
	for i := range nodes {
		nodes[i].Pct = even
	}
	nodes[max(0, min(remIdx, len(nodes)-1))].Pct += 100 - even*len(nodes)
}

func redistributePct(remaining []LayoutNode, extra, fallbackIdx int) {
	if len(remaining) == 0 {
		return
	}
	sum := 0
	for _, ch := range remaining {
		sum += max(0, ch.Pct)
	}
	if sum == 0 {
		distributeEvenPct(remaining, fallbackIdx)
		return
	}
	given := 0
	for i := range remaining {
		add := (extra * remaining[i].Pct) / sum
		remaining[i].Pct += add
		given += add
	}
	remaining[max(0, min(fallbackIdx, len(remaining)-1))].Pct += extra - given
	normalizeChildPcts(remaining)
}

func normalizeTreePcts(n *LayoutNode) {
	if len(n.Children) == 0 {
		return
	}
	normalizeChildPcts(n.Children)
	for i := range n.Children {
		normalizeTreePcts(&n.Children[i])
	}
}

func normalizeChildPcts(children []LayoutNode) {
	if len(children) == 0 {
		return
	}
	sum := 0
	for _, ch := range children {
		if ch.Pct > 0 {
			sum += ch.Pct
		}
	}
	if sum == 100 {
		return
	}
	if sum == 0 {
		distributeEvenPct(children, 0)
		return
	}
	assigned := 0
	for i := range children {
		w := max(1, (children[i].Pct*100)/sum)
		children[i].Pct = w
		assigned += w
	}
	children[len(children)-1].Pct += 100 - assigned
}

func nodeAtPath(root LayoutNode, path []int) (LayoutNode, bool) {
	ptr := nodePtrAtPath(&root, path)
	if ptr == nil {
		return LayoutNode{}, false
	}
	return *ptr, true
}

func nodePtrAtPath(root *LayoutNode, path []int) *LayoutNode {
	cur := root
	for _, idx := range path {
		if idx < 0 || idx >= len(cur.Children) {
			return nil
		}
		cur = &cur.Children[idx]
	}
	return cur
}

func edgeLeafPath(n LayoutNode, last bool) []int {
	if n.IsLeaf() {
		return nil
	}
	idx := 0
	if last {
		idx = len(n.Children) - 1
	}
	return append([]int{idx}, edgeLeafPath(n.Children[idx], last)...)
}

func firstLeafPath(n LayoutNode) []int { return edgeLeafPath(n, false) }
func lastLeafPath(n LayoutNode) []int  { return edgeLeafPath(n, true) }

func collectLeafPaths(n LayoutNode, prefix []int, out *[][]int) {
	if n.IsLeaf() {
		*out = append(*out, slices.Clone(prefix))
		return
	}
	for i, ch := range n.Children {
		collectLeafPaths(ch, append(slices.Clone(prefix), i), out)
	}
}

func walkLayoutNodes(n LayoutNode, fn func(LayoutNode)) {
	fn(n)
	for _, ch := range n.Children {
		walkLayoutNodes(ch, fn)
	}
}

func nextPrefixedID(root LayoutNode, prefix string) string {
	used := map[string]bool{}
	walkLayoutNodes(root, func(n LayoutNode) {
		if n.ID != "" {
			used[n.ID] = true
		}
	})
	for i := 1; ; i++ {
		if id := fmt.Sprintf("%s%d", prefix, i); !used[id] {
			return id
		}
	}
}

func nextRegionTitle(root LayoutNode) string {
	count := 0
	walkLayoutNodes(root, func(n LayoutNode) {
		if n.IsLeaf() {
			count++
		}
	})
	return fmt.Sprintf("Region %d", count+1)
}

func decodeIntSlice(raw any) ([]int, bool) {
	switch list := raw.(type) {
	case []int:
		return slices.Clone(list), true
	case []any:
		out := make([]int, 0, len(list))
		for _, item := range list {
			switch v := item.(type) {
			case int:
				out = append(out, v)
			case float64:
				out = append(out, int(v))
			case string:
				n, err := strconv.Atoi(v)
				if err != nil {
					return nil, false
				}
				out = append(out, n)
			default:
				return nil, false
			}
		}
		return out, true
	default:
		return nil, false
	}
}
