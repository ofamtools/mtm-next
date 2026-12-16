package values

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// RelationEdgeKind classifies one node in a RelationGraph tree.
type RelationEdgeKind string

const (
	RelationEdgeOrigin  RelationEdgeKind = "origin"
	RelationEdgeHasOne  RelationEdgeKind = "has-one"
	RelationEdgeHasMany RelationEdgeKind = "has-many"
	RelationEdgePinned  RelationEdgeKind = "pinned"
	RelationEdgeCycle   RelationEdgeKind = "cycle"
)

// RelationGraphNode is one immutable node in a record-centered relation graph.
type RelationGraphNode struct {
	PathKey    string              `json:"pathKey"`
	Hop        int                 `json:"hop"`
	EdgeName   string              `json:"edgeName,omitempty"`
	Direction  string              `json:"direction,omitempty"`
	TargetKind string              `json:"targetKind,omitempty"`
	Ref        Ref                 `json:"ref,omitempty"`
	Title      string              `json:"title,omitempty"`
	Icon       string              `json:"icon,omitempty"`
	Status     string              `json:"status,omitempty"`
	StatusTone string              `json:"statusTone,omitempty"`
	Kind       RelationEdgeKind    `json:"kind"`
	Targets    []Ref               `json:"targets,omitempty"`
	Children   []RelationGraphNode `json:"children,omitempty"`
	HasHidden  bool                `json:"hasHidden,omitempty"`
}

// IsConcrete reports whether this node resolves to a single concrete record
// that can be traversed further.
func (n RelationGraphNode) IsConcrete() bool {
	return n.Kind == RelationEdgeOrigin || n.Kind == RelationEdgeHasOne || n.Kind == RelationEdgePinned
}

func (n RelationGraphNode) clone() RelationGraphNode {
	n.Targets = slices.Clone(n.Targets)
	if len(n.Children) > 0 {
		children := make([]RelationGraphNode, len(n.Children))
		for i, c := range n.Children {
			children[i] = c.clone()
		}
		n.Children = children
	}
	return n
}

// RelationGraph is a pure, immutable snapshot of a record's multi-hop relations.
type RelationGraph struct {
	Origin         Ref                 `json:"origin"`
	OriginTitle    string              `json:"originTitle,omitempty"`
	MaxDepth       int                 `json:"maxDepth"`
	Nodes          []RelationGraphNode `json:"nodes,omitempty"`
	FocusRelations []string            `json:"focusRelations,omitempty"`
}

type schemaKindsReader interface {
	SchemaKinds() []string
}

type mutableGraphNode struct {
	node     RelationGraphNode
	parent   *mutableGraphNode
	children []*mutableGraphNode
}

func (m *mutableGraphNode) freeze() RelationGraphNode {
	out := m.node.clone()
	if len(m.children) > 0 {
		out.Children = make([]RelationGraphNode, len(m.children))
		for i, child := range m.children {
			out.Children[i] = child.freeze()
		}
	}
	return out
}

type discoveredEdge struct {
	name       string
	direction  string
	targetKind string
	targets    []Ref
}

type relationGraphBuilder struct {
	reader          GraphReader
	maxDepth        int
	pinned          map[string]Ref
	focusRelations  []string
	knownKinds      []string
	referringKinds  map[string][]string
	schemalessKinds []string
	loaded          map[Ref]Record
}

