package ui

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// buildPromptCardDetail projects a single-scrollable, webpage-style turn detail
// view containing the hero banner, full prompt, full markdown response (and
// optional summary), interactive focusable artifact/subagent dots, and all
// remaining non-empty turn properties.
func buildPromptCardDetail(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "prompt.card.detail")
	args := values.Args(in.Params)
	width := args.Int("width", 0)
	if width <= 0 && in.TerminalSize.Width > 0 {
		width = in.TerminalSize.Width
	}
	if width <= 0 {
		width = 80
	}
	display := timestampDisplayFromParams(in.Params)

	turnRec, hasTurn := resolvePromptDetailTurn(in)
	dots, selectedDot := resolvePromptDetailDots(in, turnRec, hasTurn)

	var children []ochazukeui.ViewNode
	heroFocusID := id + "/hero/title"

	// 1. Hero Banner
	if hasTurn {
		children = append(children, buildPromptDetailHero(id+"/hero", turnRec, display)...)
	} else {
		children = append(children, ochazukeui.ViewNode{
			ID:        heroFocusID,
			Kind:      ochazukeui.KindText,
			Tone:      "title",
			Focusable: true,
			Box:       layout.Constraints{FixedH: 1},
			Props:     map[string]any{"text": "Turn Details"},
		})
	}
	children = append(children, promptDetailSpacer(id+"/gap/hero"))

	// 2. PROMPT section (full unwrapped text, never truncated)
	children = append(children, promptDetailSectionHeading(id+"/prompt", "PROMPT", width)...)
	promptText := ""
	if hasTurn {
		promptText = strings.TrimSpace(turnRec.Field("prompt").DisplayText())
		if promptText == "" {
			promptText = strings.TrimSpace(turnRec.Field("title").DisplayText())
		}
	}
	if promptText != "" {
		children = append(children, buildPromptDetailTextBlock(id+"/prompt/body", promptText)...)
	} else {
		children = append(children, ochazukeui.ViewNode{
			ID:    id + "/prompt/empty",
			Kind:  ochazukeui.KindText,
			Tone:  "muted",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": "No prompt recorded."},
		})
	}
	children = append(children, promptDetailSpacer(id+"/gap/prompt"))

	// 3. RESPONSE section (+ optional SUMMARY subsection)
	children = append(children, promptDetailSectionHeading(id+"/response", "RESPONSE", width)...)
	responseText, summaryText := "", ""
	if hasTurn {
		if raw := strings.TrimSpace(turnRec.Field("response").DisplayText()); !isPlaceholderTurnText(raw) {
			responseText = raw
		}
		if raw := strings.TrimSpace(turnRec.Field("summary").DisplayText()); !isPlaceholderTurnText(raw) {
			summaryText = raw
		}
	}
	switch {
	case responseText != "":
		children = append(children, ochazukeui.ViewNode{
			ID:    id + "/response/body",
			Kind:  ochazukeui.KindMarkdown,
			Props: map[string]any{"markdown": responseText},
			Facts: map[string]any{"section": "response"},
		})
		if summaryText != "" && summaryText != responseText {
			children = append(children, promptDetailSpacer(id+"/gap/summary"))
			children = append(children, promptDetailSectionHeading(id+"/summary", "SUMMARY", width)...)
			children = append(children, ochazukeui.ViewNode{
				ID:    id + "/summary/body",
				Kind:  ochazukeui.KindMarkdown,
				Props: map[string]any{"markdown": summaryText},
				Facts: map[string]any{"section": "summary"},
			})
		}
	case summaryText != "":
		children = append(children, ochazukeui.ViewNode{
			ID:    id + "/response/body",
			Kind:  ochazukeui.KindMarkdown,
			Props: map[string]any{"markdown": summaryText},
			Facts: map[string]any{"section": "response", "fromSummary": true},
		})
	default:
		children = append(children, ochazukeui.ViewNode{
			ID:    id + "/response/empty",
			Kind:  ochazukeui.KindText,
			Tone:  "muted",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": "No response recorded yet."},
		})
	}
	children = append(children, promptDetailSpacer(id+"/gap/response"))

	// 4. ARTIFACTS & SUBAGENTS (N) section
	dotsHeading := fmt.Sprintf("ARTIFACTS & SUBAGENTS (%d)", len(dots))
	children = append(children, promptDetailSectionHeading(id+"/dots", dotsHeading, width)...)
	focusTarget := heroFocusID
	if len(dots) == 0 {
		children = append(children, ochazukeui.ViewNode{
			ID:    id + "/dots/empty",
			Kind:  ochazukeui.KindText,
			Tone:  "muted",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": "No artifacts or subagents recorded on this turn."},
		})
	} else {
		for i, dotRec := range dots {
			isSelected := i == selectedDot
			rowID := fmt.Sprintf("%s/dot/%d", id, i)
			if isSelected {
				focusTarget = rowID
			}
			children = append(children, buildPromptDetailDotRow(rowID, dotRec, i, isSelected))
		}
	}

	// 5. PROPERTIES section (Constitutional Law 1 Complete Transparency)
	if hasTurn {
		if propNodes := buildPromptDetailProperties(id+"/properties", turnRec, width, display); len(propNodes) > 0 {
			children = append(children, promptDetailSpacer(id+"/gap/properties"))
			children = append(children, promptDetailSectionHeading(id+"/properties", "PROPERTIES", width)...)
			children = append(children, propNodes...)
		}
	}

	props := map[string]any{
		"focusTarget": focusTarget,
	}
	if offset := args.Int("scroll", 0); offset > 0 {
		props["offset"] = offset
	}
	facts := map[string]any{
		"view":        "prompt.card.detail",
		"dotCount":    len(dots),
		"selectedDot": selectedDot,
		"hasTurn":     hasTurn,
	}
	scroll := ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindScroll,
		Focusable: true,
		Traits:    []string{"scroll"},
		Box:       layout.Constraints{Flex: 1},
		Props:     props,
		Facts:     facts,
		Children:  children,
	}
	if hasTurn && !turnRec.Ref().IsZero() {
		scroll.Ref = coreRef(turnRec.Ref())
		scroll.Title = resolveTurnPaneTitle(turnRec, turnRec.Title())
	}
	return scroll, nil
}

