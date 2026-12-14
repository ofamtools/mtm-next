package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func (p RegionProjector) showScopeBadge() bool {
	settings := p.projector.activeSettings(p.output)
	pageSettings := p.page.Settings()
	if pageSettings == nil || sameSettingsReader(pageSettings, settings.source) {
		return settings.showScopeBadge
	}
	return pageSettings.Bool("region.showScopeBadge", true)
}

func withScopeProps(node ochazukeui.ViewNode, r values.Region, target *values.ScopeTarget, index, total int) ochazukeui.ViewNode {
	if !r.HasActiveScope() {
		return node
	}
	id := r.ScopeID()
	label := id
	for _, scope := range r.AvailableScopes() {
		if scope.ID == id && scope.Label != "" {
			label = scope.Label
			break
		}
	}
	node.Props = maps.Clone(node.Props)
	builder := newNodeBuilder(node).
		WithProp("scopeID", id).
		WithProp("scopeLabel", label).
		WithProp("scopeIndex", index).
		WithProp("scopeTotal", total)
	if target != nil {
		builder = builder.WithProp("highlightSpan", scopeSpan(*target))
	}
	return builder.Node()
}

func regionScopeProps(content ochazukeui.ViewNode) values.Map {
	if _, ok := content.Props["scopeID"]; !ok {
		return nil
	}
	props := values.Map{}
	for _, name := range []string{"scopeID", "scopeLabel", "scopeIndex", "scopeTotal", "highlightSpan"} {
		if value, ok := content.Props[name]; ok {
			props[name] = value
		}
	}
	return props
}

func scopeBadge(props values.Map) ochazukeui.Badge {
	label, _ := props["scopeLabel"].(string)
	index, _ := props["scopeIndex"].(int)
	total, _ := props["scopeTotal"].(int)
	return ochazukeui.Badge{Text: fmt.Sprintf("%s %d/%d", label, index, total), Tone: "accent"}
}

func scopeSpan(target values.ScopeTarget) values.Map {
	return values.Map{
		"recordRef": target.RecordRef, "field": target.Field, "kind": target.Kind,
		"line": target.Line, "startCol": target.StartCol, "endCol": target.EndCol, "label": target.Label,
	}
}

// recordScopeLine retrieves the source line for the chosen field. Targets from
// non-text properties may have a label without a span into their display text.
func recordScopeLine(target *values.ScopeTarget, rec values.Record) (line string, start, end int, ok bool) {
	if target == nil || target.Kind == "section" || rec.Ref() != target.RecordRef {
		return "", 0, 0, false
	}
	raw := rec.Field(target.Field).DisplayText()
	lines := strings.Split(raw, "\n")
	if target.Line >= 0 && target.Line < len(lines) {
		line := lines[target.Line]
		if start, end := target.StartCol, target.EndCol; start >= 0 && start < end && end <= len(line) {
			return line, start, end, true
		}
	}
	return target.Label, 0, len(target.Label), target.Label != ""
}

// scopeRowSpan projects a source range into a rendered label, allowing
// decorations such as template checkmarks before the title. If the active
// field is outside the layout, its selected text accompanies the label.
func scopeRowSpan(row, line string, start, end int) (string, ochazukeui.ToneSpan) {
	if span, ok := existingScopeSpan(row, line, start, end); ok {
		return row, span
	}
	text := line[start:end]
	span := ochazukeui.ToneSpan{To: utf8.RuneCountInString(text), Tone: "link"}
	if row != "" {
		text += " · " + row
	}
	return text, span
}

func existingScopeSpan(text, line string, start, end int) (ochazukeui.ToneSpan, bool) {
	pos := strings.Index(text, line)
	if pos < 0 {
		return ochazukeui.ToneSpan{}, false
	}
	return ochazukeui.ToneSpan{
		From: utf8.RuneCountInString(text[:pos+start]), To: utf8.RuneCountInString(text[:pos+end]), Tone: "link",
	}, true
}

