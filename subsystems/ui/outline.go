package ui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type outlineProjection struct {
	outline      values.Outline
	records      []values.Record
	input        values.ViewInput
	views        *ViewRegistry
	gutters      map[values.Ref][]ochazukeui.GutterCell
	rightGutters map[values.Ref][]ochazukeui.TreeMeta
	statusBadges map[values.Ref][]ochazukeui.Badge
	timeDisplay  timestampDisplay
	cursor       int
}

// nodes consumes one level of the collection's visible pre-order traversal.
func (p *outlineProjection) nodes(depth int) []ochazukeui.TreeNode {
	var nodes []ochazukeui.TreeNode
	for p.cursor < len(p.records) {
		rec := p.records[p.cursor]
		ref := rec.Ref()
		if p.outline.Depth(ref) != depth {
			break
		}
		node := p.views.treeNode(p.input, rec, p.cursor, p.outline.TemplateRef(depth))
		p.styleRow(&node, rec)
		if badges := p.statusBadges[ref]; len(badges) > 0 {
			node.Badges = append(node.Badges, badges...)
		}
		node.Gutters = p.gutters[ref]
		if right := p.rightGutters[ref]; len(right) > 0 {
			node.Meta = append(node.Meta, right...)
		}
		p.cursor++
		if p.outline.Folded(ref) {
			expanded := false
			node.Expanded = &expanded
			// A collapsed branch has a marker without projecting its hidden rows.
			node.Children = []ochazukeui.TreeNode{{}}
		} else {
			node.Children = p.nodes(depth + 1)
		}
		nodes = append(nodes, node)
	}
	return nodes
}

// styleRow draws a row the outline configures: its badge or icon, one line of
// text, unread marker, and declarative right-aligned TreeNode.Meta columns.
func (p *outlineProjection) styleRow(node *ochazukeui.TreeNode, rec values.Record) {
	row, label, ok := p.outline.Row(rec)
	if !ok {
		return
	}
	node.Label, node.LabelRuns = label, nil
	if row.MatchesUnread(rec) {
		node.Unread = true
	}
	if meta := p.rowMeta(row.Meta, rec); len(meta) > 0 {
		node.Meta = append(node.Meta, meta...)
	}
	if row.Badge != "" {
		width := p.outline.BadgeWidth()
		node.Icon, node.IconTone = fmt.Sprintf("%-*s", width, row.Badge), row.Tone
		return
	}
	if row.IconField != "" {
		if icon, tone := rowIcon(row, rec); icon != "" {
			node.Icon, node.IconTone = icon, tone
			return
		}
	}
	if row.Tone != "" {
		node.Tone = row.Tone
	}
}

func rowIcon(row values.OutlineRow, rec values.Record) (string, string) {
	field := rec.Field(row.IconField)
	val := field.DisplayText()
	if opt, ok := row.IconMap[val]; ok && opt.Label != "" {
		return opt.Label, cmp.Or(opt.Tone, row.Tone)
	}
	if choice, ok := field.Choice(); ok && choice.Icon != "" {
		return choice.Icon, cmp.Or(choice.Tone, row.Tone)
	}
	return "", ""
}

func (p *outlineProjection) rowMeta(specs []values.OutlineRowMeta, rec values.Record) []ochazukeui.TreeMeta {
	if len(specs) == 0 {
		return nil
	}
	out := make([]ochazukeui.TreeMeta, 0, len(specs))
	for _, spec := range specs {
		field, raw := metaFieldValue(spec, rec)
		if raw == "" {
			continue
		}
		text := p.formatMetaValue(spec, field, raw)
		if text == "" {
			continue
		}
		tone := spec.ToneMap[raw]
		if tone == "" {
			if choice, ok := field.Choice(); ok && choice.Tone != "" {
				tone = choice.Tone
			}
		}
		if tone == "" {
			tone = spec.Tone
		}
		out = append(out, ochazukeui.TreeMeta{Text: spec.Prefix + text, Tone: tone})
	}
	return out
}

func metaFieldValue(spec values.OutlineRowMeta, rec values.Record) (values.Field, string) {
	if spec.Field != "" {
		f := rec.Field(spec.Field)
		if raw := strings.TrimSpace(singleLineCell(f.DisplayText())); raw != "" {
			return f, raw
		}
	}
	for _, name := range spec.Fields {
		f := rec.Field(name)
		if raw := strings.TrimSpace(singleLineCell(f.DisplayText())); raw != "" {
			return f, raw
		}
	}
	return values.Field{}, ""
}

