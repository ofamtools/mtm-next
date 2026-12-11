package values

import (
	"fmt"
	"maps"
	"slices"
)

type graphHistoryFrame struct {
	origin      Ref
	focusedPath string
	pinned      map[string]Ref
	title       string
}

type graphWalkState struct {
	focusedPath   string
	maxDepth      int
	pinned        map[string]Ref
	history       []graphHistoryFrame
	lastChild     map[string]int
	focusedRecord *Record
}

func cloneGraphWalk(g *graphWalkState) *graphWalkState {
	if g == nil {
		return nil
	}
	out := &graphWalkState{
		focusedPath: g.focusedPath,
		maxDepth:    g.maxDepth,
		pinned:      maps.Clone(g.pinned),
		lastChild:   maps.Clone(g.lastChild),
	}
	if len(g.history) > 0 {
		out.history = make([]graphHistoryFrame, len(g.history))
		for i, frame := range g.history {
			frame.pinned = maps.Clone(frame.pinned)
			out.history[i] = frame
		}
	}
	if g.focusedRecord != nil {
		copied := *g.focusedRecord
		out.focusedRecord = &copied
	}
	return out
}

func (r Region) graphState() *graphWalkState {
	if r.graph != nil {
		return cloneGraphWalk(r.graph)
	}
	return &graphWalkState{
		focusedPath: "root",
		maxDepth:    r.GraphMaxDepth(),
	}
}

// GraphMaxDepth returns the active hop depth (1..4) for a relation-graph region.
func (r Region) GraphMaxDepth() int {
	if r.graph != nil && r.graph.maxDepth > 0 {
		return normalizeGraphDepth(r.graph.maxDepth)
	}
	return normalizeGraphDepth(Args(r.viewParams).Int("maxDepth", 2))
}

// GraphFocusedPath returns the focused PathKey in a relation-graph region.
func (r Region) GraphFocusedPath() string {
	if r.graph != nil && r.graph.focusedPath != "" {
		return r.graph.focusedPath
	}
	return "root"
}

// GraphPinned returns a defensive copy of pinned has-many path targets.
func (r Region) GraphPinned() map[string]Ref {
	if r.graph == nil || len(r.graph.pinned) == 0 {
		return nil
	}
	return maps.Clone(r.graph.pinned)
}

// GraphHistoryCount returns the depth of the jump-back history stack.
func (r Region) GraphHistoryCount() int {
	if r.graph == nil {
		return 0
	}
	return len(r.graph.history)
}

// GraphTrail returns human-readable breadcrumbs covering jump history and the
// active path from origin to the focused node (zero raw IDs).
func (r Region) GraphTrail(g RelationGraph) []string {
	var trail []string
	if r.graph != nil {
		for _, frame := range r.graph.history {
			if frame.title != "" {
				trail = append(trail, frame.title)
			}
		}
	}
	path := g.ActivePathNodes(r.GraphFocusedPath())
	for _, node := range path {
		label := node.Title
		if node.Kind == RelationEdgeHasMany {
			name := node.EdgeName
			if name == "" {
				name = node.TargetKind
			}
			label = fmt.Sprintf("%s (%d)", name, len(node.Targets))
		}
		if label == "" {
			label = HumanizeLabel(node.TargetKind)
		}
		if label != "" {
			trail = append(trail, label)
		}
	}
	return trail
}

// BuildRegionRelationGraph computes a RelationGraph for this region's origin record.
func (r Region) BuildRegionRelationGraph() (RelationGraph, bool) {
	origin, ok := r.nav.Selected()
	if !ok {
		return RelationGraph{}, false
	}
	focusRelations := Args(r.viewParams).Strings("focusRelations")
	return origin.BuildRelationGraph(r.GraphMaxDepth(), r.GraphPinned(), focusRelations), true
}

