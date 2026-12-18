package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const (
	minHintGridColW     = 12
	maxHintGridCols     = 4
	defaultHintGridCols = 3
)

// bindingHintGrid preserves dispatch order and groups alternate keys under one
// label. Without an explicit pane width, ochazuke's KindGrid derives the column
// count from MinColW and the live viewport width.
func bindingHintGrid(id string, hints []values.Hint) ochazukeui.ViewNode {
	return bindingHintGridForWidth(id, hints, 0, 0)
}

// bindingHintGridForWidth builds a compact, width-adaptive KindGrid of key-hint
// badges. When width > 0 it bounds columns to 1..4; when maxRows > 0 it bounds
// total rendered cells and replaces excess hints with a muted "+N more" badge.
func bindingHintGridForWidth(id string, hints []values.Hint, width, maxRows int) ochazukeui.ViewNode {
	labels, keys := groupBindingHints(hints)
	if len(labels) == 0 {
		return ochazukeui.ViewNode{
			ID:    id,
			Kind:  ochazukeui.KindGrid,
			Facts: map[string]any{"hints": 0, "shown": 0, "overflow": 0, "cols": 0},
		}
	}

	var keyWidth, labelWidth int
	for _, label := range labels {
		keyWidth = max(keyWidth, displayWidth(strings.Join(keys[label], "/")))
		labelWidth = max(labelWidth, displayWidth(label))
	}
	minColW := max(minHintGridColW, keyWidth+labelWidth+4)
	cols := hintGridColumns(width, minColW, len(labels))

	visible := labels
	overflow := 0
	if maxRows > 0 {
		effCols := cols
		if effCols <= 0 {
			effCols = min(len(labels), defaultHintGridCols)
		}
		capacity := max(1, effCols*maxRows)
		if len(labels) > capacity {
			keep := max(0, capacity-1)
			overflow = len(labels) - keep
			visible = labels[:keep]
		}
	}

	children := make([]ochazukeui.ViewNode, 0, len(visible)+1)
	for i, label := range visible {
		key := strings.Join(keys[label], "/")
		pad := strings.Repeat(" ", max(1, keyWidth-displayWidth(key)+1))
		runs := []ochazukeui.InlineRun{
			{Kind: "badge", Label: " " + key + " ", Tone: "accent"},
			{Text: pad + label},
		}
		plain := " " + key + " " + pad + label
		children = append(children, ochazukeui.ViewNode{
			ID:   fmt.Sprintf("%s/%d", id, i),
			Kind: ochazukeui.KindText,
			Box:  layout.Constraints{FixedH: 1},
			Props: map[string]any{
				"text": plain,
				"runs": runs,
			},
		})
	}
	if overflow > 0 {
		more := fmt.Sprintf("+%d more", overflow)
		runs := []ochazukeui.InlineRun{
			{Kind: "badge", Label: " … ", Tone: "muted"},
			{Text: " " + more, Tone: "muted"},
		}
		children = append(children, ochazukeui.ViewNode{
			ID:   id + "/overflow",
			Kind: ochazukeui.KindText,
			Box:  layout.Constraints{FixedH: 1},
			Props: map[string]any{
				"text": " …  " + more,
				"runs": runs,
			},
		})
	}

	grid := ochazukeui.ViewNode{
		ID:       id,
		Kind:     ochazukeui.KindGrid,
		Cols:     cols,
		MinColW:  minColW,
		Children: children,
		Facts: map[string]any{
			"hints":    len(labels),
			"shown":    len(visible),
			"overflow": overflow,
			"cols":     cols,
			"minColW":  minColW,
		},
	}
	if cols > 0 && len(children) > 0 {
		grid.Box = layout.Constraints{FixedH: (len(children) + cols - 1) / cols}
	}
	return grid
}

// hintGridColumns computes a responsive column count bounded to 1..4.
// A non-positive width returns 0 so ochazuke derives columns from MinColW.
func hintGridColumns(width, minColW, count int) int {
	if count <= 0 || width <= 0 {
		return 0
	}
	colW := max(1, minColW)
	fit := max(1, width/colW)
	return min(fit, count, maxHintGridCols)
}

