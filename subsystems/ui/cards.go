package ui

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func (r *ViewRegistry) buildCards(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "cards")
	set, selected := viewportSet(in)
	cards := make([]ochazukeui.ViewNode, 0, set.Len())
	var focusTarget string
	offset := viewportOffset(in)
	var headings map[int]string
	if in.Nav != nil && in.Nav.GroupField() != "" {
		headings = collectionHeadings(in, offset, set.Len())
	}
	args := values.Args(in.Params)
	fields := args.Strings("columns")
	opts := cardOptionsFromParams(in.Params)
	if opts.dotFocusTurn == "" && in.Route != nil && in.Route.Params != nil {
		rargs := values.Args(in.Route.Params)
		if turn := rargs.String("dotFocusTurn", ""); turn != "" {
			opts.dotFocusTurn = turn
			opts.dotFocusIdx = rargs.Int("dotFocusIdx", -1)
		}
	}
	decorators := in.Decorators
	if !slices.Contains(decorators, "flag_gutter") {
		decorators = append(slices.Clone(decorators), "flag_gutter")
	}
	expandAll := args.Bool("expandAll", false)
	columnFront := args.Bool("columnFront", false)
	for i, rec := range set.Items() {
		cid := fmt.Sprintf("%s/%d", id, offset+i)
		if heading, exists := headings[i]; exists {
			cards = append(cards, textNode(cid+"/group", heading, "accent"))
		}
		badges := r.decorators.project(decorators, rec, in.Params)
		for _, field := range args.Strings("badgeFields") {
			if text := opts.time.field(rec.Field(field)); text != "" {
				tone := rec.Field(field).Tone
				if tone == "" {
					tone = args.String("badgeTone", "accent")
				}
				badges = append(badges, ochazukeui.Badge{Text: text, Tone: tone})
			}
		}
		var relCounts []values.ChoiceOption
		if in.Nav != nil {
			relCounts = in.Nav.RelationCounts(rec.Ref())
		}
		if searchMatch(in, offset+i) {
			badges = append(badges, ochazukeui.Badge{Text: "•", Tone: "match"})
		}
		active := in.Nav != nil && i == selected
		if active {
			focusTarget = cid
		}
		onBack := opts.paged && in.Nav != nil && in.Nav.CardPage(rec.Ref())%values.CardFaceCount(rec) > 0
		if !onBack {
			if custom, ok := r.renderSurfaceCard(cid, rec, offset+i, active, in, opts, badges); ok {
				cards = append(cards, highlightScopeCard(custom, in.ScopeTarget, rec))
				continue
			}
		}
		var front func() []ochazukeui.ViewNode
		hasStructuredFront := opts.promptLines > 0 || opts.responseLines > 0 || opts.dotsRow
		// Collections can supply front content explicitly, such as an activity
		// feed's Markdown body and its nested children.
		if !hasStructuredFront && !args.Bool("usePresentation", false) && (expandAll || columnFront || (rec.Schema().Presentation == nil && len(fields) > 0)) {
			front = func() []ochazukeui.ViewNode {
				if !active && !expandAll {
					return nil
				}
				return cardCollectionContents(cid, rec, fields, in)
			}
		}
		card := buildPresentationCard(cid, rec, offset+i, active, in, opts, badges, relCounts, front)
		cards = append(cards, highlightScopeCard(card, in.ScopeTarget, rec))
	}
	if args.Bool("loading", false) {
		loadLabel := args.String("loadingLabel", "◌ Loading turns…")
		banner := ochazukeui.ViewNode{
			ID:        id + "/loading-banner",
			Kind:      ochazukeui.KindText,
			Tone:      "info",
			Focusable: false,
			Box:       layout.Constraints{FixedH: 1},
			Props: map[string]any{
				"text": "  " + loadLabel,
				"runs": []ochazukeui.InlineRun{{Text: "  "}, {Kind: "badge", Label: " " + loadLabel + " ", Tone: "info"}},
			},
			Facts: map[string]any{"loading": true, "loadingBanner": true},
		}
		cards = append([]ochazukeui.ViewNode{banner}, cards...)
	}
	scroll := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Traits: []string{"scroll"},
		Gap:   max(0, values.Args(in.Params).Int("cardGap", 0)),
		Props: map[string]any{"focusTarget": focusTarget}, Children: cards,
	}
	scroll = cardStyleScrollProps(scroll, opts)
	if opts.paged && in.Nav != nil {
		if rec, ok := in.Nav.Selected(); ok && in.Nav.CardPage(rec.Ref()) > 0 {
			scroll.Props["cardScrollLine"] = in.Nav.CardScrollLine(rec.Ref())
		}
	}
	if in.Nav == nil || len(in.Nav.ActivityBadges()) == 0 {
		return scroll, nil
	}
	var pills []ochazukeui.ViewNode
	for i, badge := range in.Nav.ActivityBadges() {
		tone := "muted"
		if badge.Selected() {
			tone = badge.Tone()
		}
		label := fmt.Sprintf(" %d %s %d ", i+1, badge.Label(), badge.Count())
		pills = append(pills, ochazukeui.ViewNode{ID: fmt.Sprintf("%s/type/%s", id, badge.ID()), Kind: ochazukeui.KindText, Tone: tone, Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": label, "runs": []ochazukeui.InlineRun{{Kind: "badge", Label: label, Tone: tone}}}, Facts: map[string]any{"selected": badge.Selected()}})
	}
	scroll.Box = layout.Constraints{Flex: 1}
	return ochazukeui.ViewNode{ID: id + "/feed", Kind: ochazukeui.KindVStack, Children: []ochazukeui.ViewNode{{ID: id + "/types", Kind: ochazukeui.KindHStack, Box: layout.Constraints{FixedH: 1}, Children: pills}, scroll}}, nil
}

func cardCollectionContents(id string, rec values.Record, fields []string, in values.ViewInput) []ochazukeui.ViewNode {
	body := cardContents(id, rec, fields, in.Params)
	if in.Nav == nil {
		return body
	}
	for j, child := range in.Nav.ActivityChildren(rec.Ref()).Items() {
		childID := fmt.Sprintf("%s/child/%d", id, j)
		var runs []ochazukeui.InlineRun
		for _, part := range in.Nav.ActivityGutter(child) {
			runs = append(runs, ochazukeui.InlineRun{Label: part.Label + " ", Tone: part.Tone})
		}
		runs = append(runs, ochazukeui.InlineRun{Label: child.Title()})
		heading := textNode(childID+"/title", child.Title(), "text")
		heading.Props["runs"] = runs
		body = append(body, ochazukeui.ViewNode{ID: childID, Kind: ochazukeui.KindVStack, Children: append([]ochazukeui.ViewNode{heading}, cardContents(childID, child, fields, in.Params)...)})
	}
	return body
}

func cardFields(id string, record values.Record, names []string, brackets bool, display timestampDisplay) []ochazukeui.ViewNode {
	var fields []ochazukeui.ViewNode
	for _, name := range names {
		if name == "title" {
			continue
		}
		field := record.Field(name)
		text := display.field(field)
		if text == "" {
			continue
		}
		pill := " " + cardFieldLabel(field) + " "
		if brackets {
			pill = "[" + pill + "]"
		}
		labelNode := ochazukeui.ViewNode{
			ID:   id + "/" + name + "/label",
			Kind: ochazukeui.KindText,
			Tone: "accent",
			Box:  layout.Constraints{FixedW: len([]rune(pill))},
			Props: map[string]any{
				"text": pill,
				"runs": []ochazukeui.InlineRun{{Kind: "badge", Label: pill, Tone: "accent"}},
			},
		}
		valueNode := textNode(id+"/"+name+"/value", text, "")
		valueNode.Box = layout.Constraints{Flex: 1}
		fields = append(fields, ochazukeui.ViewNode{
			ID:       id + "/" + name,
			Kind:     ochazukeui.KindHStack,
			Gap:      1,
			Children: []ochazukeui.ViewNode{labelNode, valueNode},
		})
	}
	return fields
}

func cardFieldLabel(f values.Field) string {
	raw := fieldLabel(f)
	if f.Label != "" && f.Label != f.Name {
		return raw
	}
	var b strings.Builder
	runes := []rune(raw)
	for i, r := range runes {
		switch {
		case r == '_' || r == '-':
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
		case i == 0 || runes[i-1] == '_' || runes[i-1] == '-':
			b.WriteRune(unicode.ToUpper(r))
		case unicode.IsUpper(r) && unicode.IsLower(runes[i-1]):
			b.WriteByte(' ')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func cardContents(id string, record values.Record, fields []string, params values.Map) []ochazukeui.ViewNode {
	body := cardFields(id, record, fields, values.Args(params).Bool("labelBrackets", true), timestampDisplayFromParams(params))
	if values.Args(params).Bool("markdownFields", false) {
		for i, field := range body {
			value := field.Children[1]
			value.Kind = ochazukeui.KindMarkdown
			value.Props = map[string]any{"markdown": value.Props["text"]}
			body[i].Children[1] = value
		}
	}
	return body
}

func isRecordStarred(rec values.Record) bool {
	return strings.EqualFold(strings.TrimSpace(rec.Field("starStatus").DisplayText()), "starred")
}

func isRecordPinned(rec values.Record) bool {
	return strings.EqualFold(strings.TrimSpace(rec.Field("pinStatus").DisplayText()), "pinned")
}

func paneTurnCountOf(rec values.Record) int {
	if n := values.Args(rec.Raw()).Int("paneTurnCount", 0); n > 0 {
		return n
	}
	if n, ok := rec.Field("paneTurnCount").Value.(int64); ok && n > 0 {
		return int(n)
	}
	return 0
}

func paneTurnIndexOf(rec values.Record) int {
	if n := values.Args(rec.Raw()).Int("paneTurnIndex", 0); n > 0 {
		return n
	}
	if n, ok := rec.Field("paneTurnIndex").Value.(int64); ok && n > 0 {
		return int(n)
	}
	return 0
}

func paneTurnPagingBadge(rec values.Record) (label, tone string, ok bool) {
	cnt := paneTurnCountOf(rec)
	if cnt <= 1 {
		return "", "", false
	}
	idx := min(max(0, paneTurnIndexOf(rec)), cnt-1)
	hasOlder := idx < cnt-1
	hasNewer := idx > 0
	tone = "muted"
	if hasNewer {
		tone = "info"
	}
	switch {
	case hasOlder && hasNewer:
		return fmt.Sprintf(" ◀ %d/%d ▶ ", idx+1, cnt), tone, true
	case hasOlder:
		return fmt.Sprintf(" ◀ %d/%d ", idx+1, cnt), tone, true
	default:
		return fmt.Sprintf(" %d/%d ▶ ", idx+1, cnt), tone, true
	}
}

func turnReasoningLevel(rec values.Record) string {
	for _, field := range []string{"reasoningLevel", "reasoning", "reasoningEffort"} {
		if val := singleLineText(rec.Field(field).DisplayText()); val != "" {
			return val
		}
	}
	return ""
}

func collectTurnTags(rec values.Record) []string {
	raw, ok := rec.Raw()[values.TurnTagsField]
	if !ok || raw == nil {
		return nil
	}
	var out []string
	add := func(s string) {
		s = strings.TrimLeft(singleLineText(s), "#")
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	switch list := raw.(type) {
	case []string:
		for _, item := range list {
			add(item)
		}
	case []any:
		for _, item := range list {
			if s, ok := item.(string); ok {
				add(s)
			}
		}
	case string:
		for _, part := range strings.Split(list, ",") {
			add(part)
		}
	}
	return out
}

func buildStructuredCardTitleRuns(
	rec values.Record,
	spec values.CardSpec,
	accent, fallbackTitle, faceLabel string,
	faceIdx, totalFaces int,
	expanded, isFocused bool,
	display timestampDisplay,
	extraBadges []ochazukeui.Badge,
) []ochazukeui.InlineRun {
	runs := make([]ochazukeui.InlineRun, 0, 18)
	starred := isRecordStarred(rec)
	pinned := isRecordPinned(rec)
	if starred {
		runs = append(runs,
			ochazukeui.InlineRun{Kind: "badge", Label: " ★ ", Tone: "warning"},
			ochazukeui.InlineRun{Text: " "},
		)
	}
	if pinned {
		runs = append(runs,
			ochazukeui.InlineRun{Kind: "badge", Label: " ◈ pin ", Tone: "accent"},
			ochazukeui.InlineRun{Text: " "},
		)
	}

	if isTurnWorking(rec) {
		runs = append(runs,
			ochazukeui.InlineRun{Kind: "badge", Label: " ▶ Working… ", Tone: "success"},
			ochazukeui.InlineRun{Text: " "},
		)
	} else {
		icon, _, iconTone := turnStatusBadge(rec)
		if icon == "" {
			icon, iconTone = recordStatusIcon(rec)
		}
		if icon == "" {
			icon = spec.Icon
			iconTone = accent
		}
		if iconTone == "" {
			iconTone = "accent"
		}
		if icon != "" {
			runs = append(runs,
				ochazukeui.InlineRun{Kind: "badge", Label: " " + icon + " ", Tone: iconTone},
				ochazukeui.InlineRun{Text: " "},
			)
		}
	}

	headTitle := resolveTurnPaneTitle(rec, fallbackTitle)
	titleTone := "title"
	if starred {
		titleTone = "warning"
	}
	runs = append(runs, ochazukeui.InlineRun{Text: headTitle, Tone: titleTone})

	harness := singleLineText(rec.Field("harness").DisplayText())
	model := singleLineText(rec.Field("agentModel").DisplayText())
	reasoning := turnReasoningLevel(rec)
	if harness != "" {
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " " + harness + " ", Tone: "info"},
		)
	}
	if model != "" && !strings.EqualFold(model, harness) {
		modelTone := "muted"
		if harness == "" {
			modelTone = "info"
		}
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " " + model + " ", Tone: modelTone},
		)
	}
	if reasoning != "" {
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " " + reasoning + " ", Tone: "accent"},
		)
	}
	if topic := singleLineText(rec.Field("topic").DisplayText()); topic != "" {
		if ansi.StringWidth(topic) > 22 {
			topic = truncateWithEllipsis(topic, 22)
		}
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " " + topic + " ", Tone: "accent"},
		)
	}
	for i, tag := range collectTurnTags(rec) {
		if i >= 3 {
			break
		}
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " #" + tag + " ", Tone: "info"},
		)
	}
	for _, tsField := range []string{"startedAt", "createdAt", "updatedAt"} {
		if ts := formatTurnTimestamp(rec.Field(tsField).DisplayText(), display); ts != "" {
			runs = append(runs, ochazukeui.InlineRun{Text: " · " + ts, Tone: "muted"})
			break
		}
	}
	if label, tone, ok := paneTurnPagingBadge(rec); ok {
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: label, Tone: tone},
		)
	}

	for _, b := range extraBadges {
		if (b.Text == "" && b.Tone == "") || b.Text == "▸" {
			continue
		}
		if starred && b.Text == "★" {
			continue
		}
		if pinned && b.Text == "▲" {
			continue
		}
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " " + b.Text + " ", Tone: b.Tone},
		)
	}
	if expanded && faceIdx == 0 {
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " ▾ All ", Tone: "info"},
		)
	} else if totalFaces > 1 {
		indicator := fmt.Sprintf(" %s %d/%d", faceLabel, faceIdx+1, totalFaces)
		if dots := pageDots(faceIdx, totalFaces); dots != "" {
			indicator += " " + dots
		}
		indicator += " "
		indTone := "muted"
		if faceIdx > 0 {
			indTone = "info"
		}
		if isFocused {
			indTone = "focus"
		}
		runs = append(runs,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: indicator, Tone: indTone},
		)
	}
	return runs
}