// ActivePathNodes returns the ordered slice of nodes from Origin to focusedPath.
func (g RelationGraph) ActivePathNodes(focusedPath string) []RelationGraphNode {
	if focusedPath == "" && len(g.Nodes) > 0 {
		return []RelationGraphNode{g.Nodes[0]}
	}
	var result []RelationGraphNode
	var walk func(nodes []RelationGraphNode, trail []RelationGraphNode) bool
	walk = func(nodes []RelationGraphNode, trail []RelationGraphNode) bool {
		for _, n := range nodes {
			next := append(trail, n)
			if n.PathKey == focusedPath {
				result = slices.Clone(next)
				return true
			}
			if walk(n.Children, next) {
				return true
			}
		}
		return false
	}
	if !walk(g.Nodes, nil) && len(g.Nodes) > 0 {
		return []RelationGraphNode{g.Nodes[0]}
	}
	return result
}

func (g RelationGraph) parentOf(pathKey string) (RelationGraphNode, int, bool) {
	var walk func(parent RelationGraphNode) (RelationGraphNode, int, bool)
	walk = func(parent RelationGraphNode) (RelationGraphNode, int, bool) {
		for i, child := range parent.Children {
			if child.PathKey == pathKey {
				return parent, i, true
			}
			if found, idx, ok := walk(child); ok {
				return found, idx, true
			}
		}
		return RelationGraphNode{}, -1, false
	}
	for _, root := range g.Nodes {
		if root.PathKey == pathKey {
			return RelationGraphNode{}, -1, false
		}
		if found, idx, ok := walk(root); ok {
			return found, idx, true
		}
	}
	return RelationGraphNode{}, -1, false
}

func (g RelationGraph) nodesAtHop(hop int) []RelationGraphNode {
	var out []RelationGraphNode
	var walk func(nodes []RelationGraphNode)
	walk = func(nodes []RelationGraphNode) {
		for _, n := range nodes {
			if n.Hop == hop {
				out = append(out, n)
				continue
			}
			walk(n.Children)
		}
	}
	walk(g.Nodes)
	return out
}

func resolveGraphFocusRecord(origin Record, graph RelationGraph, focusedPath string) *Record {
	node, ok := graph.FindNode(focusedPath)
	if !ok || node.Ref.IsZero() || node.Ref == origin.Ref() {
		return nil
	}
	if rec, err := origin.Resolve(node.Ref); err == nil {
		return &rec
	}
	return nil
}

func (r Region) graphFocusedNode(graph RelationGraph) (RelationGraphNode, bool) {
	if node, ok := graph.FindNode(r.GraphFocusedPath()); ok {
		return node, true
	}
	if len(graph.Nodes) > 0 {
		return graph.Nodes[0], true
	}
	return RelationGraphNode{}, false
}

// graphFocusedRef is the focused concrete node's record, else the origin.
func (r Region) graphFocusedRef(origin Record) Ref {
	if graph, ok := r.BuildRegionRelationGraph(); ok {
		if node, ok := r.graphFocusedNode(graph); ok && !node.Ref.IsZero() {
			return node.Ref
		}
	}
	return origin.Ref()
}

func (r Region) graphCapabilities() []Capability {
	origin, ok := r.nav.Selected()
	if !ok {
		return nil
	}
	id := r.id
	caps := []Capability{
		{Name: "graph.moveRight", Hint: "step into relation", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return r.applyGraphMoveRight(rs, id, origin)
		}},
		{Name: "graph.moveLeft", Hint: "step to parent", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return r.applyGraphMoveLeft(rs, id, origin)
		}},
		{Name: "graph.moveDown", Hint: "next branch", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return r.applyGraphStepSibling(rs, id, origin, 1)
		}},
		{Name: "graph.moveUp", Hint: "previous branch", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return r.applyGraphStepSibling(rs, id, origin, -1)
		}},
		{Name: "graph.depthInc", Hint: "increase hop depth", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return r.applyGraphDepth(rs, id, origin, 1)
		}},
		{Name: "graph.depthDec", Hint: "decrease hop depth", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return r.applyGraphDepth(rs, id, origin, -1)
		}},
		{Name: "graph.activate", Hint: "jump or pick target", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return r.applyGraphActivate(rs, id, origin)
		}},
		{Name: "graph.pinTarget", Hint: "pin picked target", Owner: r.Ref(), Apply: func(rs RunState, args Args) RunState {
			return r.applyGraphPinTarget(rs, id, origin, args)
		}},
		{Name: "graph.unpin", Hint: "unpin has-many branch", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return r.applyGraphUnpin(rs, id, origin)
		}},
		{Name: "graph.resetFocus", Hint: "focus origin", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region {
				st := cur.graphState()
				st.focusedPath = "root"
				st.focusedRecord = nil
				cur.graph = st
				return cur
			}))
		}},
		{Name: "graph.relate", Hint: "relate focused record", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return rs.Invoke(Command{Verb: "record.pickRelate", Args: Args{"from": r.graphFocusedRef(origin)}})
		}},
		{Name: "graph.openFocused", Hint: "open focused record", Owner: r.Ref(), Apply: func(rs RunState, args Args) RunState {
			openArgs := Args{"ref": r.graphFocusedRef(origin)}
			if view := args.String("view", ""); view != "" {
				openArgs["view"] = view
			}
			return rs.Invoke(Command{Verb: "route.open", Args: openArgs})
		}},
	}
	if r.GraphHistoryCount() > 0 {
		caps = append(caps, Capability{
			Name: "graph.back", Hint: "jump back", Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return r.applyGraphBack(rs, id, origin)
			},
		})
	}
	return caps
}

