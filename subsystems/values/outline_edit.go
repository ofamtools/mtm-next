package values

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

type outlineSlot struct {
	parent Ref
	index  int
}

type hierarchyDraft struct {
	record    Ref
	anchor    Ref
	placement string
}

// ParentField names the property that nests this outline's rows; it is empty
// when rows cannot be nested.
func (o Outline) ParentField() string { return o.config.Parent }

// OrderField names the property that orders siblings.
func (o Outline) OrderField() string { return o.config.Order }

// PlanInsert reserves a 1-based position and returns the existing rows that
// need new order values. A zero selection appends a root.
func (o Outline) PlanInsert(selected Ref, placement string) (parent Ref, order int, shifts []PropertyPatch) {
	slot, ok := o.slot(selected, placement)
	if !ok || placement == "replace" {
		return Ref{}, 0, nil
	}
	siblings := slices.Insert(slices.Clone(o.children[slot.parent]), slot.index, Ref{})
	return slot.parent, slot.index + 1, o.changes(Ref{}, slot.parent, siblings)
}

func (o Outline) slot(anchor Ref, placement string) (outlineSlot, bool) {
	switch placement {
	case "above", "below", "child", "replace":
	default:
		return outlineSlot{}, false
	}
	if anchor.IsZero() {
		return outlineSlot{index: len(o.children[Ref{}])}, placement != "replace"
	}
	if _, found := o.items[anchor]; !found {
		return outlineSlot{}, false
	}
	if placement == "child" {
		return outlineSlot{parent: anchor, index: len(o.children[anchor])}, true
	}
	parent := o.treeParent[anchor]
	index := slices.Index(o.children[parent], anchor)
	if placement == "below" {
		index++
	}
	return outlineSlot{parent: parent, index: index}, true
}

func (r Region) statusProperty(rs RunState, args Args) RunState {
	field := args.String("field", r.nav.outline.config.Status)
	if rec, ok := r.Selected(); ok && r.nav.outline.InDrawer(rec.Ref()) {
		field = "" // The hierarchy's status belongs to its own rows.
	}
	if field == "" {
		rec, ok := r.Selected()
		field = args.String("fallback", "")
		if !ok || !rec.Field(field).IsChoice() {
			return rs.WithValue("", nil)
		}
	}
	return rs.WithValue("", field)
}

func (r Region) planInsert(rs RunState, args Args) RunState {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	anchor, _ := args.Ref("anchor")
	if _, supplied := args["anchor"]; !supplied {
		record, _ := r.Selected()
		anchor = record.Ref()
	}
	anchor = r.nav.outline.rowOwner(anchor)
	route := page.Route()
	source := r.source.ForRoute(route)
	kind, fields := insertionDefaults(source, route, args, anchor)
	if kind == "" {
		return rs.Fail(fmt.Errorf("collection.planInsert: specify the noun kind for this collection"))
	}
	outline, err := r.currentHierarchy(page.Reader(), QuerySpec{Kind: kind, IncludeArchived: source.IncludeArchived})
	if err != nil {
		return rs.Fail(err)
	}
	parent, order, shifts := outline.PlanInsert(anchor, args.String("placement", ""))
	if order == 0 {
		return rs.Fail(fmt.Errorf("The insertion point is no longer available"))
	}
	if err := checkPlacementParent(args, parent); err != nil {
		return rs.Fail(err)
	}
	if outline.config.Parent != "" {
		fields[outline.config.Parent] = parent
	}
	if outline.config.Order != "" {
		fields[outline.config.Order] = order
	}
	return rs.WithValue("", Map{"kind": kind, "fields": fields, "patches": shifts, "offset": r.nav.window.Offset})
}

