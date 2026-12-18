package ui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type cardRenderOptions struct {
	time           timestampDisplay
	style          string
	border         string
	lines          int
	gap            int
	colorBy        string
	paged          bool
	showZeroBadges bool
	hideBackEmpty  bool
	width          int
	focused        bool
	promptLines    int
	responseLines  int
	promptTone     string
	responseTone   string
	dotsRow        bool
	cardMaxWidth   int
	cardAlign      string
}

func (o cardRenderOptions) effectiveBodyWidth() int {
	cardW := o.width
	if o.cardMaxWidth > 0 && (cardW <= 0 || cardW > o.cardMaxWidth) {
		cardW = o.cardMaxWidth
	}
	if cardW <= 0 {
		cardW = 80
	}
	return max(12, cardW-4)
}

func cardOptionsFromParams(params values.Map) cardRenderOptions {
	args := values.Args(params)
	style := args.String("cardStyle", "")
	if style == "" {
		style = args.String("style", "")
	}
	if style == "" {
		style = "bordered"
	}
	border := args.String("cardBorder", "rounded")
	if border == "" {
		border = "rounded"
	}
	lines := args.Int("cardLines", 3)
	if lines < 1 {
		lines = 1
	}
	if lines > 6 {
		lines = 6
	}
	gap := max(0, args.Int("cardGap", 1))
	colorBy := args.String("cardColorBy", "noun")
	if colorBy == "" {
		colorBy = "noun"
	}
	promptTone := args.String("promptTone", "heading.1")
	if promptTone == "" {
		promptTone = "heading.1"
	}
	responseTone := args.String("responseTone", "text")
	if responseTone == "" {
		responseTone = "text"
	}
	return cardRenderOptions{
		time:           timestampDisplayFromParams(params),
		style:          style,
		border:         border,
		lines:          lines,
		gap:            gap,
		colorBy:        colorBy,
		paged:          args.Bool("cardPaged", true) && args.Bool("cardFlipEnabled", true),
		showZeroBadges: args.Bool("showZeroBadges", false),
		hideBackEmpty:  args.Bool("cardBackHideEmpty", true),
		width:          args.Int("width", 80),
		focused:        args.Bool("focused", false),
		promptLines:    max(0, args.Int("promptLines", 0)),
		responseLines:  max(0, args.Int("responseLines", 0)),
		promptTone:     promptTone,
		responseTone:   responseTone,
		dotsRow:        args.Bool("dotsRow", false),
		cardMaxWidth:   max(0, args.Int("cardMaxWidth", 0)),
		cardAlign:      args.String("cardAlign", ""),
	}
}

func cardSpecFor(rec values.Record) values.CardSpec {
	var spec values.CardSpec
	if pres := rec.Schema().Presentation; pres != nil {
		spec = pres.Card
	}
	if spec.Icon == "" {
		spec.Icon = rec.Schema().Icon
	}
	return spec
}

func cardAccentAndBg(rec values.Record, spec values.CardSpec, colorBy string) (accent, bg string) {
	switch colorBy {
	case "theme":
		return "", ""
	case "pane":
		return paneAccentToken(rec), spec.BgColor
	case "status":
		if tone := primaryStatusTone(rec, spec); tone != "" {
			return tone, spec.BgColor
		}
		return spec.EffectiveColor(), spec.BgColor
	default: // "noun"
		return spec.EffectiveColor(), spec.BgColor
	}
}

func primaryStatusTone(rec values.Record, spec values.CardSpec) string {
	for _, name := range spec.EyebrowFields {
		f := rec.Field(name)
		if f.Tone != "" {
			return f.Tone
		}
	}
	for _, f := range rec.Fields() {
		if f.Kind == values.FieldChoice && f.Tone != "" {
			return f.Tone
		}
	}
	return ""
}

