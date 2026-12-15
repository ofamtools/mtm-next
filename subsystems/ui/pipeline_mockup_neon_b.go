package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

var neonBStageReplacer = strings.NewReplacer(
	"──▶", "\n", "-->", "\n", "->", "\n", "→", "\n", "|", "\n", "›", "\n", ",", "\n",
)

// buildPipelineMockupNeonB renders the Neon B ("Runbooks") visual-studio view:
// mission header with inline telemetry pills, action strip, live focused-item
// inspector card, boxed flow-canvas chains, QA Merge Gate + stepper, 3-step
// Ideas wizard, and studio accordion sections.
func buildPipelineMockupNeonB(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "mockup_neon_b")
	data := decodePipelineWorkspace(in)
	runs, conflicts, qaItems := neonBStats(data)

	children, focusID := neonBHeaderNodes(id, data, runs, len(qaItems), conflicts)
	var focusedItem pipelineWorkspaceItem
	hasFocused := len(data.Items) > 0
	if hasFocused {
		idx := max(0, min(data.Cursor, len(data.Items)-1))
		focusedItem = data.Items[idx]
		children = append(children, neonBInspectorCard(id+"/inspector", focusedItem))
	}
	if data.Screen == "qa" {
		children = append(children, neonBMergeGateBanner(id+"/merge-gate", qaItems, conflicts))
		if stepper, ok := neonBQAStepperBar(id+"/qa-stepper", data, qaItems); ok {
			children = append(children, stepper)
		}
	} else if data.Screen == "ideas" {
		children = append(children, neonBIdeasWizardHeader(id+"/ideas-wizard", focusedItem, hasFocused))
	}
	qaIndexByNav := make(map[int]int, len(qaItems))
	for i, item := range qaItems {
		qaIndexByNav[item.NavIndex] = i
	}
	for secIdx, sec := range data.bodySections("kpi", "action", "button") {
		hdr := pipelineTextLine(fmt.Sprintf("%s/section/%d", id, secIdx), []ochazukeui.InlineRun{{Text: fmt.Sprintf("▾ %s (%d)", strings.ToUpper(sec.Name), len(sec.Items)), Tone: "accent"}})
		hdr.Facts = map[string]any{"accordion": true, "section": sec.Name, "count": len(sec.Items)}
		children = append(children, hdr)
		for _, item := range sec.Items {
			itemID, focused := fmt.Sprintf("%s/item/%d", id, item.NavIndex), data.isFocused(item)
			focusID = neonBIf(focused, itemID, focusID)
			children = append(children, neonBBodyItemNodes(itemID, item, focused, data.Screen, qaIndexByNav, len(qaItems))...)
		}
	}
	return pipelineScrollRoot(id, children, focusID, data, "mockup_neon_b", in), nil
}

func neonBHeaderNodes(id string, data pipelineWorkspaceData, runs, qa, conflicts int) ([]ochazukeui.ViewNode, string) {
	title := pipelineTextLine(id+"/header", []ochazukeui.InlineRun{
		{Text: "✦ ", Tone: "warning"}, {Text: "RUNBOOKS STUDIO", Tone: "accent"},
		{Text: " · ", Tone: "muted"}, {Text: data.ScreenTitle, Tone: "title"},
	})
	title.Facts = map[string]any{"studioHeader": true, "screen": data.Screen}
	nodes := []ochazukeui.ViewNode{title}
	if data.ScreenSubtitle != "" {
		nodes = append(nodes, pipelineTextLine(id+"/subtitle", []ochazukeui.InlineRun{{Text: data.ScreenSubtitle, Tone: "muted"}}))
	}
	telemetry := pipelineTextLine(id+"/telemetry", []ochazukeui.InlineRun{
		{Kind: "badge", Label: fmt.Sprintf(" ● %d Runs ", runs), Tone: neonBIf(runs > 0, "accent", "muted")},
		{Text: " · ", Tone: "muted"},
		{Kind: "badge", Label: fmt.Sprintf(" ✈ %d QA ", qa), Tone: neonBIf(qa > 0, "info", "muted")},
		{Text: " · ", Tone: "muted"},
		{Kind: "badge", Label: fmt.Sprintf(" ⚠ %d Conflicts ", conflicts), Tone: neonBIf(conflicts > 0, "warning", "success")},
	})
	telemetry.Facts = map[string]any{"telemetryBar": true, "runs": runs, "qa": qa, "conflicts": conflicts}
	nodes = append(nodes, telemetry)
	focusID := ""
	for _, s := range []struct {
		suffix string
		items  []pipelineWorkspaceItem
		asKPI  bool
	}{{"/kpis", data.byKinds("kpi"), true}, {"/actions", data.byKinds("action", "button"), false}} {
		rows, foc := neonBInlineStrip(id+s.suffix, data, s.items, s.asKPI)
		nodes, focusID = append(nodes, rows...), neonBOr(foc, focusID)
	}
	return nodes, focusID
}

