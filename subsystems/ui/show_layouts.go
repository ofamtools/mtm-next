package ui

import (
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func buildDossierShow(id string, rec values.Record, attachments string, rows showPropertyRows) []ochazukeui.ViewNode {
	plan := rec.PlanShowDossier()
	out := []ochazukeui.ViewNode{buildShowHeroHeader(id+"/hero", rec, attachments)}
	for _, band := range plan.Bands() {
		indices := rows.visibleBand(band.Indices)
		if len(indices) == 0 {
			continue
		}
		if band.Grid {
			out = append(out, buildAlignedToggleGrid(id+"/"+band.ID, rows.toggleItems(id, indices), rows.width)...)
			continue
		}
		if band.ID != "" || band.Title != "" {
			out = append(out, showSectionHeading(id+"/section/"+band.ID, band.Title))
		}
		for _, idx := range indices {
			out = append(out, rows.node(id, idx))
		}
	}
	return out
}

func buildShowHeroHeader(id string, rec values.Record, attachments string) ochazukeui.ViewNode {
	spec := cardSpecFor(rec)
	accent := spec.EffectiveColor()
	if accent == "" {
		accent = "accent"
	}
	runs := make([]ochazukeui.InlineRun, 0, 5)
	if spec.Icon != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: spec.Icon + " ", Tone: accent})
	}
	if kind := rec.Kind(); kind != "" {
		badgeTone := accent
		if strings.HasPrefix(accent, "noun.") {
			badgeTone = accent + ".badge"
		}
		runs = append(runs,
			ochazukeui.InlineRun{Kind: "badge", Label: " " + kind + " ", Tone: badgeTone},
			ochazukeui.InlineRun{Text: " "},
		)
	}
	title := cardAnchorTitle(rec)
	runs = append(runs, ochazukeui.InlineRun{Text: title, Tone: "title"})
	if attachments != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: "  " + attachments, Tone: "accent"})
	}
	plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
	return ochazukeui.ViewNode{
		ID:    id,
		Kind:  ochazukeui.KindText,
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": plain, "runs": runs},
	}
}

func showSectionHeading(id, title string) ochazukeui.ViewNode {
	n := textNode(id, title, "accent")
	n.Box = layout.Constraints{FixedH: 1}
	return n
}
