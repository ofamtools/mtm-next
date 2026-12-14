package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
	"strings"
)

// buildQuickAdd projects a draft using the normal input primitive and pure parser.
func buildQuickAdd(in values.ViewInput) (ochazukeui.ViewNode, error) {
	args := values.Args(in.Params)
	text := args.String("value", "")
	if in.Input != nil {
		text = in.Input.Value()
	}
	var route values.Args
	if in.Route != nil {
		route = values.Args(in.Route.Params)
	}
	parsed := values.ParseQuickAdd(text, route.Strings("knownKinds"), args.String("defaultKind", "note"), args.Bool("autoDetect", true))
	id := nodeID(in, "quick-add")
	tone, label := "muted", "["+parsed.Kind+"]"
	if parsed.ExplicitType {
		tone = "accent"
	} else if parsed.InferredType {
		tone = "info"
		label += " (auto)"
	}
	pills := []ochazukeui.ViewNode{textNode(id+"/type", label, tone)}
	for _, tag := range parsed.Tags {
		pills = append(pills, textNode(id+"/tag/"+tag, "#"+tag, "info"))
	}
	if scope := route.String("scope", ""); scope != "" {
		pills = append(pills, textNode(id+"/scope", scope, "accent"))
	}
	if len(parsed.PrefixHint) > 0 {
		pills = append(pills, textNode(id+"/types", strings.Join(parsed.PrefixHint, " · "), "muted"))
	}
	editor := composeTextPrimitive(in, "quick-add", args.String("hint", ""), 5, nil)
	header := ochazukeui.ViewNode{ID: id + "/header", Kind: ochazukeui.KindHStack, Box: layout.Constraints{FixedH: 1}, Children: pills}
	editor.Children = append([]ochazukeui.ViewNode{header}, editor.Children...)
	return editor, nil
}