func neonBInlineStrip(baseID string, data pipelineWorkspaceData, items []pipelineWorkspaceItem, asKPI bool) ([]ochazukeui.ViewNode, string) {
	if len(items) == 0 {
		return nil, ""
	}
	limit, used, focusID := max(60, data.Width), 0, ""
	var rows, cur []ochazukeui.ViewNode
	for _, item := range items {
		itemID, focused := fmt.Sprintf("%s/item/%d", baseID, item.NavIndex), data.isFocused(item)
		focusID = neonBIf(focused, itemID, focusID)
		label, tone := item.Title, item.BadgeTone
		if asKPI {
			label, tone = neonBIf(item.Badge != "", label+": "+item.Badge, label), neonBOr(tone, "info")
		}
		btn := pipelineButtonNode(itemID, label, tone, focused, pipelineItemActionHint(item))
		text, _ := btn.Props["text"].(string)
		w := max(1, len([]rune(text)))
		btn.Box = layout.Constraints{FixedH: 1, FixedW: w}
		if len(cur) > 0 && used+1+w > limit {
			rows, cur, used = append(rows, ochazukeui.ViewNode{ID: fmt.Sprintf("%s/row/%d", baseID, len(rows)), Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1}, Children: cur}), nil, 0
		}
		used += w + min(1, len(cur))
		cur = append(cur, btn)
	}
	if len(cur) > 0 {
		rows = append(rows, ochazukeui.ViewNode{ID: fmt.Sprintf("%s/row/%d", baseID, len(rows)), Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1}, Children: cur})
	}
	return rows, focusID
}

func neonBInspectorCard(id string, item pipelineWorkspaceItem) ochazukeui.ViewNode {
	var body []ochazukeui.ViewNode
	hintText, hintTone := "j/k move · Enter open", "muted"
	if item.Verb != "" {
		hintText, hintTone = fmt.Sprintf("%s → %s", neonBIf(item.HasCheck, "Enter/Space", "Enter"), item.Verb), "accent"
	}
	for _, kv := range [][4]string{
		{"subtitle", "Summary", item.Subtitle, "text"},
		{"meta", "Meta", item.Meta, "info"},
		{"detail", "Detail", item.Detail, "text"},
		{"hint", "Action", hintText, hintTone},
	} {
		if kv[0] == "detail" && item.Stepper != "" {
			body = append(body, neonBFlowCanvasLine(id+"/flow", item.Stepper, true, false))
		}
		if kv[2] != "" {
			body = append(body, pipelineTextLine(id+"/"+kv[0], []ochazukeui.InlineRun{{Text: kv[1] + ": ", Tone: "muted"}, {Text: kv[2], Tone: kv[3]}}))
		}
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindCard, Title: "INSPECTOR · " + item.Title,
		Tone: "accent", Border: true, Badges: neonBItemBadges(item), Children: body,
		Facts: map[string]any{"inspector": true, "targetID": item.ID, "targetNavIndex": item.NavIndex, "targetTitle": item.Title, "verb": item.Verb},
	}
}

