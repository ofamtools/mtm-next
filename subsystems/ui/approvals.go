package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func prepareApprovalQueue(in values.ViewInput, _ *values.Region, prep *viewPreparation) {
	if in.Params["approvalItems"] != nil {
		return
	}
	set, _ := viewportSet(in)
	resolved := make(map[values.Ref]values.ApprovalItem, set.Len())
	for _, rec := range set.Items() {
		resolved[rec.Ref()] = prepareApprovalItem(in, prep, rec)
	}
	in.Params["approvalItems"] = resolved
}

func prepareApprovalDetail(in values.ViewInput, _ *values.Region, prep *viewPreparation) {
	if in.Params["approvalItem"] != nil {
		return
	}
	if rec, err := inputRecord(in); err == nil {
		in.Params["approvalItem"] = prepareApprovalItem(in, prep, rec)
	}
}

func prepareApprovalItem(in values.ViewInput, prep *viewPreparation, rec values.Record) values.ApprovalItem {
	return prepareValue(prep, in, "approvalItem", rec.Ref(), rec, func() values.ApprovalItem {
		return values.PresentApprovalItem(rec)
	})
}

// buildApprovalQueue renders pending approvals, ui.ask decisions, signals, and
// resolved history as a theme-tokenized grouped table with zero raw IDs.
func (r *ViewRegistry) buildApprovalQueue(in values.ViewInput) (ochazukeui.ViewNode, error) {
	all := inputSet(in)
	set, selected := viewportSet(in)
	resolved, _ := in.Params["approvalItems"].(map[values.Ref]values.ApprovalItem)

	headers := []string{"Risk", "Item", "Context", "Status"}
	rows := make([]ochazukeui.TableRowSpec, 0, set.Len())
	refs := make([]string, 0, set.Len())
	offset := viewportOffset(in)
	headings := collectionHeadings(in, offset, set.Len())
	selection := selected

	for i, rec := range set.Items() {
		if label, exists := headings[i]; exists {
			rows = append(rows, ochazukeui.TableRowSpec{
				Cells: []any{label, "", "", ""},
				Tone:  "accent",
			})
			refs = append(refs, "")
			if i <= selected {
				selection++
			}
		}
		item := approvalItemFor(rec, resolved)
		riskText, riskTone := item.Risk, item.RiskTone
		if item.Handled && item.Verdict != "" {
			riskText, riskTone = item.Verdict, item.VerdictTone
		}
		title := item.Title
		if item.Tool != "" && item.Tool != "ui.ask" && item.Tool != "Permission" && item.Tool != "Signal" {
			title = item.Tool + " · " + title
		}
		rowTone := ""
		if item.Handled {
			rowTone = "muted"
		} else if searchMatch(in, offset+i) {
			rowTone = "match"
		}
		rows = append(rows, ochazukeui.TableRowSpec{
			Cells:     []any{riskText, title, item.ContextLabel, item.StatusLabel},
			CellTones: []string{riskTone, "", "muted", item.StatusTone},
			Tone:      rowTone,
		})
		refs = append(refs, rec.Ref().String())
	}

	id := nodeID(in, "approval-queue")
	pendingCount, handledCount := 0, 0
	for _, rec := range all.Items() {
		if approvalItemFor(rec, resolved).Handled {
			handledCount++
		} else {
			pendingCount++
		}
	}
	facts := map[string]any{
		"empty":        all.Empty(),
		"rows":         all.Len(),
		"cursor":       cursor(in),
		"pendingCount": pendingCount,
		"handledCount": handledCount,
	}
	props := map[string]any{
		"columns":  headers,
		"rows":     rows,
		"rowRefs":  refs,
		"selected": selection,
		"subtitle": fmt.Sprintf("%d waiting · %d history", pendingCount, handledCount),
	}
	return withPageFacts(ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindTable,
		Focusable: true,
		Traits:    []string{"nav", "scroll", "filter", "select"},
		Filter:    &ochazukeui.FilterSpec{ID: id, Fields: []string{"title", "prompt", "status", "triageState"}},
		Facts:     facts,
		Props:     props,
	}, in), nil
}

