package subsystems

import (
	"fmt"
	"maps"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) runStudioCanvasContent(
	rs values.RunState,
	d *designer,
	rec values.Record,
	canvas values.LayoutCanvas,
	action string,
	a values.Args,
) values.RunState {
	mutated := false
	switch action {
	case "addLine":
		kind := values.NormalizeContentKind(a.String("kind", ""))
		if kind == "" {
			d.canvas, d.hasCanvas, d.canvasRef = canvas, true, rec.Ref()
			rs = d.show(p, rs)
			return p.openCanvasAddLinePicker(rs)
		}
		text := a.String("text", "")
		tone := strings.TrimSpace(a.String("tone", ""))
		bold := a.Bool("bold", false)
		confirmed := a.Bool("confirmed", false)
		if (kind == values.ContentKindText || kind == values.ContentKindBadge) && strings.TrimSpace(text) == "" {
			if !confirmed {
				d.canvas, d.hasCanvas, d.canvasRef = canvas, true, rec.Ref()
				rs = d.show(p, rs)
				promptLabel := "Label / text (or {{field}})"
				if kind == values.ContentKindBadge {
					promptLabel = "Badge text (or {{priority}})"
				} else if bold {
					promptLabel = "Heading text (or {{title}})"
				}
				return openCanvasLinePrompt(rs, "canvas.addLine", promptLabel, "", values.Args{
					"kind": kind, "tone": tone, "bold": bold, "confirmed": true,
				})
			}
			if kind == values.ContentKindBadge {
				text = "Badge"
			} else {
				text = "Label"
			}
		}
		item := values.ContentItem{
			Kind:  kind,
			Text:  text,
			Label: a.String("label", ""),
			Field: strings.TrimSpace(a.String("field", "")),
			Tone:  tone,
			Bold:  bold,
		}
		if kind == values.ContentKindField && item.Field == "" {
			item.Field = "workStatus"
			if item.Label == "" {
				item.Label = "Status"
			}
		}
		if kind == values.ContentKindRow {
			if rawKids, ok := a["children"]; ok && rawKids != nil {
				if kids, err := values.DecodeContentItems(rawKids); err == nil && len(kids) > 0 {
					item.Children = kids
				}
			}
			if len(item.Children) == 0 {
				item.Children = defaultRowChildren()
			}
		}
		canvas = canvas.AppendContentItem(item)
		mutated = true
		if leaf, ok := canvas.FocusedNode(); ok {
			d.notice = fmt.Sprintf("Added %s line (%d total)", item.Kind, len(leaf.Items))
			d.noticeTone = "success"
		}

	case "editLine":
		leaf, ok := canvas.FocusedNode()
		if !ok {
			return d.show(p, rs)
		}
		values.HydrateNodeContentItems(&leaf)
		if len(leaf.Items) == 0 {
			d.notice, d.noticeTone = "No content lines to edit (press a to add one)", "info"
			d.canvas, d.hasCanvas, d.canvasRef = canvas, true, rec.Ref()
			d.refreshWithSize(p, rs.Screen().Size())
			return d.show(p, rs)
		}
		idx := a.Int("index", -1)
		if idx < 0 || idx >= len(leaf.Items) {
			idx = len(leaf.Items) - 1
		}
		if _, hasText := a["text"]; !hasText {
			if tone := strings.TrimSpace(a.String("tone", "")); tone != "" {
				canvas = canvas.UpdateContentItem(idx, leaf.Items[idx].EditableText(), tone)
				mutated = true
				d.notice, d.noticeTone = fmt.Sprintf("Updated line %d tone to %s", idx+1, tone), "success"
			} else {
				d.canvas, d.hasCanvas, d.canvasRef = canvas, true, rec.Ref()
				rs = d.show(p, rs)
				return openCanvasLinePrompt(rs, "canvas.editLine", fmt.Sprintf("Edit line %d", idx+1), leaf.Items[idx].EditableText(), values.Args{
					"index": idx,
				})
			}
		} else {
			canvas = canvas.UpdateContentItem(idx, a.String("text", ""), a.String("tone", ""))
			mutated = true
			d.notice, d.noticeTone = fmt.Sprintf("Updated line %d", idx+1), "success"
		}

	case "removeLine":
		leaf, ok := canvas.FocusedNode()
		if !ok {
			return d.show(p, rs)
		}
		values.HydrateNodeContentItems(&leaf)
		if len(leaf.Items) == 0 {
			d.notice, d.noticeTone = "No content lines to remove", "info"
			d.canvas, d.hasCanvas, d.canvasRef = canvas, true, rec.Ref()
			d.refreshWithSize(p, rs.Screen().Size())
			return d.show(p, rs)
		}
		idx := a.Int("index", -1)
		canvas = canvas.RemoveContentItem(idx)
		mutated = true
		remaining := 0
		if updatedLeaf, ok := canvas.FocusedNode(); ok {
			remaining = len(updatedLeaf.Items)
		}
		d.notice, d.noticeTone = fmt.Sprintf("Removed line (%d left)", remaining), "info"

	case "moveLine":
		leaf, ok := canvas.FocusedNode()
		if !ok {
			return d.show(p, rs)
		}
		values.HydrateNodeContentItems(&leaf)
		if len(leaf.Items) <= 1 {
			d.notice, d.noticeTone = "Need at least 2 lines to reorder", "info"
			d.canvas, d.hasCanvas, d.canvasRef = canvas, true, rec.Ref()
			d.refreshWithSize(p, rs.Screen().Size())
			return d.show(p, rs)
		}
		idx := a.Int("index", -1)
		delta := a.Int("delta", -1)
		canvas = canvas.MoveContentItem(idx, delta)
		mutated = true
		d.notice, d.noticeTone = "Reordered content lines", "info"
	}

	d.canvas, d.hasCanvas, d.canvasRef = canvas, true, rec.Ref()
	if mutated {
		updated, patchErr := d.writeCanvasToSandbox(rec, canvas)
		if patchErr != nil {
			return rs.Fail(patchErr)
		}
		d.current = updated
		d.canvasRef = updated.Ref()
		d.canvas.DraftRef = updated.Ref()
	}
	d.refreshWithSize(p, rs.Screen().Size())
	return d.show(p, rs)
}

