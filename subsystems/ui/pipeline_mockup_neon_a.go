package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const neonAViewBadge = " View: Neon A (g V to switch) "

var neonADefaultSubtitles = map[string]string{
	"runs":       "Monitor active Playbook runs, answer blocking questions inline, and check branch file-touch overlaps.",
	"qa":         "Verify user-facing checks 1-by-1; unchecked or failed items build the Active Punch List.",
	"kits":       "Playbook = Pipeline + Agents + Models + Contexts + Per-Phase Overrides.",
	"playground": "Dry-run any Playbook, inspect the 4-level resolved cascade, and catch lint warnings.",
}

func buildPipelineMockupNeonA(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "mockup_neon_a")
	data := decodePipelineWorkspace(in)
	var children []ochazukeui.ViewNode
	var focusID string
	rendered := make(map[int]bool, len(data.Items))

	track := func(item pipelineWorkspaceItem, nid string) bool {
		rendered[item.NavIndex] = true
		if data.isFocused(item) {
			focusID = nid
			return true
		}
		return false
	}
	appendItems := func(headID, title, tone string, items []pipelineWorkspaceItem, render func(string, pipelineWorkspaceItem, bool) ochazukeui.ViewNode) {
		if len(items) == 0 {
			return
		}
		children = append(children, pipelineSectionHeading(headID, title, len(items), tone))
		for _, item := range items {
			nid := fmt.Sprintf("%s/item/%d", id, item.NavIndex)
			children = append(children, render(nid, item, track(item, nid)))
		}
	}

	children = append(children, neonAHeader(id, data)...)
	if actions := data.byKinds("action"); len(actions) > 0 {
		children = append(children, neonAActionBar(id, data.Width, actions, track)...)
	}
	if kpis := data.byKinds("kpi"); len(kpis) > 0 {
		children = append(children, neonAHCardStrip(id, "kpi-strip", kpis, neonAKPICard, track)...)
	}
	appendItems(id+"/questions/head", "Blocking Agent Questions", "warning", data.byKinds("question"), neonAQuestionCard)

	if data.Screen == "playground" {
		if steps := data.byKinds("phase", "step"); len(steps) > 0 {
			children = append(children, pipelineSectionHeading(id+"/pg/steps/head", "Interactive Phase Stepper", len(steps), "accent"))
			children = append(children, neonAHCardStrip(id, "pg/steps", steps, neonAPhaseStepCard, track)...)
		}
	}

	exclude := []string{"action", "kpi", "question", "conflict", "warning", "lint", "punch_list"}
	if data.Screen == "playground" {
		exclude = append(exclude, "phase", "step")
	}
	for sIdx, sec := range data.bodySections(exclude...) {
		title := sec.Name
		if data.Screen == "kits" && strings.EqualFold(title, "Launch Kits") {
			title = "Playbooks"
		}
		children = append(children, pipelineSectionHeading(fmt.Sprintf("%s/sec/%d", id, sIdx), title, len(sec.Items), "accent"))
		for _, item := range sec.Items {
			if !rendered[item.NavIndex] {
				nid := fmt.Sprintf("%s/item/%d", id, item.NavIndex)
				children = append(children, neonABodyItem(nid, data.Screen, item, track(item, nid)))
			}
		}
	}

	if punchCard, ok := neonAPunchListCard(id, data.Items, track); ok {
		children = append(children, punchCard)
	}
	appendItems(id+"/lint/head", "Validation & Lint Warnings", "warning", data.byKinds("warning", "lint"), neonALintCard)
	appendItems(id+"/conflicts/head", "Branch File-Touch Conflict Matrix", "accent", data.byKinds("conflict"), neonAConflictRow)

	if len(data.Items) == 0 {
		children = append(children, textNode(id+"/empty", "No items on this screen yet. Press Enter on an action above to create or seed defaults.", "muted"))
	}
	return pipelineScrollRoot(id, children, focusID, data, "mockup_neon_a", in), nil
}