// buildApprovalDetail renders the focused approval / ui.ask / signal preview
// pane with risk & context header, declarative action hints, numbered choices,
// diff/shell/json/markdown preview, and verdict history — zero store I/O.
func buildApprovalDetail(in values.ViewInput) (ochazukeui.ViewNode, error) {
	rec, err := inputRecord(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	var item values.ApprovalItem
	if pre, ok := in.Params["approvalItem"].(values.ApprovalItem); ok && pre.Ref == rec.Ref() {
		item = pre
	} else {
		item = values.PresentApprovalItem(rec.WithReader(nil))
	}

	id := nodeID(in, "approval-detail")
	var kids []ochazukeui.ViewNode

	// 1. Header line: risk/verdict pill + tool + status
	headerRuns := []ochazukeui.InlineRun{
		{Text: " " + item.Risk + " ", Tone: item.RiskTone},
		{Text: "  ", Tone: "muted"},
		{Text: item.Tool, Tone: "accent"},
		{Text: "  ·  ", Tone: "muted"},
		{Text: item.StatusLabel, Tone: item.StatusTone},
	}
	if item.Handled && item.Verdict != "" {
		headerRuns = append(headerRuns,
			ochazukeui.InlineRun{Text: "  ·  ", Tone: "muted"},
			ochazukeui.InlineRun{Text: item.Verdict, Tone: item.VerdictTone},
		)
	}
	kids = append(kids, inlineRunsNode(id+"/header", headerRuns))

	// 2. Title & human context breadcrumb (zero raw IDs)
	kids = append(kids, inlineRunsNode(id+"/title", []ochazukeui.InlineRun{
		{Text: item.Title, Tone: "title"},
	}))
	kids = append(kids, inlineRunsNode(id+"/context", []ochazukeui.InlineRun{
		{Text: "Context: ", Tone: "muted"},
		{Text: item.ContextLabel, Tone: "info"},
	}))
	if item.Summary != "" {
		kids = append(kids, inlineRunsNode(id+"/summary", []ochazukeui.InlineRun{
			{Text: item.Summary, Tone: "text"},
		}))
	}
	if item.AlwaysRule != "" {
		kids = append(kids, inlineRunsNode(id+"/rule", []ochazukeui.InlineRun{
			{Text: "Always rule: ", Tone: "muted"},
			{Text: item.AlwaysRule, Tone: "accent"},
		}))
	}

	// 3. Action bar (declarative bindings summary)
	kids = append(kids, approvalActionHintsNode(id+"/actions", item))

	// 4. Choices section for ui.ask / decision questions
	if len(item.Choices) > 0 {
		kids = append(kids, sectionHeadingNode(id+"/choices-heading", "Choices"))
		for i, ch := range item.Choices {
			chosen := item.Handled && (strings.EqualFold(item.Answer, ch.ID) || strings.EqualFold(item.Answer, ch.Label))
			prefix := fmt.Sprintf(" %d ", i+1)
			tone := "accent"
			if chosen {
				prefix = " ✓ "
				tone = "success"
			}
			runs := []ochazukeui.InlineRun{
				{Text: prefix, Tone: tone},
				{Text: " " + ch.Label, Tone: "text"},
			}
			if ch.Description != "" {
				runs = append(runs, ochazukeui.InlineRun{Text: " — " + ch.Description, Tone: "muted"})
			}
			kids = append(kids, inlineRunsNode(fmt.Sprintf("%s/choice/%d", id, i), runs))
		}
	}

	// 5. Rich Preview (diff / shell / json / markdown)
	if len(item.PreviewLines) > 0 {
		previewTitle := "Preview"
		if item.PreviewKind != "" {
			previewTitle = "Preview · " + values.HumanizeLabel(item.PreviewKind)
		}
		kids = append(kids, sectionHeadingNode(id+"/preview-heading", previewTitle))
		for i, line := range item.PreviewLines {
			kids = append(kids, previewLineNode(fmt.Sprintf("%s/preview/%d", id, i), item.PreviewKind, line))
		}
	}

	// 6. Verdict / Answer / Feedback History block
	if item.Handled || item.Answer != "" || item.Feedback != "" {
		kids = append(kids, sectionHeadingNode(id+"/verdict-heading", "Resolution"))
		if item.Verdict != "" {
			kids = append(kids, inlineRunsNode(id+"/verdict", []ochazukeui.InlineRun{
				{Text: "Verdict: ", Tone: "muted"},
				{Text: item.Verdict, Tone: item.VerdictTone},
			}))
		}
		if item.Answer != "" {
			kids = append(kids, inlineRunsNode(id+"/answer", []ochazukeui.InlineRun{
				{Text: "Answer: ", Tone: "muted"},
				{Text: item.Answer, Tone: "text"},
			}))
		}
		if item.Feedback != "" && item.Feedback != item.Answer {
			kids = append(kids, inlineRunsNode(id+"/feedback", []ochazukeui.InlineRun{
				{Text: "Feedback: ", Tone: "muted"},
				{Text: item.Feedback, Tone: "info"},
			}))
		}
		if item.HandledAt != "" {
			kids = append(kids, inlineRunsNode(id+"/handled-at", []ochazukeui.InlineRun{
				{Text: "Recorded: ", Tone: "muted"},
				{Text: item.HandledAt, Tone: "muted"},
			}))
		}
	}

	facts := recordFacts(rec, values.Map{
		"approvalKind": item.Kind,
		"risk":         item.Risk,
		"handled":      item.Handled,
		"choiceCount":  len(item.Choices),
		"hasPane":      !item.PaneRef.IsZero(),
	})
	return ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindScroll,
		Ref:       coreRef(rec.Ref()),
		Title:     item.Title,
		Traits:    []string{"scroll"},
		Focusable: true,
		Facts:     facts,
		Props:     map[string]any{"offset": values.Args(in.Params).Int("scroll", 0)},
		Children:  kids,
	}, nil
}

