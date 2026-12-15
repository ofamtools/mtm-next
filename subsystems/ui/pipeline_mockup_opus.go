package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type opusBuilder struct {
	id, focusID string
	data        pipelineWorkspaceData
	claimed     map[int]bool
}

var opusScreenSegments = map[string][2]string{
	"runs": {"Live", "Completed"}, "qa": {"One at a time", "Show all"},
	"ideas": {"3-Column Board", "Ideas · Refiner · Tasks"},
	"kits":  {"4-Level Cascade", "Override Matrix"}, "playground": {"4-Level Cascade", "Override Matrix"},
}

func buildPipelineMockupOpus(in values.ViewInput) (ochazukeui.ViewNode, error) {
	b := &opusBuilder{id: nodeID(in, "mockup-opus"), data: decodePipelineWorkspace(in), claimed: map[int]bool{}}
	actions := b.claimWhere(func(it pipelineWorkspaceItem) bool {
		return (strings.EqualFold(it.ItemKind, "action") || strings.EqualFold(it.ItemKind, "button")) && !(b.data.Screen == "ideas" && opusIsIdeasRefiner(it))
	})
	metrics := b.claimWhere(func(it pipelineWorkspaceItem) bool { return opusHasAny(it.ItemKind, "metric", "kpi") })
	children := b.workbenchHeader(actions, metrics)
	bodies := map[string]func() []ochazukeui.ViewNode{
		"runs": b.runsBody, "ideas": b.ideasBody, "qa": b.qaBody, "kits": b.cascadeBody, "playground": b.cascadeBody,
	}
	if fn, ok := bodies[b.data.Screen]; ok {
		children = append(children, fn()...)
	} else {
		children = append(children, b.groupedCardsBody(b.id)...)
	}
	if leftover := b.claimWhere(nil); len(leftover) > 0 {
		children = append(children, opusCard(b.id+"/more", fmt.Sprintf("Additional Items (%d)", len(leftover)), "accent", "", b.renderItems(b.id+"/more", leftover, "auto")))
	}
	return pipelineScrollRoot(b.id, children, b.focusID, b.data, "mockup_opus", in), nil
}

func (b *opusBuilder) claimWhere(fn func(pipelineWorkspaceItem) bool) (out []pipelineWorkspaceItem) {
	for _, it := range b.data.Items {
		if !b.claimed[it.NavIndex] && (fn == nil || fn(it)) {
			b.claimed[it.NavIndex] = true
			out = append(out, it)
		}
	}
	return out
}
func (b *opusBuilder) claimMatch(terms ...string) []pipelineWorkspaceItem {
	return b.claimWhere(func(it pipelineWorkspaceItem) bool {
		return opusHasAny(it.ItemKind, terms...) || opusHasAny(it.Section, terms...)
	})
}
func (b *opusBuilder) track(prefix string, it pipelineWorkspaceItem) (string, bool) {
	iid := fmt.Sprintf("%s/item/%d", prefix, it.NavIndex)
	if b.data.isFocused(it) {
		b.focusID = iid
		return iid, true
	}
	return iid, false
}

