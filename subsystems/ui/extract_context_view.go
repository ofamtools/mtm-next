package ui

import (
	"encoding/json"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// buildExtractContext projects only the supplied preview; all mutations and
// external I/O belong to the shared action/host bridge pipeline.
func buildExtractContext(in values.ViewInput) (ochazukeui.ViewNode, error) {
	request := extractViewMap(in.Params["extractRequest"])
	preview := extractViewMap(in.Params["extractPreview"])
	selected := extractViewMap(in.Params["extractSelected"])
	items := inputSet(in).Items()
	open := true
	var build func(int, int) ([]ochazukeui.TreeNode, int)
	build = func(start, depth int) ([]ochazukeui.TreeNode, int) {
		var nodes []ochazukeui.TreeNode
		i := start
		for i < len(items) {
			row := items[i]
			rowDepth := values.Args(row.Raw()).Int("depth", 0)
			if rowDepth < depth {
				break
			}
			key := row.Field("key").DisplayText()
			mark := "○"
			if selected.Bool(key, false) {
				mark = "●"
			}
			value, _ := json.Marshal(row.Field("value").Value)
			node := ochazukeui.TreeNode{Label: mark + " " + row.Title(), Meta: []ochazukeui.TreeMeta{{Text: extractAlignedValue(string(value), min(40, max(12, values.Args(in.Params).Int("width", 80)/2)))}}, Expanded: &open, Fields: map[string]any{"key": key}}
			i++
			if i < len(items) && values.Args(items[i].Raw()).Int("depth", 0) > depth {
				node.Children, i = build(i, depth+1)
			}
			nodes = append(nodes, node)
		}
		return nodes, i
	}
	nodes, _ := build(0, 0)
	status := "Using stored fields"
	if preview.Bool("hydrated", false) {
		status = "Hydrated via adapter"
	}
	tag := "off"
	if request.Bool("tagContext", false) {
		tag = "on"
	}
	id := nodeID(in, "extract-context")
	actions := []ochazukeui.ActionHint{
		{Label: "Toggle", Key: "space", Command: "extractContext.toggleItem"},
		{Label: "Depth", Key: "d", Command: "extractContext.toggleDepth"},
		{Label: "#context", Key: "c", Command: "extractContext.toggleTagContext"},
		{Label: "Re-fetch", Key: "r", Command: "extractContext.refresh"},
		{Label: "Confirm", Key: "enter", Command: "extractContext.apply"},
		{Label: "Save", Key: "ctrl+s", Command: "extractContext.apply"},
		{Label: "Cancel", Key: "esc", Command: "page.close"},
	}
	header := textNode(id+"/status", request.String("target", "Extract context")+" · "+status, "info")
	header.Box = layout.Constraints{FixedH: 1}
	options := textNode(id+"/options", fmt.Sprintf("Depth %d · #context %s", request.Int("depth", 2), tag), "muted")
	options.Box = layout.Constraints{FixedH: 1}
	children := []ochazukeui.ViewNode{header, options}
	children = append(children, extractNotes(preview)...)
	children = append(children, extractActionsNode(id+"/options-actions", actions[:4]), extractActionsNode(id+"/confirm-actions", actions[4:]))
	children = append(children, ochazukeui.ViewNode{ID: id + "/tree", Kind: ochazukeui.KindTree, Box: layout.Constraints{Flex: 1}, Props: map[string]any{"nodes": nodes, "active": cursor(in), "selected": cursor(in)}})
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack, Focusable: true, Box: layout.Constraints{Flex: 1}, Traits: []string{"nav", "scroll", "select"}, Children: children, Actions: actions, Facts: map[string]any{"rows": len(items), "empty": len(items) == 0}}, nil
}
func extractViewMap(raw any) values.Args {
	switch v := raw.(type) {
	case values.Map:
		return values.Args(v)
	}
	return values.Args{}
}

func extractAlignedValue(value string, width int) string {
	value = ansi.Truncate(strings.ReplaceAll(value, "\n", " "), width, "…")
	return value + strings.Repeat(" ", max(0, width-ansi.StringWidth(value)))
}
func extractActionsNode(id string, actions []ochazukeui.ActionHint) ochazukeui.ViewNode {
	var runs []ochazukeui.InlineRun
	for i, action := range actions {
		if i > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: " · ", Tone: "muted"})
		}
		runs = append(runs, ochazukeui.InlineRun{Kind: "link", Label: action.Key + " " + action.Label, Tone: "accent", Command: action.Command})
	}
	node := inlineRunsNode(id, runs)
	node.Box = layout.Constraints{FixedH: 1}
	return node
}
func extractNotes(preview values.Args) []ochazukeui.ViewNode {
	var out []ochazukeui.ViewNode
	for i, note := range preview.Strings("notes") {
		out = append(out, textNode(fmt.Sprintf("extract-note-%d", i), note, "warning"))
	}
	return out
}
