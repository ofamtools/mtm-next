package ui

import (
	"cmp"
	"fmt"
	"maps"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// buildKeyboard projects caller-authored keycaps; it performs no domain lookup.
func buildKeyboard(in values.ViewInput) (ochazukeui.ViewNode, error) {
	raw, provided := in.Params["keyboard"]
	if !provided {
		if rec, err := inputRecord(in); err == nil {
			raw = rec.Field("keyboard").Value
		}
		if raw == nil {
			raw = in.Params
		}
	}
	spec, err := values.DecodeKeyboard(raw)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	id := nodeID(in, "keyboard")
	width := spec.KeyWidth
	if width <= 0 {
		width = 8
	}
	available := values.Args(in.Params).Int("width", 0)
	if available > 0 {
		available = max(1, available-1) // Reserve the standard viewport's scrollbar column.
		for _, row := range spec.Rows {
			if len(row.Keys) > 0 {
				width = min(width, (available-max(0, row.Offset))/len(row.Keys))
			}
		}
	}
	width = max(6, width)
	board := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}, Facts: map[string]any{"primitive": "keyboard"}}
	if len(spec.Actions) > 0 {
		buttonWidth := 14
		if available > 0 {
			buttonWidth = min(buttonWidth, available)
		}
		controls := ochazukeui.ViewNode{ID: id + ".controls", Kind: ochazukeui.KindGrid, MinColW: buttonWidth, Gap: 1}
		for i, action := range spec.Actions {
			button := textNode(fmt.Sprintf("%s.control.%d", id, i), keyboardCell(action.Label, buttonWidth), "link")
			button.Focusable = true
			button.Box = layout.Constraints{FixedW: buttonWidth, FixedH: 1}
			button.Actions = []ochazukeui.ActionHint{keyboardActionHint(action)}
			controls.Children = append(controls.Children, button)
		}
		board.Children = append(board.Children, controls)
	}
	for i, row := range spec.Rows {
		count := max(1, len(row.Keys))
		if available > 0 && row.Offset+count*width > available {
			count = max(1, (available-max(0, row.Offset))/width)
		}
		for start := 0; start < max(1, len(row.Keys)); start += count {
			line := ochazukeui.ViewNode{ID: fmt.Sprintf("%s.row.%d.%d", id, i, start), Kind: ochazukeui.KindHStack, Box: layout.Constraints{FixedH: 4}, Padding: [4]int{0, 0, 0, max(0, row.Offset)}}
			for j := start; j < min(start+count, len(row.Keys)); j++ {
				line.Children = append(line.Children, keyboardKeyNode(fmt.Sprintf("%s.key.%d.%d", id, i, j), row.Keys[j], width))
			}
			board.Children = append(board.Children, line)
		}
	}
	if len(spec.OtherKeys) > 0 {
		other := ochazukeui.ViewNode{ID: id + ".other", Kind: ochazukeui.KindGrid, MinColW: width, Gap: 0}
		for i, key := range spec.OtherKeys {
			other.Children = append(other.Children, keyboardKeyNode(fmt.Sprintf("%s.other.%d", id, i), key, width))
		}
		board.Children = append(board.Children, other)
	}
	board.ID = id + ".rows"
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindScroll, Box: layout.Constraints{Flex: 1}, Facts: board.Facts, Children: []ochazukeui.ViewNode{board}}, nil
}

func keyboardKeyNode(id string, key values.KeyboardKey, width int) ochazukeui.ViewNode {
	state := cmp.Or(key.State, "normal")
	tone := cmp.Or(key.Tone, "keyboard."+state)
	inner := width - 2
	// Badge and sublabel always occupy the same columns, regardless of length.
	badgeWidth := min(3, inner/2)
	legend := keyboardCell(cmp.Or(key.Legend, key.Key), inner)
	badge := keyboardCell(key.Badge, badgeWidth)
	sublabel := keyboardCell(key.Sublabel, inner-badgeWidth-1) + " " + badge
	facts := maps.Clone(key.Facts)
	if facts == nil {
		facts = values.Map{}
	}
	facts["key"], facts["shiftedKey"], facts["state"] = key.Key, key.ShiftedKey, state
	node := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindText, Border: true, Focusable: true, Tone: tone,
		Box: layout.Constraints{FixedW: width, FixedH: 4}, Facts: facts,
		Props: map[string]any{
			"text":        legend + "\n" + sublabel,
			"runs":        []ochazukeui.InlineRun{{Text: legend + "\n" + sublabel, Tone: tone, Bg: key.BgTone}},
			"borderToken": tone, "rowToken": tone,
		},
	}
	for _, action := range key.Actions {
		node.Actions = append(node.Actions, keyboardActionHint(action))
	}
	return node
}

func keyboardActionHint(action values.KeyboardAction) ochazukeui.ActionHint {
	return ochazukeui.ActionHint{Label: action.Label, Command: action.Command.Verb, Args: maps.Clone(action.Command.Args)}
}

func keyboardCell(text string, width int) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\n", " "), "\r", " ")
	text = ansi.Truncate(text, width, "…")
	return text + strings.Repeat(" ", max(0, width-ansi.StringWidth(text)))
}
