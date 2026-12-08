package rendering

import (
	"maps"
	"slices"

	"ofam.dev/ochazuke/ui"
)

// styleTableHeaders resolves header tones before the native table draws its
// fixed-width columns. The view tree retains the plain titles and tone names.
func styleTableHeaders(node ui.ViewNode, theme ui.Theme) ui.ViewNode {
	if columns, ok := node.Props["columns"].([]map[string]any); node.Kind == ui.KindTable && ok {
		var styled []map[string]any
		for i, column := range columns {
			tone, _ := column["headerTone"].(string)
			title, _ := column["title"].(string)
			width, _ := column["width"].(int)
			if tone == "" || title == "" || width <= 0 {
				continue
			}
			if styled == nil {
				styled = slices.Clone(columns)
			}
			label := ui.ViewNode{Kind: ui.KindText, Tone: tone, Props: map[string]any{"text": title}}
			frame, _ := ui.Render(label, theme, "", width, 1)
			styled[i] = maps.Clone(column)
			styled[i]["title"] = frame.ANSI
		}
		if styled != nil {
			node.Props = maps.Clone(node.Props)
			node.Props["columns"] = styled
		}
	}
	if len(node.Children) > 0 {
		node.Children = slices.Clone(node.Children)
		for i, child := range node.Children {
			node.Children[i] = styleTableHeaders(child, theme)
		}
	}
	return node
}
