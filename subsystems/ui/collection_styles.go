package ui

import (
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func compactCollectionCard(in values.ViewInput, id string, rec values.Record, active bool, badges []ochazukeui.Badge) ochazukeui.ViewNode {
	runs := []ochazukeui.InlineRun{{Text: rowCursorGlyph(in, active) + " " + rec.HumanTitle(), Tone: "text"}}
	runs = append(runs, collectionBadgeRuns(badges)...)
	text, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindText, Title: rec.HumanTitle(), Ref: coreRef(rec.Ref()),
		Focusable: true, Box: layout.Constraints{FixedH: 1},
		Facts: map[string]any{"active": active},
		Props: map[string]any{"text": text, "runs": runs},
	}
}

func editorialCollectionCard(card ochazukeui.ViewNode, rec values.Record) ochazukeui.ViewNode {
	card.Padding = [4]int{1, 2, 1, 2}
	card.Gap = 1
	card.Props["cardBorder"] = ochazukeui.CardBorderRounded
	card.Badges = append(card.Badges, collectionMetadata(rec)...)
	if preview := collectionPreview(rec); preview != "" {
		card.Props["collapsed"] = false
		card.Props["summary"] = preview
	}
	return card
}

func editorialCollectionHeader(id string, rec values.Record) ochazukeui.ViewNode {
	title := rec.HumanTitle()
	runs := []ochazukeui.InlineRun{{Text: title, Tone: "accent"}}
	runs = append(runs, collectionBadgeRuns(collectionMetadata(rec))...)
	heading := textNode(id+"/title", title, "accent")
	heading.Props["runs"] = runs
	heading.Box.FixedH = 1
	children := []ochazukeui.ViewNode{heading}
	if text := collectionPreview(rec); text != "" {
		preview := textNode(id+"/text", text, "muted")
		preview.Box.FixedH = 2
		children = append(children, preview)
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedH: 2*len(children) - 1},
		Children: children,
	}
}

func collectionBadgeRuns(badges []ochazukeui.Badge) []ochazukeui.InlineRun {
	runs := make([]ochazukeui.InlineRun, 0, 2*len(badges))
	for _, badge := range badges {
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " " + badge.Text + " ", Tone: badge.Tone},
		)
	}
	return runs
}

func collectionMetadata(rec values.Record) []ochazukeui.Badge {
	var badges []ochazukeui.Badge
	for _, field := range rec.Fields() {
		if field.Kind != values.FieldChoice {
			continue
		}
		if text, tone, _ := field.Presentation(); !field.IsZero() && text != "" {
			badges = append(badges, ochazukeui.Badge{Text: text, Tone: tone})
		}
	}
	return badges
}

func collectionPreview(rec values.Record) string {
	names := slices.Concat([]string{"body", "description"}, rec.Schema().SummaryFields, []string{rec.Schema().SummaryField})
	for _, name := range names {
		if name == "" || name == "title" {
			continue
		}
		text := strings.Join(strings.Fields(rec.Field(name).DisplayText()), " ")
		if text != "" && text != rec.HumanTitle() {
			const maxRunes = 160
			runes := []rune(text)
			if len(runes) > maxRunes {
				text = string(runes[:maxRunes-1]) + "…"
			}
			return text
		}
	}
	return ""
}

func styleCollectionTree(node ochazukeui.ViewNode, style string) ochazukeui.ViewNode {
	if node.Kind != ochazukeui.KindTree {
		return node
	}
	switch style {
	case "compact":
		return newNodeBuilder(node).WithProp("guideStyle", ochazukeui.GuideNone).WithProp("wrap", false).Node()
	case "editorial":
		return newNodeBuilder(node).WithProp("guideStyle", ochazukeui.GuideBar).
			WithProp("wrap", true).WithProp("gapTopLevel", true).WithProp("gapBranches", true).Node()
	default:
		return node
	}
}
