package values

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

// OutlineConfig supplies the properties that describe a collection hierarchy.
type OutlineConfig struct {
	RichHeader    *OutlineHeaderConfig `json:"richHeader,omitempty"`
	Decorators    []string             `json:"decorators,omitempty"`
	RootRef       any                  `json:"rootRef,omitempty"`    // "ref" resolves to the route record
	ScopeField    string               `json:"scopeField,omitempty"` // direct membership, independent of the nesting parent
	LevelConfigs  []OutlineLevel       `json:"levelConfigs,omitempty"`
	DefaultConfig OutlineLevel         `json:"defaultConfig,omitempty"`
	Parent        string               `json:"parent"`
	Order         string               `json:"order"`
	Status        string               `json:"status,omitempty"`
	Siblings      string               `json:"siblings,omitempty"` // "" (the order property) | "source" (the collection's own order)
	// Parents are further reference properties read, in order, when Parent
	// is empty: a mixed-kind tree nests tasks under projects and panes
	// under tasks.
	Parents []string `json:"parents,omitempty"`
	// InitialCollapsed opens the outline with every fold closed.
	InitialCollapsed bool `json:"initialCollapsed,omitempty"`
	// Rows name how rows of a kind read: a badge before a one-line label.
	Rows []OutlineRow `json:"rows,omitempty"`
	// Drawers attach related records beneath the rows of a kind.
	Drawers []OutlineDrawer `json:"drawers,omitempty"`
	// OpenDrawers starts with the drawers of the outline's own rows open, and
	// in each the newest row that has a drawer too.
	OpenDrawers bool `json:"openDrawers,omitempty"`
	// DrawersFrom names the "page/region" origins whose rows and drawers this
	// outline shares, in order: one string or a list of them.
	DrawersFrom OutlineOrigins `json:"drawersFrom,omitempty"`
}

// OutlineHeaderConfig declares a reusable record summary above a hierarchy.
type OutlineHeaderConfig struct {
	Badges  []string               `json:"badges,omitempty"`
	Up      OutlineHeaderAction    `json:"up"`
	Related []OutlineHeaderRelated `json:"related,omitempty"`
	Actions []OutlineHeaderAction  `json:"actions,omitempty"`
}

// OutlineHeaderRelated describes a linked-record strip using schema status
// metadata. Glyphs and Tones override the icon and tone the noun schema's
// status column declares for a value; without them the schema's apply.
type OutlineHeaderRelated struct {
	Kind   string            `json:"kind"`
	Status string            `json:"status,omitempty"`
	Glyphs map[string]string `json:"glyphs,omitempty"`
	Tones  map[string]string `json:"tones,omitempty"`
}

// StatusMark is the glyph and tone for rec's status: the configured map
// entry first, then the schema status column's icon and tone.
func (r OutlineHeaderRelated) StatusMark(rec Record) (glyph, tone string) {
	field := rec.Field(r.Status)
	status := field.DisplayText()
	glyph, tone = r.Glyphs[status], r.Tones[status]
	if choice, ok := field.Choice(); ok {
		glyph, tone = cmp.Or(glyph, choice.Icon), cmp.Or(tone, choice.Tone)
	}
	return glyph, tone
}

// OutlineHeaderAction is a visible command with optional inherited value or count.
type OutlineHeaderAction struct {
	Label       string              `json:"label"`
	Command     string              `json:"command"`
	Key         string              `json:"key,omitempty"`
	Args        Map                 `json:"args,omitempty"`
	Fields      []string            `json:"fields,omitempty"`
	RelatedKind string              `json:"relatedKind,omitempty"`
	UnreadField string              `json:"unreadField,omitempty"`
	UnreadValue string              `json:"unreadValue,omitempty"`
	UnreadWhere []PropertyPredicate `json:"unreadWhere,omitempty"`
	Empty       string              `json:"empty,omitempty"`
}

// MatchesUnread reports whether rec counts as unread for this action.
func (a OutlineHeaderAction) MatchesUnread(rec Record) bool {
	if len(a.UnreadWhere) > 0 {
		for _, pred := range a.UnreadWhere {
			if !pred.matches(rec.Field(pred.Field)) {
				return false
			}
		}
		return true
	}
	if a.UnreadField == "" {
		return false
	}
	return rec.Field(a.UnreadField).DisplayText() == a.UnreadValue
}

// FocusRef reports the scope independently of the selected row.
func (o Outline) FocusRef() Ref { return o.focus }

// FocusUp steps to the projected parent; a root step restores the full tree.
func (o Outline) FocusUp() Outline {
	if o.focus.IsZero() {
		return o
	}
	return o.Focus(o.treeParent[o.focus])
}

