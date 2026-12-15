package ui

import (
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// focusShowProperties rearranges the existing renderer's property nodes. Their
// canonical indices, IDs, edit inputs and focus target stay unchanged.
func focusShowProperties(root ochazukeui.ViewNode, in values.ViewInput, rec values.Record, attachments string) ochazukeui.ViewNode {
	id := values.Args(in.Params).String("showFocus", "")
	if id == "" {
		return root
	}
	rec = rec.WithReader(surfaceReaderFor(in, rec))
	focus, ok := rec.ShowFocus(id)
	if !ok {
		return root
	}
	var properties, auxiliary []ochazukeui.ViewNode
	var collect func(ochazukeui.ViewNode)
	collect = func(n ochazukeui.ViewNode) {
		if _, ok := n.Facts["field"].(string); ok {
			properties = append(properties, n)
			return
		}
		if len(n.Children) == 0 && n.ID != root.ID+"/hero" && n.ID != root.ID+"/attachments" && !strings.HasPrefix(n.ID, root.ID+"/section/") {
			auxiliary = append(auxiliary, n)
		}
		for _, child := range n.Children {
			collect(child)
		}
	}
	collect(root)
	children := auxiliary
	children = append(children, buildShowHeroHeader(root.ID+"/hero", rec, attachments))
	relations := rec.ShowRelations()
	singles := map[string]bool{}
	for _, rel := range relations {
		if rel.Single && rel.Field != "" {
			singles[rel.Field] = true
		}
	}
	var inline, emphasized, remaining []ochazukeui.ViewNode
	for _, node := range properties {
		name := node.Facts["field"].(string)
		switch {
		case singles[name]:
			inline = append(inline, node)
		case focus.MatchesField(rec.Field(name)):
			emphasized = append(emphasized, node)
		default:
			remaining = append(remaining, node)
		}
	}
	children = append(children, inline...)
	for _, single := range []bool{true, false} {
		for _, rel := range relations {
			if rel.Single != single || rel.Field != "" && rel.Single || !rel.Single && len(rel.TargetKinds) > 0 && !focus.MatchesRelation(rel) {
				continue
			}
			band := showRelationBand(root.ID, rec, rel, focus)
			if band.ID != "" {
				children = append(children, band)
			}
		}
	}
	if len(emphasized) > 0 {
		children = append(children, showSectionHeading(root.ID+"/section/focused-properties", "Focused Properties · "+focus.Title))
		children = append(children, emphasized...)
	}
	if len(remaining) > 0 {
		children = append(children, showSectionHeading(root.ID+"/section/remaining-properties", "All Remaining Properties"))
		children = append(children, remaining...)
	}
	root.Children = children
	root.Facts["showFocus"] = focus.ID
	return root
}

func showRelationBand(id string, rec values.Record, rel values.ShowRelation, focus values.ShowFocus) ochazukeui.ViewNode {
	rows, err := rec.ShowRelationRecords(rel)
	if !rel.Single && !focus.MatchesRelation(rel) {
		rows = slices.DeleteFunc(rows, func(row values.Record) bool { return !slices.Contains(focus.TargetKinds, row.Kind()) })
		if len(rows) == 0 && err == nil {
			return ochazukeui.ViewNode{}
		}
	}
	if rel.Field != "" {
		id += "/fields"
	}
	id += "/relations/" + rel.Direction + "/" + rel.Kind
	resolved := make([]showRelationRow, 0, len(rows))
	for _, row := range rows {
		resolved = append(resolved, showRelationRow{ref: row.Ref(), title: row.HumanTitle()})
	}
	return buildShowRelationBand(id, rel.Title, rel.Kind, rel.Direction, rel.Single, resolved, err)
}
