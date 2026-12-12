package ui

import (
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// recordThemeName reads the ordinary reference property in either its compact
// ID form or the same typed reference form used by any ref property.
func recordThemeName(record values.Record) string {
	field := record.Field("theme")
	if ref, ok := field.AsRef(); ok {
		return ref.ID
	}
	return field.DisplayText()
}

// withRecordThemes attaches pure record palette metadata at the shared adapter
// boundary. Every registered view, including user views, follows this path.
func withRecordThemes(node ui.ViewNode, in values.ViewInput) ui.ViewNode {
	return applyRecordThemes(node, in, true)
}

func withRecordTheme(node ui.ViewNode, in values.ViewInput) ui.ViewNode {
	return applyRecordThemes(node, in, false)
}

func applyRecordThemes(node ui.ViewNode, in values.ViewInput, descendants bool) ui.ViewNode {
	var themes map[string]string
	var selected, selectedTheme string
	if in.Record != nil {
		selected, selectedTheme = in.Record.Ref().String(), recordThemeName(*in.Record)
	}
	themeOf := func(ref string) (string, bool) {
		if ref == "" {
			return "", false
		}
		if ref == selected {
			return selectedTheme, true
		}
		if themes == nil {
			themes = map[string]string{}
			for _, record := range inputSet(in).Items() {
				themes[record.Ref().String()] = recordThemeName(record)
			}
		}
		name, ok := themes[ref]
		return name, ok
	}
	var visit func(ui.ViewNode) ui.ViewNode
	visit = func(n ui.ViewNode) ui.ViewNode {
		n.Props = maps.Clone(n.Props)
		if n.Props == nil {
			n.Props = map[string]any{}
		}
		if n.Ref != nil {
			if name, ok := themeOf(n.Ref.Kind + ":" + n.Ref.ID); ok {
				n.Props["recordTheme"] = name
			}
		}
		_, prepared := n.Props["rowThemes"].([]string)
		if refs, ok := n.Props["rowRefs"].([]string); ok && !prepared {
			rows := make([]string, len(refs))
			for i, ref := range refs {
				rows[i], _ = themeOf(ref)
			}
			n.Props["rowThemes"] = rows
		}
		if descendants {
			n.Children = slices.Clone(n.Children)
			for i, child := range n.Children {
				n.Children[i] = visit(child)
			}
		}
		return n
	}
	node = visit(node)
	if in.Record != nil && (node.Ref != nil || in.Route != nil && in.Route.Ref != nil && *in.Route.Ref == in.Record.Ref()) {
		node.Props["recordTheme"] = selectedTheme
	}
	return node
}

func (r *sectionRows) record(record values.Record, fields []string) {
	if len(r.nodes) == 0 {
		return
	}
	n := &r.nodes[len(r.nodes)-1]
	n.Ref = coreRef(record.Ref())
	n.Props["recordTheme"] = recordThemeName(record)
	// Summary fields are declared by the view, independent of noun kind.
	runs, _ := n.Props["runs"].([]ui.InlineRun)
	if len(runs) == 0 {
		runs = []ui.InlineRun{{Label: n.Props["text"].(string), Tone: n.Tone}}
	}
	for _, name := range fields {
		field := record.Field(name)
		if !field.IsZero() {
			runs = append(runs, ui.InlineRun{Label: " " + r.time.field(field), Tone: field.Tone})
		}
	}
	n.Props["runs"] = runs
}