func (r Region) applyGraphMoveRight(rs RunState, id string, origin Record) RunState {
	graph, ok := r.BuildRegionRelationGraph()
	if !ok {
		return rs
	}
	node, ok := r.graphFocusedNode(graph)
	if !ok {
		return rs
	}
	if node.Kind == RelationEdgeHasMany {
		return r.openGraphHasManyPicker(rs, id, origin, node)
	}
	if len(node.Children) > 0 {
		idx := 0
		if r.graph != nil {
			if saved, exists := r.graph.lastChild[node.PathKey]; exists {
				idx = max(0, min(saved, len(node.Children)-1))
			}
		}
		targetPath := node.Children[idx].PathKey
		focusedRec := resolveGraphFocusRecord(origin, graph, targetPath)
		return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region {
			st := cur.graphState()
			st.focusedPath = targetPath
			st.focusedRecord = focusedRec
			cur.graph = st
			return cur
		}))
	}
	if node.HasHidden && r.GraphMaxDepth() < 4 {
		nextDepth := r.GraphMaxDepth() + 1
		expanded := origin.BuildRelationGraph(nextDepth, r.GraphPinned(), Args(r.viewParams).Strings("focusRelations"))
		targetPath := node.PathKey
		if updated, found := expanded.FindNode(node.PathKey); found && len(updated.Children) > 0 {
			targetPath = updated.Children[0].PathKey
		}
		focusedRec := resolveGraphFocusRecord(origin, expanded, targetPath)
		screen := rs.Screen().UpdateRegion(id, func(cur Region) Region {
			st := cur.graphState()
			st.maxDepth = nextDepth
			st.focusedPath = targetPath
			st.focusedRecord = focusedRec
			cur.graph = st
			return cur
		}).Notify(Toast{Tone: "info", Message: fmt.Sprintf("Expanded graph depth to Hop %d/4", nextDepth)})
		return rs.WithScreen(screen)
	}
	return rs.WithScreen(rs.Screen().Notify(Toast{Tone: "info", Message: "Leaf node — press Enter to jump here as new origin"}))
}

func (r Region) applyGraphMoveLeft(rs RunState, id string, origin Record) RunState {
	graph, ok := r.BuildRegionRelationGraph()
	if !ok {
		return rs
	}
	node, ok := r.graphFocusedNode(graph)
	if !ok {
		return rs
	}
	parent, idx, hasParent := graph.parentOf(node.PathKey)
	if !hasParent {
		return rs.WithScreen(rs.Screen().Notify(Toast{Tone: "info", Message: "At Origin (Hop 0) · Backspace to jump back"}))
	}
	focusedRec := resolveGraphFocusRecord(origin, graph, parent.PathKey)
	return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region {
		st := cur.graphState()
		if st.lastChild == nil {
			st.lastChild = map[string]int{}
		}
		st.lastChild[parent.PathKey] = idx
		st.focusedPath = parent.PathKey
		st.focusedRecord = focusedRec
		cur.graph = st
		return cur
	}))
}

