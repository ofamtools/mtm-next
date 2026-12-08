package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const (
	maxInlineEnumOptions = 4
	maxTreeRowChips      = 3
)

type resolvedRefCell struct {
	text string
	tone string
}

// tableCellValue resolves reference-typed fields to human titles (matching
// Show/Detail) while caching resolved targets across a table viewport.
func tableCellValue(rec values.Record, f values.Field, cache map[values.Ref]resolvedRefCell) (string, string) {
	_, isRefValue := f.Value.(values.Ref)
	if isRefValue || f.Kind == values.FieldRef || f.RefKind != "" {
		if ref, ok := f.AsRef(); ok {
			if hit, exists := cache[ref]; exists {
				return hit.text, hit.tone
			}
			cell := resolvedRefCell{text: f.DisplayText(), tone: f.Tone}
			if linked, err := rec.ResolveReference(f); err == nil {
				cell = resolvedRefCell{text: "↗ " + linked.HumanTitle(), tone: "accent"}
			}
			if cache != nil {
				cache[ref] = cell
			}
			return cell.text, cell.tone
		}
	}
	text, tone, _ := f.Presentation()
	return text, tone
}

// treeRowChips projects compact schema-driven choice/status badges from a
// noun's DefaultColumns onto tree/outline rows without special-casing any kind.
func treeRowChips(in values.ViewInput, rec values.Record, existing []ochazukeui.Badge) []ochazukeui.Badge {
	schema := rec.Schema()
	if len(schema.DefaultColumns) == 0 {
		return nil
	}
	var hidden []string
	if in.Nav != nil {
		hidden = in.Nav.HiddenColumns()
	}
	seen := make(map[string]bool, len(existing))
	for _, badge := range existing {
		seen[strings.Trim(badge.Text, "[]")] = true
	}
	var chips []ochazukeui.Badge
	for _, col := range schema.DefaultColumns {
		if len(chips) >= maxTreeRowChips {
			break
		}
		if col == schema.SummaryField || slices.Contains(schema.SummaryFields, col) || slices.Contains(hidden, col) {
			continue
		}
		f := rec.Field(col)
		if f.Kind != values.FieldChoice {
			continue
		}
		val := strings.TrimSpace(f.DisplayText())
		if val == "" || seen[val] {
			continue
		}
		seen[val] = true
		chips = append(chips, ochazukeui.Badge{
			Text: "[" + val + "]",
			Tone: choiceTone(f, val),
		})
	}
	return chips
}

func choiceTone(f values.Field, value string) string {
	for _, ch := range f.Choices {
		if ch.Value == value && ch.Tone != "" {
			return ch.Tone
		}
	}
	if f.Tone != "" {
		return f.Tone
	}
	return "muted"
}

// rowCursorGlyph returns the non-color leading cursor glyph for a table/picker
// row ("▸" focused selected, "›" unfocused selected, " " unselected).
func rowCursorGlyph(in values.ViewInput, selected bool) string {
	if !selected {
		return " "
	}
	if values.Args(in.Params).Bool("focused", true) {
		return "▸"
	}
	return "›"
}

// markTreeSelectionGutter sets a 1-cell non-color focus cursor ("▸"/"›") in
// column 0 of a KindTree without mutating TreeNode.Label.
func markTreeSelectionGutter(node ochazukeui.ViewNode, in values.ViewInput) ochazukeui.ViewNode {
	if node.Kind != ochazukeui.KindTree {
		return node
	}
	selected, ok := node.Props["selected"].(int)
	if !ok || selected < 0 {
		return node
	}
	nodes, ok := node.Props["nodes"].([]ochazukeui.TreeNode)
	if !ok || len(nodes) == 0 {
		return node
	}
	glyph := rowCursorGlyph(in, true)
	tone := "focus"
	if glyph != "▸" {
		tone = "accent"
	}
	rowIdx := 0
	updated := markTreeNodesGutter(nodes, selected, &rowIdx, glyph, tone)
	node.Props = maps.Clone(node.Props)
	node.Props["nodes"] = updated
	node.Props["gutter"] = true
	return node
}

func markTreeNodesGutter(nodes []ochazukeui.TreeNode, selected int, rowIdx *int, glyph, tone string) []ochazukeui.TreeNode {
	out := slices.Clone(nodes)
	for i := range out {
		if *rowIdx == selected {
			out[i].Gutter = glyph
			out[i].GutterTone = tone
		} else {
			out[i].Gutter = ""
			out[i].GutterTone = ""
		}
		*rowIdx++
		if len(out[i].Children) > 0 && (out[i].Expanded == nil || *out[i].Expanded) {
			out[i].Children = markTreeNodesGutter(out[i].Children, selected, rowIdx, glyph, tone)
		}
	}
	return out
}

func (r *ViewRegistry) anyRowDecorated(visible values.RecordSet, decorators []string) bool {
	if len(decorators) == 0 {
		return false
	}
	for _, rec := range visible.Items() {
		if badgeText(r.decorators.Decorate(decorators, rec)) != "" {
			return true
		}
	}
	return false
}

func formatEditChoice(raw string) string {
	return humanizeLabel(raw)
}

func editChoiceRadioWidth(options []string) int {
	if len(options) == 0 {
		return 0
	}
	total := 0
	for i, opt := range options {
		if i > 0 {
			total += 2
		}
		total += 4 + len([]rune(opt))
	}
	return total
}

func shouldUseCompactEditPicker(options []string, width, maxLabelW int) bool {
	if len(options) > maxInlineEnumOptions {
		return true
	}
	if width <= 0 {
		return false
	}
	labelCol := max(24, maxLabelW+4)
	avail := max(28, width-labelCol)
	return editChoiceRadioWidth(options) > avail
}

func isEmptyEditValue(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) == ""
	default:
		return strings.TrimSpace(fmt.Sprint(v)) == ""
	}
}
