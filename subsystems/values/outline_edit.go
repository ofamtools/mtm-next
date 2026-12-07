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
	field := args.String("field", r.nav.outline.statusField)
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
	if outline.parentField != "" {
		fields[outline.parentField] = parent
	}
	if outline.orderField != "" {
		fields[outline.orderField] = order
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
		if outline.parentField == "" || !outline.canReparent(ref, slot.parent) {
			return rs.Fail(fmt.Errorf("The outline item cannot move to this parent"))
		}
		siblings := slices.Clone(outline.children[slot.parent])
		if previous := slices.Index(siblings, ref); previous >= 0 {
			siblings = slices.Delete(siblings, previous, previous+1)
			if previous < slot.index {
				slot.index--
			}
		}
		patches = outline.changes(ref, slot.parent, slices.Insert(siblings, slot.index, ref))
	}
	fields := Map{"title": args.String("title", "")}
	if i := slices.IndexFunc(patches, func(p PropertyPatch) bool { return p.Ref() == ref }); i >= 0 {
		patches[i].fields["title"] = fields["title"]
	} else {
		patches = append(patches, NewPropertyPatch(ref, fields))
	}
	return rs.WithValue("", Map{"patches": patches, "moved": moved, "offset": r.nav.window.Offset})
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
	fields["title"] = args.String("title", "")
	return kind, fields
}

// openHierarchyInput uses the same text buffer and submit contract for any
// configured hierarchy, whether the title is edited in its region or an overlay.
func (r Region) openHierarchyInput(rs RunState, args Args) RunState {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	view := args.String("overlay", "")
	setting, overlayValue := args.String("positionSetting", ""), args.String("overlayValue", "")
	if view == "" || (page.Settings() != nil && page.Settings().String(setting, overlayValue) != overlayValue) {
		return r.openCommandInput(rs, args)
	}
	anchor, _ := args.Ref("anchor")
	source := r.source.ForRoute(page.Route())
	kind, _ := insertionDefaults(source, page.Route(), args, anchor)
	outline, err := r.currentHierarchy(page.Reader(), QuerySpec{Kind: kind, IncludeArchived: source.IncludeArchived})
	if err != nil {
		return rs.Fail(err)
	}
	placement := args.String("inline", "")
	slot, ok := outline.slot(anchor, placement)
	if !ok {
		return rs.Fail(fmt.Errorf("The outline placement is no longer available"))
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
		input := newCommandTextInput(region.ID()+"/input", args, close)
		return outline.withDraftPlacement(region.WithInput(input), args, anchor, placement, slot)
	})
	return rs.WithScreen(rs.Screen().Push(overlay))
}

func (o Outline) withDraftPlacement(region Region, args Args, anchor Ref, placement string, slot outlineSlot) Region {
	next := maps.Clone(args)
	next["anchor"], next["placement"], next["expectedParent"] = anchor, placement, slot.parent
	title := args.String("rootLabel", "")
	if !slot.parent.IsZero() {
		parent, found := o.items[slot.parent]
		if !found && o.source.reader != nil {
			parent, _ = o.source.reader.Load(slot.parent)
		}
		title = parent.HumanTitle()
	}
	context := args.String("parentLabel", "") + " " + strings.Join(strings.Fields(title), " ")
	region.markdown = "```\n" + context + "\n```"
	input := region.input.withCommand(next)
	input.onAdjust = func(rs RunState, direction Args) RunState {
		record, _ := args.Ref("record")
		anchor, placement, ok := o.adjustDraft(slot, record, direction.String("action", ""))
		if !ok {
			return rs
		}
		nextSlot, ok := o.slot(anchor, placement)
		if !ok || !o.canReparent(record, nextSlot.parent) {
			return rs
		}
		return rs.WithScreen(rs.Screen().UpdateFocusedRegion(func(cur Region) Region {
			return o.withDraftPlacement(cur, args, anchor, placement, nextSlot)
		}))
	}
	return region.WithInput(input)
}

func (o Outline) adjustDraft(slot outlineSlot, record Ref, action string) (Ref, string, bool) {
	if o.parentField == "" {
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