// HeaderConfig supplies the data-defined header for this outline.
func (o Outline) HeaderConfig() *OutlineHeaderConfig { return o.config.RichHeader }

// HeaderSubject chooses the scoped record or the selected record's visible root.
func (o Outline) HeaderSubject(selected Ref) (Record, bool) {
	ref := o.focus
	if ref.IsZero() {
		ref = selected
		for parent := o.treeParent[ref]; !parent.IsZero(); parent = o.treeParent[ref] {
			ref = parent
		}
	}
	rec, ok := o.items[ref]
	return rec, ok
}

// Ancestors returns the record's parents nearest first using the configured parent properties.
func (o Outline) Ancestors(rec Record) []Record {
	var records []Record
	seen := map[Ref]bool{rec.Ref(): true}
	for ref := o.parentOf(rec); !ref.IsZero() && !seen[ref]; ref = o.parentOf(rec) {
		seen[ref] = true
		next, ok := o.items[ref]
		if !ok && rec.Reader() != nil {
			var err error
			next, err = rec.Reader().Load(ref)
			ok = err == nil
		}
		if !ok {
			break
		}
		records = append(records, next)
		rec = next
	}
	return records
}

// OutlineSiblingsSource keeps siblings in the order their collection lists them.
const OutlineSiblingsSource = "source"

type OutlineLevel struct {
	TemplateRef string `json:"templateRef,omitempty"`
}

func (c OutlineConfig) TemplateRefs() []string {
	var refs []string
	for _, level := range append(slices.Clone(c.LevelConfigs), c.DefaultConfig) {
		if ref := level.TemplateRef; ref != "" && !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	return refs
}

// Outline is an immutable projection of a collection's configured hierarchy.
// Record changes replace the snapshot without resetting its fold or focus state.
type Outline struct {
	config        OutlineConfig
	preserveOrder bool
	source        RecordSet
	items         map[Ref]Record
	parents       map[Ref]Ref
	treeParent    map[Ref]Ref
	siblings      map[Ref][]Ref
	children      map[Ref][]Ref
	depths        map[Ref]int
	focus         Ref
	unfoldFocus   bool
	foldAll       bool
	folds         map[Ref]bool
	drawers       outlineDrawers
}

// NewOutline arranges set using the named parent and order properties.
func NewOutline(set RecordSet, parentField, orderField string) Outline {
	return (Outline{config: OutlineConfig{Parent: parentField, Order: orderField}}).WithRecords(set)
}

// TemplateRef chooses a row template relative to the current focus.
func (o Outline) TemplateRef(depth int) string {
	if levels := o.config.LevelConfigs; depth >= 0 && depth < len(levels) && levels[depth].TemplateRef != "" {
		return levels[depth].TemplateRef
	}
	return o.config.DefaultConfig.TemplateRef
}

// subtree runs before filtering, so a matching child survives a filtered parent.
// A related collection can start below the root, which is shown in its own region.
func (o Outline) subtree(root Ref) RecordSet {
	roots := o.siblings[root]
	if _, present := o.items[root]; present {
		roots = []Ref{root}
	}
	var records []Record
	o.walk(roots, false, func(ref Ref, _ int) {
		records = append(records, o.items[ref])
	})
	return o.source.furtherProjection(records)
}

// WithRecords replaces the backing collection, retaining fold choices by ref.
func (o Outline) WithRecords(set RecordSet) Outline {
	root, rooted := (Args{"root": o.config.RootRef}).Ref("root")
	if rooted && o.config.ScopeField != "" {
		return o.project(set.Where(o.config.ScopeField, root)).readDrawers(true)
	}
	o = o.project(set)
	if rooted && len(o.siblings[root]) < len(o.items) {
		o = o.project(o.subtree(root))
	}
	return o.readDrawers(true)
}

func (o Outline) project(set RecordSet) Outline {
	o.source, o.drawers.under, o.drawers.owners = set, nil, nil
	o.items = make(map[Ref]Record, set.Len())
	o.parents = make(map[Ref]Ref, set.Len())
	o.siblings = make(map[Ref][]Ref)
	refs := make([]Ref, 0, set.Len())
	for _, rec := range set.Items() {
		ref := rec.Ref()
		if _, seen := o.items[ref]; ref.IsZero() || seen {
			continue
		}
		o.items[ref] = rec
		refs = append(refs, ref)
		o.parents[ref] = o.parentOf(rec)
		parent := o.parents[ref]
		o.siblings[parent] = append(o.siblings[parent], ref)
	}
	o.buildTree(refs)
	return o
}

// keepFocus drops a focus whose record left the outline.
func (o Outline) keepFocus() Outline {
	if _, present := o.items[o.focus]; !present {
		o.focus, o.unfoldFocus = Ref{}, false
	}
	return o
}

// parentOf reads the parent property, then each fallback property in order.
func (o Outline) parentOf(rec Record) Ref {
	return recordTreeParent(rec, append([]string{o.config.Parent}, o.config.Parents...))
}

// buildTree gives missing parents and each cycle a visible root while
// preserving the actual parent properties for hierarchy edits.
func (o *Outline) buildTree(refs []Ref) {
	o.treeParent = o.treeParents(refs)
	o.children = make(map[Ref][]Ref)
	for _, ref := range refs {
		parent := o.treeParent[ref]
		o.children[parent] = append(o.children[parent], ref)
	}
	o.sortSiblings(o.children)
	o.sortSiblings(o.siblings)
	o.buildDepths()
}

func (o *Outline) buildDepths() {
	o.depths = make(map[Ref]int, len(o.items))
	o.walk(o.children[Ref{}], false, func(ref Ref, depth int) {
		o.depths[ref] = depth
	})
}

func (o Outline) treeParents(refs []Ref) map[Ref]Ref {
	parents := maps.Clone(o.parents)
	seen := make(map[Ref]Ref, len(refs))
	for _, start := range refs {
		for ref := start; !ref.IsZero(); ref = parents[ref] {
			if _, present := o.items[ref]; !present {
				break
			}
			if first, visited := seen[ref]; visited {
				if first == start {
					delete(parents, ref)
				}
				break
			}
			seen[ref] = start
			if parent := parents[ref]; !parent.IsZero() {
				if _, present := o.items[parent]; !present {
					delete(parents, ref)
				}
			}
		}
	}
	return parents
}

func (o Outline) sortSiblings(groups map[Ref][]Ref) {
	if o.preserveOrder || o.config.Siblings == OutlineSiblingsSource {
		return
	}
	for _, group := range groups {
		slices.SortStableFunc(group, o.compareOrder)
	}
}

func (o Outline) compareOrder(a, b Ref) int {
	left, right := o.items[a], o.items[b]
	if o.config.Order != "" {
		leftOrder, leftOK := outlineOrder(left.Field(o.config.Order).Value)
		rightOrder, rightOK := outlineOrder(right.Field(o.config.Order).Value)
		switch {
		case leftOK && !rightOK:
			return -1
		case rightOK && !leftOK:
			return 1
		case leftOK && leftOrder != rightOrder:
			return cmp.Compare(leftOrder, rightOrder)
		}
	}
	leftCreated, _ := time.Parse(time.RFC3339Nano, left.Field("createdAt").DisplayText())
	rightCreated, _ := time.Parse(time.RFC3339Nano, right.Field("createdAt").DisplayText())
	return cmp.Or(leftCreated.Compare(rightCreated), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Kind, b.Kind))
}

