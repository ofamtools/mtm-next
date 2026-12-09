package ui

import (
	"fmt"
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
			if field.IsToggle() {
				text = humanizeChipText(field, text)
			}
			badges = append(badges, ochazukeui.Badge{Text: text, Tone: tone})
		}
	}
	return badges
}

func collectionPreview(rec values.Record) string {
	names := slices.Concat([]string{"summary", "body", "description"}, rec.Schema().SummaryFields, []string{rec.Schema().SummaryField})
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

func cardSpecFor(rec values.Record) values.CardSpec {
	schema := rec.Schema()
	var spec values.CardSpec
	if schema.Presentation != nil {
		spec = schema.Presentation.Card
	}
	if spec.Icon == "" {
		spec.Icon = schema.Icon
	}
	if spec.AccentTone == "" {
		spec.AccentTone = "accent"
	}
	return spec
}

// tailoredCollectionCard builds a multi-zone declarative Noun Card driven
// strictly by Schema.Presentation.Card (with graceful schema fallback).
func tailoredCollectionCard(
	cid string,
	rec values.Record,
	active bool,
	baseBadges []ochazukeui.Badge,
	relCounts []values.ChoiceOption,
	showZeroBadges bool,
	refCache map[values.Ref]resolvedRefCell,
	activityChildren []ochazukeui.ViewNode,
) ochazukeui.ViewNode {
	spec := cardSpecFor(rec)
	title := rec.HumanTitle()
	eyebrow := tailoredEyebrowBadges(rec, spec, baseBadges)

	var body []ochazukeui.ViewNode
	var subtitle string
	if spec.SubtitleField != "" {
		f := rec.Field(spec.SubtitleField)
		if !f.IsUnset() {
			text, _ := tableCellValue(rec, f, refCache)
			text = singleLine(text)
			if text != "" && text != title {
				subtitle = text
				subNode := textNode(cid+"/subtitle", subtitle, "muted")
				subNode.Box = layout.Constraints{FixedH: 1}
				body = append(body, subNode)
			}
		}
	}

	if preview := tailoredPreview(rec, spec, title, subtitle); preview != "" {
		previewNode := textNode(cid+"/preview", preview, "text")
		previewNode.Props["wrap"] = true
		body = append(body, previewNode)
	}

	if metaRuns := tailoredMetaRuns(rec, spec, relCounts, showZeroBadges, refCache); len(metaRuns) > 0 {
		metaText, _, _ := ochazukeui.CompileInlineRuns(metaRuns, -1)
		metaNode := textNode(cid+"/meta", metaText, "muted")
		metaNode.Props["runs"] = metaRuns
		metaNode.Box = layout.Constraints{FixedH: 1}
		body = append(body, metaNode)
	}

	body = append(body, activityChildren...)

	return ochazukeui.ViewNode{
		ID:        cid,
		Kind:      ochazukeui.KindCard,
		Title:     title,
		Ref:       coreRef(rec.Ref()),
		Focusable: true,
		Badges:    eyebrow,
		Padding:   [4]int{0, 1, 0, 1},
		Facts:     map[string]any{"active": active, "cardStyle": "tailored"},
		Props: map[string]any{
			"collapsed":  len(body) == 0,
			"seam":       "collapsed",
			"cardBorder": ochazukeui.CardBorderRounded,
		},
		Children: body,
	}
}

func tailoredEyebrowBadges(rec values.Record, spec values.CardSpec, baseBadges []ochazukeui.Badge) []ochazukeui.Badge {
	seen := map[string]bool{}
	var badges []ochazukeui.Badge
	add := func(b ochazukeui.Badge) {
		key := strings.TrimSpace(b.Text)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		badges = append(badges, b)
	}

	if spec.Icon != "" {
		label := spec.Icon
		if nounTitle := strings.TrimSpace(rec.Schema().Title); nounTitle != "" {
			label = spec.Icon + " " + nounTitle
		}
		add(ochazukeui.Badge{Text: label, Tone: spec.AccentTone})
	}

	if len(spec.EyebrowFields) > 0 {
		for _, name := range spec.EyebrowFields {
			f := rec.Field(name)
			if f.IsToggle() {
				text, tone, on := f.Presentation()
				if f.Kind == values.FieldBool {
					if f.Value != nil {
						add(ochazukeui.Badge{Text: text, Tone: tone})
					}
				} else if on {
					add(ochazukeui.Badge{Text: text, Tone: tone})
				}
				continue
			}
			if f.IsUnset() {
				continue
			}
			text, tone, _ := f.Presentation()
			text = singleLine(text)
			if text == "" || strings.EqualFold(text, "none") || strings.EqualFold(text, "unknown") {
				continue
			}
			if f.HasDropdown() {
				text += " ▾"
			}
			if tone == "" {
				tone = spec.AccentTone
			}
			add(ochazukeui.Badge{Text: text, Tone: tone})
		}
	} else {
		for _, b := range collectionMetadata(rec) {
			add(b)
		}
	}

	for _, name := range spec.ToggleFields {
		f := rec.Field(name)
		text, tone, on := f.Presentation()
		if on && text != "" {
			add(ochazukeui.Badge{Text: text, Tone: tone})
		}
	}

	for _, b := range baseBadges {
		add(b)
	}
	return badges
}

func tailoredPreview(rec values.Record, spec values.CardSpec, title, subtitle string) string {
	var text string
	if spec.PreviewField != "" {
		text = singleLine(rec.Field(spec.PreviewField).DisplayText())
	}
	if text == "" {
		text = collectionPreview(rec)
	}
	if text == "" || text == title || text == subtitle {
		return ""
	}
	const maxRunes = 160
	runes := []rune(text)
	if len(runes) > maxRunes {
		text = string(runes[:maxRunes-1]) + "…"
	}
	return text
}

func tailoredMetaRuns(
	rec values.Record,
	spec values.CardSpec,
	relCounts []values.ChoiceOption,
	showZeroBadges bool,
	refCache map[values.Ref]resolvedRefCell,
) []ochazukeui.InlineRun {
	var runs []ochazukeui.InlineRun
	appendPill := func(label, tone string) {
		if len(runs) > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: " "})
		}
		runs = append(runs, ochazukeui.InlineRun{Kind: "badge", Label: " " + label + " ", Tone: tone})
	}

	for _, name := range spec.MetaFields {
		f := rec.Field(name)
		if f.IsUnset() {
			continue
		}
		if f.IsToggle() {
			text, tone, on := f.Presentation()
			if on && text != "" {
				appendPill(text, tone)
			}
			continue
		}
		val, tone := tableCellValue(rec, f, refCache)
		val = singleLine(val)
		if val == "" {
			continue
		}
		if tone == "" {
			tone = "muted"
		}
		pill := f.DisplayLabel() + ": " + compactShowText(val, 36)
		appendPill(pill, tone)
	}

	for _, count := range orderedRelationCounts(relCounts, spec.RelationBadges, showZeroBadges) {
		tone := count.Tone
		if tone == "" {
			tone = "info"
		}
		appendPill(fmt.Sprintf("%s %d", count.Label, count.Count), tone)
	}
	return runs
}

func orderedRelationCounts(counts []values.ChoiceOption, preferred []string, showZero bool) []values.ChoiceOption {
	if len(counts) == 0 {
		return nil
	}
	visible := func(c values.ChoiceOption) bool { return c.Count > 0 || showZero }
	if len(preferred) == 0 {
		var out []values.ChoiceOption
		for _, c := range counts {
			if visible(c) {
				out = append(out, c)
			}
		}
		return out
	}
	matches := func(c values.ChoiceOption, want string) bool {
		if strings.EqualFold(c.Value, want) {
			return true
		}
		label := strings.ToLower(strings.TrimSpace(c.Label))
		target := strings.ToLower(strings.TrimSpace(want))
		return label == target || label == target+"s"
	}
	var out []values.ChoiceOption
	used := make([]bool, len(counts))
	for _, want := range preferred {
		for i, c := range counts {
			if used[i] || !matches(c, want) {
				continue
			}
			used[i] = true
			if visible(c) {
				out = append(out, c)
			}
		}
	}
	for i, c := range counts {
		if !used[i] && visible(c) {
			out = append(out, c)
		}
	}
	return out
}