func neonAHeader(id string, data pipelineWorkspaceData) []ochazukeui.ViewNode {
	title := data.ScreenTitle
	if data.Screen == "kits" && (title == "" || strings.HasPrefix(title, "Launch Kits")) {
		title = "Playbooks"
	}
	left := pipelineTextLine(id+"/head/title", []ochazukeui.InlineRun{{Text: "PLAYBOOKS · ", Tone: "accent"}, {Text: title, Tone: "title"}})
	left.Box = layout.Constraints{Flex: 1, FixedH: 1}
	badge := ochazukeui.ViewNode{
		ID: id + "/head/view", Kind: ochazukeui.KindText, Tone: "accent",
		Box:   layout.Constraints{FixedW: len([]rune(neonAViewBadge)), FixedH: 1},
		Props: map[string]any{"text": neonAViewBadge, "runs": []ochazukeui.InlineRun{{Kind: "badge", Label: neonAViewBadge, Tone: "accent"}}},
	}
	nodes := []ochazukeui.ViewNode{{ID: id + "/head", Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1}, Children: []ochazukeui.ViewNode{left, badge}}}
	if sub := neonATone(data.ScreenSubtitle, neonADefaultSubtitles[data.Screen]); sub != "" {
		nodes = append(nodes, pipelineTextLine(id+"/head/sub", []ochazukeui.InlineRun{{Text: sub, Tone: "muted"}}))
	}
	return nodes
}

func neonAActionBar(id string, width int, actions []pipelineWorkspaceItem, track func(pipelineWorkspaceItem, string) bool) []ochazukeui.ViewNode {
	maxW, curW := max(48, width-4), 0
	var rows, cur []ochazukeui.ViewNode
	flush := func() {
		if len(cur) > 0 {
			rows = append(rows, ochazukeui.ViewNode{ID: fmt.Sprintf("%s/actions/%d", id, len(rows)), Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1}, Children: cur})
			cur, curW = nil, 0
		}
	}
	for _, item := range actions {
		nid := fmt.Sprintf("%s/item/%d", id, item.NavIndex)
		btn := pipelineButtonNode(nid, neonAMetaLine(item.Title, item.Badge), item.BadgeTone, track(item, nid), pipelineItemActionHint(item))
		btnW := len([]rune(fmt.Sprint(btn.Props["text"])))
		if len(cur) > 0 && curW+1+btnW > maxW {
			flush()
		}
		btn.Box = layout.Constraints{FixedH: 1, FixedW: btnW}
		cur, curW = append(cur, btn), curW+btnW+1
	}
	flush()
	return rows
}

func neonAHCardStrip(baseID, slug string, items []pipelineWorkspaceItem, build func(string, pipelineWorkspaceItem, bool) ochazukeui.ViewNode, track func(pipelineWorkspaceItem, string) bool) []ochazukeui.ViewNode {
	var rows []ochazukeui.ViewNode
	for start := 0; start < len(items); start += 4 {
		chunk := items[start:min(start+4, len(items))]
		cards, rowH := make([]ochazukeui.ViewNode, 0, len(chunk)), 4
		for _, item := range chunk {
			nid := fmt.Sprintf("%s/item/%d", baseID, item.NavIndex)
			card := build(nid, item, track(item, nid))
			card.Box = layout.Constraints{Flex: 1}
			h := len(card.Children) + 2
			if len(card.Actions) > 0 {
				h++
			}
			rowH, cards = max(rowH, h), append(cards, card)
		}
		rows = append(rows, ochazukeui.ViewNode{ID: fmt.Sprintf("%s/%s/%d", baseID, slug, start/4), Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: rowH}, Children: cards})
	}
	return rows
}

func neonAKPICard(id string, item pipelineWorkspaceItem, focused bool) ochazukeui.ViewNode {
	val, lbl, sub := item.Badge, item.Title, neonATone(item.Subtitle, item.Meta)
	if val == "" {
		val, lbl, sub = item.Title, item.Subtitle, item.Meta
	}
	prefix, bg, valTone := neonAFocus(focused, neonATone(item.BadgeTone, "accent"))
	lblTone, borderTone := "muted", ""
	if focused {
		lblTone, borderTone = "focus.fg", "accent"
	}
	kids := []ochazukeui.ViewNode{
		pipelineTextLine(id+"/val", []ochazukeui.InlineRun{{Text: prefix + val, Tone: valTone, Bg: bg}}),
		pipelineTextLine(id+"/lbl", []ochazukeui.InlineRun{{Text: lbl, Tone: lblTone, Bg: bg}}),
	}
	if sub != "" {
		kids = append(kids, pipelineTextLine(id+"/sub", []ochazukeui.InlineRun{{Text: sub, Tone: "muted"}}))
	}
	return neonACard(id, borderTone, item, focused, kids, map[string]any{"kpiValue": val, "kpiLabel": lbl})
}