func resolvePromptDetailTurn(in values.ViewInput) (values.Record, bool) {
	extractTurn := func(raw any) (values.Record, bool) {
		switch r := raw.(type) {
		case values.Record:
			if !r.Ref().IsZero() {
				return r, true
			}
		case *values.Record:
			if r != nil && !r.Ref().IsZero() {
				return *r, true
			}
		}
		return values.Record{}, false
	}
	if raw, ok := in.Params["turnRecord"]; ok && raw != nil {
		if rec, ok := extractTurn(raw); ok {
			return rec, true
		}
	}
	if in.Route != nil && in.Route.Params != nil {
		if raw, ok := in.Route.Params["turnRecord"]; ok && raw != nil {
			if rec, ok := extractTurn(raw); ok {
				return rec, true
			}
		}
	}
	if in.Record != nil && in.Record.Kind() == "turn" {
		return *in.Record, true
	}
	if in.Route != nil && in.Route.Ref != nil && !in.Route.Ref.IsZero() {
		if reader, ok := in.Params["reader"].(values.GraphReader); ok && reader != nil {
			if rec, err := reader.Load(*in.Route.Ref); err == nil && !rec.Ref().IsZero() {
				return rec, true
			}
		}
		if in.Nav != nil {
			if first, ok := inputSet(in).First(); ok {
				if rec, err := first.Resolve(*in.Route.Ref); err == nil && !rec.Ref().IsZero() {
					return rec, true
				}
			}
		}
	}
	if in.Record != nil && in.Record.Kind() != "turn.dot" {
		return *in.Record, true
	}
	return values.Record{}, false
}

