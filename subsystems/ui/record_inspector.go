package ui

import (
	"cmp"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// paramInspectorSources carries the inspected record's source lines, with
// each ref named by its record's title, resolved before paint.
const paramInspectorSources = "_inspectorSources"

type preparedInspectorSources struct {
	ref   values.Ref
	lines []string
}

// prepareRecordInspector names the record's sourceFields ("Task: Retry
// parser") so painting never loads a ref.
func prepareRecordInspector(in values.ViewInput, _ *values.Region, prep *viewPreparation) {
	rec, err := inputRecord(in)
	if err != nil {
		return
	}
	fields := values.Args(in.Params).Strings("sourceFields")
	key := struct {
		fields string
		rev    int64
	}{fields: strings.Join(fields, ",")}
	if reader := rec.Reader(); reader != nil {
		key.rev = reader.Rev()
	}
	in.Params[paramInspectorSources] = prepareValue(prep, in, paramInspectorSources, rec.Ref(), key, func() preparedInspectorSources {
		var lines []string
		for _, name := range fields {
			field := rec.Field(name)
			text := singleLineCell(field.DisplayText())
			if ref, ok := field.AsRef(); ok && rec.Reader() != nil {
				if target, err := rec.Reader().Load(ref); err == nil {
					text = cmp.Or(target.Schema().Icon+" ", "") + target.HumanTitle()
				}
			}
			if text != "" {
				lines = append(lines, fieldLabel(field)+": "+text)
			}
		}
		return preparedInspectorSources{ref: rec.Ref(), lines: lines}
	})
}

// buildRecordInspector draws a compact, fixed-height summary of one record:
// its noun's icon and name, title, status, sources, a body preview and the
// view's action hints. Every value comes from the record or the prepare pass.
func buildRecordInspector(in values.ViewInput) (ochazukeui.ViewNode, error) {
	args := values.Args(in.Params)
	id := nodeID(in, "record-inspector")
	if in.Record == nil || in.Record.Ref().IsZero() {
		return textNode(id, args.String("emptyText", "Nothing focused."), "muted"), nil
	}
	rec := *in.Record
	width := max(20, args.Int("width", 80))
	schema := rec.Schema()
	kind := cmp.Or(schema.Title, rec.Kind())
	head := []ochazukeui.InlineRun{
		{Text: strings.TrimSpace(schema.Icon+" "+kind) + "  ", Tone: "muted"},
		{Text: truncDisplay(rec.HumanTitle(), width-displayWidth(kind)-6), Tone: "title"},
	}
	lines := []ochazukeui.ViewNode{inspectorLine(id+"/head", head)}
	var facts []ochazukeui.InlineRun
	if field, ok := rec.StatusField(); ok {
		label, tone := field.DisplayText(), field.Tone
		if choice, chosen := field.Choice(); chosen {
			label, tone = strings.TrimSpace(choice.Icon+" "+cmp.Or(choice.Label, choice.Value)), cmp.Or(choice.Tone, tone)
		}
		facts = append(facts, ochazukeui.InlineRun{Kind: "badge", Label: " " + label + " ", Tone: tone}, ochazukeui.InlineRun{Text: "  "})
	}
	if updated := rec.Field("updatedAt"); !updated.IsZero() {
		facts = append(facts, ochazukeui.InlineRun{Text: "updated " + timestampDisplayFromParams(in.Params).field(updated), Tone: "muted"})
	}
	if len(facts) > 0 {
		lines = append(lines, inspectorLine(id+"/facts", facts))
	}
	if sources, ok := in.Params[paramInspectorSources].(preparedInspectorSources); ok && sources.ref == rec.Ref() && len(sources.lines) > 0 {
		text := truncDisplay(strings.Join(sources.lines, "  ·  "), width)
		lines = append(lines, inspectorLine(id+"/sources", []ochazukeui.InlineRun{{Text: text, Tone: "info"}}))
	}
	for i, line := range inspectorBody(rec, args.Strings("bodyFields"), args.Int("bodyLines", 2)) {
		lines = append(lines, inspectorLine(fmt.Sprintf("%s/body/%d", id, i), []ochazukeui.InlineRun{{Text: truncDisplay(line, width)}}))
	}
	if hints := args.String("hints", ""); hints != "" {
		lines = append(lines, inspectorLine(id+"/hints", []ochazukeui.InlineRun{{Text: truncDisplay(hints, width), Tone: "muted"}}))
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Ref: coreRef(rec.Ref()), Children: lines,
		Facts: map[string]any{"view": "record-inspector", "inspected": rec.Ref().String()},
	}, nil
}

// inspectorBody is the first bodyLines non-blank lines of the first set
// body field.
func inspectorBody(rec values.Record, fields []string, limit int) []string {
	for _, name := range fields {
		text := strings.TrimSpace(rec.Field(name).DisplayText())
		if text == "" {
			continue
		}
		var out []string
		for _, line := range strings.Split(text, "\n") {
			if line = strings.TrimSpace(line); line != "" && len(out) < limit {
				out = append(out, line)
			}
		}
		return out
	}
	return nil
}

func inspectorLine(id string, runs []ochazukeui.InlineRun) ochazukeui.ViewNode {
	node := inlineRunsNode(id, runs)
	plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
	node.Props["text"] = plain
	node.Box = layout.Constraints{FixedH: 1}
	return node
}