func (b *opusBuilder) workbenchHeader(actions, metrics []pipelineWorkspaceItem) []ochazukeui.ViewNode {
	seg := opusScreenSegments[b.data.Screen]
	if seg[0] == "" {
		seg = [2]string{"Master", "Detail"}
	}
	nodes := []ochazukeui.ViewNode{pipelineTextLine(b.id+"/header", []ochazukeui.InlineRun{
		opusBadge("BLUEPRINTS", "accent"), {Text: " · ", Tone: "muted"}, {Text: b.data.ScreenTitle, Tone: "title"},
		{Text: "   ", Tone: "muted"}, opusBadge(seg[0], "accent"), {Text: " | ", Tone: "muted"}, opusBadge(seg[1], "badge.off"),
	})}
	if b.data.ScreenSubtitle != "" {
		nodes = append(nodes, opusText(b.id+"/subtitle", b.data.ScreenSubtitle, "muted"))
	}
	bar, hasAsk := make([]ochazukeui.ViewNode, 0, len(actions)+1), false
	for _, it := range actions {
		hasAsk = hasAsk || opusHasAny(it.Title, "ask agent")
		bid, focused := b.track(b.id+"/actions", it)
		btn := pipelineButtonNode(bid, it.Title, opusFallback(it.BadgeTone, "accent"), focused, pipelineItemActionHint(it))
		btn.Box.FixedW = opusRunesWidth(btn.Props["text"])
		bar = append(bar, btn)
	}
	if !hasAsk {
		ask := pipelineButtonNode(b.id+"/ask-agent", "💬 Ask Agent", "info", false, ochazukeui.ActionHint{})
		ask.Focusable, ask.Box.FixedW = false, opusRunesWidth(ask.Props["text"])
		bar = append(bar, ask)
	}
	nodes = append(nodes, ochazukeui.ViewNode{ID: b.id + "/actions", Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1}, Children: bar})
	if len(metrics) > 0 {
		cells := make([]ochazukeui.ViewNode, len(metrics))
		for i, it := range metrics {
			mid, focused := b.track(b.id+"/metrics", it)
			cells[i] = pipelineLinkNode(mid, strings.TrimSpace("◈ "+it.Title+" "+opusFallback(it.Badge, it.Meta)), opusFallback(it.BadgeTone, "info"), focused, pipelineItemActionHint(it))
			cells[i].Box.FixedW = opusRunesWidth(cells[i].Props["text"])
		}
		return append(nodes, ochazukeui.ViewNode{ID: b.id + "/metrics", Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{FixedH: 1}, Children: cells})
	}
	checked, badged := 0, 0
	for _, it := range b.data.Items {
		checked, badged = checked+opusBoolInt(it.Checked), badged+opusBoolInt(it.Badge != "")
	}
	return append(nodes, opusText(b.id+"/metrics", fmt.Sprintf("Items %d  ·  Badged %d  ·  Checked %d", len(b.data.Items), badged, checked), "info"))
}

func (b *opusBuilder) runsBody() []ochazukeui.ViewNode {
	conflicts, questions := b.claimMatch("conflict", "file-touch"), b.claimMatch("question", "walkthrough", "concern", "note")
	runs := b.claimWhere(func(it pipelineWorkspaceItem) bool {
		return strings.EqualFold(it.ItemKind, "run") || (!strings.EqualFold(it.ItemKind, "link") && (opusHasAny(it.Section, "pipeline runs", "live runs", "completed runs") || it.Stepper != ""))
	})
	if len(runs) == 0 {
		runs = b.claimWhere(func(it pipelineWorkspaceItem) bool { return !strings.EqualFold(it.ItemKind, "link") })
	}
	out := make([]ochazukeui.ViewNode, 0, len(runs)+2)
	for _, it := range runs {
		out = append(out, b.runPanel(it))
	}
	cCard := opusCard(b.id+"/runs/conflicts", fmt.Sprintf("Branch File-Touch Conflicts (%d)", len(conflicts)), "accent", "✓ Safe to Merge — no overlapping files.", b.renderItems(b.id+"/runs/conflicts", conflicts, "auto"))
	qCard := opusCard(b.id+"/runs/questions", fmt.Sprintf("Agent Questions & Walkthrough (%d)", len(questions)), "accent", "No open agent questions or walkthrough concerns.", b.renderItems(b.id+"/runs/questions", questions, "auto"))
	out = append(out, opusColumns(b.id+"/runs/sub", []ochazukeui.ViewNode{cCard, qCard}, b.data.Width, 72))
	return append(out, b.groupedCardsBody(b.id+"/runs/extra")...)
}