func approvalItemFor(rec values.Record, cache map[values.Ref]values.ApprovalItem) values.ApprovalItem {
	if cache != nil {
		if item, ok := cache[rec.Ref()]; ok {
			return item
		}
	}
	return values.PresentApprovalItem(rec.WithReader(nil))
}

func approvalActionHintsNode(id string, item values.ApprovalItem) ochazukeui.ViewNode {
	var runs []ochazukeui.InlineRun
	add := func(key, label, tone string) {
		if len(runs) > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: "  ·  ", Tone: "muted"})
		}
		runs = append(runs,
			ochazukeui.InlineRun{Text: key, Tone: tone},
			ochazukeui.InlineRun{Text: " " + label, Tone: "text"},
		)
	}
	if !item.Handled {
		if len(item.Choices) > 0 {
			add(fmt.Sprintf("1-%d", min(4, len(item.Choices))), "Pick Choice", "accent")
		}
		add("y", "Allow Once", "success")
		add("a", "Allow Always", "success")
		add("d", "Deny", "error")
		add("f", "Feedback", "info")
	}
	if !item.PaneRef.IsZero() || !item.TaskRef.IsZero() {
		add("o", "Jump Pane", "accent")
	}
	add("H", "Scope", "muted")
	add("S", "Show", "muted")
	add("e", "Edit", "muted")
	return inlineRunsNode(id, runs)
}

func sectionHeadingNode(id, title string) ochazukeui.ViewNode {
	return inlineRunsNode(id, []ochazukeui.InlineRun{{Text: title, Tone: "accent"}})
}

func previewLineNode(id, kind, line string) ochazukeui.ViewNode {
	tone := "text"
	switch kind {
	case "diff":
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---") || strings.HasPrefix(line, "diff --git"):
			tone = "accent"
		case strings.HasPrefix(line, "@@"):
			tone = "info"
		case strings.HasPrefix(line, "+"):
			tone = "success"
		case strings.HasPrefix(line, "-"):
			tone = "error"
		}
	case "shell":
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "#"):
			tone = "muted"
		case strings.HasPrefix(trimmed, "$"):
			tone = "accent"
		}
	case "json":
		if strings.Contains(line, ":") {
			tone = "info"
		}
	}
	return inlineRunsNode(id, []ochazukeui.InlineRun{{Text: line, Tone: tone}})
}

func inlineRunsNode(id string, runs []ochazukeui.InlineRun) ochazukeui.ViewNode {
	var plain strings.Builder
	for _, r := range runs {
		plain.WriteString(r.Text)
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