func groupBindingHints(hints []values.Hint) ([]string, map[string][]string) {
	var labels []string
	keys := make(map[string][]string, len(hints))
	for _, h := range hints {
		key := strings.TrimSpace(h.Key)
		label := strings.TrimSpace(h.Label)
		if key == "" && label == "" {
			continue
		}
		if _, ok := keys[label]; !ok {
			labels = append(labels, label)
		}
		if key != "" && !slices.Contains(keys[label], key) {
			keys[label] = append(keys[label], key)
		}
	}
	return labels, keys
}

// decodeBindingHints accepts either []values.Hint or pure-data slices of
// {key, label} maps passed through ViewParams.
func decodeBindingHints(raw any) []values.Hint {
	switch list := raw.(type) {
	case []values.Hint:
		return slices.Clone(list)
	case []map[string]any:
		out := make([]values.Hint, 0, len(list))
		for _, item := range list {
			if h, ok := hintFromMap(item); ok {
				out = append(out, h)
			}
		}
		return out
	case []any:
		out := make([]values.Hint, 0, len(list))
		for _, item := range list {
			switch v := item.(type) {
			case values.Hint:
				out = append(out, v)
			case map[string]any:
				if h, ok := hintFromMap(v); ok {
					out = append(out, h)
				}
			}
		}
		return out
	}
	return nil
}

func hintFromMap(m map[string]any) (values.Hint, bool) {
	args := values.Args(m)
	key := strings.TrimSpace(args.String("key", ""))
	label := strings.TrimSpace(args.String("label", ""))
	if key == "" && label == "" {
		return values.Hint{}, false
	}
	ref, _ := args.Ref("target")
	return values.Hint{Key: key, Label: label, Target: ref}, true
}

// buildBindingFooter renders a sticky, non-focusable, non-scrollable footer bar
// showing contextual key bindings for the currently focused item/region.
func buildBindingFooter(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "binding-footer")
	args := values.Args(in.Params)
	if !args.Bool("enabled", true) {
		return ochazukeui.ViewNode{
			ID:        id,
			Kind:      ochazukeui.KindVStack,
			Focusable: false,
			Box:       layout.Constraints{FixedH: 0},
			Facts:     map[string]any{"enabled": false, "hints": 0, "stickyFooter": true},
		}, nil
	}

	hints := slices.Clone(in.FooterHints)
	if extra := decodeBindingHints(in.Params["extraHints"]); len(extra) > 0 {
		hints = append(hints, extra...)
	}
	if len(hints) == 0 {
		if fallback := decodeBindingHints(in.Params["fallbackHints"]); len(fallback) > 0 {
			hints = fallback
		} else if static := decodeBindingHints(in.Params["hints"]); len(static) > 0 {
			hints = static
		}
	}

	maxRows := args.Int("maxRows", 2)
	if maxRows < 1 {
		maxRows = 2
	}
	width := args.Int("width", 0)
	if width <= 0 && in.TerminalSize.Width > 0 {
		width = in.TerminalSize.Width
	}
	if width <= 0 {
		width = 80
	}
	pageLoading := args.Bool("pageLoading", false)
	loadingLabel := strings.TrimSpace(args.String("loadingLabel", ""))
	if loadingLabel == "" {
		loadingLabel = "◌ Loading…"
	}
	bar := buildCompactHintBar(id+"/bar", hints, width, maxRows, pageLoading, loadingLabel)
	bar.Focusable = false

	showDivider := args.Bool("showDivider", true)
	children := make([]ochazukeui.ViewNode, 0, 2)
	if showDivider {
		children = append(children, ochazukeui.ViewNode{
			ID:        id + "/divider",
			Kind:      ochazukeui.KindText,
			Tone:      "border",
			Focusable: false,
			Box:       layout.Constraints{FixedH: 1},
			Props:     map[string]any{"text": strings.Repeat("─", width)},
		})
	}
	children = append(children, bar)

	barRows := max(1, bar.Box.FixedH)
	totalH := barRows
	if showDivider {
		totalH++
	}

	return ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindVStack,
		Focusable: false,
		Box:       layout.Constraints{FixedH: totalH},
		Facts: map[string]any{
			"enabled":      true,
			"stickyFooter": true,
			"compact":      true,
			"loading":      pageLoading,
			"hints":        bar.Facts["hints"],
			"shown":        bar.Facts["shown"],
			"overflow":     bar.Facts["overflow"],
			"maxRows":      maxRows,
		},
		Children: children,
	}, nil
}

