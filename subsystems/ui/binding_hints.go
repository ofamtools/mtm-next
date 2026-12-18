package ui

import (
	"fmt"
	"slices"
	"strings"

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
	grid := bindingHintGridForWidth(id+"/grid", hints, width, maxRows)
	grid.Focusable = false

	showDivider := args.Bool("showDivider", true)
	children := make([]ochazukeui.ViewNode, 0, 2)
	if showDivider {
		dividerW := width
		if dividerW <= 0 {
			dividerW = 80
		}
		children = append(children, ochazukeui.ViewNode{
			ID:        id + "/divider",
			Kind:      ochazukeui.KindText,
			Tone:      "border",
			Focusable: false,
			Box:       layout.Constraints{FixedH: 1},
			Props:     map[string]any{"text": strings.Repeat("─", dividerW)},
		})
	}
	children = append(children, grid)

	gridRows := grid.Box.FixedH
	if gridRows <= 0 {
		if len(grid.Children) > 0 {
			gridRows = min(maxRows, max(1, (len(grid.Children)+defaultHintGridCols-1)/defaultHintGridCols))
		} else {
			gridRows = 1
		}
	}
	totalH := gridRows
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
			"hints":        grid.Facts["hints"],
			"shown":        grid.Facts["shown"],
			"overflow":     grid.Facts["overflow"],
			"maxRows":      maxRows,
		},
		Children: children,
	}, nil
}
