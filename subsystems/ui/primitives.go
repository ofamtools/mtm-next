package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func (r *ViewRegistry) registerPrimitives() {
	for _, entry := range []struct {
		key string
		fn  func(values.ViewInput) (ochazukeui.ViewNode, error)
	}{
		{values.ContentKindText, buildPrimitiveItem(values.ContentKindText)},
		{values.ContentKindBadge, buildPrimitiveItem(values.ContentKindBadge)},
		{values.ContentKindField, buildPrimitiveItem(values.ContentKindField)},
		{values.ContentKindDivider, buildPrimitiveItem(values.ContentKindDivider)},
		{values.ViewKeyContentStack, buildContentStack},
		{"swatch-strip", buildSwatchStrip},
		{"keyboard", buildKeyboard},
	} {
		r.Register(AdapterFunc{Name: entry.key, Fn: entry.fn})
	}
	r.registerInlinePrimitives()
	r.registerMarkdownPrimitives()
}

var primitiveTones = map[string]string{
	"text": "text", "muted": "muted", "accent": "accent", "info": "info",
	"success": "success", "warning": "warning", "error": "error", "title": "title", "focus": "focus",
}

func primitiveTone(tone, fallback string) string {
	if t, ok := primitiveTones[strings.ToLower(strings.TrimSpace(tone))]; ok {
		return t
	}
	return fallback
}

func primitiveRecord(in values.ViewInput) (values.Record, bool) {
	rec, err := inputRecord(in)
	return rec, err == nil
}

func primitiveRef(rec values.Record, hasRec bool) *core.Ref {
	if !hasRec || rec.Ref().IsZero() {
		return nil
	}
	return coreRef(rec.Ref())
}

func interpolatePrimitive(text string, rec values.Record, hasRec bool) string {
	if !hasRec || text == "" {
		return text
	}
	return interpolate(text, rec)
}

func buildPrimitiveItem(kind string) func(values.ViewInput) (ochazukeui.ViewNode, error) {
	return func(in values.ViewInput) (ochazukeui.ViewNode, error) {
		args := values.Args(in.Params)
		rec, hasRec := primitiveRecord(in)
		item := values.ContentItem{
			Kind:  kind,
			Text:  args.String("text", ""),
			Label: args.String("label", ""),
			Field: args.String("field", ""),
			Tone:  args.String("tone", ""),
			Bold:  args.Bool("bold", false),
		}
		node := renderContentItem(nodeID(in, kind), item, rec, hasRec, args.Int("width", 0))
		node.Ref = primitiveRef(rec, hasRec)
		return node, nil
	}
}

func buildContentStack(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, values.ViewKeyContentStack)
	args := values.Args(in.Params)
	rec, hasRec := primitiveRecord(in)
	items, err := values.DecodeContentItems(in.Params["items"])
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	width := args.Int("width", 0)
	kids := make([]ochazukeui.ViewNode, 0, max(1, len(items)))
	for i, item := range items {
		kids = append(kids, renderContentItem(fmt.Sprintf("%s/%d", id, i), item, rec, hasRec, width))
	}
	if len(kids) == 0 {
		empty := textNode(id+"/empty", "Empty content stack · press a to add a line", "muted")
		empty.Box = layout.Constraints{FixedH: 1}
		kids = append(kids, empty)
	}
	return ochazukeui.ViewNode{
		ID:       id,
		Kind:     ochazukeui.KindVStack,
		Gap:      max(0, args.Int("gap", 0)),
		Ref:      primitiveRef(rec, hasRec),
		Box:      layout.Constraints{Flex: 1},
		Facts:    map[string]any{"primitive": values.ViewKeyContentStack, "lineCount": len(items)},
		Children: kids,
	}, nil
}

func renderContentItem(id string, item values.ContentItem, rec values.Record, hasRec bool, width int) ochazukeui.ViewNode {
	switch values.NormalizeContentKind(item.Kind) {
	case values.ContentKindBadge:
		return renderBadgeItem(id, item, rec, hasRec)
	case values.ContentKindField:
		return renderFieldItem(id, item, rec, hasRec)
	case values.ContentKindDivider:
		return renderDividerItem(id, item, rec, hasRec, width)
	case values.ContentKindRow:
		return renderRowItem(id, item, rec, hasRec, width)
	default:
		return renderTextItem(id, item, rec, hasRec)
	}
}