func (p *Prototype) openCanvasAddLinePicker(rs values.RunState) values.RunState {
	type linePreset struct {
		id, title, desc string
		item            values.ContentItem
	}
	presets := []linePreset{
		{
			id: "line:text", title: "Label / Text", desc: "Static label or {{field}} text prompt",
			item: values.ContentItem{Kind: values.ContentKindText, Tone: "text"},
		},
		{
			id: "line:heading", title: "Heading (Bold Accent)", desc: "Bold accent heading line",
			item: values.ContentItem{Kind: values.ContentKindText, Tone: "accent", Bold: true},
		},
		{
			id: "line:title", title: "Record Title ({{title}})", desc: "Live record title line",
			item: values.ContentItem{Kind: values.ContentKindText, Text: "{{title}}", Bold: true},
		},
		{
			id: "line:priority-badge", title: "Badge / Pill ({{priority}})", desc: "Accent pill badge for priority",
			item: values.ContentItem{Kind: values.ContentKindBadge, Text: "{{priority}}", Tone: "accent"},
		},
		{
			id: "line:status-badge", title: "Status Badge ({{workStatus}})", desc: "Info pill badge for work status",
			item: values.ContentItem{Kind: values.ContentKindBadge, Text: "{{workStatus}}", Tone: "info"},
		},
		{
			id: "line:field", title: "Record Field", desc: "Labeled field row (Status: workStatus)",
			item: values.ContentItem{Kind: values.ContentKindField, Label: "Status", Field: "workStatus"},
		},
		{
			id: "line:row", title: "Inline Row (Badge + Title)", desc: "Horizontal line of badge and record title",
			item: values.ContentItem{Kind: values.ContentKindRow, Children: defaultRowChildren()},
		},
		{
			id: "line:divider", title: "Divider (───)", desc: "Horizontal rule separator line",
			item: values.ContentItem{Kind: values.ContentKindDivider, Tone: "muted"},
		},
	}
	rows := make([]values.Record, 0, len(presets))
	for _, preset := range presets {
		fields := values.Map{
			"id":          preset.id,
			"title":       preset.title,
			"description": preset.desc,
			"kind":        preset.item.Kind,
			"text":        preset.item.Text,
			"label":       preset.item.Label,
			"field":       preset.item.Field,
			"tone":        preset.item.Tone,
			"bold":        preset.item.Bold,
		}
		if len(preset.item.Children) > 0 {
			fields["children"] = values.ContentItemsToAny(preset.item.Children)
		}
		rows = append(rows, values.NewRecord(values.Ref{Kind: "choice", ID: preset.id}, values.Schema{}, fields, nil, nil))
	}
	return rs.Invoke(values.Command{
		Verb: "ui.pick",
		Args: values.Args{
			"title":  "Add Content Line to Region",
			"items":  values.NewRecordSet(rows, nil),
			"onPick": "canvas.addLine",
			"onPickArgs": values.Map{
				"kind":     "$picked.kind",
				"text":     "$picked.text",
				"label":    "$picked.label",
				"field":    "$picked.field",
				"tone":     "$picked.tone",
				"bold":     "$picked.bold",
				"children": "$picked.children",
			},
		},
	})
}

func openCanvasLinePrompt(rs values.RunState, submitVerb, label, initial string, extra values.Args) values.RunState {
	args := values.Args{
		"label":       label,
		"initial":     initial,
		"submitVerb":  submitVerb,
		"submitField": "text",
	}
	maps.Copy(args, extra)
	return rs.Invoke(values.Command{Verb: "input.open", Args: args})
}

func defaultRowChildren() []values.ContentItem {
	return []values.ContentItem{
		{Kind: values.ContentKindBadge, Text: "{{priority}}", Tone: "accent"},
		{Kind: values.ContentKindText, Text: "{{title}}", Bold: true},
	}
}

func seedPrimitiveView(canvas values.LayoutCanvas, viewKey string) values.LayoutCanvas {
	switch strings.ToLower(strings.TrimSpace(viewKey)) {
	case values.ContentKindText:
		return canvas.SetViewParams(values.Map{"text": "Label", "tone": "text"})
	case values.ContentKindBadge:
		return canvas.SetViewParams(values.Map{"text": "{{priority}}", "tone": "accent"})
	case values.ContentKindField:
		return canvas.SetViewParams(values.Map{"label": "Status", "field": "workStatus"})
	case values.ContentKindDivider:
		return canvas.SetViewParams(values.Map{"tone": "muted"})
	case values.ViewKeyContentStack:
		if leaf, ok := canvas.FocusedNode(); ok && len(leaf.Items) > 0 {
			return canvas
		}
		return canvas.AppendContentItem(values.ContentItem{Kind: values.ContentKindText, Text: "{{title}}", Bold: true})
	default:
		return canvas
	}
}
