package ui

import (
	"strconv"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func (a storedPageAdapter) visitTextEditors(in values.ViewInput, placement string, visit func(string, values.ViewInput, string)) {
	rec, err := inputRecord(in)
	if err != nil || param(in, "view", "rendered") == "show" {
		return
	}
	_, root, err := storedPageContent(in, rec)
	if err != nil {
		return
	}
	var walk func(ochazukeui.ViewNode, string)
	walk = func(node ochazukeui.ViewNode, path string) {
		leaf, key, ref, err := authoredLeaf(node, in, path)
		if err != nil {
			return
		}
		if key != "" {
			visit(key, leaf, path)
			return
		}
		if ref != "" {
			if c, err := a.views.authoredComposition(rec.Reader(), ref); err == nil {
				c.visitTextEditors(leaf, path, visit)
			}
			return
		}
		for i, child := range node.Children {
			walk(child, path+"/"+strconv.Itoa(i))
		}
	}
	walk(root, placement+"/authored")
}