func renderTextItem(id string, item values.ContentItem, rec values.Record, hasRec bool) ochazukeui.ViewNode {
	props := map[string]any{"text": interpolatePrimitive(item.Text, rec, hasRec)}
	if item.Bold {
		props["bold"] = true
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindText, Tone: primitiveTone(item.Tone, "text"),
		Box: layout.Constraints{FixedH: 1}, Props: props,
		Facts: map[string]any{"primitive": values.ContentKindText, "bold": item.Bold},
	}
}

func renderBadgeItem(id string, item values.ContentItem, rec values.Record, hasRec bool) ochazukeui.ViewNode {
	text := strings.TrimSpace(interpolatePrimitive(item.Text, rec, hasRec))
	tone := primitiveTone(item.Tone, "accent")
	pill := " " + text + " "
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindText, Tone: tone, Box: layout.Constraints{FixedH: 1},
		Badges: []ochazukeui.Badge{{Text: text, Tone: tone}},
		Props:  map[string]any{"text": pill, "runs": []ochazukeui.InlineRun{{Kind: "badge", Label: pill, Tone: tone}}},
		Facts:  map[string]any{"primitive": values.ContentKindBadge},
	}
}

func renderFieldItem(id string, item values.ContentItem, rec values.Record, hasRec bool) ochazukeui.ViewNode {
	fieldName := strings.TrimSpace(item.Field)
	label := interpolatePrimitive(item.Label, rec, hasRec)
	var val, valTone string
	if hasRec && fieldName != "" {
		f := rec.Field(fieldName)
		val = f.DisplayText()
		if label == "" {
			label = fieldLabel(f)
		}
		valTone = primitiveTone(item.Tone, primitiveTone(f.Tone, "text"))
	} else {
		if fieldName != "" {
			val = "{{" + fieldName + "}}"
		}
		valTone = primitiveTone(item.Tone, "muted")
	}
	runs := []ochazukeui.InlineRun{{Text: val, Tone: valTone}}
	plain := val
	if label != "" {
		runs = []ochazukeui.InlineRun{{Text: label + ": ", Tone: "muted"}, {Text: val, Tone: valTone}}
		plain = label + ": " + val
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindText, Tone: valTone, Box: layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": plain, "runs": runs},
		Facts: map[string]any{"primitive": values.ContentKindField, "field": fieldName},
	}
}

func renderDividerItem(id string, item values.ContentItem, rec values.Record, hasRec bool, width int) ochazukeui.ViewNode {
	label := strings.TrimSpace(interpolatePrimitive(item.Label, rec, hasRec))
	if label == "" && item.Text != "" {
		label = strings.TrimSpace(interpolatePrimitive(item.Text, rec, hasRec))
	}
	line := "─── " + label + " ───"
	if label == "" {
		w := 24
		if width > 0 {
			w = max(3, min(width, 60))
		}
		line = strings.Repeat("─", w)
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindText, Tone: primitiveTone(item.Tone, "muted"),
		Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": line},
		Facts: map[string]any{"primitive": values.ContentKindDivider},
	}
}

func renderRowItem(id string, item values.ContentItem, rec values.Record, hasRec bool, width int) ochazukeui.ViewNode {
	kids := make([]ochazukeui.ViewNode, 0, len(item.Children))
	for i, ch := range item.Children {
		child := renderContentItem(fmt.Sprintf("%s/%d", id, i), ch, rec, hasRec, width)
		text, _ := child.Props["text"].(string)
		if i == len(item.Children)-1 && values.NormalizeContentKind(ch.Kind) == values.ContentKindText {
			child.Box = layout.Constraints{FixedH: 1, Flex: 1}
		} else {
			child.Box = layout.Constraints{FixedH: 1, FixedW: max(1, len([]rune(text)))}
		}
		kids = append(kids, child)
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1},
		Facts: map[string]any{"primitive": values.ContentKindRow, "count": len(kids)}, Children: kids,
	}
}