func resolvePromptDetailDots(in values.ViewInput, turnRec values.Record, hasTurn bool) ([]values.Record, int) {
	var dots []values.Record
	selected := -1
	if in.Nav != nil {
		items := inputSet(in).Items()
		cur := in.Nav.Window().Cursor
		for i, item := range items {
			if item.Kind() != "turn.dot" {
				continue
			}
			if i == cur {
				selected = len(dots)
			}
			dots = append(dots, item)
		}
	}
	if len(dots) == 0 && hasTurn {
		for _, dot := range values.RecordTurnDots(turnRec) {
			dots = append(dots, values.DotToRecord(dot))
		}
	}
	if len(dots) > 0 && (selected < 0 || selected >= len(dots)) {
		selected = 0
	}
	return dots, selected
}

func buildPromptDetailHero(id string, rec values.Record, display timestampDisplay) []ochazukeui.ViewNode {
	var nodes []ochazukeui.ViewNode

	// Row 1: Status badge + bold Pane Title + #sequence badge
	var titleRuns []ochazukeui.InlineRun
	icon, label, tone := turnStatusBadge(rec)
	if icon == "" {
		icon, tone = recordStatusIcon(rec)
		label = singleLineText(rec.Field("turnStatus").DisplayText())
	}
	if icon != "" || label != "" {
		if tone == "" {
			tone = "accent"
		}
		badgeText := strings.TrimSpace(icon + " " + label)
		titleRuns = append(titleRuns,
			ochazukeui.InlineRun{Kind: "badge", Label: " " + badgeText + " ", Tone: tone},
			ochazukeui.InlineRun{Text: " "},
		)
	}
	paneTitle := resolveTurnPaneTitle(rec, cardAnchorTitle(rec))
	titleRuns = append(titleRuns, ochazukeui.InlineRun{Text: paneTitle, Tone: "title"})
	if seq := singleLineText(rec.Field("sequence").DisplayText()); seq != "" && seq != "0" {
		titleRuns = append(titleRuns,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " #" + seq + " ", Tone: "muted"},
		)
	}
	plainTitle, _, _ := ochazukeui.CompileInlineRuns(titleRuns, -1)
	nodes = append(nodes, ochazukeui.ViewNode{
		ID:        id + "/title",
		Kind:      ochazukeui.KindText,
		Focusable: true,
		Box:       layout.Constraints{FixedH: 1},
		Props:     map[string]any{"text": plainTitle, "runs": titleRuns},
		Facts:     map[string]any{"section": "hero"},
	})

	// Row 2: Harness & Model badges + relative & exact timestamps
	var metaRuns []ochazukeui.InlineRun
	harness := singleLineText(rec.Field("harness").DisplayText())
	model := singleLineText(rec.Field("agentModel").DisplayText())
	if harness != "" {
		metaRuns = append(metaRuns, ochazukeui.InlineRun{Kind: "badge", Label: " " + harness + " ", Tone: "info"})
	}
	if model != "" && !strings.EqualFold(model, harness) {
		if len(metaRuns) > 0 {
			metaRuns = append(metaRuns, ochazukeui.InlineRun{Text: " "})
		}
		metaRuns = append(metaRuns, ochazukeui.InlineRun{Kind: "badge", Label: " " + model + " ", Tone: "muted"})
	}
	for _, tsField := range []string{"startedAt", "createdAt", "updatedAt"} {
		rawTS := strings.TrimSpace(rec.Field(tsField).DisplayText())
		if rawTS == "" {
			continue
		}
		tsText := formatTurnTimestampPair(rawTS, display)
		if tsText != "" {
			if len(metaRuns) > 0 {
				metaRuns = append(metaRuns, ochazukeui.InlineRun{Text: "  ", Tone: "muted"})
			}
			metaRuns = append(metaRuns, ochazukeui.InlineRun{Text: tsText, Tone: "muted"})
			break
		}
	}
	if len(metaRuns) > 0 {
		plainMeta, _, _ := ochazukeui.CompileInlineRuns(metaRuns, -1)
		nodes = append(nodes, ochazukeui.ViewNode{
			ID:    id + "/meta",
			Kind:  ochazukeui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": plainMeta, "runs": metaRuns},
			Facts: map[string]any{"section": "hero"},
		})
	}

	// Row 3: Topic badges + Task & Lane refs
	var refRuns []ochazukeui.InlineRun
	for _, topic := range collectTurnTopics(rec) {
		if len(refRuns) > 0 {
			refRuns = append(refRuns, ochazukeui.InlineRun{Text: " "})
		}
		refRuns = append(refRuns, ochazukeui.InlineRun{Kind: "badge", Label: " #" + topic + " ", Tone: "accent"})
	}
	for _, pair := range [][2]string{{"task", "Task"}, {"lane", "Lane"}} {
		f := rec.Field(pair[0])
		val := singleLineText(resolveFieldDisplay(rec, f, display))
		if val == "" {
			continue
		}
		if len(refRuns) > 0 {
			refRuns = append(refRuns, ochazukeui.InlineRun{Text: "  ", Tone: "muted"})
		}
		refRuns = append(refRuns, ochazukeui.InlineRun{Text: "↗ " + pair[1] + ": " + val, Tone: "info"})
	}
	if len(refRuns) > 0 {
		plainRefs, _, _ := ochazukeui.CompileInlineRuns(refRuns, -1)
		nodes = append(nodes, ochazukeui.ViewNode{
			ID:    id + "/refs",
			Kind:  ochazukeui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": plainRefs, "runs": refRuns},
			Facts: map[string]any{"section": "hero"},
		})
	}

	return nodes
}

