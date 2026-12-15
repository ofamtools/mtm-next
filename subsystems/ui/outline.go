package ui

import (
	"fmt"
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type outlineProjection struct {
	outline values.Outline
	records []values.Record
	input   values.ViewInput
	views   *ViewRegistry
	gutters map[values.Ref][]ochazukeui.GutterCell
	cursor  int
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
		node.Gutters = p.gutters[ref]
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

// styleRow draws a row the outline configures: its badge in a column every
// row shares, then one line of text.
func (p *outlineProjection) styleRow(node *ochazukeui.TreeNode, rec values.Record) {
	row, label, ok := p.outline.Row(rec)
	if !ok {
		return
	}
	node.Label, node.LabelRuns = label, nil
	if row.Badge == "" {
		if row.Tone != "" {
			node.Tone = row.Tone
		}
		return
	}
	width := p.outline.BadgeWidth()
	node.Icon, node.IconTone = fmt.Sprintf("%-*s", width, row.Badge), row.Tone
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