func swatchStripCompactMode(params values.Map) string {
	args := values.Args(params)
	mode := strings.ToLower(strings.TrimSpace(args.String("swatchStripCompactMode", args.String("compactMode", "runs"))))
	if mode == "middle" || mode == "none" {
		return mode
	}
	return "runs"
}

// swatchStripRuns turns a slice of records into a horizontal swatch strip:
// 3-char solid background blocks separated by gap, centered dark-contrast
// glyphs for active statuses in glyphMap, and configurable compaction when
// the item count exceeds maxItems. Shared by both the swatch-strip primitive
// and record-header related status strips.
func swatchStripRuns(items []values.Record, in values.ViewInput, defaultStatusField, tonePrefix string) (runs []ochazukeui.InlineRun, shownCount, hiddenCount int) {
	args := values.Args(in.Params)
	statusField := strings.TrimSpace(args.String("statusField", defaultStatusField))
	if statusField == "" {
		statusField = "status"
	}
	swatch := args.String("swatch", "   ")
	if swatch == "" {
		swatch = "   "
	}
	gap := args.String("gap", " ")
	fallbackTone := strings.TrimSpace(args.String("fallbackTone", "muted"))
	if fallbackTone == "" {
		fallbackTone = "muted"
	}
	toneMap := decodeStringMap(in.Params["toneMap"])
	glyphMap := decodeStringMap(in.Params["glyphMap"])
	showGlyphs := args.Bool("swatchStripGlyphs", true) && args.Bool("statusIcons", true)
	glyphTone := strings.TrimSpace(args.String("glyphTone", "swatch.glyph"))
	if glyphTone == "" {
		glyphTone = "swatch.glyph"
	}
	compactMode := swatchStripCompactMode(in.Params)
	maxItems := args.Int("swatchStripMaxItems", args.Int("maxItems", 10))
	if _, hasExplicit := in.Params["maxItems"]; hasExplicit && in.Params["swatchStripMaxItems"] == nil {
		maxItems = args.Int("maxItems", 10)
	}
	overflowFmt := args.String("overflowFormat", "...%d...")
	if overflowFmt == "" {
		overflowFmt = "...%d..."
	}
	overflowTone := strings.TrimSpace(args.String("overflowTone", "muted"))
	if overflowTone == "" {
		overflowTone = "muted"
	}

	makeSwatchRun := func(ch values.Record) ochazukeui.InlineRun {
		status := strings.ToLower(strings.TrimSpace(ch.Field(statusField).DisplayText()))
		bg := strings.TrimSpace(toneMap[status])
		if bg == "" && tonePrefix != "" && status != "" {
			bg = tonePrefix + status
		}
		if bg == "" {
			if fTone := strings.TrimSpace(ch.Field(statusField).Tone); fTone != "" {
				bg = fTone
			} else {
				bg = fallbackTone
			}
		}
		if showGlyphs {
			if glyph := strings.TrimSpace(glyphMap[status]); glyph != "" {
				return ochazukeui.InlineRun{Text: " " + glyph + " ", Tone: glyphTone, Bg: bg}
			}
		}
		return ochazukeui.InlineRun{Text: swatch, Bg: bg}
	}

	type statusRun struct {
		start, end int
		compact    bool
	}
	spans := []statusRun{{start: 0, end: len(items)}}
	if maxItems > 0 && len(items) > maxItems {
		switch compactMode {
		case "middle":
			edge := max(1, (maxItems-2)/2)
			if edge*2 >= len(items) {
				edge = max(1, maxItems/2)
			}
			spans = []statusRun{{0, edge, false}, {edge, len(items) - edge, true}, {len(items) - edge, len(items), false}}
		case "runs":
			spans = nil
			previous := ""
			for i, item := range items {
				status := strings.ToLower(strings.TrimSpace(item.Field(statusField).DisplayText()))
				if i == 0 || status != previous {
					spans = append(spans, statusRun{start: i, end: i + 1})
				} else {
					spans[len(spans)-1].end = i + 1
				}
				previous = status
			}
			for slots := len(items); slots > maxItems; {
				longest, length := -1, 3
				for i, span := range spans {
					if n := span.end - span.start; !span.compact && n > length {
						longest, length = i, n
					}
				}
				if longest < 0 {
					break
				}
				spans[longest].compact = true
				slots -= length - 3
			}
		}
	}
	appendRun := func(run ochazukeui.InlineRun) {
		if len(runs) > 0 && gap != "" {
			runs = append(runs, ochazukeui.InlineRun{Text: gap})
		}
		runs = append(runs, run)
	}
	appendSwatch := func(item values.Record) {
		appendRun(makeSwatchRun(item))
		shownCount++
	}
	for _, span := range spans {
		if !span.compact {
			for _, item := range items[span.start:span.end] {
				appendSwatch(item)
			}
			continue
		}
		start, end := span.start, span.end
		if compactMode == "runs" {
			appendSwatch(items[start])
			start++
			end--
		}
		hidden := end - start
		hiddenCount += hidden
		overflowText := overflowFmt
		if strings.Contains(overflowFmt, "%") {
			overflowText = fmt.Sprintf(overflowFmt, hidden)
		}
		appendRun(ochazukeui.InlineRun{Text: overflowText, Tone: overflowTone})
		if end < span.end {
			appendSwatch(items[end])
		}
	}
	return runs, shownCount, hiddenCount
}

