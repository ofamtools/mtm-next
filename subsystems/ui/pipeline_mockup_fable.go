package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func buildPipelineMockupFable(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "mockup_fable")
	data := decodePipelineWorkspace(in)
	b := &fableBuilder{id: id, data: data, consumed: make(map[int]bool, len(data.Items))}
	b.renderTopbar()
	b.renderKPIStrip()
	if steps, ok := b.numberedSteps(); ok {
		b.renderSteps(steps)
	} else {
		b.renderSummaryList()
	}
	return pipelineScrollRoot(id, b.nodes, b.focusID, data, "mockup_fable", in), nil
}

type fableBuilder struct {
	id       string
	data     pipelineWorkspaceData
	nodes    []ochazukeui.ViewNode
	focusID  string
	consumed map[int]bool
}

type fableStep struct {
	number                                  int
	title, emptyHint, affordance, cmd, mode string
	items                                   []pipelineWorkspaceItem
}

var fableScreenTemplates = map[string][3]fableStep{
	"runs": {
		{1, "Active & Completed Runs", "No runs yet — choose + Launch New Run above.", "", "", "run", nil},
		{2, "Branch File-Touch Conflict Matrix", "No overlapping files across active branches.", "", "", "matrix", nil},
		{3, "Agent Questions & Walkthrough", "No open agent questions or walkthrough concerns.", "", "", "detail", nil},
	},
	"qa": {
		{1, "Launch Trial Build", "Launch an isolated trial build before walking items.", "", "", "detail", nil},
		{2, "Checklist Items", "No checklist items queued for verification.", "", "", "qa_check", nil},
		{3, "Punch List & Merge Decision", "No failed items — Approve & Merge unlocks when all pass.", "", "", "detail", nil},
	},
	"ideas": {
		{1, "Unrefined Ideas", "No unrefined ideas — capture a rough thought to begin.", "", "", "idea_check", nil},
		{2, "Refiner Actions", "Tick ideas above, then refine into grouped or split tasks.", "", "", "detail", nil},
		{3, "Tasks Backlog", "No tasks in backlog yet.", "", "", "detail", nil},
	},
	"design": {
		{1, "Profile Defaults", "Profiles bind a pipeline to default agent, model, and contexts.", "Open Composer →", "pipeline.open_composer", "detail", nil},
		{2, "Phase Flow & Overrides", "Each phase inherits profile defaults unless overridden.", "Open Composer →", "pipeline.open_composer", "flow", nil},
		{3, "Transition Simulation", "Dry-run pass/fail transitions before launching a live run.", "Try in Playground →", "pipeline.open_playground", "detail", nil},
	},
}

func (b *fableBuilder) ruleWidth() int { return min(88, max(32, max(64, b.data.Width-4))) }

