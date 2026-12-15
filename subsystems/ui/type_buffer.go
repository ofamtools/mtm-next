package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func typeBufferBar(r values.Region, id string) ochazukeui.ViewNode {
	node := textNode(id+"/type-buffer", "Keys: ["+r.TypeBuffer()+"]  ·  / filter  ·  Enter/Esc replay bindings  ·  ^U clear", "focus")
	node.Box.FixedH = 1
	node.Facts = map[string]any{"hasTypeBuffer": true, "typeBuffer": r.TypeBuffer()}
	return node
}
