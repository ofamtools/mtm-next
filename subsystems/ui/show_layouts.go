package ui

import (
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func buildDossierShow(id string, rec values.Record, attachments string, properties []values.PropertyPresentation, active, width int, inlineInput *values.TextInput, display timestampDisplay, renderMarkdown bool, widgets *showWidgets) []ochazukeui.ViewNode {
	plan := rec.PlanShowDossier()
	var out []ochazukeui.ViewNode
	out = append(out, buildShowHeroHeader(id+"/hero", rec, attachments))
	for _, band := range plan.Bands() {
		if band.Grid {
			out = append(out, buildAlignedToggleGrid(id+"/"+band.ID, toggleItemsForIndices(id, properties, band.Indices, active), width)...)
			continue
		}
		if band.ID != "" || band.Title != "" {
			out = append(out, showSectionHeading(id+"/section/"+band.ID, band.Title))
		}
		for _, idx := range band.Indices {
			out = append(out, dossierPropNode(id, properties, idx, active, inlineInput, display, renderMarkdown, widgets))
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

func dossierPropNode(id string, properties []values.PropertyPresentation, idx, active int, inlineInput *values.TextInput, display timestampDisplay, renderMarkdown bool, widgets *showWidgets) ochazukeui.ViewNode {
	p := properties[idx]
	var fieldInput *values.TextInput
	if idx == active {
		fieldInput = inlineInput
	}
	node := propertyNode(id+"/"+p.Field().Name, p, "dossier", fieldInput, display, renderMarkdown, widgets)
	node.Facts["selected"] = idx == active
	return node
}

func toggleItemsForIndices(id string, properties []values.PropertyPresentation, indices []int, active int) []alignedToggleItem {
	items := make([]alignedToggleItem, 0, len(indices))
	for _, idx := range indices {
		p := properties[idx]
		items = append(items, alignedToggleItem{
			id:       id + "/" + p.Field().Name,
			prop:     p,
			selected: idx == active,
		})
	}
	return items
}