func (b *fableBuilder) renderTopbar() {
	b.nodes = append(b.nodes, pipelineTextLine(b.id+"/topbar/title", []ochazukeui.InlineRun{
		{Kind: "badge", Label: " PROFILES ", Tone: "accent"}, {Text: " · ", Tone: "muted"}, {Text: b.data.ScreenTitle, Tone: "title"},
	}))
	if b.data.ScreenSubtitle != "" {
		b.nodes = append(b.nodes, pipelineTextLine(b.id+"/topbar/subtitle", []ochazukeui.InlineRun{{Text: b.data.ScreenSubtitle, Tone: "muted"}}))
	}
	var controls []ochazukeui.ViewNode
	seen := map[string]bool{}
	for _, item := range b.data.Items {
		if !fableIsTopbarItem(item) {
			continue
		}
		b.consumed[item.NavIndex] = true
		lower := strings.ToLower(item.Title)
		seen["back"], seen["ask"], seen["launch"] = seen["back"] || strings.Contains(lower, "back"), seen["ask"] || strings.Contains(lower, "ask"), seen["launch"] || strings.Contains(lower, "launch")
		nid, focused := fmt.Sprintf("%s/item/%d", b.id, item.NavIndex), b.data.isFocused(item)
		if focused {
			b.focusID = nid
		}
		node := fableControlNode(nid, item.Title, item.BadgeTone, item.ItemKind == "button" || strings.Contains(lower, "launch"), focused, pipelineItemActionHint(item))
		node.Facts["navIndex"] = item.NavIndex
		controls = append(controls, node)
	}
	for _, d := range []struct {
		k, l, t, c, hk string
		btn            bool
	}{{"back", "← Back", "muted", "route.back", "esc", false}, {"ask", "Ask Agent", "accent", "ui.ask", "enter", false}, {"launch", "+ Launch New Run", "accent", "pipeline.start", "enter", true}} {
		if !seen[d.k] {
			controls = append(controls, fableControlNode(b.id+"/topbar/"+d.k, d.l, d.t, d.btn, false, ochazukeui.ActionHint{Label: d.l, Key: d.hk, Command: d.c}))
		}
	}
	b.nodes = append(b.nodes,
		ochazukeui.ViewNode{ID: b.id + "/topbar/actions", Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{FixedH: 1}, Children: controls, Facts: map[string]any{"section": "topbar", "mockupView": "mockup_fable"}},
		pipelineTextLine(b.id+"/topbar/rule", []ochazukeui.InlineRun{{Text: strings.Repeat("─", b.ruleWidth()), Tone: "muted"}}),
		pipelineTextLine(b.id+"/gap/topbar", []ochazukeui.InlineRun{{Text: " ", Tone: "muted"}}),
	)
}

func (b *fableBuilder) renderKPIStrip() {
	var pills []ochazukeui.ViewNode
	for _, item := range b.data.Items {
		if b.consumed[item.NavIndex] || item.ItemKind != "kpi" {
			continue
		}
		b.consumed[item.NavIndex] = true
		nid, focused := fmt.Sprintf("%s/item/%d", b.id, item.NavIndex), b.data.isFocused(item)
		if focused {
			b.focusID = nid
		}
		node := fableControlNode(nid, strings.TrimSpace(item.Badge+" "+item.Title), item.BadgeTone, false, focused, pipelineItemActionHint(item))
		node.Facts["navIndex"], node.Facts["primitive"] = item.NavIndex, "kpi"
		pills = append(pills, node)
	}
	if len(pills) > 0 {
		b.nodes = append(b.nodes, ochazukeui.ViewNode{ID: b.id + "/kpi", Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{FixedH: 1}, Children: pills}, pipelineTextLine(b.id+"/gap/kpi", []ochazukeui.InlineRun{{Text: " ", Tone: "muted"}}))
	}
}

func (b *fableBuilder) unconsumed() []pipelineWorkspaceItem {
	var out []pipelineWorkspaceItem
	for _, item := range b.data.Items {
		if !b.consumed[item.NavIndex] {
			out = append(out, item)
		}
	}
	return out
}

var fableBucketRules = map[string][]struct {
	bucket  int
	needles []string
}{
	"runs":   {{1, []string{"conflict", "matrix", "overlap"}}, {2, []string{"question", "walkthrough", "concern", "prompt"}}},
	"qa":     {{0, []string{"trial", "build", "command", "copy", "open run qa", "new qa checklist", "start pipeline"}}, {2, []string{"punch", "fail", "merge", "approve", "send back", "decision", "gate", "complete qa"}}},
	"ideas":  {{1, []string{"refin", "preview", "preset", "select all", "add idea"}}, {0, []string{"idea", "unrefined"}}},
	"design": {{2, []string{"simulat", "transition", "playground", "dry run", "pass", "restart"}}, {1, []string{"phase", "flow", "override", "step", "pipeline", "composer", "lint", "prompt"}}, {0, []string{"profile", "kit", "default", "binding", "cascade"}}},
}

func (b *fableBuilder) numberedSteps() ([]fableStep, bool) {
	key := b.data.Screen
	if key == "kits" || key == "pipelines" || key == "phases" || key == "playground" {
		key = "design"
	}
	tmpl, ok := fableScreenTemplates[key]
	if !ok {
		return nil, false
	}
	steps := []fableStep{tmpl[0], tmpl[1], tmpl[2]}
	for _, it := range b.unconsumed() {
		idx := fableStepBucket(b.data.Screen, key, it)
		steps[idx].items = append(steps[idx].items, it)
	}
	return steps, true
}

