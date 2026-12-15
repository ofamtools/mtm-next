package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// configureInputActivation applies authored lifecycle options to the shared input.
func configureInputActivation(input values.TextInput, args values.Args, settings values.SettingsReader) values.TextInput {
	explicit := settings == nil || settings.Bool("input.explicitActivation", true)
	return input.WithActivation(args.String("inactiveMode", ""), explicit).
		WithChangeAction(values.Command{Verb: args.String("changeVerb", ""), Args: decodeTextConfig[values.Args](args["changeArgs"])})
}

// regionContentGeometry composes native layout nodes from authored geometry.
// It applies equally to any adapter, page or dynamically supplied region.
func regionContentGeometry(region values.Region, id string, children []ochazukeui.ViewNode, availableWidth int) []ochazukeui.ViewNode {
	args := values.Args(region.ViewParams())
	width := args.Int("contentWidth", 0)
	if availableWidth > 0 {
		width = min(width, availableWidth)
	}
	align := args.String("contentAlign", "")
	if width > 0 {
		body := ochazukeui.ViewNode{ID: id + "/content-body", Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedW: width}, Children: children}
		spacer := func(suffix string) ochazukeui.ViewNode {
			return ochazukeui.ViewNode{ID: id + suffix, Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}}
		}
		row := []ochazukeui.ViewNode{body}
		if align == "center" || align == "right" {
			row = append([]ochazukeui.ViewNode{spacer("/leading-space")}, row...)
		}
		if align == "center" || align == "left" {
			row = append(row, spacer("/trailing-space"))
		}
		children = []ochazukeui.ViewNode{{ID: id + "/content-row", Kind: ochazukeui.KindHStack, Children: row, Box: layout.Constraints{Flex: 1}}}
	}
	if height := args.Int("contentHeight", 0); height > 0 {
		body := ochazukeui.ViewNode{ID: id + "/content-block", Kind: ochazukeui.KindVStack, Children: children, Box: layout.Constraints{FixedH: height}}
		children = []ochazukeui.ViewNode{body}
		if args.String("contentVerticalAlign", "") == "bottom" {
			children = append([]ochazukeui.ViewNode{{ID: id + "/upper-space", Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}}}, children...)
		}
	}
	return children
}