func (r Region) applyGraphStepSibling(rs RunState, id string, origin Record, delta int) RunState {
	graph, ok := r.BuildRegionRelationGraph()
	if !ok {
		return rs
	}
	node, ok := r.graphFocusedNode(graph)
	if !ok {
		return rs
	}
	var targetPath string
	var parentKey string
	var parentChildIdx int
	if parent, idx, hasParent := graph.parentOf(node.PathKey); hasParent && len(parent.Children) > 1 {
		next := idx + delta
		if next >= 0 && next < len(parent.Children) {
			targetPath = parent.Children[next].PathKey
			parentKey = parent.PathKey
			parentChildIdx = next
		}
	}
	if targetPath == "" {
		sameHop := graph.nodesAtHop(node.Hop)
		if len(sameHop) > 1 {
			curIdx := slices.IndexFunc(sameHop, func(n RelationGraphNode) bool { return n.PathKey == node.PathKey })
			if curIdx >= 0 {
				next := curIdx + delta
				if next >= 0 && next < len(sameHop) {
					targetPath = sameHop[next].PathKey
				}
			}
		}
	}
	if targetPath == "" {
		return rs
	}
	focusedRec := resolveGraphFocusRecord(origin, graph, targetPath)
	return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region {
		st := cur.graphState()
		if parentKey != "" {
			if st.lastChild == nil {
				st.lastChild = map[string]int{}
			}
			st.lastChild[parentKey] = parentChildIdx
		}
		st.focusedPath = targetPath
		st.focusedRecord = focusedRec
		cur.graph = st
		return cur
	}))
}

func (r Region) applyGraphDepth(rs RunState, id string, origin Record, delta int) RunState {
	curDepth := r.GraphMaxDepth()
	nextDepth := max(1, min(4, curDepth+delta))
	if nextDepth == curDepth {
		return rs.WithScreen(rs.Screen().Notify(Toast{Tone: "info", Message: fmt.Sprintf("Graph depth already at Hop %d/4", curDepth)}))
	}
	nextGraph := origin.BuildRelationGraph(nextDepth, r.GraphPinned(), Args(r.viewParams).Strings("focusRelations"))
	nextFocus := r.GraphFocusedPath()
	if _, exists := nextGraph.FindNode(nextFocus); !exists {
		nextFocus = "root"
		if prevGraph, ok := r.BuildRegionRelationGraph(); ok {
			path := prevGraph.ActivePathNodes(r.GraphFocusedPath())
			for i := len(path) - 1; i >= 0; i-- {
				if _, ok := nextGraph.FindNode(path[i].PathKey); ok {
					nextFocus = path[i].PathKey
					break
				}
			}
		}
	}
	focusedRec := resolveGraphFocusRecord(origin, nextGraph, nextFocus)
	screen := rs.Screen().UpdateRegion(id, func(cur Region) Region {
		st := cur.graphState()
		st.maxDepth = nextDepth
		st.focusedPath = nextFocus
		st.focusedRecord = focusedRec
		cur.graph = st
		return cur
	}).Notify(Toast{Tone: "info", Message: fmt.Sprintf("Graph depth: Hop %d/4", nextDepth)})
	return rs.WithScreen(screen)
}

func (r Region) applyGraphActivate(rs RunState, id string, origin Record) RunState {
	graph, ok := r.BuildRegionRelationGraph()
	if !ok {
		return rs
	}
	node, ok := r.graphFocusedNode(graph)
	if !ok {
		return rs
	}
	switch node.Kind {
	case RelationEdgeOrigin:
		return rs.Invoke(Command{Verb: "route.open", Args: Args{"ref": origin.Ref()}})
	case RelationEdgeHasMany:
		return r.openGraphHasManyPicker(rs, id, origin, node)
	default:
		if node.Ref.IsZero() {
			return rs
		}
		target, err := origin.Resolve(node.Ref)
		if err != nil {
			return rs.Fail(err)
		}
		screen := rs.Screen().UpdateRegion(id, func(cur Region) Region {
			st := cur.graphState()
			st.history = append(st.history, graphHistoryFrame{
				origin:      origin.Ref(),
				focusedPath: st.focusedPath,
				pinned:      maps.Clone(st.pinned),
				title:       origin.HumanTitle(),
			})
			st.focusedPath = "root"
			st.pinned = nil
			st.lastChild = nil
			st.focusedRecord = nil
			cur.graph = st
			cur.title = target.HumanTitle()
			cur.nav = NewNav(target.HumanTitle(), target.AsSet())
			return cur
		}).Notify(Toast{Tone: "info", Message: fmt.Sprintf("Jumped to %s", target.HumanTitle())})
		return rs.WithScreen(screen)
	}
}