func fableStepBucket(screen, key string, it pipelineWorkspaceItem) int {
	if it.HasCheck && screen == "qa" {
		return 1
	}
	if it.HasCheck && screen == "ideas" {
		return 0
	}
	hay := strings.ToLower(it.ItemKind + " " + it.Section + " " + it.Title)
	for _, rule := range fableBucketRules[key] {
		if fableHasAny(hay, rule.needles...) {
			return rule.bucket
		}
	}
	if isAct := it.ItemKind == "button" || it.ItemKind == "action"; isAct && screen == "qa" {
		return 2
	} else if isAct && screen == "ideas" {
		return 1
	}
	if screen == "qa" || screen == "pipelines" || screen == "phases" {
		return 1
	}
	if screen == "ideas" || screen == "playground" {
		return 2
	}
	return 0
}

func (b *fableBuilder) renderSummaryList() {
	b.nodes = append(b.nodes, fableSummaryStrip(b.id+"/summary", b.data.ScreenTitle, b.unconsumed()), pipelineTextLine(b.id+"/gap/summary", []ochazukeui.InlineRun{{Text: " ", Tone: "muted"}}))
	var steps []fableStep
	for _, sec := range b.data.bodySections("topbar", "back", "chrome") {
		var items []pipelineWorkspaceItem
		for _, item := range sec.Items {
			if !b.consumed[item.NavIndex] {
				items = append(items, item)
			}
		}
		if len(items) > 0 {
			steps = append(steps, fableStep{number: len(steps) + 1, title: sec.Name, mode: "flat", items: items})
		}
	}
	if len(steps) == 0 {
		steps = []fableStep{{number: 1, title: b.data.ScreenTitle, emptyHint: "No items configured yet.", mode: "flat"}}
	}
	b.renderSteps(steps)
}

func (b *fableBuilder) renderSteps(steps []fableStep) {
	sepDots := "   " + strings.Repeat("·", min(24, max(8, b.ruleWidth()/3)))
	for i, step := range steps {
		if i > 0 {
			b.nodes = append(b.nodes, pipelineTextLine(fmt.Sprintf("%s/gap/step-%d", b.id, step.number), []ochazukeui.InlineRun{{Text: " ", Tone: "muted"}}))
		}
		runs := []ochazukeui.InlineRun{{Text: fmt.Sprintf("%d. ", step.number), Tone: "accent"}, {Text: step.title, Tone: "title"}, {Text: fmt.Sprintf("  (%d)", len(step.items)), Tone: "muted"}}
		if step.affordance != "" {
			runs = append(runs, ochazukeui.InlineRun{Text: "   ", Tone: "muted"}, ochazukeui.InlineRun{Kind: "link", Label: step.affordance, Tone: "accent", Command: step.cmd})
		}
		b.nodes = append(b.nodes, pipelineTextLine(fmt.Sprintf("%s/step/%d/head", b.id, step.number), runs))
		if len(step.items) == 0 {
			b.nodes = append(b.nodes, pipelineTextLine(fmt.Sprintf("%s/step/%d/empty", b.id, step.number), []ochazukeui.InlineRun{{Text: "   " + step.emptyHint, Tone: "muted"}}))
		}
		for idx, item := range step.items {
			b.renderItem(item, step.mode)
			if step.mode != "flat" && idx < len(step.items)-1 {
				b.nodes = append(b.nodes, pipelineTextLine(fmt.Sprintf("%s/item/%d/sep", b.id, item.NavIndex), []ochazukeui.InlineRun{{Text: sepDots, Tone: "muted"}}))
			}
		}
	}
}