func outlineOrder(value any) (float64, bool) {
	switch number := value.(type) {
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case float64:
		return number, true
	default:
		return 0, false
	}
}

// Visible returns the records in visible depth-first order.
func (o Outline) Visible() RecordSet {
	var items []Record
	roots := o.children[Ref{}]
	if !o.focus.IsZero() {
		roots = []Ref{o.focus}
	}
	o.walk(roots, true, func(ref Ref, _ int) {
		items = append(items, o.items[ref])
	})
	return o.source.furtherProjection(items)
}

func (o Outline) walk(roots []Ref, respectFolds bool, visit func(Ref, int)) {
	var visitChildren func([]Ref, int)
	visitChildren = func(children []Ref, depth int) {
		for _, ref := range children {
			visit(ref, depth)
			if !respectFolds || !o.Folded(ref) {
				visitChildren(o.rowsUnder(ref), depth+1)
			}
		}
	}
	visitChildren(roots, 0)
}

// Depth returns ref's depth relative to the current focus.
func (o Outline) Depth(ref Ref) int {
	return max(0, o.depths[ref]-o.depths[o.focus])
}

// Parent returns the projected parent of ref, or zero at a root.
func (o Outline) Parent(ref Ref) Ref {
	if ref == o.focus {
		return Ref{}
	}
	return o.treeParent[ref]
}

// HasChildren reports whether the outline has child records of ref, or a
// drawer that shows as a branch before it is read.
func (o Outline) HasChildren(ref Ref) bool { return len(o.rowsUnder(ref)) > 0 || o.closedBranch(ref) }