func buildStructuredFrontCardBody(cid string, rec values.Record, opts cardRenderOptions) []ochazukeui.ViewNode {
	innerW := opts.effectiveBodyWidth()
	textW := max(8, innerW-2)
	var body []ochazukeui.ViewNode

	if opts.promptLines > 0 {
		promptText := strings.TrimSpace(rec.Field("prompt").DisplayText())
		if promptText == "" {
			promptText = strings.TrimSpace(rec.Field("title").DisplayText())
		}
		if promptText != "" {
			lines := wrapClampLines(promptText, textW, opts.promptLines)
			for i, line := range lines {
				prefix := "  "
				runs := []ochazukeui.InlineRun{
					{Text: prefix},
					{Text: line, Tone: opts.promptTone},
				}
				if i == 0 {
					prefix = "❯ "
					runs = []ochazukeui.InlineRun{
						{Text: prefix, Tone: "accent"},
						{Text: line, Tone: opts.promptTone},
					}
				}
				body = append(body, ochazukeui.ViewNode{
					ID:    fmt.Sprintf("%s/prompt/%d", cid, i),
					Kind:  ochazukeui.KindText,
					Tone:  opts.promptTone,
					Box:   layout.Constraints{FixedH: 1},
					Props: map[string]any{"text": prefix + line, "runs": runs},
					Facts: map[string]any{"cardPart": "prompt"},
				})
			}
		}
	}

	if opts.responseLines > 0 {
		responseText := cleanTurnResponseText(rec)
		if responseText != "" {
			lines := wrapClampLines(responseText, textW, opts.responseLines)
			for i, line := range lines {
				runs := []ochazukeui.InlineRun{
					{Text: "  "},
					{Text: line, Tone: opts.responseTone},
				}
				body = append(body, ochazukeui.ViewNode{
					ID:    fmt.Sprintf("%s/response/%d", cid, i),
					Kind:  ochazukeui.KindText,
					Tone:  opts.responseTone,
					Box:   layout.Constraints{FixedH: 1},
					Props: map[string]any{"text": "  " + line, "runs": runs},
					Facts: map[string]any{"cardPart": "response"},
				})
			}
		} else {
			body = append(body, ochazukeui.ViewNode{
				ID:    cid + "/response/empty",
				Kind:  ochazukeui.KindText,
				Tone:  "dim",
				Box:   layout.Constraints{FixedH: 1},
				Props: map[string]any{"text": "  No response recorded yet", "runs": []ochazukeui.InlineRun{{Text: "  "}, {Text: "No response recorded yet", Tone: "dim"}}},
				Facts: map[string]any{"cardPart": "response", "empty": true},
			})
		}
	}

	if opts.dotsRow {
		if dots := values.RecordTurnDots(rec); len(dots) > 0 {
			focusedDot := focusedDotIndex(rec, dots, opts)
			body = append(body, buildCardDotsRows(cid, dots, innerW, focusedDot)...)
			if focusedDot >= 0 {
				body = append(body, buildInlineDotDetails(cid, dots[focusedDot], innerW)...)
			}
		}
	}

	if len(body) == 0 {
		body = append(body, cardMutedLineNode(cid+"/ref", rec.Ref().String()))
	}
	return body
}