type compactHintItem struct {
	runs  []ochazukeui.InlineRun
	width int
}

// buildCompactHintBar packs grouped keycap pill badges horizontally across at
// most maxRows centered lines, optionally pinning a loading pill on the right.
func buildCompactHintBar(id string, hints []values.Hint, width, maxRows int, pageLoading bool, loadingLabel string) ochazukeui.ViewNode {
	if width <= 0 {
		width = 80
	}
	if maxRows < 1 {
		maxRows = 2
	}
	labels, keys := groupBindingHints(hints)
	items := make([]compactHintItem, 0, len(labels))
	for _, label := range labels {
		key := strings.Join(keys[label], "/")
		var runs []ochazukeui.InlineRun
		w := 0
		if key != "" {
			pill := " " + key + " "
			runs = append(runs, ochazukeui.InlineRun{Kind: "badge", Label: pill, Tone: "accent"})
			w += displayWidth(pill)
		}
		if label != "" {
			text := label
			if key != "" {
				text = " " + label
			}
			runs = append(runs, ochazukeui.InlineRun{Text: text, Tone: "muted"})
			w += displayWidth(text)
		}
		if w > 0 {
			items = append(items, compactHintItem{runs: runs, width: w})
		}
	}

	var loadingRun ochazukeui.InlineRun
	loadingW := 0
	if pageLoading {
		pill := " " + loadingLabel + " "
		loadingRun = ochazukeui.InlineRun{Kind: "badge", Label: pill, Tone: "info"}
		loadingW = displayWidth(pill)
	}

	rowLimit := func(rowIdx int) int {
		if pageLoading && rowIdx == 0 {
			return max(12, width-loadingW-2)
		}
		return width
	}

	const sepW = 2
	var rows [][]compactHintItem
	var rowWidths []int
	shown := 0
	for _, item := range items {
		if len(rows) == 0 {
			rows = append(rows, []compactHintItem{item})
			rowWidths = append(rowWidths, item.width)
			shown++
			continue
		}
		last := len(rows) - 1
		if rowWidths[last]+sepW+item.width <= rowLimit(last) {
			rows[last] = append(rows[last], item)
			rowWidths[last] += sepW + item.width
			shown++
			continue
		}
		if len(rows) < maxRows {
			rows = append(rows, []compactHintItem{item})
			rowWidths = append(rowWidths, item.width)
			shown++
			continue
		}
		break
	}

	overflow := len(items) - shown
	if overflow > 0 && len(rows) > 0 {
		last := len(rows) - 1
		limit := rowLimit(last)
		for len(rows[last]) > 0 {
			moreW := displayWidth(fmt.Sprintf(" +%d more ", overflow))
			if rowWidths[last]+sepW+moreW <= limit {
				break
			}
			popped := rows[last][len(rows[last])-1]
			rows[last] = rows[last][:len(rows[last])-1]
			rowWidths[last] -= popped.width
			if len(rows[last]) > 0 {
				rowWidths[last] -= sepW
			}
			shown--
			overflow++
		}
		morePill := fmt.Sprintf(" +%d more ", overflow)
		moreItem := compactHintItem{
			runs:  []ochazukeui.InlineRun{{Kind: "badge", Label: morePill, Tone: "muted"}},
			width: displayWidth(morePill),
		}
		if len(rows[last]) > 0 {
			rowWidths[last] += sepW
		}
		rows[last] = append(rows[last], moreItem)
		rowWidths[last] += moreItem.width
	}

	if len(rows) == 0 {
		rows = [][]compactHintItem{nil}
		rowWidths = []int{0}
	}

	rowNodes := make([]ochazukeui.ViewNode, 0, len(rows))
	for rIdx, line := range rows {
		var lineRuns []ochazukeui.InlineRun
		for i, item := range line {
			if i > 0 {
				lineRuns = append(lineRuns, ochazukeui.InlineRun{Text: "  ", Tone: "muted"})
			}
			lineRuns = append(lineRuns, item.runs...)
		}
		contentW := rowWidths[rIdx]
		var runs []ochazukeui.InlineRun
		if pageLoading && rIdx == 0 {
			if contentW == 0 {
				if pad := width - loadingW; pad > 0 {
					runs = append(runs, ochazukeui.InlineRun{Text: strings.Repeat(" ", pad)})
				}
				runs = append(runs, loadingRun)
			} else {
				centerPad := max(0, (width-contentW)/2)
				if centerPad+contentW+2+loadingW <= width {
					if centerPad > 0 {
						runs = append(runs, ochazukeui.InlineRun{Text: strings.Repeat(" ", centerPad)})
					}
					runs = append(runs, lineRuns...)
					gap := width - centerPad - contentW - loadingW
					runs = append(runs, ochazukeui.InlineRun{Text: strings.Repeat(" ", gap)}, loadingRun)
				} else {
					runs = append(runs, lineRuns...)
					gap := max(1, width-contentW-loadingW)
					runs = append(runs, ochazukeui.InlineRun{Text: strings.Repeat(" ", gap)}, loadingRun)
				}
			}
		} else {
			if pad := (width - contentW) / 2; pad > 0 && contentW > 0 {
				runs = append(runs, ochazukeui.InlineRun{Text: strings.Repeat(" ", pad)})
			}
			runs = append(runs, lineRuns...)
		}
		plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
		rowNodes = append(rowNodes, ochazukeui.ViewNode{
			ID:        fmt.Sprintf("%s/row/%d", id, rIdx),
			Kind:      ochazukeui.KindText,
			Focusable: false,
			Box:       layout.Constraints{FixedH: 1},
			Props:     map[string]any{"text": plain, "runs": runs},
		})
	}

	return ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindVStack,
		Focusable: false,
		Box:       layout.Constraints{FixedH: len(rowNodes)},
		Facts: map[string]any{
			"hints":    len(labels),
			"shown":    shown,
			"overflow": overflow,
			"rows":     len(rowNodes),
			"compact":  true,
			"loading":  pageLoading,
		},
		Children: rowNodes,
	}
}