// Folded reports whether ref's children are collapsed.
func (o Outline) Folded(ref Ref) bool {
	if len(o.rowsUnder(ref)) == 0 {
		return o.closedBranch(ref)
	}
	if ref == o.focus && o.unfoldFocus {
		return false
	}
	if folded, overridden := o.folds[ref]; overridden {
		return folded
	}
	return o.foldAll
}

// Fold returns the outline after applying a fold action.
func (o Outline) Fold(ref Ref, action string) Outline {
	switch action {
	case "openAll", "closeAll":
		o.foldAll, o.folds, o.unfoldFocus = action == "closeAll", nil, false
		if action == "openAll" {
			return o.openBranches()
		}
	case "toggle", "open", "close":
		if !o.HasChildren(ref) {
			return o
		}
		if action != "close" && o.closedBranch(ref) {
			o = o.setDrawer(ref, true)
			action = "open"
		}
		closed := action == "close" || (action == "toggle" && !o.Folded(ref))
		if ref == o.focus {
			o.unfoldFocus = false
		}
		o.folds = maps.Clone(o.folds)
		if closed == o.foldAll {
			delete(o.folds, ref)
		} else {
			if o.folds == nil {
				o.folds = make(map[Ref]bool)
			}
			o.folds[ref] = closed
		}
	}
	return o
}

// Focus makes ref the sole root and temporarily unfolds it. Zero clears the focus.
func (o Outline) Focus(ref Ref) Outline {
	if _, present := o.items[ref]; ref.IsZero() || present {
		o.focus, o.unfoldFocus = ref, !ref.IsZero()
	}
	return o
}

// Plan computes one hierarchy edit from the visible sibling order.
// Persistence can apply all its patches together in one change set.
func (o Outline) Plan(ref Ref, action string) []PropertyPatch {
	if _, exists := o.items[ref]; !exists {
		return nil
	}
	parent := o.treeParent[ref]
	siblings := o.children[parent]
	index := slices.Index(siblings, ref)
	switch action {
	case "promote":
		if _, exists := o.items[parent]; o.config.Parent == "" || !exists {
			return nil
		}
		if raw := o.parents[parent]; raw != o.treeParent[parent] {
			if _, inCycle := o.items[raw]; inCycle {
				return nil
			}
		}
		nextParent := o.treeParent[parent]
		nextSiblings := o.children[nextParent]
		after := slices.Index(nextSiblings, parent)
		return o.reparent(ref, nextParent, slices.Insert(slices.Clone(nextSiblings), after+1, ref))
	case "demote":
		if o.config.Parent == "" || index <= 0 {
			return nil
		}
		nextParent := siblings[index-1]
		nextSiblings := append(slices.Clone(o.children[nextParent]), ref)
		return o.reparent(ref, nextParent, nextSiblings)
	case "moveUp":
		return o.move(ref, siblings, index, index-1)
	case "moveDown":
		return o.move(ref, siblings, index, index+1)
	default:
		return nil
	}
}

func (o Outline) move(ref Ref, siblings []Ref, from, to int) []PropertyPatch {
	if from < 0 || to < 0 || to >= len(siblings) {
		return nil
	}
	reordered := slices.Clone(siblings)
	reordered[from], reordered[to] = reordered[to], reordered[from]
	return o.changes(ref, o.parents[ref], reordered)
}

func (o Outline) reparent(ref, parent Ref, siblings []Ref) []PropertyPatch {
	if !o.canReparent(ref, parent) {
		return nil
	}
	return o.changes(ref, parent, siblings)
}

func (o Outline) canReparent(ref, parent Ref) bool {
	seen := map[Ref]bool{ref: true}
	for ancestor := parent; !ancestor.IsZero(); ancestor = o.parents[ancestor] {
		if seen[ancestor] {
			return false
		}
		seen[ancestor] = true
	}
	return true
}

func (o Outline) changes(moved, parent Ref, siblings []Ref) []PropertyPatch {
	var changes []PropertyPatch
	for i, ref := range siblings {
		if ref.IsZero() {
			continue // An insertion reserves a position before it has a ref.
		}
		fields := make(Map)
		if ref == moved && parent != o.parents[ref] {
			fields[o.config.Parent] = nil
			if !parent.IsZero() {
				fields[o.config.Parent] = parent
			}
		}
		if o.config.Order != "" {
			position, present := outlineOrder(o.items[ref].Field(o.config.Order).Value)
			if want := i + 1; !present || position != float64(want) {
				fields[o.config.Order] = want
			}
		}
		if len(fields) > 0 {
			changes = append(changes, PropertyPatch{ref: ref, fields: fields})
		}
	}
	return changes
}
