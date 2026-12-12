package ui

import (
	"encoding/json"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const (
	defaultStudioHintRows  = 4
	defaultStudioEmptyText = "Select a definition to preview."
)

type studioPreviewSection struct {
	ID       string             `json:"id,omitempty"`
	Title    string             `json:"title,omitempty"`
	Subtitle string             `json:"subtitle,omitempty"`
	Tone     string             `json:"tone,omitempty"`
	Badges   []ochazukeui.Badge `json:"badges,omitempty"`
	Rows     []studioPreviewRow `json:"rows,omitempty"`
	Markdown string             `json:"markdown,omitempty"`
	Empty    string             `json:"empty,omitempty"`
}

type studioPreviewRow struct {
	Badge  string `json:"badge,omitempty"`
	Tone   string `json:"tone,omitempty"`
	Label  string `json:"label,omitempty"`
	Detail string `json:"detail,omitempty"`
	Meta   string `json:"meta,omitempty"`
}

var studioTones = map[string]string{
	"accent":        "accent",
	"info":          "info",
	"success":       "success",
	"warning":       "warning",
	"error":         "error",
	"muted":         "muted",
	"text":          "text",
	"status.pinned": "status.pinned",
}

func studioTone(tone, fallback string) string {
	if t, ok := studioTones[strings.TrimSpace(tone)]; ok {
		return t
	}
	return fallback
}

// buildStudioPreview renders the 3-zone Studio Preview surface:
// 1. 1-line status ribbon (opt-out via showRibbon:false)
// 2. Main live preview body (Flex:1 — projected ViewNode, structured cards, markdown, or empty state)
// 3. Optional compact key-hint footer (opt-out via showHints:false)
func buildStudioPreview(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "studio-preview")
	params := values.Args(in.Params)

	dirtyCount := params.Int("dirtyCount", params.Int("stagedCount", 0))
	frame := params.Int("frame", 0)
	pinned := params.Bool("pinned", false)
	showRibbon := params.Bool("showRibbon", true)
	showHints := params.Bool("showHints", true)

	var kids []ochazukeui.ViewNode
	if showRibbon {
		kids = append(kids, studioStatusRibbon(id+"/ribbon", params, in.Record, dirtyCount, frame, pinned))
	}

	body, bodyKind, sectionCount := studioPreviewBody(id, params)
	kids = append(kids, body)

	hints := decodeBindingHints(in.Params["hints"])
	hintsVisible := showHints && len(hints) > 0
	if hintsVisible {
		maxRows := params.Int("maxHintRows", defaultStudioHintRows)
		kids = append(kids, bindingHintGridForWidth(id+"/hints", hints, params.Int("width", 0), maxRows))
	}

	var ref *core.Ref
	if in.Record != nil && !in.Record.Ref().IsZero() {
		ref = coreRef(in.Record.Ref())
	}

	facts := map[string]any{
		"showRibbon": showRibbon,
		"showHints":  hintsVisible,
		"hintCount":  len(hints),
		"dirtyCount": dirtyCount,
		"frame":      frame,
		"pinned":     pinned,
		"bodyKind":   bodyKind,
		"empty":      bodyKind == "empty",
	}
	if sectionCount > 0 {
		facts["sectionCount"] = sectionCount
	}

	return ochazukeui.ViewNode{
		ID:       id,
		Kind:     ochazukeui.KindVStack,
		Title:    param(in, "title", ""),
		Ref:      ref,
		Gap:      1,
		Box:      layout.Constraints{Flex: 1},
		Facts:    facts,
		Children: kids,
	}, nil
}