func (b *fableBuilder) renderItem(item pipelineWorkspaceItem, mode string) {
	nid, focused, hint := fmt.Sprintf("%s/item/%d", b.id, item.NavIndex), b.data.isFocused(item), pipelineItemActionHint(item)
	if focused {
		b.focusID = nid
	}
	isBtn, isLink := item.ItemKind == "button" || item.ItemKind == "action", item.ItemKind == "link"
	isCheck := item.HasCheck || ((mode == "qa_check" || mode == "idea_check") && !isBtn && !isLink)
	node := fableStackedRow(nid, item, focused, hint)
	if isCheck {
		node = pipelineCheckNode(nid, item.Title, item.Checked, focused, item.Badge, item.BadgeTone, hint)
	} else if isBtn {
		node = pipelineButtonNode(nid, item.Title, item.BadgeTone, focused, hint)
	} else if isLink {
		node = pipelineLinkNode(nid, item.Title, item.BadgeTone, focused, hint)
	}
	node.Facts["navIndex"] = item.NavIndex
	b.nodes = append(b.nodes, node)
	plainCard := !isCheck && !isBtn && !isLink
	if plainCard && mode == "run" {
		b.appendRunMeta(nid, item)
	} else if plainCard && mode == "flow" && item.Stepper != "" {
		b.nodes = append(b.nodes, pipelineTextLine(nid+"/flow", []ochazukeui.InlineRun{{Text: "    flow: ", Tone: "muted"}, {Text: item.Stepper, Tone: "info"}}))
	}
	b.appendSubline(nid, item, mode == "qa_check", !(plainCard && mode == "run"))
}

func (b *fableBuilder) appendRunMeta(nid string, item pipelineWorkspaceItem) {
	bar, qaCue, cueTone := fableProgressBar(item.Stepper), fableRunQACue(item), "muted"
	if strings.Contains(qaCue, "Open QA") {
		cueTone = "accent"
	}
	runs := []ochazukeui.InlineRun{{Text: "    ", Tone: "muted"}}
	for _, seg := range [][2]string{{bar, "accent"}, {item.Stepper, "muted"}, {item.Meta, "muted"}, {qaCue, cueTone}} {
		if seg[0] != "" {
			if len(runs) > 1 {
				runs = append(runs, ochazukeui.InlineRun{Text: "  ·  ", Tone: "muted"})
			}
			runs = append(runs, ochazukeui.InlineRun{Text: seg[0], Tone: seg[1]})
		}
	}
	if len(runs) > 1 {
		b.nodes = append(b.nodes, pipelineTextLine(nid+"/progress", runs))
	}
}

func (b *fableBuilder) appendSubline(nid string, item pipelineWorkspaceItem, expectedCue, includeMeta bool) {
	var parts []string
	for _, s := range []string{item.Subtitle, item.Detail} {
		if s != "" && (len(parts) == 0 || parts[0] != s) {
			parts = append(parts, s)
		}
	}
	if includeMeta && item.Meta != "" && item.Meta != item.Subtitle && item.Meta != item.Detail && (!expectedCue || len(parts) == 0) {
		parts = append(parts, item.Meta)
	}
	if len(parts) > 0 {
		prefix := "    "
		if expectedCue {
			prefix = "     ↳ "
		}
		b.nodes = append(b.nodes, pipelineTextLine(nid+"/sub", []ochazukeui.InlineRun{{Text: prefix + strings.Join(parts, " · "), Tone: "muted"}}))
	}
}

func fableStackedRow(id string, item pipelineWorkspaceItem, focused bool, action ochazukeui.ActionHint) ochazukeui.ViewNode {
	prefix, bg, fg := "  │ ", "", "text"
	if focused {
		prefix, bg, fg = "▸ │ ", "focus.bg", "focus.fg"
	}
	runs, plain := []ochazukeui.InlineRun{{Text: prefix, Tone: fg, Bg: bg}, {Text: item.Title, Tone: fg, Bg: bg}}, prefix+item.Title
	for i, b := range [][2]string{{item.Badge, item.BadgeTone}, {item.SecondaryBadge, "muted"}} {
		if b[0] == "" {
			continue
		}
		gap, tone := "  ", b[1]
		if i > 0 {
			gap = " "
		}
		if tone == "" {
			tone = "badge.off"
		}
		runs = append(runs, ochazukeui.InlineRun{Text: gap, Bg: bg}, ochazukeui.InlineRun{Kind: "badge", Label: " " + b[0] + " ", Tone: tone})
		plain += gap + "[" + b[0] + "]"
	}
	node := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindText, Tone: fg, Focusable: true, Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": plain, "runs": runs, "label": item.Title}, Facts: map[string]any{"primitive": "fable_card_row", "focused": focused, "navIndex": item.NavIndex}}
	if action.Command != "" {
		node.Actions = []ochazukeui.ActionHint{action}
	}
	return node
}