func neonAPhaseStepCard(id string, item pipelineWorkspaceItem, focused bool) ochazukeui.ViewNode {
	prefix, bg, fg := neonAFocus(focused, "title")
	tone := ""
	if focused {
		tone = "accent"
	} else if item.BadgeTone == "warning" {
		tone = "warning"
	}
	kids := []ochazukeui.ViewNode{pipelineTextLine(id+"/title", []ochazukeui.InlineRun{{Text: prefix + item.Title, Tone: fg, Bg: bg}})}
	if meta := neonATone(neonAMetaLine(item.Badge, item.Subtitle), item.Meta); meta != "" {
		kids = append(kids, pipelineTextLine(id+"/meta", []ochazukeui.InlineRun{{Text: meta, Tone: neonATone(item.BadgeTone, "muted")}}))
	}
	return neonACard(id, tone, item, focused, kids, map[string]any{"step": item.Title})
}

func neonABodyItem(id, screen string, item pipelineWorkspaceItem, focused bool) ochazukeui.ViewNode {
	switch {
	case item.ItemKind == "run":
		return neonAStructuredCard(id, item, focused, "run")
	case item.HasCheck || item.ItemKind == "qa_item" || item.ItemKind == "toggle" || item.ItemKind == "idea" || item.ItemKind == "setting":
		return neonACheckItem(id, item, focused)
	case item.ItemKind == "cascade":
		return neonAStructuredCard(id, item, focused, "cascade")
	case item.ItemKind == "kit" || item.ItemKind == "playbook" || (screen == "kits" && item.ItemKind != "link"):
		return neonAStructuredCard(id, item, focused, "playbook")
	case item.ItemKind == "link":
		return pipelineLinkNode(id, item.Title, item.BadgeTone, focused, pipelineItemActionHint(item))
	default:
		return neonAStructuredCard(id, item, focused, "ops")
	}
}

func neonAStructuredCard(id string, item pipelineWorkspaceItem, focused bool, style string) ochazukeui.ViewNode {
	kids := []ochazukeui.ViewNode{neonAHeaderLine(id+"/title", item, focused, style == "run")}
	if item.Stepper != "" {
		runs := neonAStepperRuns(item.Stepper)
		if style == "playbook" {
			runs = append([]ochazukeui.InlineRun{{Text: "  Per-Phase Overrides: ", Tone: "warning"}}, runs...)
		}
		kids = append(kids, pipelineTextLine(id+"/stepper", runs))
	}
	kids = append(kids, neonADetailLines(id, item)...)
	tone := ""
	switch {
	case focused:
		tone = "accent"
	case style == "run" && (item.BadgeTone == "error" || item.BadgeTone == "warning"):
		tone = item.BadgeTone
	case style == "cascade" && (item.BadgeTone == "warning" || strings.Contains(strings.ToLower(item.Badge), "override")):
		tone = "warning"
	}
	props := map[string]any{"title": item.Title, "cardStyle": style}
	if style == "run" {
		props["status"], props["stepper"] = item.Badge, item.Stepper
	}
	return neonACard(id, tone, item, focused, kids, props)
}

func neonAQuestionCard(id string, item pipelineWorkspaceItem, focused bool) ochazukeui.ViewNode {
	prefix, bg, fg := neonAFocus(focused, "warning")
	head := pipelineTextLine(id+"/head", []ochazukeui.InlineRun{
		{Text: prefix + "⚡ " + item.Title, Tone: fg, Bg: bg}, {Text: "  ", Bg: bg},
		{Kind: "badge", Label: " " + neonATone(item.Badge, "Blocking Run") + " ", Tone: "warning"},
	})
	return neonACard(id, "warning", item, focused, append([]ochazukeui.ViewNode{head}, neonADetailLines(id, item)...), map[string]any{"title": item.Title})
}