func focusedDotIndex(rec values.Record, dots []values.TurnDot, opts cardRenderOptions) int {
	if opts.dotFocusTurn == "" || opts.dotFocusIdx < 0 || opts.dotFocusIdx >= len(dots) {
		return -1
	}
	if opts.dotFocusTurn == rec.Ref().ID || opts.dotFocusTurn == rec.Ref().String() {
		return opts.dotFocusIdx
	}
	return -1
}

func buildCardDotsRows(cid string, dots []values.TurnDot, innerW, focusedIdx int) []ochazukeui.ViewNode {
	if len(dots) == 0 {
		return nil
	}
	maxRowW := max(12, innerW)

	type rowAccum struct {
		runs        []ochazukeui.InlineRun
		width       int
		count       int
		hasFocusDot bool
	}
	var rows []rowAccum
	cur := rowAccum{runs: []ochazukeui.InlineRun{{Text: "  "}}, width: 2}

	for i, dot := range dots {
		icon := strings.TrimSpace(dot.Icon)
		if icon == "" {
			icon = "●"
		}
		tone := strings.TrimSpace(dot.Tone)
		if tone == "" {
			tone = "accent"
		}
		isFocused := i == focusedIdx
		var run ochazukeui.InlineRun
		var itemW int
		if isFocused {
			label := "▸" + icon + " "
			run = ochazukeui.InlineRun{Kind: "badge", Label: label, Tone: "focus"}
			itemW = ansi.StringWidth(label)
		} else {
			run = ochazukeui.InlineRun{Text: icon, Tone: tone}
			itemW = max(1, ansi.StringWidth(icon))
		}
		sep := "  "
		sepW := 2
		if cur.count > 0 && cur.width+sepW+itemW > maxRowW {
			rows = append(rows, cur)
			cur = rowAccum{runs: []ochazukeui.InlineRun{{Text: "  "}}, width: 2}
		}
		if cur.count > 0 {
			cur.runs = append(cur.runs, ochazukeui.InlineRun{Text: sep})
			cur.width += sepW
		}
		cur.runs = append(cur.runs, run)
		cur.width += itemW
		cur.count++
		if isFocused {
			cur.hasFocusDot = true
		}
	}
	if cur.count > 0 {
		rows = append(rows, cur)
	}

	nodes := make([]ochazukeui.ViewNode, 0, len(rows))
	for i, row := range rows {
		plain, _, _ := ochazukeui.CompileInlineRuns(row.runs, -1)
		facts := map[string]any{"cardPart": "dots", "dotCount": row.count}
		if row.hasFocusDot {
			facts["focusedDot"] = focusedIdx
		}
		nodes = append(nodes, ochazukeui.ViewNode{
			ID:    fmt.Sprintf("%s/dots/%d", cid, i),
			Kind:  ochazukeui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": plain, "runs": row.runs},
			Facts: facts,
		})
	}
	return nodes
}

