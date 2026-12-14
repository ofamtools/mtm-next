package rendering

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// projectMarkdownHighlights specializes the native literal highlight to one
// source occurrence. The painter's cell buffer discards control bytes, so the
// marker never reaches the frame. The original tree remains the export source.
func projectMarkdownHighlights(node ui.ViewNode) (ui.ViewNode, bool) {
	if node.Kind == ui.KindMarkdown {
		props, ok := node.Props["highlightSpan"].(values.Map)
		if !ok {
			return node, false
		}
		source, _ := node.Props["markdown"].(string)
		marked, term := markdownScopeTerm(source, values.Args(props))
		if term == "" {
			return node, false
		}
		node.Props = maps.Clone(node.Props)
		node.Props["markdown"] = marked
		node.Props["highlight"] = term
		node.Props["highlightTone"] = "selected"
		node.CacheKey = 0
		return node, true
	}
	childrenChanged := false
	for i, child := range node.Children {
		marked, changed := projectMarkdownHighlights(child)
		if !changed {
			continue
		}
		if !childrenChanged {
			node.Children = slices.Clone(node.Children)
			node.CacheKey = 0
			childrenChanged = true
		}
		node.Children[i] = marked
		if node.Kind == ui.KindScroll && marked.Kind == ui.KindMarkdown {
			node.Props = maps.Clone(node.Props)
			delete(node.Props, "offset")
			node.Props["scrollToHighlight"] = true
			node.Props["highlightContextLines"] = 0
		}
	}
	return node, childrenChanged
}

func markdownScopeTerm(source string, span values.Args) (marked, term string) {
	lines := strings.Split(source, "\n")
	line := span.Int("line", -1)
	start, end := span.Int("startCol", -1), span.Int("endCol", -1)
	if line < 0 || line >= len(lines) || start < 0 || start >= end || end > len(lines[line]) {
		return "", ""
	}
	raw := lines[line][start:end]
	if !utf8.ValidString(raw) {
		return "", ""
	}
	code := false
	for _, previous := range lines[:line] {
		if strings.HasPrefix(strings.TrimLeft(previous, " "), "```") {
			code = !code
		}
	}
	const unitSeparator = "\x1f"
	marker := unitSeparator
	for strings.Contains(source, marker) {
		marker += unitSeparator
	}
	insertion, visible := end, raw
	if !code {
		runs := ui.MarkdownInlineRuns(raw)
		var display strings.Builder
		for _, run := range runs {
			display.WriteString(run.Text)
		}
		visible = display.String()
		if len(runs) == 1 && runs[0].Href != "" {
			labelPrefix := "[" + runs[0].Text
			if labelStart := strings.Index(raw, labelPrefix+"]("); labelStart >= 0 {
				insertion = start + labelStart + len(labelPrefix)
			}
		}
	}
	if strings.TrimSpace(visible) == "" {
		return "", ""
	}
	lines[line] = lines[line][:insertion] + marker + lines[line][insertion:]
	return strings.Join(lines, "\n"), visible + marker
}