func neonACheckItem(id string, item pipelineWorkspaceItem, focused bool) ochazukeui.ViewNode {
	check := pipelineCheckNode(id, item.Title, item.Checked, focused, neonAMetaLine(item.Badge, item.SecondaryBadge), item.BadgeTone, pipelineItemActionHint(item))
	check.Facts["itemKind"], check.Facts["navIndex"] = item.ItemKind, item.NavIndex
	if extra := neonADetailLines(id, item); len(extra) > 0 {
		return ochazukeui.ViewNode{ID: id + "/wrap", Kind: ochazukeui.KindVStack, Children: append([]ochazukeui.ViewNode{check}, extra...)}
	}
	return check
}

func neonAPunchListCard(id string, items []pipelineWorkspaceItem, track func(pipelineWorkspaceItem, string) bool) (ochazukeui.ViewNode, bool) {
	var explicit, failedQA []pipelineWorkspaceItem
	for _, it := range items {
		if it.ItemKind == "punch_list" {
			explicit = append(explicit, it)
		} else if it.ItemKind == "qa_item" && (!it.Checked || it.BadgeTone == "error" || strings.Contains(strings.ToLower(it.Badge), "fail")) {
			failedQA = append(failedQA, it)
		}
	}
	total := len(explicit) + len(failedQA)
	if total == 0 {
		return ochazukeui.ViewNode{}, false
	}
	kids := []ochazukeui.ViewNode{pipelineTextLine(id+"/punch/head", []ochazukeui.InlineRun{
		{Text: fmt.Sprintf("ACTIVE PUNCH LIST (%d)  ", total), Tone: "error"},
		{Kind: "badge", Label: " Blocks Merge ", Tone: "error"},
	})}
	for _, it := range explicit {
		nid := fmt.Sprintf("%s/item/%d", id, it.NavIndex)
		kids = append(kids, neonAFlatRow(nid, "✗ ", it, track(it, nid), "error", true))
	}
	for i, it := range failedQA {
		kids = append(kids, neonAFlatRow(fmt.Sprintf("%s/punch/qa/%d", id, i), "✗ ", it, false, "error", false))
	}
	return ochazukeui.ViewNode{
		ID: id + "/punch_list", Kind: ochazukeui.KindCard, Tone: "error", Border: true,
		Props: map[string]any{"punchListCount": total}, Facts: map[string]any{"section": "punch_list", "count": total}, Children: kids,
	}, true
}

func neonALintCard(id string, item pipelineWorkspaceItem, focused bool) ochazukeui.ViewNode {
	tone, glyph := neonATone(item.BadgeTone, "warning"), "⚠ "
	if tone == "success" {
		glyph = "✓ "
	}
	return neonACard(id, tone, item, focused, []ochazukeui.ViewNode{neonAFlatRow(id+"/row", glyph, item, focused, tone, false)}, map[string]any{"lint": true})
}

func neonAConflictRow(id string, item pipelineWorkspaceItem, focused bool) ochazukeui.ViewNode {
	lower := strings.ToLower(item.Badge)
	safe := item.BadgeTone == "success" || strings.Contains(lower, "safe") || strings.Contains(lower, "zero")
	badge := neonATone(item.Badge, map[bool]string{true: "Safe to Merge", false: "Overlap"}[safe])
	badgeTone := neonATone(item.BadgeTone, map[bool]string{true: "success", false: "error"}[safe])
	prefix, bg, fg := neonAFocus(focused, "text")
	runs := []ochazukeui.InlineRun{{Text: prefix + item.Title, Tone: fg, Bg: bg}}
	if info := neonAMetaLine(item.Subtitle, item.Meta); info != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: "  ·  " + info, Tone: "muted", Bg: bg})
	}
	runs = append(runs, ochazukeui.InlineRun{Text: "  ", Bg: bg}, ochazukeui.InlineRun{Kind: "badge", Label: " " + badge + " ", Tone: badgeTone})
	node := pipelineTextLine(id, runs)
	node.Focusable, node.Tone = true, fg
	node.Facts = map[string]any{"itemKind": "conflict", "safe": safe, "focused": focused, "navIndex": item.NavIndex}
	neonAAttachAction(&node, item)
	return node
}