func fableSummaryStrip(id, title string, items []pipelineWorkspaceItem) ochazukeui.ViewNode {
	checked, warnings := 0, 0
	for _, it := range items {
		if it.Checked {
			checked++
		}
		if it.BadgeTone == "warning" || it.BadgeTone == "error" {
			warnings++
		}
	}
	runs := []ochazukeui.InlineRun{{Text: title + "  ", Tone: "muted"}, {Kind: "badge", Label: fmt.Sprintf(" %d total ", len(items)), Tone: "badge.off"}}
	if checked > 0 {
		runs = append(runs, ochazukeui.InlineRun{Text: "  ", Tone: "muted"}, ochazukeui.InlineRun{Kind: "badge", Label: fmt.Sprintf(" %d enabled ", checked), Tone: "success"})
	}
	if warnings > 0 {
		runs = append(runs, ochazukeui.InlineRun{Text: "  ", Tone: "muted"}, ochazukeui.InlineRun{Kind: "badge", Label: fmt.Sprintf(" %d attention ", warnings), Tone: "warning"})
	}
	return pipelineTextLine(id, runs)
}

func fableControlNode(id, label, tone string, button, focused bool, action ochazukeui.ActionHint) ochazukeui.ViewNode {
	node := pipelineLinkNode(id, label, tone, focused, action)
	if button {
		node = pipelineButtonNode(id, label, tone, focused, action)
	}
	text, _ := node.Props["text"].(string)
	node.Box = layout.Constraints{FixedH: 1, FixedW: max(1, len([]rune(text)))}
	return node
}

func fableRunQACue(item pipelineWorkspaceItem) string {
	joined := strings.ToLower(item.Badge + " " + item.SecondaryBadge + " " + item.Meta + " " + item.Detail)
	if item.ItemKind != "run" || fableHasAny(joined, "open qa", "require qa", "merged", "done", "completed") {
		return ""
	}
	if fableHasAny(joined, "qa", "checklist") {
		return "Open QA Checklist →"
	}
	if item.Checked {
		return "☑ Require QA"
	}
	return "Require QA"
}

func fableProgressBar(stepper string) string {
	done, active, total := 0, 0, 0
	for _, r := range stepper {
		if strings.ContainsRune("✓✔☑", r) {
			done, total = done+1, total+1
		} else if strings.ContainsRune("●▶▸", r) {
			active, total = active+1, total+1
		} else if strings.ContainsRune("○☐–", r) {
			total++
		}
	}
	if total == 0 {
		return ""
	}
	filled, cur := max(min(done, 1), (done*8)/total), 0
	if active > 0 && filled < 8 {
		cur = 1
	}
	return fmt.Sprintf("[%s%s%s] %d/%d", strings.Repeat("█", filled), strings.Repeat("▓", cur), strings.Repeat("░", max(0, 8-filled-cur)), done, total)
}

func fableIsTopbarItem(item pipelineWorkspaceItem) bool {
	if item.ItemKind == "topbar" || item.ItemKind == "back" || item.ItemKind == "chrome" {
		return true
	}
	if item.ItemKind == "action" && strings.EqualFold(item.Section, "Actions") {
		return true
	}
	return (item.ItemKind == "action" || item.ItemKind == "button" || item.ItemKind == "link") && fableHasAny(strings.ToLower(item.Title), "back", "ask agent", "launch new run", "launch run")
}

func fableHasAny(hay string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(hay, n) {
			return true
		}
	}
	return false
}