func buildInlineDotDetails(cid string, dot values.TurnDot, innerW int) []ochazukeui.ViewNode {
	rail := ochazukeui.InlineRun{Text: "  │ ", Tone: "focus"}
	bodyW := max(10, innerW-4)

	icon := strings.TrimSpace(dot.Icon)
	if icon == "" {
		icon = "●"
	}
	label := singleLineText(dot.Label)
	if label == "" {
		label = formatDotKindLabel(dot.DotKind)
	}
	tone := strings.TrimSpace(dot.Tone)
	if tone == "" {
		tone = "accent"
	}
	title := singleLineText(dot.Title)

	// Line 1: colored Type pill + bold dot.Title
	headRuns := []ochazukeui.InlineRun{
		rail,
		{Kind: "badge", Label: " " + icon + " " + label + " ", Tone: tone},
	}
	if title != "" {
		headRuns = append(headRuns, ochazukeui.InlineRun{Text: " " + title, Tone: "title"})
	}
	headPlain, _, _ := ochazukeui.CompileInlineRuns(headRuns, -1)
	nodes := []ochazukeui.ViewNode{
		{
			ID:    cid + "/dot-detail/header",
			Kind:  ochazukeui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": headPlain, "runs": headRuns},
			Facts: map[string]any{"cardPart": "dotDetail", "dotDetailPart": "header", "dotKind": dot.DotKind},
		},
	}

	// Line 2: main content / target (Preview if non-empty, else URL / Path / Target), max 2 wrapped lines
	contentTone := "text"
	content := strings.TrimSpace(dot.Preview)
	if content == "" {
		contentTone = "muted"
		content = firstNonEmptySingleLine(dot.URL, dot.Path, dot.Target, dot.Ref.String())
	}
	if content != "" {
		for i, ln := range wrapClampLines(content, bodyW, 2) {
			runs := []ochazukeui.InlineRun{rail, {Text: ln, Tone: contentTone}}
			plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
			nodes = append(nodes, ochazukeui.ViewNode{
				ID:    fmt.Sprintf("%s/dot-detail/body/%d", cid, i),
				Kind:  ochazukeui.KindText,
				Tone:  contentTone,
				Box:   layout.Constraints{FixedH: 1},
				Props: map[string]any{"text": plain, "runs": runs},
				Facts: map[string]any{"cardPart": "dotDetail", "dotDetailPart": "body"},
			})
		}
	}

	// Line 3: compact action hints
	type hintPair struct{ key, desc string }
	hints := []hintPair{{key: "enter/o", desc: "open"}}
	if dot.URL != "" || dot.Path != "" || dot.DotKind == values.DotKindFile || dot.DotKind == values.DotKindLink {
		hints = append(hints, hintPair{key: "O", desc: "browser"})
	}
	if dot.Path != "" {
		hints = append(hints, hintPair{key: "R", desc: "reveal"})
	}
	hints = append(hints,
		hintPair{key: "y", desc: "copy"},
		hintPair{key: ".", desc: "actions"},
		hintPair{key: "esc", desc: "exit"},
	)
	hintRuns := []ochazukeui.InlineRun{rail}
	for i, h := range hints {
		if i > 0 {
			hintRuns = append(hintRuns, ochazukeui.InlineRun{Text: "  ", Tone: "muted"})
		}
		hintRuns = append(hintRuns,
			ochazukeui.InlineRun{Text: "[" + h.key + "]", Tone: "accent"},
			ochazukeui.InlineRun{Text: " " + h.desc, Tone: "muted"},
		)
	}
	hintPlain, _, _ := ochazukeui.CompileInlineRuns(hintRuns, -1)
	nodes = append(nodes, ochazukeui.ViewNode{
		ID:    cid + "/dot-detail/hints",
		Kind:  ochazukeui.KindText,
		Tone:  "muted",
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": hintPlain, "runs": hintRuns},
		Facts: map[string]any{"cardPart": "dotDetail", "dotDetailPart": "hints"},
	})
	return nodes
}