// BuildRelationGraph expands relations starting at r up to maxDepth hops
// (clamped 1..4, defaulting to 2). Primary has-one spines are expanded first,
// then remaining concrete branches are BFS-expanded once at their shallowest
// hop. Multi-target edges collapse into has-many nodes unless pinned by
// pathKey, ancestor loops become cycle nodes, and immediate single-target
// bounce-back to a parent is skipped.
func (r Record) BuildRelationGraph(maxDepth int, pinned map[string]Ref, focusRelations []string) RelationGraph {
	depth := normalizeGraphDepth(maxDepth)
	focus := cleanRelationList(focusRelations)
	if r.ref.IsZero() {
		return RelationGraph{MaxDepth: depth, FocusRelations: focus}
	}

	b := &relationGraphBuilder{
		reader:         r.reader,
		maxDepth:       depth,
		pinned:         maps.Clone(pinned),
		focusRelations: focus,
		loaded:         map[Ref]Record{r.ref: r},
	}
	b.knownKinds = b.discoverKnownKinds()
	b.indexReferringKinds()

	originTitle := r.HumanTitle()
	status, statusTone := recordStatusInfo(r)
	root := &mutableGraphNode{
		node: RelationGraphNode{
			PathKey:    "root",
			Hop:        0,
			TargetKind: r.Kind(),
			Ref:        r.ref,
			Title:      originTitle,
			Icon:       r.schema.Icon,
			Status:     status,
			StatusTone: statusTone,
			Kind:       RelationEdgeOrigin,
			Targets:    []Ref{r.ref},
		},
	}

	// 1. Expand the primary concrete spine first so multi-hop chains own their
	// full expansion before secondary cross-links.
	expanded := map[Ref]bool{r.ref: true}
	var spineVisited []*mutableGraphNode
	cur := root
	for cur != nil {
		b.expandOneLevel(cur)
		spineVisited = append(spineVisited, cur)
		var nextPrimary *mutableGraphNode
		for _, c := range cur.children {
			if c.node.IsConcrete() && !c.node.Ref.IsZero() && !expanded[c.node.Ref] {
				nextPrimary = c
				expanded[c.node.Ref] = true
				break
			}
		}
		cur = nextPrimary
	}

	// 2. BFS-expand remaining concrete branches once at their shallowest hop.
	var queue []*mutableGraphNode
	for _, sn := range spineVisited {
		for _, c := range sn.children {
			if c.node.IsConcrete() && !c.node.Ref.IsZero() && !expanded[c.node.Ref] {
				expanded[c.node.Ref] = true
				queue = append(queue, c)
			}
		}
	}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		b.expandOneLevel(node)
		for _, c := range node.children {
			if c.node.IsConcrete() && !c.node.Ref.IsZero() && !expanded[c.node.Ref] {
				expanded[c.node.Ref] = true
				queue = append(queue, c)
			}
		}
	}

	return RelationGraph{
		Origin:         r.ref,
		OriginTitle:    originTitle,
		MaxDepth:       depth,
		Nodes:          []RelationGraphNode{root.freeze()},
		FocusRelations: focus,
	}
}

func normalizeGraphDepth(maxDepth int) int {
	if maxDepth <= 0 {
		return 2
	}
	if maxDepth < 1 {
		return 1
	}
	if maxDepth > 4 {
		return 4
	}
	return maxDepth
}