func (r Region) planMove(rs RunState, args Args) RunState {
	ref, _ := args.Ref("record")
	anchor, _ := args.Ref("anchor")
	placement := args.String("placement", "")
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	source := r.source.ForRoute(page.Route())
	outline, err := r.currentHierarchy(page.Reader(), QuerySpec{Kind: ref.Kind, IncludeArchived: source.IncludeArchived})
	if err != nil {
		return rs.Fail(err)
	}
	slot, ok := outline.slot(anchor, placement)
	if _, exists := outline.items[ref]; !ok || !exists {
		return rs.Fail(fmt.Errorf("The outline item or its placement is no longer available"))
	}
	if err := checkPlacementParent(args, slot.parent); err != nil {
		return rs.Fail(err)
	}
	var patches []PropertyPatch
	moved := placement != "replace"
	if moved {
		if outline.config.Parent == "" || !outline.canReparent(ref, slot.parent) {
			return rs.Fail(fmt.Errorf("The outline item cannot move to this parent"))
		}
		patches = outline.changes(ref, slot.parent, outline.placedSiblings(ref, slot))
	}
	fields := Map{"title": args.String("title", "")}
	if i := slices.IndexFunc(patches, func(p PropertyPatch) bool { return p.Ref() == ref }); i >= 0 {
		patches[i].fields["title"] = fields["title"]
	} else {
		patches = append(patches, NewPropertyPatch(ref, fields))
	}
	return rs.WithValue("", Map{"patches": patches, "moved": moved, "offset": r.nav.window.Offset})
}

func (o Outline) placedSiblings(ref Ref, slot outlineSlot) []Ref {
	siblings := slices.Clone(o.children[slot.parent])
	if previous := slices.Index(siblings, ref); previous >= 0 {
		siblings = slices.Delete(siblings, previous, previous+1)
		if previous < slot.index {
			slot.index--
		}
	}
	return slices.Insert(siblings, slot.index, ref)
}

func checkPlacementParent(args Args, parent Ref) error {
	if _, supplied := args["expectedParent"]; supplied {
		if expected, _ := args.Ref("expectedParent"); expected != parent {
			return fmt.Errorf("The outline parent changed while the title editor was open")
		}
	}
	return nil
}

func (r Region) keepViewport(rs RunState, args Args) RunState {
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(region Region) Region {
		nav := region.nav
		nav.viewportIntent = nil
		nav.window.Offset = args.Int("offset", nav.window.Offset)
		region.nav = nav.WithViewport(nav.window.Height, nav.window.ScrollOff)
		return region
	}))
}

func insertionDefaults(source SourceConfig, route Route, args Args, anchor Ref) (string, Map) {
	kind := args.String("kind", Args(route.Params).String("kind", ""))
	fields := make(Map)
	if route.SetSpec != nil {
		kind = args.String("kind", route.SetSpec.Kind)
		maps.Copy(fields, route.SetSpec.Where)
	}
	if source.Kind != "" {
		kind = source.Kind
	}
	if !anchor.IsZero() {
		kind = anchor.Kind
	}
	for field, value := range source.Where {
		if _, exists := fields[field]; !exists {
			fields[field] = value
		}
	}
	if route.Ref != nil {
		// A row created in a route-scoped collection joins that scope.
		if rule := source.RouteScope[route.Ref.Kind]; rule.Where != "" {
			fields[rule.Where] = *route.Ref
		}
	}
	fields["title"] = args.String("title", "")
	return kind, fields
}

