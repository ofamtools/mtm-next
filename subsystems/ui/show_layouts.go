package ui

import (
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func buildDossierShow(id string, rec values.Record, attachments string, properties []values.PropertyPresentation, active, width int, inlineInput *values.TextInput, display timestampDisplay, widgets *showWidgets) []ochazukeui.ViewNode {
	plan := rec.PlanShowDossier()
	var out []ochazukeui.ViewNode
	out = append(out, buildShowHeroHeader(id+"/hero", rec, attachments))

	if !plan.Tailored {
		return append(out, buildFallbackDossierBody(id, properties, plan, active, width, inlineInput, display, widgets)...)
	}

	if plan.HeroTitle >= 0 && plan.HeroTitle < len(properties) {
		out = append(out, dossierPropNode(id, properties, plan.HeroTitle, active, inlineInput, display, widgets))
	}
	for _, idx := range plan.HeroSubtitles {
		out = append(out, dossierPropNode(id, properties, idx, active, inlineInput, display, widgets))
	}
	for _, idx := range plan.HeroBadges {
		out = append(out, dossierPropNode(id, properties, idx, active, inlineInput, display, widgets))
	}
	if len(plan.HeroToggles) > 0 {
		out = append(out, buildAlignedToggleGrid(id+"/chips", toggleItemsForIndices(id, properties, plan.HeroToggles, active), width)...)
	}
	for _, sec := range plan.Sections {
		if len(sec.FieldIndices) == 0 {
			continue
		}
		out = append(out, showSectionHeading(id+"/section/"+sec.ID, sec.Title))
		for _, idx := range sec.FieldIndices {
			out = append(out, dossierPropNode(id, properties, idx, active, inlineInput, display, widgets))
		}
	}
	if len(plan.More) > 0 {
		out = append(out, showSectionHeading(id+"/section/more", "Additional Properties"))
		for _, idx := range plan.More {
			out = append(out, dossierPropNode(id, properties, idx, active, inlineInput, display, widgets))
		}
	}
	if len(plan.Unset) > 0 {
		out = append(out, showSectionHeading(id+"/section/unset", "Unset Fields"))
		for _, idx := range plan.Unset {
			out = append(out, dossierPropNode(id, properties, idx, active, inlineInput, display, widgets))
		}
	}
	return out
}

func buildFallbackDossierBody(id string, properties []values.PropertyPresentation, plan values.ShowDossierPlan, active, width int, inlineInput *values.TextInput, display timestampDisplay, widgets *showWidgets) []ochazukeui.ViewNode {
	var out []ochazukeui.ViewNode
	if len(plan.FallbackToggles) > 0 {
		out = append(out, buildAlignedToggleGrid(id+"/chips", toggleItemsForIndices(id, properties, plan.FallbackToggles, active), width)...)
	}
	appendBucket := func(secID, title string, indices []int) {
		if len(indices) == 0 {
			return
		}
		out = append(out, showSectionHeading(id+"/section/"+secID, title))
		for _, idx := range indices {
			out = append(out, dossierPropNode(id, properties, idx, active, inlineInput, display, widgets))
		}
	}
	appendBucket("core", "Core Fields", plan.FallbackCore)
	appendBucket("refs", "References & Links", plan.FallbackRefs)
	appendBucket("meta", "Metadata", plan.FallbackMeta)
	appendBucket("unset", "Unset Fields", plan.Unset)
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

func dossierPropNode(id string, properties []values.PropertyPresentation, idx, active int, inlineInput *values.TextInput, display timestampDisplay, widgets *showWidgets) ochazukeui.ViewNode {
	p := properties[idx]
	var fieldInput *values.TextInput
	if idx == active {
		fieldInput = inlineInput
	}
	node := propertyNode(id+"/"+p.Field().Name, p, "dossier", fieldInput, display, widgets)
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