func highlightTreeRow(node *ochazukeui.TreeNode, target *values.ScopeTarget, rec values.Record) {
	line, start, end, ok := recordScopeLine(target, rec)
	if !ok {
		return
	}
	var span ochazukeui.ToneSpan
	node.Label, span = scopeRowSpan(node.Label, line, start, end)
	node.LabelSpans = append(node.LabelSpans, span)
}

func highlightTableRow(row *ochazukeui.TableRowSpec, target *values.ScopeTarget, rec values.Record, cols []string, hasDecorators bool) {
	line, start, end, ok := recordScopeLine(target, rec)
	if !ok || len(cols) == 0 {
		return
	}
	column := slices.Index(cols, target.Field)
	if column < 0 {
		column = max(0, slices.Index(cols, "title"))
	}
	if hasDecorators {
		column++
	}
	cell, _ := row.Cells[column].(string)
	text, span := scopeRowSpan(cell, line, start, end)
	row.Cells[column] = text
	if extra := column + 1 - len(row.CellSpans); extra > 0 {
		row.CellSpans = append(row.CellSpans, make([][]ochazukeui.ToneSpan, extra)...)
	}
	row.CellSpans[column] = append(row.CellSpans[column], span)
}

func shiftCellSpans(row *ochazukeui.TableRowSpec) {
	if len(row.CellSpans) > 0 {
		row.CellSpans = append([][]ochazukeui.ToneSpan{nil}, row.CellSpans...)
	}
}

func sectionHighlight(target *values.ScopeTarget, ref values.Ref, label string) []ochazukeui.ToneSpan {
	if target == nil || target.Kind != "section" || target.RecordRef != ref || target.Label != label {
		return nil
	}
	return []ochazukeui.ToneSpan{{From: 0, To: utf8.RuneCountInString(label), Tone: "selected"}}
}

func highlightScopeCard(card ochazukeui.ViewNode, target *values.ScopeTarget, rec values.Record) ochazukeui.ViewNode {
	line, start, end, ok := recordScopeLine(target, rec)
	if !ok {
		return card
	}
	card.Props = maps.Clone(card.Props)
	if card.Props == nil {
		card.Props = values.Map{}
	}
	if runs, ok := ochazukeui.DecodeInlineRuns(card.Props["titleRuns"]); ok {
		text, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
		if span, shown := existingScopeSpan(text, line, start, end); shown {
			card.Props["titleSpans"] = []ochazukeui.ToneSpan{span}
			return card
		}
	}
	for i, child := range card.Children {
		if highlighted, shown := highlightCardText(child, line, start, end); shown {
			card.Children = slices.Clone(card.Children)
			card.Children[i] = highlighted
			return card
		}
	}

	// A collapsed or compact card may have no surface for the current
	// property's text. Its selected excerpt is a regular text node.
	text, span := scopeRowSpan("", line, start, end)
	excerpt := textNode(card.ID+"/scope-target", text, "text")
	excerpt.Props["spans"] = []ochazukeui.ToneSpan{span}
	card.Children = append([]ochazukeui.ViewNode{excerpt}, card.Children...)
	card.Props["collapsed"] = false
	return card
}

func highlightCardText(node ochazukeui.ViewNode, line string, start, end int) (ochazukeui.ViewNode, bool) {
	if node.Kind == ochazukeui.KindText {
		text, _ := node.Props["text"].(string)
		if runs, ok := ochazukeui.DecodeInlineRuns(node.Props["runs"]); ok {
			text, _, _ = ochazukeui.CompileInlineRuns(runs, -1)
		}
		if span, shown := existingScopeSpan(text, line, start, end); shown {
			previous, _ := node.Props["spans"].([]ochazukeui.ToneSpan)
			node.Props = maps.Clone(node.Props)
			node.Props["spans"] = append(slices.Clone(previous), span)
			return node, true
		}
	}
	for i, child := range node.Children {
		if highlighted, shown := highlightCardText(child, line, start, end); shown {
			node.Children = slices.Clone(node.Children)
			node.Children[i] = highlighted
			return node, true
		}
	}
	return node, false
}