func (r Region) openGraphHasManyPicker(rs RunState, id string, origin Record, node RelationGraphNode) RunState {
	items := make([]Record, 0, len(node.Targets))
	for _, ref := range node.Targets {
		if rec, err := origin.Resolve(ref); err == nil {
			items = append(items, rec)
		}
	}
	if len(items) == 0 {
		return rs.WithScreen(rs.Screen().Notify(Toast{Tone: "info", Message: "No targets available for this branch"}))
	}
	label := HumanizeLabel(node.EdgeName)
	if label == "" {
		label = HumanizeLabel(node.TargetKind)
	}
	return rs.Invoke(Command{
		Verb: "ui.pick",
		Args: Args{
			"items":  NewRecordSet(items, origin.reader),
			"title":  fmt.Sprintf("Pick %s (%d)", label, len(items)),
			"onPick": "graph.pinTarget",
			"onPickArgs": Args{
				"region":  id,
				"pathKey": node.PathKey,
				"ref":     "$picked",
			},
		},
	})
}

func (r Region) applyGraphPinTarget(rs RunState, id string, origin Record, args Args) RunState {
	pathKey := args.String("pathKey", "")
	ref, ok := args.Ref("ref")
	if pathKey == "" || !ok {
		return rs.Fail(fmt.Errorf("graph.pinTarget requires pathKey and ref"))
	}
	target, err := origin.Resolve(ref)
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen().UpdateRegion(id, func(cur Region) Region {
		st := cur.graphState()
		if st.pinned == nil {
			st.pinned = map[string]Ref{}
		}
		st.pinned[pathKey] = ref
		st.focusedPath = pathKey
		copied := target
		st.focusedRecord = &copied
		cur.graph = st
		return cur
	}).Notify(Toast{Tone: "success", Message: fmt.Sprintf("Pinned %s", target.HumanTitle())})
	return rs.WithScreen(screen)
}

func (r Region) applyGraphUnpin(rs RunState, id string, origin Record) RunState {
	graph, ok := r.BuildRegionRelationGraph()
	if !ok {
		return rs
	}
	node, ok := r.graphFocusedNode(graph)
	if !ok || node.Kind != RelationEdgePinned {
		return rs
	}
	screen := rs.Screen().UpdateRegion(id, func(cur Region) Region {
		st := cur.graphState()
		delete(st.pinned, node.PathKey)
		st.focusedRecord = nil
		cur.graph = st
		return cur
	}).Notify(Toast{Tone: "info", Message: fmt.Sprintf("Unpinned %s", HumanizeLabel(node.EdgeName))})
	return rs.WithScreen(screen)
}

func (r Region) applyGraphBack(rs RunState, id string, origin Record) RunState {
	if r.graph == nil || len(r.graph.history) == 0 {
		return rs
	}
	frame := r.graph.history[len(r.graph.history)-1]
	prev, err := origin.Resolve(frame.origin)
	if err != nil {
		return rs.Fail(err)
	}
	prevGraph := prev.BuildRelationGraph(r.GraphMaxDepth(), frame.pinned, Args(r.viewParams).Strings("focusRelations"))
	focusedRec := resolveGraphFocusRecord(prev, prevGraph, frame.focusedPath)
	screen := rs.Screen().UpdateRegion(id, func(cur Region) Region {
		st := cur.graphState()
		st.history = st.history[:len(st.history)-1]
		st.focusedPath = frame.focusedPath
		if st.focusedPath == "" {
			st.focusedPath = "root"
		}
		st.pinned = maps.Clone(frame.pinned)
		st.lastChild = nil
		st.focusedRecord = focusedRec
		cur.graph = st
		cur.title = prev.HumanTitle()
		cur.nav = NewNav(prev.HumanTitle(), prev.AsSet())
		return cur
	}).Notify(Toast{Tone: "info", Message: fmt.Sprintf("Returned to %s", prev.HumanTitle())})
	return rs.WithScreen(screen)
}