func cardAnchorTitle(rec values.Record) string {
	if t := strings.TrimSpace(rec.HumanTitle()); t != "" {
		return singleLineText(t)
	}
	if t := strings.TrimSpace(rec.Title()); t != "" {
		return singleLineText(t)
	}
	return rec.Ref().String()
}

func buildPresentationCard(
	cid string,
	rec values.Record,
	index int,
	active bool,
	in values.ViewInput,
	opts cardRenderOptions,
	extraBadges []ochazukeui.Badge,
	relCounts []values.ChoiceOption,
	front func() []ochazukeui.ViewNode,
) ochazukeui.ViewNode {
	spec := cardSpecFor(rec)
	accent, bg := cardAccentAndBg(rec, spec, opts.colorBy)
	title := cardAnchorTitle(rec)

	faceIdx := 0
	expanded := false
	totalFaces := 1
	if in.Nav == nil {
		opts.paged = false
	}
	if opts.paged {
		totalFaces = values.CardFaceCount(rec)
	}
	if in.Nav != nil {
		if totalFaces > 1 {
			faceIdx = in.Nav.CardPage(rec.Ref()) % totalFaces
		}
		expanded = in.Nav.CardExpanded(rec.Ref())
	}

	if faceIdx == 0 && !expanded && front != nil && len(relCounts) > 0 {
		extraBadges = append([]ochazukeui.Badge(nil), extraBadges...)
		for _, count := range relCounts {
			if count.Count > 0 || opts.showZeroBadges {
				extraBadges = append(extraBadges, ochazukeui.Badge{Text: fmt.Sprintf("%s %d", count.Label, count.Count), Tone: count.Tone})
			}
		}
	}
	var badgeRow []ochazukeui.Badge
	if faceIdx == 0 && front != nil {
		badgeRow, extraBadges = extraBadges, nil
	}
	faceLabel := cardFaceLabel(spec, faceIdx)
	var titleRuns []ochazukeui.InlineRun
	if opts.promptLines > 0 || opts.responseLines > 0 {
		titleRuns = buildStructuredCardTitleRuns(rec, spec, accent, title, faceLabel, faceIdx, totalFaces, expanded, active && opts.focused, opts.time, extraBadges)
	} else {
		titleRuns = buildCardTitleRuns(rec, spec, accent, title, faceLabel, faceIdx, totalFaces, expanded, active && opts.focused, opts.colorBy, extraBadges)
	}
	if faceIdx == 0 && front != nil {
		// Column-front cards carry their badges on a separate row. Keep
		// their title cues as text so the title follows the card's background.
		for i := range titleRuns {
			run := &titleRuns[i]
			if run.Kind == "badge" {
				run.Kind, run.Text, run.Label = "", run.Label, ""
				run.Tone = strings.TrimSuffix(run.Tone, ".badge")
			}
		}
	}

	var body []ochazukeui.ViewNode
	switch {
	case faceIdx > 0:
		body = buildBackFaceCardBody(cid, rec, spec, faceIdx, opts)
	case expanded:
		body = buildExpandedCardBody(cid, rec, opts)
	case front != nil:
		body = front()
	case opts.promptLines > 0 || opts.responseLines > 0:
		body = buildStructuredFrontCardBody(cid, rec, opts)
	default:
		body = buildFrontFaceCardBody(cid, rec, spec, accent, opts.lines, relCounts, opts.showZeroBadges, opts.time)
		if opts.dotsRow {
			if dots := values.RecordTurnDots(rec); len(dots) > 0 {
				body = append(body, buildCardDotsRows(cid, dots, opts.effectiveBodyWidth())...)
			}
		}
	}

	facts := map[string]any{
		"active":     active,
		"nounKind":   rec.Kind(),
		"cardStyle":  opts.style,
		"cardPage":   faceIdx,
		"cardPages":  totalFaces,
		"cardFace":   faceLabel,
		"expanded":   expanded,
		"anchorText": title,
	}
	props := map[string]any{
		"collapsed":  len(body) == 0,
		"seam":       "collapsed",
		"titleRuns":  titleRuns,
		"cardAccent": accent,
		"cardBg":     bg,
		"cardIndex":  index,
		"cardFace":   faceLabel,
		"cardPage":   faceIdx,
		"cardPages":  totalFaces,
		"expanded":   expanded,
	}
	return ochazukeui.ViewNode{
		ID:        cid,
		Kind:      ochazukeui.KindCard,
		Title:     title,
		Ref:       coreRef(rec.Ref()),
		Focusable: true,
		Badges:    badgeRow,
		Facts:     facts,
		Props:     props,
		Children:  body,
	}
}