func cleanRelationList(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		name := strings.TrimSpace(item)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func (b *relationGraphBuilder) discoverKnownKinds() []string {
	if b.reader == nil {
		return nil
	}
	seen := map[string]bool{}
	var kinds []string
	add := func(kind string) {
		kind = strings.TrimSpace(kind)
		if kind == "" || seen[kind] {
			return
		}
		seen[kind] = true
		kinds = append(kinds, kind)
	}
	if sr, ok := b.reader.(schemaKindsReader); ok {
		for _, k := range sr.SchemaKinds() {
			add(k)
		}
	}
	if len(kinds) == 0 {
		if nouns, err := b.reader.Query(QuerySpec{Kind: "noun"}); err == nil {
			for _, noun := range nouns.Items() {
				add(noun.NamedKind())
			}
		}
	}
	slices.Sort(kinds)
	return kinds
}

type relationLister interface {
	Relations(Ref) ([]RelativeRelation, error)
}

func (b *relationGraphBuilder) indexReferringKinds() {
	if b.reader == nil || len(b.knownKinds) == 0 {
		return
	}
	if _, ok := b.reader.(relationLister); !ok {
		b.schemalessKinds = slices.Clone(b.knownKinds)
		return
	}
	b.referringKinds = map[string][]string{}
	for _, kind := range b.knownKinds {
		schema, ok := b.reader.Schema(kind)
		if !ok || (len(schema.Fields) == 0 && len(schema.Refs) == 0 && schema.Parent == "") {
			b.schemalessKinds = append(b.schemalessKinds, kind)
			continue
		}
		targets := map[string]bool{}
		if schema.Parent != "" {
			targets[kind] = true
		}
		for _, rk := range schema.Refs {
			if rk != "" {
				targets[rk] = true
			}
		}
		for _, f := range schema.Fields {
			if !isReferenceField(f) {
				continue
			}
			if f.RefKind != "" {
				targets[f.RefKind] = true
			} else {
				targets["*"] = true
			}
		}
		for target := range targets {
			b.referringKinds[target] = append(b.referringKinds[target], kind)
		}
	}
	for target := range b.referringKinds {
		slices.Sort(b.referringKinds[target])
	}
}

func (b *relationGraphBuilder) loadRecord(ref Ref) (Record, bool) {
	if ref.IsZero() {
		return Record{}, false
	}
	if rec, ok := b.loaded[ref]; ok {
		return rec, true
	}
	if b.reader == nil {
		return Record{}, false
	}
	rec, err := b.reader.Load(ref)
	if err != nil {
		return Record{}, false
	}
	b.loaded[ref] = rec
	return rec, true
}

func (b *relationGraphBuilder) resolveNodeMeta(ref Ref, fallbackKind string) (targetKind, title, icon, status, statusTone string) {
	targetKind = ref.Kind
	if targetKind == "" {
		targetKind = fallbackKind
	}
	if rec, ok := b.loadRecord(ref); ok {
		if rec.Kind() != "" {
			targetKind = rec.Kind()
		}
		title = rec.HumanTitle()
		icon = rec.schema.Icon
		status, statusTone = recordStatusInfo(rec)
		return
	}
	if b.reader != nil && targetKind != "" {
		if schema, ok := b.reader.Schema(targetKind); ok {
			icon = schema.Icon
			if schema.Title != "" {
				title = schema.Title
			}
		}
	}
	if title == "" {
		if targetKind != "" {
			title = HumanizeLabel(targetKind)
		} else {
			title = "Untitled record"
		}
	}
	return
}

func (b *relationGraphBuilder) expandOneLevel(m *mutableGraphNode) {
	if !m.node.IsConcrete() {
		return
	}
	rec, ok := b.loadRecord(m.node.Ref)
	if !ok {
		return
	}

	if m.node.Hop >= b.maxDepth {
		var parentRef Ref
		if m.parent != nil {
			parentRef = m.parent.node.Ref
		}
		m.node.HasHidden = b.hasHiddenRelations(rec, parentRef)
		return
	}

	edges := b.discoverEdges(rec, m.node.Hop)

	onAncestor := map[Ref]bool{}
	for anc := m; anc != nil; anc = anc.parent {
		if !anc.node.Ref.IsZero() {
			onAncestor[anc.node.Ref] = true
		}
	}

	for _, e := range edges {
		if len(e.targets) == 0 {
			continue
		}
		// Skip trivial immediate bounce-back on single-target reverse edges.
		if len(e.targets) == 1 && m.parent != nil && e.targets[0] == m.parent.node.Ref {
			continue
		}

		childKey := m.node.PathKey + "/" + e.name
		if len(e.targets) == 1 {
			target := e.targets[0]
			tKind, title, icon, status, statusTone := b.resolveNodeMeta(target, e.targetKind)
			kind := RelationEdgeHasOne
			if onAncestor[target] {
				kind = RelationEdgeCycle
			}
			child := &mutableGraphNode{
				parent: m,
				node: RelationGraphNode{
					PathKey:    childKey,
					Hop:        m.node.Hop + 1,
					EdgeName:   e.name,
					Direction:  e.direction,
					TargetKind: tKind,
					Ref:        target,
					Title:      title,
					Icon:       icon,
					Status:     status,
					StatusTone: statusTone,
					Kind:       kind,
					Targets:    slices.Clone(e.targets),
				},
			}
			m.children = append(m.children, child)
			continue
		}

		// Multi-target edge: check whether one target is pinned for this pathKey.
		if pinnedRef, ok := b.pinned[childKey]; ok && !pinnedRef.IsZero() && slices.Contains(e.targets, pinnedRef) {
			tKind, title, icon, status, statusTone := b.resolveNodeMeta(pinnedRef, e.targetKind)
			kind := RelationEdgePinned
			if onAncestor[pinnedRef] {
				kind = RelationEdgeCycle
			}
			child := &mutableGraphNode{
				parent: m,
				node: RelationGraphNode{
					PathKey:    childKey,
					Hop:        m.node.Hop + 1,
					EdgeName:   e.name,
					Direction:  e.direction,
					TargetKind: tKind,
					Ref:        pinnedRef,
					Title:      title,
					Icon:       icon,
					Status:     status,
					StatusTone: statusTone,
					Kind:       kind,
					Targets:    slices.Clone(e.targets),
				},
			}
			m.children = append(m.children, child)
			continue
		}

		// Unresolved has-many stop node.
		tKind := e.targetKind
		if tKind == "" && len(e.targets) > 0 {
			tKind = e.targets[0].Kind
		}
		manyTitle := HumanizeLabel(e.name)
		manyIcon := ""
		if b.reader != nil && tKind != "" {
			if schema, ok := b.reader.Schema(tKind); ok {
				manyIcon = schema.Icon
				if schema.Plural != "" && e.name == tKind {
					manyTitle = schema.Plural
				}
			}
		}
		child := &mutableGraphNode{
			parent: m,
			node: RelationGraphNode{
				PathKey:    childKey,
				Hop:        m.node.Hop + 1,
				EdgeName:   e.name,
				Direction:  e.direction,
				TargetKind: tKind,
				Title:      manyTitle,
				Icon:       manyIcon,
				Kind:       RelationEdgeHasMany,
				Targets:    slices.Clone(e.targets),
			},
		}
		m.children = append(m.children, child)
	}
}

func (b *relationGraphBuilder) discoverEdges(rec Record, hop int) []discoveredEdge {
	byName := map[string]*discoveredEdge{}
	var order []string
	coveredTargets := map[Ref]string{}

	addTarget := func(edgeName, direction, targetKind string, target Ref) {
		edgeName = strings.TrimSpace(edgeName)
		if edgeName == "" || target.IsZero() || target == rec.ref {
			return
		}
		if targetKind == "" {
			targetKind = target.Kind
		}
		edge, exists := byName[edgeName]
		if !exists {
			edge = &discoveredEdge{
				name:       edgeName,
				direction:  direction,
				targetKind: targetKind,
			}
			byName[edgeName] = edge
			order = append(order, edgeName)
		} else {
			if edge.direction != direction && direction != "" {
				if edge.direction == "" {
					edge.direction = direction
				} else {
					edge.direction = "both"
				}
			}
			if edge.targetKind == "" {
				edge.targetKind = targetKind
			}
		}
		if !slices.Contains(edge.targets, target) {
			edge.targets = append(edge.targets, target)
		}
		if _, seen := coveredTargets[target]; !seen {
			coveredTargets[target] = edgeName
		}
	}

	// 1. Direct reference properties on the record (works even with nil reader).
	for _, f := range rec.Fields() {
		if !isReferenceField(f) {
			continue
		}
		ref, ok := f.AsRef()
		if !ok || ref.IsZero() || ref == rec.ref {
			continue
		}
		tKind := ref.Kind
		if tKind == "" {
			tKind = f.RefKind
		}
		addTarget(f.Name, "out", tKind, ref)
	}

	// 2. Store-level explicit relation edges (when reader supports Relations).
	if rels, err := rec.Relations(); err == nil {
		for _, rel := range rels {
			if rel.Target.IsZero() || rel.Target == rec.ref {
				continue
			}
			dir := "out"
			if rel.Direction == "incoming" {
				dir = "in"
			}
			if dir == "out" {
				if covered, exists := coveredTargets[rel.Target]; exists {
					if rel.Kind == "" || rel.Kind == EdgeParent || rel.Kind == EdgeRef || rel.Kind == EdgeBelongsTo || rel.Kind == covered {
						continue
					}
				}
				edgeName := rel.Kind
				if edgeName == "" || edgeName == EdgeRef || edgeName == EdgeBelongsTo {
					edgeName = rel.Target.Kind
				}
				addTarget(edgeName, dir, rel.Target.Kind, rel.Target)
			} else {
				if _, exists := coveredTargets[rel.Target]; exists {
					continue
				}
				edgeName := rel.Target.Kind
				if rel.Kind != "" && rel.Kind != EdgeParent && rel.Kind != EdgeRef && rel.Kind != EdgeBelongsTo {
					if slices.Contains(b.focusRelations, rel.Kind) && !slices.Contains(b.focusRelations, rel.Target.Kind) {
						edgeName = rel.Kind
					} else if edgeName == "" {
						edgeName = rel.Kind
					}
				}
				addTarget(edgeName, dir, rel.Target.Kind, rel.Target)
			}
		}
	}

	// 3. GraphReader.Related across candidate hops (focusRelations, schema, known kinds).
	if b.reader != nil {
		for _, candidate := range b.candidateHops(rec, hop) {
			linked, err := b.reader.Related(rec.ref, candidate)
			if err != nil || len(linked) == 0 {
				continue
			}
			dir := "in"
			if candidate == rec.schema.Parent || candidate == EdgeParent || slices.Contains(rec.schema.Refs, candidate) {
				dir = "out"
			}
			for _, linkedRec := range linked {
				tRef := linkedRec.Ref()
				if tRef.IsZero() || tRef == rec.ref {
					continue
				}
				if _, cached := b.loaded[tRef]; !cached {
					b.loaded[tRef] = linkedRec
				}
				if _, exists := coveredTargets[tRef]; exists {
					continue
				}
				addTarget(candidate, dir, tRef.Kind, tRef)
			}
		}
	}

	// 4. Direct (depth 0) in-memory lineage refs not yet covered.
	for _, item := range rec.TrackedLineage() {
		if item.Depth() > 0 || item.Ref().IsZero() || item.Ref() == rec.ref {
			continue
		}
		if _, exists := coveredTargets[item.Ref()]; exists {
			continue
		}
		addTarget(item.Kind(), "out", item.Kind(), item.Ref())
	}

	edges := make([]discoveredEdge, 0, len(order))
	for _, name := range order {
		edges = append(edges, *byName[name])
	}
	b.sortEdges(edges, hop)
	return edges
}

func (b *relationGraphBuilder) hasHiddenRelations(rec Record, parentRef Ref) bool {
	for _, f := range rec.Fields() {
		if !isReferenceField(f) {
			continue
		}
		if ref, ok := f.AsRef(); ok && !ref.IsZero() && ref != rec.ref && ref != parentRef {
			return true
		}
	}
	if rels, err := rec.Relations(); err == nil {
		for _, rel := range rels {
			if !rel.Target.IsZero() && rel.Target != rec.ref && rel.Target != parentRef {
				return true
			}
		}
	}
	if b.reader != nil {
		for _, candidate := range b.candidateHops(rec, b.maxDepth) {
			linked, err := b.reader.Related(rec.ref, candidate)
			if err != nil {
				continue
			}
			for _, linkedRec := range linked {
				if tRef := linkedRec.Ref(); !tRef.IsZero() && tRef != rec.ref && tRef != parentRef {
					return true
				}
			}
		}
	}
	return false
}

func (b *relationGraphBuilder) candidateHops(rec Record, hop int) []string {
	seen := map[string]bool{}
	var hops []string
	add := func(h string) {
		h = strings.TrimSpace(h)
		if h == "" || seen[h] {
			return
		}
		seen[h] = true
		hops = append(hops, h)
	}
	if hop == 0 {
		for _, h := range b.focusRelations {
			add(h)
		}
	}
	add(rec.schema.Parent)
	for _, refKind := range rec.schema.Refs {
		add(refKind)
	}
	for _, p := range slices.Sorted(maps.Keys(rec.schema.Paths)) {
		add(p)
	}
	for _, k := range b.referringKinds[rec.Kind()] {
		add(k)
	}
	for _, k := range b.referringKinds["*"] {
		add(k)
	}
	for _, k := range b.schemalessKinds {
		add(k)
	}
	return hops
}

func (b *relationGraphBuilder) focusIndex(e discoveredEdge) (idx int, exact bool) {
	best := len(b.focusRelations) + 1
	bestExact := false
	for i, want := range b.focusRelations {
		if e.name == want {
			return i, true
		}
		if e.targetKind == want && i < best {
			best = i
		}
	}
	return best, bestExact
}

func (b *relationGraphBuilder) sortEdges(edges []discoveredEdge, hop int) {
	slices.SortStableFunc(edges, func(a, c discoveredEdge) int {
		if hop == 0 && len(b.focusRelations) > 0 {
			ai, aExact := b.focusIndex(a)
			ci, cExact := b.focusIndex(c)
			if ai != ci {
				return ai - ci
			}
			if aExact != cExact {
				if aExact {
					return -1
				}
				return 1
			}
		}

		ar, cr := edgeStructuralRank(a), edgeStructuralRank(c)
		if ar != cr {
			return ar - cr
		}
		if hop > 0 && len(b.focusRelations) > 0 {
			ai, _ := b.focusIndex(a)
			ci, _ := b.focusIndex(c)
			if ai != ci {
				return ai - ci
			}
		}
		return strings.Compare(a.name, c.name)
	})
}

func edgeStructuralRank(e discoveredEdge) int {
	hasOne := len(e.targets) == 1
	switch {
	case hasOne && e.direction == "out" && e.name == EdgeParent:
		return 0
	case hasOne && e.direction == "out":
		return 1
	case hasOne:
		return 2
	default:
		return 3
	}
}

func recordStatusInfo(rec Record) (status, tone string) {
	if f, ok := recordStatusField(rec); ok {
		return fieldStatusDisplay(f)
	}
	return "", ""
}

// recordStatusField finds the property that states a record's status: the
// one its schema gives the status role, a conventional status name, or any
// other set choice property named *Status (the bookkeeping flags excepted).
func recordStatusField(rec Record) (Field, bool) {
	fields := rec.Fields()
	for _, f := range fields {
		if f.DisplayRole() == "status" && !f.IsZero() {
			return f, true
		}
	}
	for _, name := range []string{"workStatus", "laneStatus", "agentState", "status", "state", "phase"} {
		if f := rec.Field(name); !f.IsZero() {
			return f, true
		}
	}
	for _, f := range fields {
		if f.IsZero() || !f.IsChoice() {
			continue
		}
		switch f.Name {
		case "starStatus", "pinStatus", "markStatus", "archiveStatus":
			continue
		}
		if strings.HasSuffix(f.Name, "Status") {
			return f, true
		}
	}
	return Field{}, false
}

func fieldStatusDisplay(f Field) (string, string) {
	raw := strings.TrimSpace(f.DisplayText())
	if raw == "" {
		return "", ""
	}
	for _, ch := range f.Choices {
		if ch.Value == raw {
			label := ch.Label
			if strings.TrimSpace(label) == "" {
				label = ch.Value
			}
			tone := ch.Tone
			if tone == "" {
				tone = f.Tone
			}
			return label, tone
		}
	}
	return raw, f.Tone
}

// FlatOrder returns every node's PathKey in deterministic pre-order traversal.
func (g RelationGraph) FlatOrder() []string {
	var out []string
	var walk func(nodes []RelationGraphNode)
	walk = func(nodes []RelationGraphNode) {
		for _, n := range nodes {
			out = append(out, n.PathKey)
			walk(n.Children)
		}
	}
	walk(g.Nodes)
	return out
}

// FindNode returns a copy of the node matching pathKey.
func (g RelationGraph) FindNode(pathKey string) (RelationGraphNode, bool) {
	if pathKey == "" {
		return RelationGraphNode{}, false
	}
	var walk func(nodes []RelationGraphNode) (RelationGraphNode, bool)
	walk = func(nodes []RelationGraphNode) (RelationGraphNode, bool) {
		for _, n := range nodes {
			if n.PathKey == pathKey {
				return n.clone(), true
			}
			if found, ok := walk(n.Children); ok {
				return found, true
			}
		}
		return RelationGraphNode{}, false
	}
	return walk(g.Nodes)
}

// ActivePath returns the set of PathKeys from root down to focusedPath.
func (g RelationGraph) ActivePath(focusedPath string) map[string]bool {
	set := map[string]bool{}
	if focusedPath == "" {
		return set
	}
	var walk func(nodes []RelationGraphNode, trail []string) bool
	walk = func(nodes []RelationGraphNode, trail []string) bool {
		for _, n := range nodes {
			next := append(trail, n.PathKey)
			if n.PathKey == focusedPath {
				for _, key := range next {
					set[key] = true
				}
				return true
			}
			if walk(n.Children, next) {
				return true
			}
		}
		return false
	}
	walk(g.Nodes, nil)
	return set
}

// ToMermaid emits deterministic, valid Mermaid `flowchart LR` source for g.
func (g RelationGraph) ToMermaid() string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	if len(g.Nodes) == 0 {
		if !g.Origin.IsZero() {
			id := mermaidNodeID(g.Origin.String())
			title := g.OriginTitle
			if strings.TrimSpace(title) == "" {
				title = HumanizeLabel(g.Origin.Kind)
			}
			label := mermaidQuote(mermaidConcreteLabel(g.Origin.Kind, title))
			fmt.Fprintf(&b, "  %s[\"%s\"]\n", id, label)
		}
		return b.String()
	}

	declared := map[string]bool{}
	var declLines []string
	var edgeLines []string

	declareNode := func(n RelationGraphNode) string {
		var id string
		if n.Kind == RelationEdgeHasMany || n.Ref.IsZero() {
			id = mermaidNodeID("many_" + n.PathKey)
		} else {
			id = mermaidNodeID(n.Ref.String())
		}
		if declared[id] {
			return id
		}
		declared[id] = true
		if n.Kind == RelationEdgeHasMany {
			lbl := fmt.Sprintf("%s (%d)", n.EdgeName, len(n.Targets))
			if strings.TrimSpace(n.EdgeName) == "" {
				lbl = fmt.Sprintf("%s (%d)", n.Title, len(n.Targets))
			}
			declLines = append(declLines, fmt.Sprintf("  %s([\"%s\"])", id, mermaidQuote(lbl)))
			return id
		}
		lbl := mermaidConcreteLabel(n.TargetKind, n.Title)
		declLines = append(declLines, fmt.Sprintf("  %s[\"%s\"]", id, mermaidQuote(lbl)))
		return id
	}

	var walk func(parentID string, nodes []RelationGraphNode)
	walk = func(parentID string, nodes []RelationGraphNode) {
		for _, n := range nodes {
			id := declareNode(n)
			if parentID != "" {
				edgeLabel := n.EdgeName
				if edgeLabel == "" {
					edgeLabel = n.TargetKind
				}
				switch n.Kind {
				case RelationEdgeHasMany:
					edgeLines = append(edgeLines, fmt.Sprintf("  %s -->|\"%s\"| %s", parentID, mermaidQuote(fmt.Sprintf("%s (%d)", edgeLabel, len(n.Targets))), id))
				case RelationEdgeCycle:
					edgeLines = append(edgeLines, fmt.Sprintf("  %s -.->|\"%s\"| %s", parentID, mermaidQuote(edgeLabel), id))
				default:
					edgeLines = append(edgeLines, fmt.Sprintf("  %s -->|\"%s\"| %s", parentID, mermaidQuote(edgeLabel), id))
				}
			}
			walk(id, n.Children)
		}
	}
	walk("", g.Nodes)

	for _, line := range declLines {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	for _, line := range edgeLines {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func mermaidConcreteLabel(kind, title string) string {
	cleanTitle := strings.Join(strings.Fields(title), " ")
	if cleanTitle == "" {
		cleanTitle = "Untitled record"
	}
	if strings.TrimSpace(kind) == "" {
		return cleanTitle
	}
	return HumanizeLabel(kind) + ": " + cleanTitle
}

func mermaidNodeID(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "n_node"
	}
	first := rune(out[0])
	if !unicode.IsLetter(first) {
		return "n_" + out
	}
	return out
}

func mermaidQuote(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.ReplaceAll(s, `"`, `'`)
	return s
}
