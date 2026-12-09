package ui

import (
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func buildObjectEditor(in values.ViewInput) (ochazukeui.ViewNode, error) {
	return buildStructuredEditor(in, false)
}

func buildListEditor(in values.ViewInput) (ochazukeui.ViewNode, error) {
	return buildStructuredEditor(in, true)
}

func buildStructuredEditor(in values.ViewInput, isList bool) (ochazukeui.ViewNode, error) {
	rec, err := inputRecord(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	params := values.Args(in.Params)
	active := params.Int("active", 0)
	state := values.StructuredEditorStateFromRecord(rec, active)
	if isList != state.IsList {
		if isList {
			state = values.NewListEditorState(state.FieldName, state.Label, values.NormalizeListValue(rec.Raw()["value"]))
		} else {
			state = values.NewObjectEditorState(state.FieldName, state.Label, values.NormalizeObjectValue(rec.Raw()["value"]))
		}
		state.Cursor = min(max(0, active), max(0, len(state.Entries())-1))
	}
	entries := state.Entries()

	viewKey := "object_editor"
	badgeLabel := " OBJECT "
	badgeTone := "info"
	columns := []string{"Key", "Type", "Value"}
	emptyText := "No entries yet — press a to add or J for raw JSON"
	footerText := "Enter edit · a add · r rename · d delete · J raw JSON · Esc close"
	countLabel := structuredCountLabel(len(entries), "key", "keys")
	if isList {
		viewKey = "list_editor"
		badgeLabel = " LIST "
		badgeTone = "accent"
		columns = []string{"#", "Type", "Value"}
		emptyText = "No items yet — press a to add or J for raw JSON"
		footerText = "Enter edit · a add · d delete · K/M move · J raw JSON · Esc close"
		countLabel = structuredCountLabel(len(entries), "item", "items")
	}

	id := nodeID(in, viewKey)
	title := state.Label
	if title == "" {
		title = param(in, "title", "Structured Value")
	}
	headerText := fmt.Sprintf("%s  %s · %s", badgeLabel, title, countLabel)
	header := textNode(id+"/header", headerText, "text")
	header.Box = layout.Constraints{FixedH: 1}
	header.Props["runs"] = []ochazukeui.InlineRun{
		{Kind: "badge", Label: badgeLabel, Tone: badgeTone},
		{Text: "  " + title + " ", Tone: "text"},
		{Text: "· " + countLabel, Tone: "muted"},
	}

	rows := make([]ochazukeui.TableRowSpec, 0, len(entries))
	refs := make([]string, 0, len(entries))
	selected := -1
	if len(entries) > 0 {
		selected = state.Cursor
	}
	for i, entry := range entries {
		keyCell := entry.Key
		if isList {
			keyCell = fmt.Sprintf("%d", i+1)
		}
		row := ochazukeui.TableRowSpec{
			Cells: []any{
				keyCell,
				structuredTypeBadge(entry.Kind),
				structuredValueCell(entry),
			},
			CellTones: []string{"text", structuredTypeTone(entry.Kind), entry.Tone},
			CellIcons: []string{rowCursorGlyph(in, i == selected)},
		}
		rows = append(rows, row)
		refs = append(refs, fmt.Sprintf("%s#%d", rec.Ref().String(), i))
	}

	tableProps := map[string]any{
		"columns":  columns,
		"rows":     rows,
		"rowRefs":  refs,
		"selected": selected,
	}
	if len(entries) == 0 {
		tableProps["emptyText"] = emptyText
	}
	table := ochazukeui.ViewNode{
		ID:        id + "/entries",
		Kind:      ochazukeui.KindTable,
		Focusable: true,
		Title:     title,
		Traits:    []string{"nav", "scroll"},
		Facts: map[string]any{
			"empty":      len(entries) == 0,
			"rows":       len(entries),
			"cursor":     selected,
			"editorKind": map[bool]string{false: "object", true: "list"}[isList],
		},
		Props: tableProps,
	}

	children := []ochazukeui.ViewNode{header}
	if len(entries) == 0 {
		table.Box.FixedH = 2
		emptyNode := textNode(id+"/empty", emptyText, "muted")
		emptyNode.Box = layout.Constraints{Flex: 1}
		children = append(children, table, emptyNode)
	} else {
		table.Box = layout.Constraints{Flex: 1}
		children = append(children, table)
	}

	footer := textNode(id+"/footer", footerText, "muted")
	footer.Box = layout.Constraints{FixedH: 1}
	children = append(children, footer)

	return ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindVStack,
		Ref:       coreRef(rec.Ref()),
		Title:     title,
		Focusable: true,
		Box:       layout.Constraints{Flex: 1},
		Props:     map[string]any{"focusTarget": table.ID},
		Facts: map[string]any{
			"editorKind": map[bool]string{false: "object", true: "list"}[isList],
			"entries":    len(entries),
			"empty":      len(entries) == 0,
			"cursor":     selected,
		},
		Children: children,
	}, nil
}

func structuredCountLabel(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func structuredTypeBadge(kind values.FieldKind) []ochazukeui.InlineRun {
	label := string(kind)
	if label == "" {
		label = "text"
	}
	return []ochazukeui.InlineRun{{Kind: "badge", Label: " " + label + " ", Tone: structuredTypeTone(kind)}}
}

func structuredTypeTone(kind values.FieldKind) string {
	switch kind {
	case values.FieldBool:
		return "success"
	case values.FieldObject:
		return "info"
	case values.FieldList:
		return "accent"
	case values.FieldNumber:
		return "warning"
	case values.FieldRef:
		return "accent"
	default:
		return "muted"
	}
}

func structuredValueCell(entry values.StructuredEntry) any {
	switch entry.Kind {
	case values.FieldBool:
		b, _ := entry.Value.(bool)
		if b {
			return []ochazukeui.InlineRun{{Kind: "badge", Label: " ● true ", Tone: "success"}}
		}
		return []ochazukeui.InlineRun{{Kind: "badge", Label: " ○ false ", Tone: "muted"}}
	case values.FieldObject:
		return []ochazukeui.InlineRun{{Kind: "badge", Label: " " + entry.Display + " ▸ ", Tone: "info"}}
	case values.FieldList:
		return []ochazukeui.InlineRun{{Kind: "badge", Label: " " + entry.Display + " ▸ ", Tone: "accent"}}
	default:
		if entry.Display == "" {
			return "—"
		}
		return entry.Display
	}
}