func neonACard(id, tone string, item pipelineWorkspaceItem, focused bool, kids []ochazukeui.ViewNode, props map[string]any) ochazukeui.ViewNode {
	card := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindCard, Tone: tone, Border: true, Focusable: true, Props: props, Children: kids,
		Facts: map[string]any{"itemKind": item.ItemKind, "focused": focused, "navIndex": item.NavIndex},
	}
	neonAAttachAction(&card, item)
	return card
}

func neonAHeaderLine(id string, item pipelineWorkspaceItem, focused, showReqQA bool) ochazukeui.ViewNode {
	prefix, bg, fg := neonAFocus(focused, "title")
	runs := []ochazukeui.InlineRun{{Text: prefix + item.Title, Tone: fg, Bg: bg}}
	if item.Badge != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: "  ", Bg: bg}, ochazukeui.InlineRun{Kind: "badge", Label: " " + item.Badge + " ", Tone: neonATone(item.BadgeTone, "accent")})
	}
	sec := item.SecondaryBadge
	if sec == "" && showReqQA && item.HasCheck && item.Checked {
		sec = "Require QA"
	}
	if sec != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: " ", Bg: bg}, ochazukeui.InlineRun{Kind: "badge", Label: " " + sec + " ", Tone: "info"})
	}
	return pipelineTextLine(id, runs)
}

func neonADetailLines(id string, item pipelineWorkspaceItem) []ochazukeui.ViewNode {
	var lines []ochazukeui.ViewNode
	if meta := neonAMetaLine(item.Subtitle, item.Meta); meta != "" {
		lines = append(lines, pipelineTextLine(id+"/meta", []ochazukeui.InlineRun{{Text: "  " + meta, Tone: "muted"}}))
	}
	if item.Detail != "" {
		lines = append(lines, pipelineTextLine(id+"/detail", []ochazukeui.InlineRun{{Text: "  " + item.Detail, Tone: "text"}}))
	}
	return lines
}

func neonAFlatRow(id, glyph string, item pipelineWorkspaceItem, focused bool, tone string, focusable bool) ochazukeui.ViewNode {
	prefix, bg, fg := neonAFocus(focused, tone)
	runs := []ochazukeui.InlineRun{{Text: prefix + glyph + item.Title, Tone: fg, Bg: bg}}
	if detail := neonAMetaLine(item.Subtitle, item.Detail); detail != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: " — " + detail, Tone: "muted", Bg: bg})
	}
	node := pipelineTextLine(id, runs)
	node.Focusable = focusable
	if focusable {
		node.Facts = map[string]any{"itemKind": item.ItemKind, "focused": focused, "navIndex": item.NavIndex}
		neonAAttachAction(&node, item)
	}
	return node
}

func neonAStepperRuns(stepper string) []ochazukeui.InlineRun {
	stepTones := map[rune]string{'✓': "success", '●': "accent", '▶': "accent", '✗': "error", '✕': "error", '○': "muted"}
	runs, emitted := []ochazukeui.InlineRun{{Text: "  ", Tone: "muted"}}, 0
	for _, raw := range strings.Split(strings.ReplaceAll(stepper, "->", "→"), "→") {
		if seg := strings.TrimSpace(raw); seg != "" {
			if emitted > 0 {
				runs = append(runs, ochazukeui.InlineRun{Text: " → ", Tone: "muted"})
			}
			emitted++
			first := []rune(seg)[0]
			runs = append(runs, ochazukeui.InlineRun{Text: seg, Tone: neonATone(stepTones[first], "text")})
		}
	}
	return runs
}

func neonAFocus(focused bool, defFg string) (string, string, string) {
	if focused {
		return "▸ ", "focus.bg", "focus.fg"
	}
	return "  ", "", defFg
}

func neonAAttachAction(node *ochazukeui.ViewNode, item pipelineWorkspaceItem) {
	if act := pipelineItemActionHint(item); act.Command != "" {
		node.Actions = []ochazukeui.ActionHint{act}
	}
}

func neonAMetaLine(a, b string) string {
	if a != "" && b != "" {
		return a + " · " + b
	}
	return neonATone(a, b)
}

func neonATone(tone, fallback string) string {
	if tone != "" {
		return tone
	}
	return fallback
}