func (b *opusBuilder) runPanel(it pipelineWorkspaceItem) ochazukeui.ViewNode {
	rid, focused := b.track(b.id+"/runs", it)
	cardTone := opusFallback(it.BadgeTone, "accent")
	if focused {
		cardTone = "focus"
	}
	headRuns := opusTitleRuns(it, focused, "title")
	if it.SecondaryBadge != "" {
		headRuns = append(headRuns, ochazukeui.InlineRun{Text: " "}, opusBadge(it.SecondaryBadge, "info"))
	}
	status := opusFallback(it.Badge, "running")
	if it.HasCheck {
		status += map[bool]string{true: " · ☑ QA Required", false: " · ☐ QA Optional"}[it.Checked]
	}
	cols := []ochazukeui.ViewNode{
		opusMetaCol(rid+"/meta", "Branch / Meta", opusFallback(it.Meta, it.Subtitle, "main"), "info", 1),
		opusMetaCol(rid+"/status", "Status / QA", status, opusFallback(it.BadgeTone, "accent"), 1),
		opusMetaCol(rid+"/stepper", "Progress Stepper", opusFallback(it.Stepper, it.Detail, "Spec ✓ → Impl ● → Gate · → QA"), "success", 2),
	}
	kids := []ochazukeui.ViewNode{pipelineTextLine(rid+"/head", headRuns), opusColumns(rid+"/grid", cols, b.data.Width, 72)}
	if it.Detail != "" && it.Stepper != "" {
		kids = append(kids, opusText(rid+"/detail", "  "+it.Detail, "muted"))
	}
	card := opusCard(rid, "Run · "+it.Title, cardTone, "", kids)
	card.Focusable, card.Facts = true, map[string]any{"navIndex": it.NavIndex, "focused": focused, "panel": "run"}
	return opusWithAction(card, it)
}

func (b *opusBuilder) ideasBody() []ochazukeui.ViewNode {
	refiner, tasks := b.claimWhere(opusIsIdeasRefiner), b.claimMatch("task")
	rough := b.claimWhere(func(it pipelineWorkspaceItem) bool {
		return opusHasAny(it.ItemKind, "idea", "concept") || opusHasAny(it.Section, "idea", "rough") || it.HasCheck
	})
	tasks = append(tasks, b.claimWhere(nil)...)
	c1 := opusCard(b.id+"/ideas/rough", fmt.Sprintf("1 · Rough Ideas (%d)", len(rough)), "accent", "No rough ideas queued.", b.renderItems(b.id+"/ideas/c1", rough, "check"))
	c2 := opusCard(b.id+"/ideas/refiner", fmt.Sprintf("2 · Refiner Actions (%d)", len(refiner)), "info", "Select ideas, then Refine into task drafts.", b.renderItems(b.id+"/ideas/c2", refiner, "refiner"))
	c3 := opusCard(b.id+"/ideas/tasks", fmt.Sprintf("3 · Active Tasks (%d)", len(tasks)), "success", "No active tasks ready yet.", b.renderItems(b.id+"/ideas/c3", tasks, "auto"))
	return []ochazukeui.ViewNode{opusColumns(b.id+"/ideas/board", []ochazukeui.ViewNode{c1, c2, c3}, b.data.Width, 84)}
}