func cardFaceLabel(spec values.CardSpec, faceIdx int) string {
	if faceIdx == 0 {
		return "Front"
	}
	if idx := faceIdx - 1; idx >= 0 && idx < len(spec.Faces) && spec.Faces[idx].Label != "" {
		return spec.Faces[idx].Label
	}
	if faceIdx == 1 {
		return "Back"
	}
	return fmt.Sprintf("Page %d", faceIdx+1)
}

func pageDots(current, total int) string {
	if total <= 1 || total > 6 {
		return ""
	}
	var b strings.Builder
	for i := range total {
		if i == current {
			b.WriteRune('●')
		} else {
			b.WriteRune('○')
		}
	}
	return b.String()
}

func buildCardTitleRuns(
	rec values.Record,
	spec values.CardSpec,
	accent, title, faceLabel string,
	faceIdx, totalFaces int,
	expanded, isFocused bool,
	colorBy string,
	extraBadges []ochazukeui.Badge,
) []ochazukeui.InlineRun {
	runs := make([]ochazukeui.InlineRun, 0, 10)
	iconTone := accent
	if iconTone == "" {
		iconTone = "accent"
	}
	if spec.Icon != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: spec.Icon + " ", Tone: iconTone})
	}
	kindLabel := rec.Kind()
	if kindLabel != "" {
		badgeTone := "accent"
		if colorBy != "theme" && spec.EffectiveColor() != "" {
			if strings.HasPrefix(spec.EffectiveColor(), "noun.") {
				badgeTone = spec.EffectiveColor() + ".badge"
			} else {
				badgeTone = spec.EffectiveColor()
			}
		}
		runs = append(runs,
			ochazukeui.InlineRun{Kind: "badge", Label: " " + kindLabel + " ", Tone: badgeTone},
			ochazukeui.InlineRun{Text: " "},
		)
	}
	runs = append(runs, ochazukeui.InlineRun{Text: title, Tone: "title"})

	for _, b := range extraBadges {
		if (b.Text == "" && b.Tone == "") || b.Text == "▸" {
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

func buildStructuredCardTitleRuns(
	rec values.Record,
	spec values.CardSpec,
	accent, fallbackTitle, faceLabel string,
	faceIdx, totalFaces int,
	expanded, isFocused bool,
	display timestampDisplay,
	extraBadges []ochazukeui.Badge,
) []ochazukeui.InlineRun {
	runs := make([]ochazukeui.InlineRun, 0, 12)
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

	headTitle := resolveTurnPaneTitle(rec, fallbackTitle)
	runs = append(runs, ochazukeui.InlineRun{Text: headTitle, Tone: "title"})

	harness := singleLineText(rec.Field("harness").DisplayText())
	model := singleLineText(rec.Field("agentModel").DisplayText())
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
	for _, tsField := range []string{"startedAt", "createdAt", "updatedAt"} {
		if ts := formatTurnTimestamp(rec.Field(tsField).DisplayText(), display); ts != "" {
			runs = append(runs, ochazukeui.InlineRun{Text: " · " + ts, Tone: "muted"})
			break
		}
	}

	for _, b := range extraBadges {
		if (b.Text == "" && b.Tone == "") || b.Text == "▸" {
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

func recordStatusIcon(rec values.Record) (string, string) {
	for _, f := range rec.Fields() {
		if !f.IsStatus() && len(f.Choices) == 0 {
			continue
		}
		val := strings.TrimSpace(f.DisplayText())
		if val == "" {
			continue
		}
		for _, opt := range f.Choices {
			if strings.EqualFold(opt.Value, val) || strings.EqualFold(opt.Label, val) {
				if opt.Icon != "" {
					tone := opt.Tone
					if tone == "" {
						tone = f.Tone
					}
					return opt.Icon, tone
				}
			}
		}
	}
	return "", ""
}

func buildFrontFaceCardBody(
	cid string,
	rec values.Record,
	spec values.CardSpec,
	accent string,
	cardLines int,
	relCounts []values.ChoiceOption,
	showZeroBadges bool,
	display timestampDisplay,
) []ochazukeui.ViewNode {
	maxBody := cardLines - 1
	if maxBody <= 0 {
		return nil
	}
	var body []ochazukeui.ViewNode
	usedFields := map[string]bool{"title": true}
	if sf := rec.Schema().SummaryField; sf != "" {
		usedFields[sf] = true
	}

	// Line 2: Eyebrow pills, active toggles, relation counts, and subtitle cue.
	if len(body) < maxBody {
		if row := buildCardEyebrowRow(cid+"/eyebrow", rec, spec, accent, relCounts, showZeroBadges, usedFields, display); row != nil {
			body = append(body, *row)
		}
	}

	// Line 3: Preview / summary / description snippet (or fallback metadata cue).
	if len(body) < maxBody {
		if row := buildCardPreviewRow(cid+"/preview", rec, spec, usedFields, display); row != nil {
			body = append(body, *row)
		}
	}

	// Line 4: Structured metadata footer (metaFields + ref/timestamp).
	if len(body) < maxBody {
		if row := buildCardMetaRow(cid+"/meta", rec, spec, usedFields, display); row != nil {
			body = append(body, *row)
		}
	}

	// Lines 5..6 (or filling up to maxBody if earlier sections were sparse):
	// pull remaining populated fields so cards consistently deliver rich 3–4 line density.
	if len(body) < maxBody {
		for _, f := range rec.DetailFields() {
			if len(body) >= maxBody {
				break
			}
			if usedFields[f.Name] || f.IsToggle() {
				continue
			}
			val := singleLineText(resolveFieldDisplay(rec, f, display))
			if val == "" || val == "—" {
				continue
			}
			usedFields[f.Name] = true
			body = append(body, cardKVLineNode(cid+"/extra/"+f.Name, cardFieldLabel(f), val, f.Tone))
		}
	}

	// Guarantee at least ref/kind cue if a sparse record produced fewer than maxBody lines.
	if len(body) < maxBody && !usedFields["__ref"] {
		usedFields["__ref"] = true
		body = append(body, cardMutedLineNode(cid+"/ref", rec.Ref().String()))
	}
	return body
}

func buildCardEyebrowRow(
	id string,
	rec values.Record,
	spec values.CardSpec,
	accent string,
	relCounts []values.ChoiceOption,
	showZeroBadges bool,
	used map[string]bool,
	display timestampDisplay,
) *ochazukeui.ViewNode {
	runs := []ochazukeui.InlineRun{{Text: "  "}}
	added := 0
	appendBadge := func(label, tone string) {
		if label == "" {
			return
		}
		if added > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: " "})
		}
		if tone == "" {
			tone = accent
		}
		if tone == "" {
			tone = "accent"
		}
		runs = append(runs, ochazukeui.InlineRun{Kind: "badge", Label: " " + label + " ", Tone: tone})
		added++
	}

	for _, name := range spec.EyebrowFields {
		f := rec.Field(name)
		if f.IsToggle() {
			text, tone, on := f.Presentation()
			if on && text != "" {
				used[name] = true
				appendBadge(text, tone)
			}
			continue
		}
		val := singleLineText(resolveFieldDisplay(rec, f, display))
		if val == "" {
			continue
		}
		used[name] = true
		tone := f.Tone
		if tone == "" && added == 0 {
			tone = accent
		}
		appendBadge(val, tone)
	}

	for _, name := range spec.ToggleFields {
		if used[name] {
			continue
		}
		f := rec.Field(name)
		if !f.IsToggle() {
			continue
		}
		text, tone, on := f.Presentation()
		if on && text != "" {
			used[name] = true
			appendBadge(text, tone)
		}
	}

	for _, count := range relCounts {
		if count.Count == 0 && !showZeroBadges {
			continue
		}
		appendBadge(fmt.Sprintf("%s %d", count.Label, count.Count), count.Tone)
	}

	if spec.SubtitleField != "" && !used[spec.SubtitleField] {
		f := rec.Field(spec.SubtitleField)
		if val := singleLineText(resolveFieldDisplay(rec, f, display)); val != "" {
			used[spec.SubtitleField] = true
			prefix := ""
			if added > 0 {
				prefix = "  "
			}
			if _, ok := f.AsRef(); ok && f.Kind != values.FieldTime {
				prefix += "↗ "
			}
			runs = append(runs, ochazukeui.InlineRun{Text: prefix + val, Tone: "muted"})
			added++
		}
	}

	if added == 0 {
		// Fallback to populated DefaultColumns for sparse records.
		for _, name := range rec.Schema().DefaultColumns {
			if used[name] {
				continue
			}
			f := rec.Field(name)
			if val := singleLineText(resolveFieldDisplay(rec, f, display)); val != "" {
				used[name] = true
				appendBadge(val, f.Tone)
				if added >= 3 {
					break
				}
			}
		}
	}
	if added == 0 {
		return nil
	}
	plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
	return &ochazukeui.ViewNode{
		ID:    id,
		Kind:  ochazukeui.KindText,
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": plain, "runs": runs},
	}
}

var cardPreviewFallbacks = []string{"summary", "description", "body", "prompt", "command", "content", "message", "notes", "value", "url", "filePath"}

func buildCardPreviewRow(id string, rec values.Record, spec values.CardSpec, used map[string]bool, display timestampDisplay) *ochazukeui.ViewNode {
	candidates := make([]string, 0, len(cardPreviewFallbacks)+1)
	if spec.PreviewField != "" {
		candidates = append(candidates, spec.PreviewField)
	}
	candidates = append(candidates, cardPreviewFallbacks...)
	for _, name := range candidates {
		if used[name] {
			continue
		}
		f := rec.Field(name)
		val := singleLineText(resolveFieldDisplay(rec, f, display))
		if val == "" {
			continue
		}
		used[name] = true
		if len([]rune(val)) > 120 {
			val = string([]rune(val)[:119]) + "…"
		}
		runs := []ochazukeui.InlineRun{
			{Text: "  "},
			{Text: val, Tone: "text"},
		}
		return &ochazukeui.ViewNode{
			ID:    id,
			Kind:  ochazukeui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": "  " + val, "runs": runs},
		}
	}
	return nil
}

func buildCardMetaRow(id string, rec values.Record, spec values.CardSpec, used map[string]bool, display timestampDisplay) *ochazukeui.ViewNode {
	var parts []string
	for _, name := range spec.MetaFields {
		if used[name] {
			continue
		}
		f := rec.Field(name)
		val := singleLineText(resolveFieldDisplay(rec, f, display))
		if val == "" {
			continue
		}
		used[name] = true
		if _, ok := f.AsRef(); ok && f.Kind != values.FieldTime {
			val = "↗ " + val
		}
		parts = append(parts, cardFieldLabel(f)+": "+val)
	}
	if len(parts) == 0 {
		if updated := singleLineText(display.field(rec.Field("updatedAt"))); updated != "" && !used["updatedAt"] {
			used["updatedAt"] = true
			parts = append(parts, "Updated: "+updated)
		}
		if len(parts) == 0 {
			used["__ref"] = true
			parts = append(parts, rec.Ref().String())
		}
	}
	text := strings.Join(parts, " · ")
	return cardMutedLineNodePtr(id, text)
}

func buildBackFaceCardBody(cid string, rec values.Record, spec values.CardSpec, faceIdx int, opts cardRenderOptions) []ochazukeui.ViewNode {
	fields, hidden := cardDetailFields(rec, opts.hideBackEmpty)
	properties := make([]cardDetailRow, 0, len(fields))
	if idx := faceIdx - 1; idx >= 0 && idx < len(spec.Faces) {
		for _, name := range spec.Faces[idx].Fields {
			for i, f := range fields {
				if f.Name == name {
					properties = append(properties, cardPropertyRow(cid, f, opts.time))
					fields = append(fields[:i], fields[i+1:]...)
					break
				}
			}
		}
	}
	for _, f := range fields {
		properties = append(properties, cardPropertyRow(cid, f, opts.time))
	}

	edges, err := rec.Relations()
	relations := make([]cardDetailRow, 0, len(edges))
	for i, edge := range edges {
		value := fmt.Sprintf("%s (position %d)", edge.Target, edge.Position)
		if len(edge.Meta) > 0 {
			value += " " + cardDetailValue(edge.Meta)
		}
		relations = append(relations, cardDetailRow{id: fmt.Sprintf("%s/relation/%d", cid, i), label: rec.RelationCaption(edge), value: value})
	}
	labelWidth := max(cardLabelWidth(properties, opts.width), cardLabelWidth(relations, opts.width))
	body := cardDetailLines(properties, labelWidth, true)
	switch {
	case err != nil:
		body = append(body, cardKVLineNode(cid+"/relations/error", "Relations", err.Error(), "error"))
	case len(relations) == 0:
		body = append(body, cardMutedLineNode(cid+"/relations", "Relations: none"))
	default:
		body = append(body, cardMutedLineNode(cid+"/relations", "Relations"))
		body = append(body, cardDetailLines(relations, labelWidth, true)...)
	}
	return withEmptyPropertiesFooter(body, cid, hidden)
}

func cardPropertyRow(cid string, f values.Field, display timestampDisplay) cardDetailRow {
	value := cardDetailValue(f.Value)
	if f.Kind == values.FieldTime {
		if relative := display.field(f); relative != "" && relative != value {
			value = relative + " (" + value + ")"
		}
	}
	return cardDetailRow{id: cid + "/prop/" + f.Name, label: f.Name, value: value, tone: f.Tone}
}

func cardDetailValue(value any) string {
	switch v := value.(type) {
	case nil:
		return "—"
	case values.Ref:
		return v.String()
	case string:
		if v == "" || strings.ContainsAny(v, "\n\r\t") {
			return fmt.Sprintf("%q", v)
		}
		return v
	default:
		if data, err := json.Marshal(v); err == nil {
			return string(data)
		}
		return fmt.Sprint(value)
	}
}

func buildExpandedCardBody(cid string, rec values.Record, opts cardRenderOptions) []ochazukeui.ViewNode {
	props, hidden := cardDetailFields(rec, opts.hideBackEmpty)
	rows := make([]cardDetailRow, 0, len(props))
	for _, f := range props {
		var val, tone string
		if f.IsToggle() {
			val, tone, _ = f.Presentation()
		} else {
			val = singleLineText(resolveFieldDisplay(rec, f, opts.time))
			tone = f.Tone
		}
		if val == "" {
			val = "—"
			tone = "muted"
		}
		rows = append(rows, cardDetailRow{id: cid + "/prop/" + f.Name, label: cardFieldLabel(f), value: val, tone: tone})
	}
	body := cardDetailLines(rows, cardLabelWidth(rows, opts.width), false)
	return withEmptyPropertiesFooter(body, cid, hidden)
}

type cardDetailRow struct{ id, label, value, tone string }

func cardDetailFields(rec values.Record, hideEmpty bool) ([]values.Field, int) {
	fields := rec.DetailFields()
	if !hideEmpty {
		return fields, 0
	}
	visible := fields[:0]
	for _, field := range fields {
		if !field.IsEmptyValue() {
			visible = append(visible, field)
		}
	}
	return visible, len(fields) - len(visible)
}

func cardLabelWidth(rows []cardDetailRow, width int) int {
	labelWidth := 0
	for _, row := range rows {
		labelWidth = max(labelWidth, ansi.StringWidth(row.label))
	}
	return min(labelWidth, max(1, (width-8)/3))
}

func cardDetailLines(rows []cardDetailRow, width int, wrapping bool) []ochazukeui.ViewNode {
	nodes := make([]ochazukeui.ViewNode, 0, len(rows))
	for _, row := range rows {
		label := ansi.Truncate(row.label, width, "…")
		line := cardKVLineNode(row.id, label, row.value, row.tone)
		pad := strings.Repeat(" ", width-ansi.StringWidth(label))
		runs := line.Props["runs"].([]ochazukeui.InlineRun)
		runs[1].Text += pad
		line.Props["text"] = "  " + label + ": " + pad + row.value
		if wrapping {
			line.Box = layout.Constraints{}
		}
		nodes = append(nodes, line)
	}
	return nodes
}

func cardKVLineNode(id, label, value, valueTone string) ochazukeui.ViewNode {
	if valueTone == "" {
		valueTone = "text"
	}
	runs := []ochazukeui.InlineRun{
		{Text: "  "},
		{Text: label + ": ", Tone: "muted"},
		{Text: value, Tone: valueTone},
	}
	return ochazukeui.ViewNode{
		ID:    id,
		Kind:  ochazukeui.KindText,
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": "  " + label + ": " + value, "runs": runs},
	}
}

func cardMutedLineNode(id, text string) ochazukeui.ViewNode {
	return ochazukeui.ViewNode{
		ID:    id,
		Kind:  ochazukeui.KindText,
		Tone:  "muted",
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": "  " + text},
	}
}

func cardMutedLineNodePtr(id, text string) *ochazukeui.ViewNode {
	n := cardMutedLineNode(id, text)
	return &n
}

func resolveFieldDisplay(rec values.Record, f values.Field, display timestampDisplay) string {
	if f.Kind == values.FieldTime {
		return display.field(f)
	}
	if f.Name == "pane" {
		if paneTitle := singleLineText(rec.Field(values.TurnPaneTitleField).DisplayText()); paneTitle != "" {
			return paneTitle
		}
	}
	if ref, ok := f.AsRef(); ok {
		if target, err := rec.Resolve(ref); err == nil {
			if title := strings.TrimSpace(target.HumanTitle()); title != "" {
				return title
			}
		}
		return ref.String()
	}
	return display.field(f)
}

func singleLineText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.Join(strings.Fields(s), " ")
}

func cardStyleScrollProps(scroll ochazukeui.ViewNode, opts cardRenderOptions) ochazukeui.ViewNode {
	if scroll.Props == nil {
		scroll.Props = map[string]any{}
	}
	scroll.Props["cardStyle"] = opts.style
	scroll.Props["cardBorder"] = opts.border
	scroll.Props["cardLines"] = opts.lines
	scroll.Props["cardColorBy"] = opts.colorBy
	scroll.Props["cardPaged"] = opts.paged
	if opts.cardMaxWidth > 0 {
		scroll.Props["cardMaxWidth"] = opts.cardMaxWidth
	}
	if opts.cardAlign != "" {
		scroll.Props["cardAlign"] = opts.cardAlign
	}
	switch opts.style {
	case "joined", "stacked-bg", "divider":
		scroll.Gap = 0
	case "borderless":
		scroll.Gap = max(1, opts.gap)
	default:
		scroll.Gap = opts.gap
	}
	return scroll
}