func formatTurnTimestampPair(raw string, display timestampDisplay) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	at, ok := parseTimestamp(raw)
	if !ok {
		return singleLineText(raw)
	}
	rel := display.format(raw)
	exact := at.Format("2006-01-02 15:04:05")
	if rel != "" && rel != exact {
		return rel + " · " + exact
	}
	return exact
}

func collectTurnTopics(rec values.Record) []string {
	var out []string
	add := func(s string) {
		s = singleLineText(s)
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	add(rec.Field("topic").DisplayText())
	switch list := rec.Raw()["topics"].(type) {
	case []string:
		for _, t := range list {
			add(t)
		}
	case []any:
		for _, item := range list {
			if s, ok := item.(string); ok {
				add(s)
			}
		}
	}
	return out
}

func buildPromptDetailTextBlock(id, text string) []ochazukeui.ViewNode {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	rawLines := strings.Split(normalized, "\n")
	nodes := make([]ochazukeui.ViewNode, 0, len(rawLines))
	for i, line := range rawLines {
		if strings.TrimSpace(line) == "" {
			nodes = append(nodes, promptDetailSpacer(fmt.Sprintf("%s/%d", id, i)))
			continue
		}
		nodes = append(nodes, ochazukeui.ViewNode{
			ID:    fmt.Sprintf("%s/%d", id, i),
			Kind:  ochazukeui.KindText,
			Tone:  "text",
			Props: map[string]any{"text": line, "runs": []ochazukeui.InlineRun{{Text: line, Tone: "text"}}},
			Facts: map[string]any{"section": "prompt"},
		})
	}
	return nodes
}

func buildPromptDetailDotRow(id string, dotRec values.Record, idx int, selected bool) ochazukeui.ViewNode {
	icon := strings.TrimSpace(dotRec.Field("icon").DisplayText())
	if icon == "" {
		icon = "●"
	}
	dotKind := strings.TrimSpace(dotRec.Field("dotKind").DisplayText())
	if dotKind == "" {
		dotKind = "artifact"
	}
	tone := strings.TrimSpace(dotRec.Field("tone").DisplayText())
	if tone == "" {
		tone = "accent"
	}
	title := singleLineText(dotRec.Title())
	if title == "" {
		title = singleLineText(dotRec.Field("label").DisplayText())
	}
	if title == "" {
		title = dotKind
	}
	target := firstNonEmptySingleLine(
		dotRec.Field("url").DisplayText(),
		dotRec.Field("path").DisplayText(),
		dotRec.Field("target").DisplayText(),
		dotRec.Field("targetRef").DisplayText(),
	)

	marker := ochazukeui.InlineRun{Text: "  ", Tone: "muted"}
	titleTone := "title"
	if selected {
		marker = ochazukeui.InlineRun{Text: "▸ ", Tone: "focus"}
		titleTone = "focus"
	}
	badgeLabel := " " + icon + " " + dotKind + " "
	runs := []ochazukeui.InlineRun{
		marker,
		{Kind: "badge", Label: badgeLabel, Tone: tone},
		{Text: " " + title, Tone: titleTone},
	}
	if target != "" && target != title {
		runs = append(runs, ochazukeui.InlineRun{Text: "  " + target, Tone: "muted"})
	}
	plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
	return ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindText,
		Ref:       coreRef(dotRec.Ref()),
		Scope:     dotRec.Kind(),
		Focusable: true,
		Box:       layout.Constraints{FixedH: 1},
		Props:     map[string]any{"text": plain, "runs": runs},
		Facts: map[string]any{
			"section":  "dots",
			"dotIndex": idx,
			"dotKind":  dotKind,
			"selected": selected,
		},
	}
}