func studioStatusRibbon(id string, params values.Args, rec *values.Record, dirtyCount, frame int, pinned bool) ochazukeui.ViewNode {
	var runs []ochazukeui.InlineRun
	var badges []ochazukeui.Badge
	addPill := func(text, tone string) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		if len(runs) > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: "  ", Tone: "muted"})
		}
		t := studioTone(tone, "info")
		runs = append(runs, ochazukeui.InlineRun{Kind: "badge", Label: " " + text + " ", Tone: t})
		badges = append(badges, ochazukeui.Badge{Text: text, Tone: t})
	}

	if dirtyCount > 0 {
		dirtyLabel := params.String("dirtyLabel", fmt.Sprintf("%d staged", dirtyCount))
		addPill(dirtyLabel, params.String("dirtyTone", "warning"))
	} else if label := params.String("dirtyLabel", ""); label != "" {
		addPill(label, params.String("dirtyTone", "success"))
	}

	frameLabel, frameTone := studioFramePill(params, frame)
	addPill(frameLabel, frameTone)

	if pinned {
		title := params.String("pinnedTitle", params.String("previewTitle", ""))
		if title == "" && rec != nil {
			title = rec.Title()
		}
		if title != "" {
			addPill("Pinned: "+title, "status.pinned")
		} else {
			addPill("Pinned", "status.pinned")
		}
	}

	if subject := params.String("subject", params.String("subjectTitle", "")); subject != "" {
		addPill("Sample: "+subject, "info")
	}

	if notice := params.String("notice", ""); notice != "" {
		addPill(notice, params.String("noticeTone", "warning"))
	}

	for _, extra := range decodeBadges(params["ribbonBadges"]) {
		addPill(extra.Text, extra.Tone)
	}

	var plain strings.Builder
	for _, r := range runs {
		if r.Label != "" {
			plain.WriteString(r.Label)
		} else {
			plain.WriteString(r.Text)
		}
	}

	return ochazukeui.ViewNode{
		ID:     id,
		Kind:   ochazukeui.KindText,
		Box:    layout.Constraints{FixedH: 1},
		Badges: badges,
		Props: map[string]any{
			"text": plain.String(),
			"runs": runs,
		},
	}
}

func studioFramePill(params values.Args, frame int) (string, string) {
	if label := strings.TrimSpace(params.String("frameLabel", "")); label != "" {
		defaultTone := "info"
		if frame == 0 && strings.EqualFold(label, "live") {
			defaultTone = "success"
		}
		return label, params.String("frameTone", defaultTone)
	}
	switch {
	case frame < 0:
		return fmt.Sprintf("Frame %d", frame), params.String("frameTone", "info")
	case frame > 0:
		return fmt.Sprintf("Frame #%d", frame), params.String("frameTone", "info")
	default:
		return "Live", params.String("frameTone", "success")
	}
}

func studioPreviewBody(id string, params values.Args) (ochazukeui.ViewNode, string, int) {
	if preview, ok := decodePreviewNode(params["previewNode"]); ok {
		if preview.ID == "" {
			preview.ID = id + "/preview"
		}
		if preview.Box.Flex == 0 && preview.Box.FixedH == 0 {
			preview.Box.Flex = 1
		}
		return preview, "preview", 0
	}

	if sections := decodePreviewSections(params["sections"]); len(sections) > 0 {
		cards := make([]ochazukeui.ViewNode, 0, len(sections))
		for i, section := range sections {
			cards = append(cards, buildStudioPreviewSection(id, i, section))
		}
		return ochazukeui.ViewNode{
			ID:        id + "/body",
			Kind:      ochazukeui.KindScroll,
			Traits:    []string{"scroll"},
			Focusable: true,
			Gap:       1,
			Box:       layout.Constraints{Flex: 1},
			Props:     map[string]any{"offset": params.Int("scroll", 0)},
			Children:  cards,
		}, "sections", len(sections)
	}

	if md := strings.TrimSpace(params.String("markdown", "")); md != "" {
		return ochazukeui.ViewNode{
			ID:        id + "/body",
			Kind:      ochazukeui.KindScroll,
			Traits:    []string{"scroll"},
			Focusable: true,
			Box:       layout.Constraints{Flex: 1},
			Props:     map[string]any{"offset": params.Int("scroll", 0)},
			Children: []ochazukeui.ViewNode{
				{ID: id + "/markdown", Kind: ochazukeui.KindMarkdown, Props: map[string]any{"markdown": md}},
			},
		}, "markdown", 0
	}

	empty := params.String("emptyText", defaultStudioEmptyText)
	if strings.TrimSpace(empty) == "" {
		empty = defaultStudioEmptyText
	}
	return ochazukeui.ViewNode{
		ID:   id + "/body",
		Kind: ochazukeui.KindVStack,
		Box:  layout.Constraints{Flex: 1},
		Children: []ochazukeui.ViewNode{
			textNode(id+"/empty", empty, "muted"),
		},
	}, "empty", 0
}