// buildSwatchStrip renders one horizontal line of solid-colored swatches (e.g.
// 3-space blocks separated by " "), one per child record, colored by each
// child's statusField through toneMap (never blank/transparent). Statuses in
// glyphMap center a dark-contrast glyph in the middle cell; strips exceeding
// maxItems compact according to compactMode using overflowFormat (default "...%d...").
func buildSwatchStrip(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "swatch-strip")
	args := values.Args(in.Params)
	rec, hasRec := primitiveRecord(in)
	childKind := strings.TrimSpace(args.String("childKind", ""))
	if childKind == "" && hasRec {
		childKind = rec.Kind()
	}
	parentField := strings.TrimSpace(args.String("parentField", ""))
	statusField := strings.TrimSpace(args.String("statusField", "status"))

	var children []values.Record
	if hasRec && !rec.Ref().IsZero() && childKind != "" {
		seen := map[values.Ref]bool{rec.Ref(): true}
		reader := surfaceReaderFor(in, rec)
		if reader != nil && parentField != "" {
			if set, err := reader.Query(values.QuerySpec{Kind: childKind, Where: values.Map{parentField: rec.Ref()}, Limit: 256}); err == nil {
				for _, ch := range set.Items() {
					if !seen[ch.Ref()] {
						seen[ch.Ref()] = true
						children = append(children, ch)
					}
				}
			}
		}
		if len(children) == 0 {
			for _, ch := range rec.Related(childKind).Items() {
				if !seen[ch.Ref()] {
					seen[ch.Ref()] = true
					children = append(children, ch)
				}
			}
		}
	}

	runs, shownCount, hiddenCount := swatchStripRuns(children, in, statusField, "")
	plain := ""
	if len(runs) > 0 {
		plain, _, _ = ochazukeui.CompileInlineRuns(runs, -1)
	} else if empty := args.String("emptyText", ""); empty != "" {
		plain = empty
		runs = []ochazukeui.InlineRun{{Text: empty, Tone: "muted"}}
	}
	props := map[string]any{"text": plain}
	if len(runs) > 0 {
		props["runs"] = runs
	}
	return ochazukeui.ViewNode{
		ID:    id,
		Kind:  ochazukeui.KindText,
		Ref:   primitiveRef(rec, hasRec),
		Box:   layout.Constraints{FixedH: 1},
		Props: props,
		Facts: map[string]any{
			"primitive":   "swatch-strip",
			"childKind":   childKind,
			"parentField": parentField,
			"statusField": statusField,
			"swatchCount": len(children),
			"shownCount":  shownCount,
			"hiddenCount": hiddenCount,
			"shown":       shownCount,
			"hidden":      hiddenCount,
			"total":       len(children),
			"compactMode": swatchStripCompactMode(in.Params),
		},
	}, nil
}

func decodeStringMap(raw any) map[string]string {
	out := map[string]string{}
	switch m := raw.(type) {
	case map[string]string:
		for k, v := range m {
			out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	case map[string]any:
		for k, v := range m {
			if s, ok := v.(string); ok {
				out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(s)
			}
		}
	}
	return out
}