func firstNonEmptySingleLine(values ...string) string {
	for _, v := range values {
		if s := singleLineText(v); s != "" {
			return s
		}
	}
	return ""
}

func buildPromptDetailProperties(id string, rec values.Record, width int, display timestampDisplay) []ochazukeui.ViewNode {
	skipBody := map[string]bool{
		"prompt":             true,
		"response":           true,
		"summary":            true,
		values.TurnDotsField: true,
	}
	var rows []cardDetailRow
	seen := map[string]bool{}
	if !rec.Ref().IsZero() {
		rows = append(rows, cardDetailRow{id: id + "/id", label: "id", value: rec.Ref().ID, tone: "muted"})
		seen["id"] = true
	}
	for _, f := range rec.Fields() {
		if skipBody[f.Name] || seen[f.Name] || f.IsEmptyValue() {
			continue
		}
		seen[f.Name] = true
		val := ""
		tone := f.Tone
		rawText := strings.TrimSpace(f.DisplayText())
		if f.Kind == values.FieldTime || strings.HasSuffix(f.Name, "At") {
			val = formatTurnTimestampPair(rawText, display)
		} else if ref, ok := f.AsRef(); ok {
			resolved := singleLineText(resolveFieldDisplay(rec, f, display))
			if resolved != "" && resolved != ref.String() {
				val = resolved + " (" + ref.String() + ")"
			} else {
				val = ref.String()
			}
		} else {
			val = singleLineText(cardDetailValue(f.Value))
		}
		if val == "" || val == "—" {
			continue
		}
		rows = append(rows, cardDetailRow{
			id:    id + "/" + f.Name,
			label: f.Name,
			value: val,
			tone:  tone,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return cardDetailLines(rows, cardLabelWidth(rows, width), true)
}

func promptDetailSectionHeading(id, title string, width int) []ochazukeui.ViewNode {
	divW := max(16, min(width-2, 88))
	return []ochazukeui.ViewNode{
		{
			ID:    id + "/heading",
			Kind:  ochazukeui.KindText,
			Tone:  "accent",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": title, "runs": []ochazukeui.InlineRun{{Text: title, Tone: "accent"}}},
			Facts: map[string]any{"sectionHeading": title},
		},
		{
			ID:    id + "/divider",
			Kind:  ochazukeui.KindText,
			Tone:  "border",
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": strings.Repeat("─", divW)},
		},
	}
}

func promptDetailSpacer(id string) ochazukeui.ViewNode {
	return ochazukeui.ViewNode{
		ID:    id,
		Kind:  ochazukeui.KindText,
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": ""},
	}
}