func pillChipNode(cid string, rec values.Record, cursorSelected bool) ochazukeui.ViewNode {
	return pillChipNodeWithOptions(cid, rec, cursorSelected, false)
}

func pillChipNodeWithOptions(cid string, rec values.Record, cursorSelected, removableOverride bool) ochazukeui.ViewNode {
	selected, _ := rec.Field("selected").AsBool()
	active, _ := rec.Field("active").AsBool()
	disabled, _ := rec.Field("disabled").AsBool()
	recRemovable, _ := rec.Field("removable").AsBool()
	removable := removableOverride || recRemovable
	recTone := strings.TrimSpace(rec.Field("tone").DisplayText())
	rowGroup := strings.TrimSpace(rec.Field("rowGroup").DisplayText())
	if rowGroup == "" {
		rowGroup = strings.TrimSpace(rec.Field("group").DisplayText())
	}
	label := rec.Title()
	if removable && !strings.HasPrefix(label, "✕") {
		label = "✕ " + label
	}
	if selected {
		label = "✓ " + label
	}
	if cursorSelected {
		label = "▸ " + label
	}
	tone := "muted"
	switch {
	case cursorSelected:
		tone = "focus"
	case disabled:
		tone = "dim"
		if recTone == "info" || recTone == "muted" || recTone == "dim" {
			tone = recTone
		}
	case removable:
		tone = "info"
		if recTone != "" && recTone != "muted" {
			tone = recTone
		}
	case active || selected:
		tone = "info"
		if recTone != "" && recTone != "muted" {
			tone = recTone
		}
	}
	pill := " " + label + " "
	pillW := max(displayWidth(pill), ansi.StringWidth(pill))
	facts := map[string]any{
		"pill":      true,
		"selected":  cursorSelected || selected,
		"active":    active || selected || removable,
		"disabled":  disabled,
		"removable": removable,
	}
	if rowGroup != "" {
		facts["rowGroup"] = rowGroup
	}
	return ochazukeui.ViewNode{
		ID: cid, Kind: ochazukeui.KindText, Ref: coreRef(rec.Ref()), Tone: tone,
		Box:   layout.Constraints{FixedH: 1, FixedW: pillW},
		Props: map[string]any{"text": pill, "runs": []ochazukeui.InlineRun{{Kind: "badge", Label: pill, Tone: tone}}},
		Facts: facts,
	}
}

