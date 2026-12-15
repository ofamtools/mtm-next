package ui

import (
	"cmp"
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const paramShowRelations = "showRelations"

type showRelationRow struct {
	ref   values.Ref
	title string
}

type showRelationSection struct {
	kind, direction, caption string
	rows                     []showRelationRow
}

type showRelationSections struct {
	sections []showRelationSection
	err      error
}

func prepareShowRelations(in values.ViewInput, prep *viewPreparation, rec values.Record) {
	if param(in, "showFocus", "") != "" {
		return
	}
	rec = rec.WithReader(surfaceReaderFor(in, rec))
	input := struct {
		schema values.Schema
		rev    int64
	}{rec.Schema(), rec.Reader().Rev()}
	in.Params[paramShowRelations] = prepareValue(prep, in, paramShowRelations, rec.Ref(), input, func() showRelationSections {
		return presentShowRelations(rec)
	})
}

func presentShowRelations(rec values.Record) showRelationSections {
	edges, err := rec.Relations()
	if err != nil {
		return showRelationSections{err: err}
	}
	type edgeGroup struct{ kind, direction string }
	groups := make(map[edgeGroup]int)
	titles := make(map[values.Ref]string)
	var out showRelationSections
	for _, edge := range edges {
		group := edgeGroup{edge.Kind, edge.Direction}
		index, exists := groups[group]
		if !exists {
			index = len(out.sections)
			groups[group] = index
			out.sections = append(out.sections, showRelationSection{
				kind: edge.Kind, direction: edge.Direction, caption: rec.RelationCaption(edge),
			})
		}
		title, ok := titles[edge.Target]
		if !ok {
			title = edge.Target.String()
			if record, err := rec.Resolve(edge.Target); err == nil {
				title = cmp.Or(record.HumanTitle(), title)
			}
			titles[edge.Target] = title
		}
		out.sections[index].rows = append(out.sections[index].rows, showRelationRow{edge.Target, title})
	}
	return out
}

func buildShowRelations(id string, in values.ViewInput, rec values.Record) []ochazukeui.ViewNode {
	result, ok := in.Params[paramShowRelations].(showRelationSections)
	if !ok {
		result = presentShowRelations(rec.WithReader(surfaceReaderFor(in, rec)))
	}
	id += "/relations"
	if result.err != nil {
		return []ochazukeui.ViewNode{textNode(id+"/error", result.err.Error(), "error")}
	}
	out := make([]ochazukeui.ViewNode, 0, len(result.sections))
	for _, section := range result.sections {
		bandID := id + "/" + section.direction + "/" + section.kind
		out = append(out, buildShowRelationBand(bandID, section.caption, section.kind, section.direction, false, section.rows, nil))
	}
	return out
}

func buildShowRelationBand(id, caption, kind, direction string, single bool, rows []showRelationRow, err error) ochazukeui.ViewNode {
	band := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack, Facts: map[string]any{
		"relation": kind, "direction": direction, "single": single, "count": len(rows),
	}}
	band.Children = append(band.Children, showSectionHeading(id+"/heading", fmt.Sprintf("%s (%d)", caption, len(rows))))
	if err != nil {
		band.Children = append(band.Children, textNode(id+"/error", err.Error(), "error"))
		return band
	}
	for _, row := range rows {
		target := row.ref.String()
		link := textNode(id+"/"+target, "↗ "+row.title, "accent")
		link.Ref = coreRef(row.ref)
		link.Focusable = true
		link.Facts = map[string]any{"ref": target, "relatedRecord": true}
		link.Props["runs"] = []ochazukeui.InlineRun{{Kind: "link", Label: row.title, Ref: link.Ref, Command: "route.open", Args: map[string]any{"ref": target}}}
		link.Actions = []ochazukeui.ActionHint{{Label: "Open", Key: "enter", Command: "route.open", Args: map[string]any{"ref": target}}}
		band.Children = append(band.Children, link)
	}
	return band
}