func buildStudioPreviewSection(rootID string, index int, section studioPreviewSection) ochazukeui.ViewNode {
	cardID := section.ID
	if cardID == "" {
		cardID = fmt.Sprintf("%s/section/%d", rootID, index)
	}
	var kids []ochazukeui.ViewNode
	if section.Subtitle != "" {
		sub := textNode(cardID+"/subtitle", section.Subtitle, "muted")
		sub.Box = layout.Constraints{FixedH: 1}
		kids = append(kids, sub)
	}
	for j, row := range section.Rows {
		kids = append(kids, buildStudioPreviewRow(fmt.Sprintf("%s/row/%d", cardID, j), row))
	}
	if section.Markdown != "" {
		kids = append(kids, ochazukeui.ViewNode{
			ID:    cardID + "/markdown",
			Kind:  ochazukeui.KindMarkdown,
			Props: map[string]any{"markdown": section.Markdown},
		})
	}
	if len(kids) == 0 {
		placeholder := section.Empty
		if placeholder == "" {
			placeholder = "None"
		}
		empty := textNode(cardID+"/empty", placeholder, "muted")
		empty.Box = layout.Constraints{FixedH: 1}
		kids = append(kids, empty)
	}
	return ochazukeui.ViewNode{
		ID:       cardID,
		Kind:     ochazukeui.KindCard,
		Title:    section.Title,
		Tone:     studioTone(section.Tone, ""),
		Border:   true,
		Badges:   section.Badges,
		Children: kids,
	}
}

func buildStudioPreviewRow(id string, row studioPreviewRow) ochazukeui.ViewNode {
	var runs []ochazukeui.InlineRun
	var plain strings.Builder
	if row.Badge != "" {
		pill := " " + row.Badge + " "
		runs = append(runs, ochazukeui.InlineRun{Kind: "badge", Label: pill, Tone: studioTone(row.Tone, "accent")})
		plain.WriteString(pill)
		if row.Label != "" || row.Detail != "" {
			runs = append(runs, ochazukeui.InlineRun{Text: " "})
			plain.WriteString(" ")
		}
	}
	if row.Label != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: row.Label, Tone: "text"})
		plain.WriteString(row.Label)
	}
	if row.Detail != "" {
		sep := ""
		if row.Label != "" {
			sep = "  "
		}
		runs = append(runs, ochazukeui.InlineRun{Text: sep + row.Detail, Tone: "muted"})
		plain.WriteString(sep + row.Detail)
	}
	if row.Meta != "" {
		sep := ""
		if plain.Len() > 0 {
			sep = "  ·  "
		}
		runs = append(runs, ochazukeui.InlineRun{Text: sep + row.Meta, Tone: "info"})
		plain.WriteString(sep + row.Meta)
	}
	return ochazukeui.ViewNode{
		ID:   id,
		Kind: ochazukeui.KindText,
		Box:  layout.Constraints{FixedH: 1},
		Props: map[string]any{
			"text": plain.String(),
			"runs": runs,
		},
	}
}

func decodePreviewNode(raw any) (ochazukeui.ViewNode, bool) {
	switch v := raw.(type) {
	case ochazukeui.ViewNode:
		return v, v.Kind != ""
	case *ochazukeui.ViewNode:
		if v == nil {
			return ochazukeui.ViewNode{}, false
		}
		return *v, v.Kind != ""
	case map[string]any:
		encoded, err := json.Marshal(v)
		if err != nil {
			return ochazukeui.ViewNode{}, false
		}
		var node ochazukeui.ViewNode
		if err := json.Unmarshal(encoded, &node); err != nil {
			return ochazukeui.ViewNode{}, false
		}
		return node, node.Kind != ""
	}
	return ochazukeui.ViewNode{}, false
}

func decodePreviewSections(raw any) []studioPreviewSection {
	if raw == nil {
		return nil
	}
	if sections, ok := raw.([]studioPreviewSection); ok {
		return sections
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var sections []studioPreviewSection
	if err := json.Unmarshal(encoded, &sections); err != nil {
		return nil
	}
	return sections
}

func decodeBadges(raw any) []ochazukeui.Badge {
	if raw == nil {
		return nil
	}
	if badges, ok := raw.([]ochazukeui.Badge); ok {
		return badges
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var badges []ochazukeui.Badge
	if err := json.Unmarshal(encoded, &badges); err != nil {
		return nil
	}
	return badges
}