func (b *opusBuilder) qaBody() []ochazukeui.ViewNode {
	punch, checks := b.claimMatch("punch", "fail"), b.claimWhere(nil)
	passed, failed := 0, 0
	var active *pipelineWorkspaceItem
	for i := range checks {
		it := &checks[i]
		if active == nil || b.data.isFocused(*it) {
			active = it
		}
		passed += opusBoolInt(it.Checked || opusHasAny(it.Badge, "pass"))
		failed += opusBoolInt(!(it.Checked || opusHasAny(it.Badge, "pass")) && (opusHasAny(it.Badge, "fail") || it.BadgeTone == "danger"))
	}
	var detailKids []ochazukeui.ViewNode
	if active != nil {
		detailKids = []ochazukeui.ViewNode{
			pipelineTextLine(b.id+"/qa/preview/title", []ochazukeui.InlineRun{{Text: active.Title + "  ", Tone: "title"}, opusBadge(opusFallback(active.Badge, "pending"), opusFallback(active.BadgeTone, "info"))}),
			opusText(b.id+"/qa/preview/scope", "How / Scope: "+opusFallback(active.Subtitle, active.Meta, "Run trial build and verify path"), "text"),
			opusText(b.id+"/qa/preview/detail", "Expected:    "+opusFallback(active.Detail, "Passes cleanly with zero regressions."), "info"),
		}
	}
	left := opusCard(b.id+"/qa/rail", fmt.Sprintf("QA Checklist Rail (%d)", len(checks)), "accent", "No QA checklist items.", b.renderItems(b.id+"/qa/rail", checks, "qa"))
	right := opusCard(b.id+"/qa/detail", "Focused Detail Preview", "info", "Select a QA check from the rail to inspect details.", detailKids)
	left.Box.Flex, right.Box.Flex = 2, 3
	punchKids := append([]ochazukeui.ViewNode{pipelineTextLine(b.id+"/qa/punch/summary", []ochazukeui.InlineRun{
		{Text: fmt.Sprintf("Progress: %d passed · %d failed · %d remaining  ", passed, failed, max(0, len(checks)-passed-failed)), Tone: "text"},
		opusBadge("One at a time | Show all", "badge.off"),
	})}, b.renderItems(b.id+"/qa/punch", punch, "auto")...)
	if len(punch) == 0 && failed == 0 {
		punchKids = append(punchKids, opusText(b.id+"/qa/punch/clean", "No failures recorded on Punch List.", "success"))
	}
	return []ochazukeui.ViewNode{opusColumns(b.id+"/qa/split", []ochazukeui.ViewNode{left, right}, b.data.Width, 72), opusCard(b.id+"/qa/punch", fmt.Sprintf("Punch List Summary (%d)", len(punch)+failed), "warning", "", punchKids)}
}

func (b *opusBuilder) cascadeBody() []ochazukeui.ViewNode {
	cascade := b.claimMatch("cascade", "override", "level", "matrix")
	rows := []ochazukeui.ViewNode{opusCascadeRow(b.id+"/cascade/head", "Setting", [4]string{"Phase Default", "Pipeline", "Blueprint", "Run Override ✓"}, -1, false)}
	for _, it := range cascade {
		cid, focused := b.track(b.id+"/cascade", it)
		vals, win := opusCascadeLevels(it)
		rows = append(rows, opusWithAction(opusCascadeRow(cid, it.Title, vals, win, focused), it))
	}
	if len(cascade) == 0 {
		rows = append(rows,
			opusCascadeRow(b.id+"/cascade/sample-model", "Model", [4]string{"default", "inherit", "claude-opus-5-5", "run-pin ✓"}, 3, false),
			opusCascadeRow(b.id+"/cascade/sample-qa", "QA Gate", [4]string{"inherit", "required", "required ✓", "—"}, 2, false),
		)
	}
	return append([]ochazukeui.ViewNode{opusCard(b.id+"/cascade", "4-Level Override Cascade Matrix", "accent", "", rows)}, b.groupedCardsBody(b.id+"/cascade/rest")...)
}

func (b *opusBuilder) groupedCardsBody(prefix string) []ochazukeui.ViewNode {
	var cards []ochazukeui.ViewNode
	for i, g := range b.data.bodySections("action", "button", "metric", "kpi") {
		items := b.claimWhere(func(it pipelineWorkspaceItem) bool { return opusFallback(it.Section, "Items") == g.Name })
		if len(items) > 0 {
			secID := fmt.Sprintf("%s/sec/%d", prefix, i)
			cards = append(cards, opusCard(secID, fmt.Sprintf("%s (%d)", g.Name, len(items)), "accent", "", b.renderItems(secID, items, "auto")))
		}
	}
	if len(cards) == 0 {
		return nil
	}
	out := []ochazukeui.ViewNode{opusText(prefix+"/summary", fmt.Sprintf("Summary · %d group(s) · ↑/↓ + Enter to toggle checks or follow inline links", len(cards)), "accent")}
	for i := 0; i < len(cards); i += 2 {
		out = append(out, opusColumns(fmt.Sprintf("%s/pair/%d", prefix, i/2), cards[i:min(i+2, len(cards))], b.data.Width, 72))
	}
	return out
}