func chipRowGroup(chip ochazukeui.ViewNode) string {
	if chip.Facts == nil {
		return ""
	}
	if g, ok := chip.Facts["rowGroup"].(string); ok {
		if trimmed := strings.TrimSpace(g); trimmed != "" {
			return trimmed
		}
	}
	if g, ok := chip.Facts["group"].(string); ok {
		if trimmed := strings.TrimSpace(g); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func pillChipRows(id string, chips []ochazukeui.ViewNode, perRow int, align string, maxW int) ochazukeui.ViewNode {
	type chipSection struct {
		group string
		chips []ochazukeui.ViewNode
	}
	var sections []chipSection
	sectionIndex := make(map[string]int)
	for _, chip := range chips {
		g := chipRowGroup(chip)
		idx, ok := sectionIndex[g]
		if !ok {
			idx = len(sections)
			sectionIndex[g] = idx
			sections = append(sections, chipSection{group: g})
		}
		sections[idx].chips = append(sections[idx].chips, chip)
	}

	type packedRow struct {
		group string
		chips []ochazukeui.ViewNode
	}
	var groups []packedRow
	for _, sec := range sections {
		var cur []ochazukeui.ViewNode
		curW := 0
		for _, chip := range sec.chips {
			w := max(1, chip.Box.FixedW)
			if len(cur) > 0 && ((perRow > 0 && len(cur) >= perRow) || (maxW > 0 && curW+1+w > maxW)) {
				groups = append(groups, packedRow{group: sec.group, chips: cur})
				cur, curW = nil, 0
			}
			if len(cur) > 0 {
				curW++
			}
			cur, curW = append(cur, chip), curW+w
		}
		if len(cur) > 0 {
			groups = append(groups, packedRow{group: sec.group, chips: cur})
		}
	}

	rows := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedH: len(groups)}}
	for rIdx, packed := range groups {
		line := packed.chips
		rowID := fmt.Sprintf("%s/row-%d", id, rIdx)
		rowW := max(0, len(line)-1)
		for _, c := range line {
			rowW += max(1, c.Box.FixedW)
		}
		var rowFacts map[string]any
		if packed.group != "" {
			rowFacts = map[string]any{"rowGroup": packed.group}
		}
		inner := ochazukeui.ViewNode{
			ID:       rowID + "/pills",
			Kind:     ochazukeui.KindHStack,
			Gap:      1,
			Box:      layout.Constraints{FixedH: 1, FixedW: rowW},
			Facts:    rowFacts,
			Children: line,
		}
		if align == "center" || align == "right" {
			outerKids := []ochazukeui.ViewNode{{ID: rowID + "/lead", Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}}, inner}
			if align == "center" {
				outerKids = append(outerKids, ochazukeui.ViewNode{ID: rowID + "/trail", Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}})
			}
			rows.Children = append(rows.Children, ochazukeui.ViewNode{
				ID:       rowID,
				Kind:     ochazukeui.KindHStack,
				Box:      layout.Constraints{FixedH: 1},
				Facts:    rowFacts,
				Children: outerKids,
			})
			continue
		}
		inner.ID = rowID
		rows.Children = append(rows.Children, inner)
	}
	return rows
}
