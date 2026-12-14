package ui

import (
	"fmt"
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func (p RegionProjector) richOutlineHeader(r values.Region, id string) []ochazukeui.ViewNode {
	settings := p.projector.activeSettings(p.output)
	enabled := settings.outlineRichHeader
	if local := p.page.Settings(); local != nil && !sameSettingsReader(local, settings.source) {
		enabled = local.Bool("outline.richHeader", true)
	}
	outline, ok := r.Nav().Outline()
	if !enabled || !ok || outline.HeaderConfig() == nil {
		return nil
	}
	selected, _ := r.Selected()
	subject, ok := outline.HeaderSubject(selected.Ref())
	if !ok {
		return nil
	}
	return []ochazukeui.ViewNode{projectOutlineHeader(id+"/outline-header", outline, subject)}
}

func projectOutlineHeader(id string, outline values.Outline, subject values.Record) ochazukeui.ViewNode {
	config := outline.HeaderConfig()
	ancestors := outline.Ancestors(subject)
	hero := []ochazukeui.InlineRun{{Text: "# " + subject.Schema().Icon + " " + subject.Title(), Tone: "title"}}
	for _, name := range config.Badges {
		field := subject.Field(name)
		if label := field.DisplayText(); label != "" {
			hero = append(hero, ochazukeui.InlineRun{Text: " "}, ochazukeui.InlineRun{Kind: "badge", Label: label, Tone: field.Tone})
		}
	}
	kids := []ochazukeui.ViewNode{outlineHeaderRow(id+"/hero", hero, nil)}
	if !outline.FocusRef().IsZero() {
		up, hint := outlineHeaderAction(config.Up, subject, ancestors)
		runs := []ochazukeui.InlineRun{up}
		for _, parent := range slices.Backward(ancestors) {
			runs = append(runs, ochazukeui.InlineRun{Text: " / "}, ochazukeui.InlineRun{Kind: "link", Label: parent.Title(), Ref: coreRef(parent.Ref())})
		}
		kids = append(kids, outlineHeaderRow(id+"/ancestors", runs, []ochazukeui.ActionHint{hint}))
	}
	for i, related := range config.Related {
		var runs []ochazukeui.InlineRun
		for _, rec := range outlineRelated(subject, related.Kind) {
			status := rec.Field(related.Status).DisplayText()
			label := related.Glyphs[status] + " " + rec.Title()
			if len(runs) > 0 {
				runs = append(runs, ochazukeui.InlineRun{Text: "  "})
			}
			runs = append(runs, ochazukeui.InlineRun{Kind: "link", Label: label, Tone: related.Tones[status], Ref: coreRef(rec.Ref())})
		}
		if len(runs) > 0 {
			kids = append(kids, outlineHeaderRow(fmt.Sprintf("%s/related/%d", id, i), runs, nil))
		}
	}
	var runs []ochazukeui.InlineRun
	var hints []ochazukeui.ActionHint
	for _, action := range config.Actions {
		run, hint := outlineHeaderAction(action, subject, ancestors)
		if len(runs) > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: "  "})
		}
		runs, hints = append(runs, run), append(hints, hint)
	}
	if len(runs) > 0 {
		kids = append(kids, outlineHeaderRow(id+"/actions", runs, hints))
	}
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack, Scope: subject.Kind(), Ref: coreRef(subject.Ref()), Children: kids,
		Box: layout.Constraints{MaxH: len(kids) + 1, Flex: 1}, Facts: map[string]any{"outlineFocused": !outline.FocusRef().IsZero()}}
}

func outlineHeaderRow(id string, runs []ochazukeui.InlineRun, actions []ochazukeui.ActionHint) ochazukeui.ViewNode {
	node := inlineRunsNode(id, runs)
	plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
	node.Props["text"] = plain
	node.Actions = actions
	return node
}

func outlineHeaderAction(spec values.OutlineHeaderAction, subject values.Record, ancestors []values.Record) (ochazukeui.InlineRun, ochazukeui.ActionHint) {
	label := spec.Label
	if len(spec.Fields) > 0 {
		value := spec.Empty
		found := false
		for _, rec := range append([]values.Record{subject}, ancestors...) {
			for _, name := range spec.Fields {
				if text := rec.Field(name).DisplayText(); text != "" {
					value, found = text, true
					break
				}
			}
			if found {
				break
			}
		}
		label += ": " + value
	}
	if spec.RelatedKind != "" {
		related := outlineRelated(subject, spec.RelatedKind)
		unread := 0
		for _, rec := range related {
			if spec.UnreadField != "" && rec.Field(spec.UnreadField).DisplayText() == spec.UnreadValue {
				unread++
			}
		}
		label += fmt.Sprintf(" (%d)", len(related))
		if unread > 0 {
			label += fmt.Sprintf(" · %d unread", unread)
		}
	}
	args := maps.Clone(map[string]any(spec.Args))
	if args == nil {
		args = map[string]any{}
	}
	for key, value := range args {
		if text, ok := value.(string); ok && text == "$ref" {
			args[key] = subject.Ref()
		}
	}
	hint := ochazukeui.ActionHint{Label: label, Key: spec.Key, Command: spec.Command, Args: args}
	return ochazukeui.InlineRun{Kind: "link", Label: label, Tone: "accent", Command: hint.Command, Args: args}, hint
}

func outlineRelated(subject values.Record, kind string) []values.Record {
	if subject.Reader() == nil {
		return nil
	}
	records, err := subject.Reader().Related(subject.Ref(), kind)
	if err != nil {
		return nil
	}
	return records
}