func (b *opusBuilder) renderItems(prefix string, items []pipelineWorkspaceItem, mode string) []ochazukeui.ViewNode {
	kids := make([]ochazukeui.ViewNode, len(items))
	for i, it := range items {
		iid, focused := b.track(prefix, it)
		switch {
		case mode == "check" || it.HasCheck || (mode == "qa" && opusHasAny(it.ItemKind, "qa", "check")):
			kids[i] = pipelineCheckNode(iid, it.Title, it.Checked, focused, it.Badge, it.BadgeTone, pipelineItemActionHint(it))
		case mode == "refiner" && opusHasAny(it.ItemKind, "action", "button", "refiner"):
			kids[i] = pipelineButtonNode(iid, it.Title, opusFallback(it.BadgeTone, "accent"), focused, pipelineItemActionHint(it))
		case strings.EqualFold(it.ItemKind, "link"):
			kids[i] = pipelineLinkNode(iid, it.Title, opusFallback(it.BadgeTone, "accent"), focused, pipelineItemActionHint(it))
		default:
			kids[i] = opusItemRow(iid, it, focused)
		}
	}
	return kids
}

func opusIsIdeasRefiner(it pipelineWorkspaceItem) bool {
	return opusHasAny(it.ItemKind, "refiner", "preview", "draft") || opusHasAny(it.Section, "refin", "preview", "draft") ||
		(opusHasAny(it.ItemKind, "action", "button") && opusHasAny(it.Title, "refine", "approve", "split"))
}

func opusCascadeLevels(it pipelineWorkspaceItem) (vals [4]string, winner int) {
	parts := strings.Split(strings.ReplaceAll(opusFallback(it.Meta, it.Detail), "→", "|"), "|")
	if len(parts) >= 4 {
		vals = [4]string{strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2]), strings.TrimSpace(parts[3])}
	} else {
		vals = [4]string{opusFallback(it.Subtitle, "default"), opusFallback(it.SecondaryBadge, "inherit"), opusFallback(it.Meta, "inherit"), opusFallback(it.Badge, it.Detail, "—")}
	}
	for i := 3; i >= 0; i-- {
		if v := strings.ToLower(strings.TrimSpace(vals[i])); v != "" && v != "—" && v != "-" && v != "inherit" {
			winner = i
			break
		}
	}
	if !strings.Contains(vals[winner], "✓") {
		vals[winner] += " ✓"
	}
	return vals, winner
}