var paneAccentPalette = []string{
	"accent",
	"info",
	"success",
	"warning",
	"heading.1",
	"heading.2",
	"title",
	"error",
}

func paneAccentToken(rec values.Record) string {
	key := ""
	if ref, ok := rec.Field("pane").AsRef(); ok && !ref.IsZero() {
		key = ref.ID
	}
	if key == "" {
		key = strings.TrimSpace(rec.Field("pane").DisplayText())
	}
	if key == "" {
		key = strings.TrimSpace(rec.Field(values.TurnPaneTitleField).DisplayText())
	}
	if key == "" {
		key = strings.TrimSpace(rec.Field("sessionId").DisplayText())
	}
	if key == "" {
		key = rec.Ref().ID
	}
	if key == "" {
		return paneAccentPalette[0]
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return paneAccentPalette[int(h.Sum32())%len(paneAccentPalette)]
}

func turnStatusBadge(rec values.Record) (icon, label, tone string) {
	status := strings.ToLower(strings.TrimSpace(rec.Field("turnStatus").DisplayText()))
	switch status {
	case "done":
		return "✓", "Done", "success"
	case "running":
		return "▶", "Running", "accent"
	case "needs_input", "needs input":
		return "?", "Needs Input", "warning"
	case "interrupted":
		return "✕", "Interrupted", "error"
	}
	return "", "", ""
}

func resolveTurnPaneTitle(rec values.Record, fallback string) string {
	headTitle := singleLineText(rec.Field(values.TurnPaneTitleField).DisplayText())
	if headTitle == "" {
		if paneField := rec.Field("pane"); paneField.Name != "" {
			if ref, ok := paneField.AsRef(); ok {
				if target, err := rec.Resolve(ref); err == nil {
					headTitle = singleLineText(target.HumanTitle())
				}
			}
		}
	}
	if headTitle == "" {
		headTitle = fallback
	}
	return headTitle
}

func formatTurnTimestamp(raw string, display timestampDisplay) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	at, ok := parseTimestamp(raw)
	if !ok {
		return singleLineText(raw)
	}
	if display.relative {
		return display.format(raw)
	}
	return at.Format("Jan 2 3:04p")
}

