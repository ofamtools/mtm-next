package ui

import (
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

func (r *ViewRegistry) registerInlinePrimitives() {
	r.Register(AdapterFunc{Name: "primitive.glyph", Fn: buildGlyph})
	r.Register(AdapterFunc{Name: "primitive.label", Fn: buildLabel})
	r.Register(AdapterFunc{Name: "primitive.badge", Fn: buildBadge})
}

func primitiveText(in values.ViewInput, property string) string {
	text := values.Args(in.Params).String(property, "")
	if record, err := inputRecord(in); err == nil {
		return interpolate(text, record)
	}
	return text
}

func buildGlyph(in values.ViewInput) (ui.ViewNode, error) {
	symbol := primitiveText(in, "symbol")
	return textNode(nodeID(in, "primitive.glyph"), symbol, param(in, "tone", "text")), nil
}

func buildLabel(in values.ViewInput) (ui.ViewNode, error) {
	node := textNode(nodeID(in, "primitive.label"), primitiveText(in, "text"), param(in, "tone", "text"))
	params := values.Args(in.Params)
	node.Props["bold"] = params.Bool("bold", false)
	node.Props["dim"] = params.Bool("dim", false)
	return node, nil
}

func buildBadge(in values.ViewInput) (ui.ViewNode, error) {
	label, glyph := primitiveText(in, "label"), primitiveText(in, "glyph")
	tone := param(in, "tone", "badge.off")
	text := strings.TrimSpace(strings.Join([]string{glyph, label}, " "))
	node := textNode(nodeID(in, "primitive.badge"), text, tone)
	node.Props["runs"] = []ui.InlineRun{{Kind: "badge", Label: text, Tone: tone}}
	node.Props["label"], node.Props["glyph"] = label, glyph
	return node, nil
}