func neonBMergeGateBanner(id string, qaItems []pipelineWorkspaceItem, conflicts int) ochazukeui.ViewNode {
	passed, total := 0, len(qaItems)
	for _, item := range qaItems {
		if neonBQAPassed(item) {
			passed++
		}
	}
	unlocked := total > 0 && passed == total && conflicts == 0
	badge, tone := neonBIf(unlocked, "🚀 Unlocked", "🔒 Locked"), neonBIf(unlocked, "success", "warning")
	summary := fmt.Sprintf("Complete %d remaining QA step(s) to unlock Merge & Release.", max(0, total-passed))
	switch {
	case total == 0:
		summary = "Add or run QA verification steps to arm the Merge & Release Gate."
	case unlocked:
		summary = "All QA steps verified and branch matrix clean. Ready for Merge & Release."
	case conflicts > 0 && passed == total:
		summary = fmt.Sprintf("Resolve %d branch conflict(s) to unlock Merge & Release.", conflicts)
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindCard, Title: "Merge & Release Gate", Tone: tone, Border: true,
		Badges:   []ochazukeui.Badge{{Text: badge, Tone: tone}, {Text: fmt.Sprintf("QA %d/%d", passed, total), Tone: tone}},
		Children: []ochazukeui.ViewNode{pipelineTextLine(id+"/status", []ochazukeui.InlineRun{{Kind: "badge", Label: " " + badge + " ", Tone: tone}, {Text: "  " + summary, Tone: "text"}})},
		Facts:    map[string]any{"mergeGate": true, "unlocked": unlocked, "passed": passed, "total": total, "conflicts": conflicts},
	}
}

func neonBQAStepperBar(id string, data pipelineWorkspaceData, qaItems []pipelineWorkspaceItem) (ochazukeui.ViewNode, bool) {
	if len(qaItems) == 0 {
		return ochazukeui.ViewNode{}, false
	}
	activeIdx, foundFocus := -1, false
	for i, item := range qaItems {
		if data.isFocused(item) {
			activeIdx, foundFocus = i, true
			break
		}
		if activeIdx < 0 && !neonBQAPassed(item) {
			activeIdx = i
		}
	}
	activeIdx = max(0, activeIdx)
	runs := make([]ochazukeui.InlineRun, 0, len(qaItems)*2)
	for i, item := range qaItems {
		if i > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: " ──▶ ", Tone: "muted"})
		}
		label, tone, bg := fmt.Sprintf(" Step %d of %d ", i+1, len(qaItems)), "muted", ""
		if i == activeIdx {
			label = fmt.Sprintf(" ● Step %d of %d: %s ", i+1, len(qaItems), item.Title)
			tone, bg = neonBIf(foundFocus, "focus.fg", "accent"), neonBIf(foundFocus, "focus.bg", "")
		} else if neonBQAPassed(item) {
			label, tone = fmt.Sprintf(" ✓ Step %d ", i+1), "success"
		}
		runs = append(runs, ochazukeui.InlineRun{Kind: "badge", Label: label, Tone: tone, Bg: bg})
	}
	node := pipelineTextLine(id, runs)
	node.Facts = map[string]any{"qaStepper": true, "currentStep": activeIdx + 1, "totalSteps": len(qaItems)}
	return node, true
}

func neonBIdeasWizardHeader(id string, focused pipelineWorkspaceItem, hasFocused bool) ochazukeui.ViewNode {
	activeStep := 1
	if hasFocused {
		kind, sec := strings.ToLower(focused.ItemKind), strings.ToLower(focused.Section)
		if kind == "task" || kind == "run" || strings.Contains(sec, "kick") || strings.Contains(sec, "task") {
			activeStep = 3
		} else if kind == "refined_task" || kind == "diff" || strings.Contains(sec, "refin") || strings.Contains(sec, "diff") {
			activeStep = 2
		}
	}
	steps := []string{"① Select Ideas", "② Review Refined Diff", "③ Kick Off Runs"}
	runs := make([]ochazukeui.InlineRun, 0, len(steps)*2)
	for i, label := range steps {
		if i > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: "  ──▶  ", Tone: "muted"})
		}
		tone := neonBIf(i+1 == activeStep, "accent", neonBIf(i+1 < activeStep, "success", "muted"))
		runs = append(runs, ochazukeui.InlineRun{Kind: "badge", Label: " " + label + " ", Tone: tone})
	}
	node := pipelineTextLine(id, runs)
	node.Facts = map[string]any{"ideasWizard": true, "activeStep": activeStep}
	return node
}