// openHierarchyInput uses the same text buffer and submit contract for any
// configured hierarchy, whether the title is edited in its region or an overlay.
func (r Region) openHierarchyInput(rs RunState, args Args) RunState {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	region, found := page.RegionByID(r.ID())
	if !found {
		return rs.Fail(fmt.Errorf("The hierarchy editor's region is no longer available"))
	}
	view := args.String("overlay", "")
	setting, overlayValue := args.String("positionSetting", ""), args.String("overlayValue", "")
	position := args.String("positionDefault", "")
	if page.Settings() != nil && setting != "" {
		position = page.Settings().String(setting, position)
	}
	anchor, _ := args.Ref("anchor")
	record, _ := args.Ref("record")
	renamed := region.nav.outline.InDrawer(record)
	if !renamed {
		anchor = region.nav.outline.rowOwner(anchor)
	}
	source := region.source.ForRoute(page.Route())
	kind, _ := insertionDefaults(source, page.Route(), args, anchor)
	outline, err := region.currentHierarchy(page.Reader(), QuerySpec{Kind: kind, IncludeArchived: source.IncludeArchived})
	if err != nil {
		return rs.Fail(err)
	}
	if renamed {
		outline.config.Parent = "" // A drawer row has a title to edit, not a place to move to.
	}
	placement := args.String("inline", "")
	slot, ok := outline.slot(anchor, placement)
	if !ok {
		return rs.Fail(fmt.Errorf("The outline placement is no longer available"))
	}
	inOverlay := view != "" && position == overlayValue
	draft := hierarchyDraft{record: record, anchor: anchor, placement: placement}
	install := func(region Region, close func(RunState) RunState) Region {
		input := newCommandTextInput(region.ID()+"/input", args, close)
		input.aboveTree = position != "" && position == args.String("topValue", "")
		return outline.withDraftPlacement(region.WithInput(input), args, draft, slot, inOverlay)
	}
	if !inOverlay {
		close := func(rs RunState) RunState {
			return rs.WithScreen(rs.Screen().UpdateRegion(region.ID(), Region.CloseInput))
		}
		return rs.WithScreen(rs.Screen().UpdateRegion(region.ID(), func(cur Region) Region {
			return install(cur, close)
		}))
	}
	if page.Loader() == nil {
		return rs.Fail(fmt.Errorf("A page loader is required to open the title editor"))
	}
	overlay, err := page.Loader().Open(Route{View: view, Params: Map{"title": args.String("heading", "")}})
	if err != nil {
		return rs.Fail(err)
	}
	close := func(rs RunState) RunState { return rs.WithScreen(rs.Screen().Pop()) }
	overlay = overlay.UpdateRegion(overlay.FocusID(), func(region Region) Region {
		return install(region, close)
	})
	return rs.WithScreen(rs.Screen().Push(overlay))
}

func (o Outline) withDraftPlacement(region Region, args Args, draft hierarchyDraft, slot outlineSlot, inOverlay bool) Region {
	next := maps.Clone(args)
	next["anchor"], next["placement"], next["expectedParent"] = draft.anchor, draft.placement, slot.parent
	input := region.input.withCommand(next)
	input.hierarchyDraft = &draft
	if inOverlay {
		region.markdown = o.draftParentContext(args, slot.parent)
	} else {
		input.inlinePlacement = draft.placement
		if !draft.record.IsZero() {
			input.inlinePlacement = "replace"
		}
	}
	input.onAdjust = func(rs RunState, direction Args) RunState {
		if direction.String("action", "") == "previous" {
			closed := input.Cancel(rs)
			_, focused := closed.Screen().Top().Page().FocusedLeaf()
			previous, ok := focused.Nav().beforeDraft(input)
			verb := direction.String("onSelect", "")
			if !ok || verb == "" {
				return rs
			}
			return closed.Invoke(Command{Verb: verb, Args: Args{"subject": previous}})
		}
		anchor, placement, ok := o.adjustDraft(slot, draft.record, direction.String("action", ""))
		if !ok {
			return rs
		}
		nextSlot, ok := o.slot(anchor, placement)
		if !ok || !o.canReparent(draft.record, nextSlot.parent) {
			return rs
		}
		return rs.WithScreen(rs.Screen().UpdateFocusedRegion(func(cur Region) Region {
			next := hierarchyDraft{record: draft.record, anchor: anchor, placement: placement}
			return o.withDraftPlacement(cur, args, next, nextSlot, inOverlay)
		}))
	}
	return region.WithInput(input)
}

func (o Outline) draftParentContext(args Args, ref Ref) string {
	title := args.String("rootLabel", "")
	if !ref.IsZero() {
		parent, found := o.items[ref]
		if !found && o.source.reader != nil {
			parent, _ = o.source.reader.Load(ref)
		}
		title = parent.HumanTitle()
	}
	context := args.String("parentLabel", "") + " " + strings.Join(strings.Fields(title), " ")
	return "```\n" + context + "\n```"
}