func opusCascadeRow(id, setting string, levels [4]string, winner int, focused bool) ochazukeui.ViewNode {
	cols, tones := [5]string{setting, levels[0], levels[1], levels[2], levels[3]}, [5]string{"title", "muted", "info", "accent", "success"}
	if winner < 0 {
		tones[0] = "muted"
	} else {
		tones[winner+1] = "success"
	}
	cells := make([]ochazukeui.ViewNode, 5)
	for i, text := range cols {
		tone, bg := tones[i], ""
		if focused {
			tone, bg = "focus.fg", "focus.bg"
			if i == 0 {
				text = "▸ " + text
			}
		}
		cells[i] = ochazukeui.ViewNode{ID: fmt.Sprintf("%s/c%d", id, i), Kind: ochazukeui.KindText, Tone: tone, Box: layout.Constraints{FixedH: 1, Flex: 2}, Props: map[string]any{"text": text, "runs": []ochazukeui.InlineRun{{Text: text, Tone: tone, Bg: bg}}}}
	}
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindHStack, Gap: 1, Focusable: winner >= 0, Box: layout.Constraints{FixedH: 1}, Children: cells, Facts: map[string]any{"cascadeWinner": winner, "focused": focused}}
}
func opusTitleRuns(it pipelineWorkspaceItem, focused bool, baseTone string) []ochazukeui.InlineRun {
	prefix, tone, bg := "  ", baseTone, ""
	if focused {
		prefix, tone, bg = "▸ ", "focus.fg", "focus.bg"
	}
	runs := []ochazukeui.InlineRun{{Text: prefix + it.Title, Tone: tone, Bg: bg}}
	if it.Badge != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: "  ", Bg: bg}, opusBadge(it.Badge, opusFallback(it.BadgeTone, "badge.off")))
	}
	return runs
}
func opusItemRow(id string, it pipelineWorkspaceItem, focused bool) ochazukeui.ViewNode {
	runs, tone, bg, muted, acc := opusTitleRuns(it, focused, "text"), "text", "", "muted", "accent"
	if focused {
		tone, bg, muted, acc = "focus.fg", "focus.bg", "focus.fg", "focus.fg"
	}
	if meta := opusFallback(it.Meta, it.Subtitle); meta != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: "  " + meta, Tone: muted, Bg: bg})
	}
	if it.Verb != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: "  ↗", Tone: acc, Bg: bg})
	}
	n := pipelineTextLine(id, runs)
	n.Focusable, n.Tone, n.Facts = true, tone, map[string]any{"navIndex": it.NavIndex, "focused": focused}
	return opusWithAction(n, it)
}
func opusMetaCol(id, label, value, tone string, flex int) ochazukeui.ViewNode {
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: flex, FixedH: 2}, Children: []ochazukeui.ViewNode{opusText(id+"/lbl", label, "muted"), opusText(id+"/val", value, tone)}}
}
func opusCard(id, title, tone, emptyMsg string, kids []ochazukeui.ViewNode) ochazukeui.ViewNode {
	if len(kids) == 0 && emptyMsg != "" {
		kids = []ochazukeui.ViewNode{opusText(id+"/empty", emptyMsg, "muted")}
	}
	h := 0
	for _, ch := range kids {
		h += max(1, ch.Box.FixedH)
	}
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindCard, Title: title, Tone: tone, Border: true, Box: layout.Constraints{FixedH: max(1, h) + 2}, Children: kids}
}
func opusColumns(id string, cols []ochazukeui.ViewNode, width, minWide int) ochazukeui.ViewNode {
	if len(cols) == 1 {
		return cols[0]
	}
	maxH, totalH := 1, len(cols)-1
	for i := range cols {
		cols[i].Box.FixedH = max(1, cols[i].Box.FixedH)
		maxH, totalH = max(maxH, cols[i].Box.FixedH), totalH+cols[i].Box.FixedH
	}
	kind, boxH := ochazukeui.KindVStack, max(1, totalH)
	if width >= minWide {
		kind, boxH = ochazukeui.KindHStack, maxH
	}
	for i := range cols {
		if width >= minWide {
			cols[i].Box.FixedH, cols[i].Box.Flex = maxH, max(1, cols[i].Box.Flex)
		} else {
			cols[i].Box.Flex = 0
		}
	}
	return ochazukeui.ViewNode{ID: id, Kind: kind, Gap: 1, Box: layout.Constraints{FixedH: boxH}, Children: cols}
}
func opusWithAction(n ochazukeui.ViewNode, it pipelineWorkspaceItem) ochazukeui.ViewNode {
	if hint := pipelineItemActionHint(it); hint.Command != "" {
		n.Actions = []ochazukeui.ActionHint{hint}
	}
	return n
}

func opusBadge(label, tone string) ochazukeui.InlineRun {
	return ochazukeui.InlineRun{Kind: "badge", Label: " " + label + " ", Tone: tone}
}
func opusText(id, text, tone string) ochazukeui.ViewNode {
	return pipelineTextLine(id, []ochazukeui.InlineRun{{Text: text, Tone: tone}})
}
func opusHasAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(strings.ToLower(s), sub) {
			return true
		}
	}
	return false
}
func opusFallback(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
func opusRunesWidth(v any) int {
	s, _ := v.(string)
	return max(1, len([]rune(s))+strings.Count(s, "💬"))
}
func opusBoolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