func (p *outlineProjection) formatMetaValue(spec values.OutlineRowMeta, field values.Field, raw string) string {
	switch spec.Format {
	case "relative":
		return p.timeDisplay.format(raw)
	case "short":
		text := raw
		if ref, ok := field.AsRef(); ok && ref.ID != "" {
			text = ref.ID
		} else if _, id, hasColon := strings.Cut(raw, ":"); hasColon && id != "" {
			text = id
		}
		limit := cmp.Or(spec.MaxWidth, 6)
		runes := []rune(text)
		if limit > 0 && len(runes) > limit {
			return string(runes[:limit])
		}
		return text
	default:
		return raw
	}
}

func outlineDraft(input values.TextInput, inPlace bool) ochazukeui.TreeNode {
	runes := []rune(input.Value())
	cursor := min(max(0, input.Cursor()), len(runes))
	if !inPlace || cursor == len(runes) {
		return ochazukeui.TreeNode{Label: string(runes[:cursor]) + "▌" + string(runes[cursor:])}
	}
	return ochazukeui.TreeNode{
		Label:      input.Value(),
		LabelSpans: []ochazukeui.ToneSpan{{From: cursor, To: cursor + 1, Tone: "input.cursor"}},
	}
}

func withTreeInput(tree ochazukeui.ViewNode, input values.TextInput, inPlace bool) ochazukeui.ViewNode {
	nodes, ok := tree.Props["nodes"].([]ochazukeui.TreeNode)
	if !ok {
		return tree
	}
	placement := input.InlinePlacement()
	draft := outlineDraft(input, inPlace)
	selected, _ := tree.Props["selected"].(int)
	var offset int
	if len(nodes) == 0 {
		switch placement {
		case "above", "below", "child":
			nodes, selected = []ochazukeui.TreeNode{draft}, 0
		default:
			return tree
		}
	} else {
		row := selected
		nodes, offset = placeTreeInput(nodes, &row, placement, draft)
		if offset < 0 {
			return tree
		}
	}

	tree.Props, tree.Facts = maps.Clone(tree.Props), maps.Clone(tree.Facts)
	builder := newNodeBuilder(tree).WithProp("nodes", nodes).WithFact("inlineInput", true)
	if placement != "replace" {
		rows, _ := tree.Facts["rows"].(int)
		index := selected + offset
		builder = builder.WithProp("selected", index).WithProp("active", index).
			WithFact("rows", rows+1).WithFact("empty", false)
	}
	return builder.Node()
}

// placeTreeInput walks visible rows in display order and returns the draft's
// offset from the anchor. It copies only the branch containing the edit.
func placeTreeInput(nodes []ochazukeui.TreeNode, row *int, placement string, draft ochazukeui.TreeNode) ([]ochazukeui.TreeNode, int) {
	for i, node := range nodes {
		children := visibleTreeChildren(node)
		if *row == 0 {
			offset := 0
			switch placement {
			case "replace":
				node.Label = draft.Label
				node.LabelRuns, node.LabelSpans = nil, draft.LabelSpans
			case "above":
				return slices.Insert(slices.Clone(nodes), i, draft), 0
			case "below":
				return slices.Insert(slices.Clone(nodes), i+1, draft), 1 + visibleTreeSize(children)
			case "child":
				node.Children = append(slices.Clone(children), draft)
				node.Expanded = nil
				offset = 1 + visibleTreeSize(children)
			default:
				return nodes, -1
			}
			updated := slices.Clone(nodes)
			updated[i] = node
			return updated, offset
		}
		*row -= 1
		if children, offset := placeTreeInput(children, row, placement, draft); offset >= 0 {
			updated := slices.Clone(nodes)
			updated[i].Children = children
			return updated, offset
		}
	}
	return nodes, -1
}

func visibleTreeChildren(node ochazukeui.TreeNode) []ochazukeui.TreeNode {
	if node.Expanded != nil && !*node.Expanded {
		return nil
	}
	return node.Children
}

func visibleTreeSize(nodes []ochazukeui.TreeNode) int {
	size := len(nodes)
	for _, node := range nodes {
		size += visibleTreeSize(visibleTreeChildren(node))
	}
	return size
}
