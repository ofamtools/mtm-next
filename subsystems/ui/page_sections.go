package ui

import (
	"fmt"
	"maps"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func sectionConfigured(in values.ViewInput) bool {
	return values.Args(in.Params).Bool("authoredBlocks", false)
}

func storedPageSection(in values.ViewInput, rec values.Record, sections []values.PageSection) (string, ochazukeui.ViewNode, error) {
	params := values.Args(in.Params)
	index := max(0, values.IndexPageSection(sections, params.String("subPage", "")))
	section := sections[index]
	title := section.Title()
	if title == "" {
		title = rec.Title()
	}
	if params.Bool("presentationEnabled", true) && params.Bool("presenting", false) {
		title = fmt.Sprintf("Slide %d/%d · %s", index+1, len(sections), title)
	}
	root := ochazukeui.ViewNode{Kind: ochazukeui.KindVStack}
	for _, block := range section.Blocks() {
		var child ochazukeui.ViewNode
		if err := decodeRecordJSON(block, &child); err != nil {
			return "", root, err
		}
		root.Children = append(root.Children, child)
	}
	return "# " + title, root, nil
}

func visitMarkdownNodes(node *ochazukeui.ViewNode, visit func(*ochazukeui.ViewNode, string)) {
	if source, ok := node.Props["markdown"].(string); node.Kind == ochazukeui.KindMarkdown && ok {
		visit(node, source)
	}
	for i := range node.Children {
		visitMarkdownNodes(&node.Children[i], visit)
	}
}

func applyAuthoredMarkdownScope(heading, blocks *ochazukeui.ViewNode, target *values.ScopeTarget, offset int) {
	if target == nil || target.Line < offset {
		return
	}
	visitMarkdownNodes(heading, func(node *ochazukeui.ViewNode, _ string) {
		delete(node.Props, "highlightSpan")
	})
	visitMarkdownNodes(blocks, func(node *ochazukeui.ViewNode, text string) {
		lines := strings.Count(text, "\n") + 1
		if target.Line >= offset && target.Line < offset+lines {
			adjusted := *target
			adjusted.Line -= offset
			node.Props = maps.Clone(node.Props)
			node.Props["highlightSpan"] = scopeSpan(adjusted)
		}
		offset += lines + 1
	})
}

func buildCollectionCount(in values.ViewInput) (ochazukeui.ViewNode, error) {
	label := param(in, "label", "Records")
	return textNode(nodeID(in, "collection-count"), fmt.Sprintf("%s · %s", label, values.FormatCount(inputSet(in).TotalItems())), "info"), nil
}