func (o Outline) adjustDraft(slot outlineSlot, record Ref, action string) (Ref, string, bool) {
	if o.config.Parent == "" {
		return Ref{}, "", false
	}
	switch action {
	case "promote":
		return slot.parent, "below", !slot.parent.IsZero()
	case "demote":
		siblings := o.children[slot.parent]
		for i := slot.index - 1; i >= 0; i-- {
			if siblings[i] != record {
				return siblings[i], "child", true
			}
		}
	}
	return Ref{}, "", false
}

// OutlineInputPreview projects a draft into a copy of the active hierarchy.
// Its returned ref anchors the edit or insertion in the tree renderer.
func (n Nav) OutlineInputPreview(input TextInput) (Outline, Ref, bool) {
	outline, ok := n.Outline()
	draft := input.hierarchyDraft
	if !ok || draft == nil {
		return outline, Ref{}, false
	}
	if !outline.containsDraft(*draft) {
		outline = *n.outline
	}
	slot, ok := outline.slot(draft.anchor, draft.placement)
	if !ok || !outline.containsDraft(*draft) {
		return outline, Ref{}, false
	}
	outline = outline.reveal(draft.anchor)
	if draft.record.IsZero() {
		if draft.placement == "child" {
			outline = outline.Fold(draft.anchor, "open")
		}
		return outline, draft.anchor, true
	}
	if draft.placement != "replace" && outline.canReparent(draft.record, slot.parent) {
		outline = outline.previewMove(draft.record, slot)
	}
	return outline.reveal(draft.record), draft.record, true
}

// beforeDraft follows the same visible projection as the editor. A new
// sibling below a branch or an appended child follows its last visible row.
func (n Nav) beforeDraft(input TextInput) (Record, bool) {
	outline, anchor, ok := n.OutlineInputPreview(input)
	if !ok {
		return Record{}, false
	}
	draft := input.hierarchyDraft
	if draft.record.IsZero() && (draft.placement == "below" || draft.placement == "child") {
		for !outline.Folded(anchor) {
			children := outline.rowsUnder(anchor)
			if len(children) == 0 {
				break
			}
			anchor = children[len(children)-1]
		}
		row, found := outline.items[anchor]
		return row, found
	}
	rows := outline.Visible()
	i := slices.IndexFunc(rows.Items(), func(row Record) bool { return row.Ref() == anchor })
	return rows.At(i - 1)
}

func (o Outline) containsDraft(draft hierarchyDraft) bool {
	_, anchorPresent := o.items[draft.anchor]
	_, recordPresent := o.items[draft.record]
	return (draft.anchor.IsZero() || anchorPresent) && (draft.record.IsZero() || recordPresent)
}

func (o Outline) previewMove(ref Ref, slot outlineSlot) Outline {
	previousParent := o.treeParent[ref]
	o.children = maps.Clone(o.children)
	if previousParent != slot.parent {
		siblings := slices.Clone(o.children[previousParent])
		index := slices.Index(siblings, ref)
		o.children[previousParent] = slices.Delete(siblings, index, index+1)
	}
	o.children[slot.parent] = o.placedSiblings(ref, slot)
	o.treeParent = maps.Clone(o.treeParent)
	o.treeParent[ref] = slot.parent
	o.buildDepths()
	return o
}

// reveal opens ancestors and clears a subtree scope only when ref is outside it.
func (o Outline) reveal(ref Ref) Outline {
	if _, exists := o.items[ref]; !exists {
		return o
	}
	for ancestor := ref; !ancestor.IsZero(); ancestor = o.treeParent[ancestor] {
		if ancestor == o.focus {
			return o
		}
		if parent := o.treeParent[ancestor]; !parent.IsZero() && o.Folded(parent) {
			o = o.Fold(parent, "open")
		}
	}
	return o.Focus(Ref{})
}

func (n Nav) revealOutline(ref Ref) Nav {
	if n.outline == nil {
		return n
	}
	outline := n.outline.reveal(ref)
	n.outline = &outline
	return n.rebuild()
}