func neonBBodyItemNodes(itemID string, item pipelineWorkspaceItem, focused bool, screen string, qaIndexByNav map[int]int, qaTotal int) []ochazukeui.ViewNode {
	if neonBIsFlowItem(item) {
		return []ochazukeui.ViewNode{neonBFlowCanvasCard(itemID, item, focused)}
	}
	overridden, action := neonBHasOverride(item), pipelineItemActionHint(item)
	var main ochazukeui.ViewNode
	if item.HasCheck || item.ItemKind == "idea" || isNeonBQAKind(item.ItemKind) {
		label, badge, badgeTone := item.Title, item.Badge, item.BadgeTone
		if idx, ok := qaIndexByNav[item.NavIndex]; screen == "qa" && ok {
			label = fmt.Sprintf("Step %d of %d · %s", idx+1, qaTotal, item.Title)
		}
		if overridden && !neonBContainsOverride(badge) {
			badge, badgeTone = "✦ Overridden", "warning"
		}
		main = pipelineCheckNode(itemID, label, item.Checked, focused, badge, badgeTone, action)
	} else {
		tone := neonBIf(item.ItemKind == "conflict", "warning", neonBOr(item.BadgeTone, "accent"))
		label := neonBIf(item.ItemKind == "conflict", "⚠ "+item.Title, item.Title)
		label += neonBIf(item.Badge != "", "  ["+item.Badge+"]", "")
		if overridden && !neonBContainsOverride(item.Badge) {
			label, tone = label+"  [✦ Overridden]", neonBIf(tone == "accent", "warning", tone)
		}
		main = pipelineLinkNode(itemID, label, tone, focused, action)
	}
	if sub, ok := neonBMetaNode(itemID+"/meta", "    ", item); ok {
		return []ochazukeui.ViewNode{main, sub}
	}
	return []ochazukeui.ViewNode{main}
}

func neonBFlowCanvasCard(itemID string, item pipelineWorkspaceItem, focused bool) ochazukeui.ViewNode {
	overridden := neonBHasOverride(item)
	cardTone := neonBOr(item.BadgeTone, neonBIf(overridden, "warning", "accent"))
	prefix, titleTone, titleBg := "  ", "title", ""
	if focused {
		cardTone, prefix, titleTone, titleBg = "focus", "▸ ", "focus.fg", "focus.bg"
	}
	badges := neonBItemBadges(item)
	headerRuns := []ochazukeui.InlineRun{{Text: prefix + item.Title, Tone: titleTone, Bg: titleBg}}
	for _, b := range badges {
		headerRuns = append(headerRuns, ochazukeui.InlineRun{Text: " ", Bg: titleBg}, ochazukeui.InlineRun{Kind: "badge", Label: " " + b.Text + " ", Tone: b.Tone})
	}
	kids := []ochazukeui.ViewNode{
		pipelineTextLine(itemID+"/title", headerRuns),
		neonBFlowCanvasLine(itemID+"/flow", item.Stepper, focused, true),
	}
	if sub, ok := neonBMetaNode(itemID+"/meta", "  ", item); ok {
		kids = append(kids, sub)
	}
	node := ochazukeui.ViewNode{
		ID: itemID, Kind: ochazukeui.KindCard, Title: item.Title, Tone: cardTone,
		Border: true, Focusable: true, Badges: badges, Children: kids,
		Facts: map[string]any{"flowCanvas": true, "itemKind": item.ItemKind, "navIndex": item.NavIndex, "focused": focused, "overridden": overridden},
	}
	if action := pipelineItemActionHint(item); action.Command != "" {
		node.Actions = []ochazukeui.ActionHint{action}
	}
	return node
}

func neonBFlowCanvasLine(id, stepper string, focused, useDefault bool) ochazukeui.ViewNode {
	var stages []string
	for _, raw := range strings.Split(neonBStageReplacer.Replace(strings.TrimSpace(stepper)), "\n") {
		if s := strings.TrimSpace(raw); s != "" {
			stages = append(stages, s)
		}
	}
	if len(stages) == 0 && useDefault {
		stages = []string{"Spec", "Red-TDD", "● Impl", "✦ Gate", "QA"}
	}
	runs := make([]ochazukeui.InlineRun, 0, len(stages)*2)
	for i, stage := range stages {
		if i > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: " ──▶ ", Tone: "muted"})
		}
		runs = append(runs, ochazukeui.InlineRun{Kind: "badge", Label: "[ " + stage + " ]", Tone: neonBStageTone(stage, focused)})
	}
	node := pipelineTextLine(id, runs)
	node.Facts = map[string]any{"flowChain": true, "stageCount": len(stages)}
	return node
}