func isPlaceholderTurnText(s string) bool {
	trimmed := strings.TrimSpace(s)
	return trimmed == "" || strings.EqualFold(trimmed, "NO_TOOL_CALL")
}

func cleanTurnResponseText(rec values.Record) string {
	if response := strings.TrimSpace(rec.Field("response").DisplayText()); !isPlaceholderTurnText(response) {
		return response
	}
	if summary := strings.TrimSpace(rec.Field("summary").DisplayText()); !isPlaceholderTurnText(summary) {
		return summary
	}
	return ""
}

func wrapClampLines(text string, width, maxLines int) []string {
	if maxLines <= 0 {
		return nil
	}
	if width < 4 {
		width = 4
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	rawLines := strings.Split(normalized, "\n")

	var wrapped []string
	overflowed := false
	for _, raw := range rawLines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		paraLines := wrapParagraph(trimmed, width)
		for _, ln := range paraLines {
			if len(wrapped) >= maxLines {
				overflowed = true
				break
			}
			wrapped = append(wrapped, ln)
		}
		if overflowed {
			break
		}
	}
	if len(wrapped) == 0 {
		return nil
	}
	if overflowed {
		last := len(wrapped) - 1
		wrapped[last] = truncateWithEllipsis(wrapped[last], width)
	}
	return wrapped
}

