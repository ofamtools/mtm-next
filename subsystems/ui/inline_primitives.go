package ui

import (
	"maps"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

func (r *ViewRegistry) registerInlinePrimitives() {
	r.Register(AdapterFunc{Name: "primitive.glyph", Fn: buildGlyph})
	r.Register(AdapterFunc{Name: "primitive.label", Fn: buildLabel})
	r.Register(AdapterFunc{Name: "primitive.badge", Fn: buildBadge})
	r.Register(AdapterFunc{Name: "primitive.check", Fn: buildCheck})
	r.Register(AdapterFunc{Name: "primitive.button", Fn: buildButton})
	r.Register(AdapterFunc{Name: "primitive.link", Fn: buildLink})
}

func primitiveText(in values.ViewInput, property string) string {
	text := values.Args(in.Params).String(property, "")
	if record, err := inputRecord(in); err == nil {
		return interpolate(text, record)
	}
	return text
}

func primitiveBool(in values.ViewInput, property string) bool {
	if b, ok := in.Params[property].(bool); ok {
		return b
	}
	if s := strings.TrimSpace(primitiveText(in, property)); s != "" {
		return strings.EqualFold(s, "true") || s == "1" || strings.EqualFold(s, "yes")
	}
	return false
}

func inlineActionArgs(in values.ViewInput) map[string]any {
	var args map[string]any
	switch raw := in.Params["args"].(type) {
	case map[string]any:
		args = maps.Clone(raw)
	case values.Args:
		args = maps.Clone(map[string]any(raw))
	default:
		return nil
	}
	if rec, err := inputRecord(in); err == nil {
		for k, v := range args {
			if s, ok := v.(string); ok {
				args[k] = interpolate(s, rec)
			}
		}
	}
	return args
}

func inlineActionHint(in values.ViewInput, label string, keys ...string) []ui.ActionHint {
	command := primitiveText(in, "command")
	if command == "" {
		return nil
	}
	args := inlineActionArgs(in)
	hints := make([]ui.ActionHint, 0, len(keys))
	for _, key := range keys {
		hints = append(hints, ui.ActionHint{
			Label:   label,
			Key:     key,
			Command: command,
			Args:    maps.Clone(args),
		})
	}
	return hints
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

func buildCheck(in values.ViewInput) (ui.ViewNode, error) {
	checked := primitiveBool(in, "checked")
	label := primitiveText(in, "label")
	square, defaultTone := "☐", "muted"
	if checked {
		square, defaultTone = "☑", "success"
	}
	tone := param(in, "tone", defaultTone)
	text := square
	runs := []ui.InlineRun{{Text: square, Tone: tone}}
	if label != "" {
		text = square + " " + label
		runs = []ui.InlineRun{{Text: square + " ", Tone: tone}, {Text: label, Tone: "text"}}
	}
	node := textNode(nodeID(in, "primitive.check"), text, tone)
	node.Focusable = true
	node.Props["runs"] = runs
	node.Props["checked"] = checked
	node.Props["label"] = label
	node.Facts = map[string]any{"primitive": "check", "checked": checked}
	actionLabel := label
	if actionLabel == "" {
		actionLabel = "Toggle"
	}
	node.Actions = inlineActionHint(in, actionLabel, "space", "enter")
	return node, nil
}

func buildButton(in values.ViewInput) (ui.ViewNode, error) {
	label := primitiveText(in, "label")
	if label == "" {
		label = primitiveText(in, "text")
	}
	glyph := primitiveText(in, "glyph")
	inner := strings.TrimSpace(strings.Join([]string{glyph, label}, " "))
	display := "[ ]"
	if inner != "" {
		display = "[ " + inner + " ]"
	}
	tone := param(in, "tone", "accent")
	command := primitiveText(in, "command")
	args := inlineActionArgs(in)
	node := textNode(nodeID(in, "primitive.button"), display, tone)
	node.Focusable = true
	node.Props["runs"] = []ui.InlineRun{{Kind: "badge", Label: display, Tone: tone, Command: command, Args: args}}
	node.Props["label"], node.Props["glyph"] = label, glyph
	node.Facts = map[string]any{"primitive": "button"}
	actionLabel := inner
	if actionLabel == "" {
		actionLabel = "Activate"
	}
	node.Actions = inlineActionHint(in, actionLabel, "enter")
	return node, nil
}

func buildLink(in values.ViewInput) (ui.ViewNode, error) {
	label := primitiveText(in, "label")
	href := primitiveText(in, "href")
	if label == "" {
		label = primitiveText(in, "text")
	}
	if label == "" {
		label = href
	}
	tone := param(in, "tone", "accent")
	command := primitiveText(in, "command")
	args := inlineActionArgs(in)
	node := textNode(nodeID(in, "primitive.link"), label, tone)
	node.Focusable = true
	node.Props["runs"] = []ui.InlineRun{{Kind: "link", Label: label, Tone: tone, Href: href, Command: command, Args: args}}
	node.Props["label"], node.Props["href"] = label, href
	node.Facts = map[string]any{"primitive": "link"}
	actionLabel := label
	if actionLabel == "" {
		actionLabel = "Open"
	}
	node.Actions = inlineActionHint(in, actionLabel, "enter")
	return node, nil
}