func neonBStageTone(stage string, focused bool) string {
	low := strings.ToLower(stage)
	switch {
	case neonBContainsOverride(stage) || strings.Contains(stage, "⚠") || strings.Contains(low, "wait") || strings.Contains(low, "input"):
		return "warning"
	case strings.Contains(stage, "●") || strings.Contains(stage, "▶") || strings.Contains(low, "running") || strings.Contains(low, "active"):
		return "accent"
	case strings.Contains(stage, "✓") || strings.Contains(low, "done") || strings.Contains(low, "pass"):
		return "success"
	case strings.Contains(stage, "✗") || strings.Contains(low, "fail") || strings.Contains(low, "error"):
		return "error"
	default:
		return neonBIf(focused, "text", "muted")
	}
}

func neonBItemBadges(item pipelineWorkspaceItem) []ochazukeui.Badge {
	var badges []ochazukeui.Badge
	hasOv := false
	for i, raw := range []string{item.Badge, item.SecondaryBadge} {
		if raw == "" {
			continue
		}
		isOv := neonBContainsOverride(raw)
		hasOv = hasOv || isOv
		tone := neonBIf(i == 0 && item.BadgeTone != "", item.BadgeTone, neonBIf(isOv, "warning", neonBIf(i == 0, "accent", "muted")))
		badges = append(badges, ochazukeui.Badge{Text: raw, Tone: tone})
	}
	if neonBHasOverride(item) && !hasOv {
		badges = append(badges, ochazukeui.Badge{Text: "✦ Overridden", Tone: "warning"})
	}
	return badges
}

func neonBStats(data pipelineWorkspaceData) (runs, conflicts int, qaItems []pipelineWorkspaceItem) {
	var checks []pipelineWorkspaceItem
	for _, item := range data.Items {
		if item.ItemKind == "run" {
			runs++
		} else if isNeonBQAKind(item.ItemKind) {
			qaItems = append(qaItems, item)
		} else if item.ItemKind == "conflict" && item.ID != "conflicts-clear" && strings.ToLower(item.Badge) != "clear" && item.BadgeTone != "success" {
			conflicts++
		} else if data.Screen == "qa" && item.HasCheck {
			checks = append(checks, item)
		}
	}
	if len(qaItems) == 0 {
		qaItems = checks
	}
	return runs, conflicts, qaItems
}

func neonBMetaNode(id, prefix string, item pipelineWorkspaceItem) (ochazukeui.ViewNode, bool) {
	text := neonBIf(item.Subtitle != "" && item.Meta != "", item.Subtitle+" · "+item.Meta, neonBOr(item.Subtitle, item.Meta))
	if text == "" {
		return ochazukeui.ViewNode{}, false
	}
	return pipelineTextLine(id, []ochazukeui.InlineRun{{Text: prefix + text, Tone: "muted"}}), true
}

func neonBHasOverride(item pipelineWorkspaceItem) bool {
	return neonBContainsOverride(item.Badge + " " + item.SecondaryBadge + " " + item.Stepper + " " + item.Meta + " " + item.Detail)
}
func neonBContainsOverride(s string) bool {
	return strings.Contains(s, "✦") || strings.Contains(strings.ToLower(s), "overrid")
}
func isNeonBQAKind(k string) bool {
	return k == "qa" || k == "qa_step" || k == "qa_item" || k == "checklist"
}
func neonBQAPassed(item pipelineWorkspaceItem) bool {
	low := strings.ToLower(item.Badge)
	return item.Checked || strings.Contains(low, "pass") || strings.Contains(low, "done") || strings.Contains(low, "verified") || strings.Contains(low, "green")
}
func neonBIsFlowItem(item pipelineWorkspaceItem) bool {
	k := item.ItemKind
	return k == "run" || k == "pipeline" || k == "kit" || k == "playground_step" || (!item.HasCheck && item.Stepper != "")
}
func neonBIf(cond bool, yes, no string) string {
	if cond {
		return yes
	}
	return no
}
func neonBOr(val, fallback string) string { return neonBIf(val != "", val, fallback) }