func wrapParagraph(text string, width int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	var cur strings.Builder
	curW := 0

	flush := func() {
		if cur.Len() > 0 {
			lines = append(lines, cur.String())
			cur.Reset()
			curW = 0
		}
	}

	for _, word := range words {
		wordW := ansi.StringWidth(word)
		if curW == 0 {
			if wordW <= width {
				cur.WriteString(word)
				curW = wordW
			} else {
				chunks := splitLongToken(word, width)
				for i := 0; i < len(chunks)-1; i++ {
					lines = append(lines, chunks[i])
				}
				last := chunks[len(chunks)-1]
				cur.WriteString(last)
				curW = ansi.StringWidth(last)
			}
			continue
		}
		if curW+1+wordW <= width {
			cur.WriteByte(' ')
			cur.WriteString(word)
			curW += 1 + wordW
			continue
		}
		flush()
		if wordW <= width {
			cur.WriteString(word)
			curW = wordW
		} else {
			chunks := splitLongToken(word, width)
			for i := 0; i < len(chunks)-1; i++ {
				lines = append(lines, chunks[i])
			}
			last := chunks[len(chunks)-1]
			cur.WriteString(last)
			curW = ansi.StringWidth(last)
		}
	}
	flush()
	return lines
}

func splitLongToken(word string, width int) []string {
	if width <= 0 {
		return []string{word}
	}
	var out []string
	var cur strings.Builder
	curW := 0
	for _, r := range word {
		rw := ansi.StringWidth(string(r))
		if rw <= 0 {
			rw = 1
		}
		if curW > 0 && curW+rw > width {
			out = append(out, cur.String())
			cur.Reset()
			curW = 0
		}
		cur.WriteRune(r)
		curW += rw
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func truncateWithEllipsis(line string, width int) string {
	const ellipsis = "…"
	if width <= 1 {
		return ellipsis
	}
	line = strings.TrimRight(line, " \t")
	if strings.HasSuffix(line, ellipsis) && ansi.StringWidth(line) <= width {
		return line
	}
	if ansi.StringWidth(line)+1 <= width {
		return line + ellipsis
	}
	cut := strings.TrimRight(ansi.Truncate(line, width-1, ""), " \t")
	return cut + ellipsis
}
