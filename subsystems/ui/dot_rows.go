package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// Prepared params the dot-rows view paints from: every row's dots and
// metadata, read before paint, and the region's focus inside its row.
const (
	paramDotRows     = "_dotRows"
	paramDotFocusRow = "_dotFocusRow"
	paramDotFocusAt  = "_dotFocusIndex"
)

// dotRowsCommand is the verb a click on a row or dot runs, so the pointer
// focuses exactly what h/l would.
const dotRowsCommand = "dots.focus"

type preparedDotRows struct {
	rows map[values.Ref]dotRowView
	err  error
}

// dotRowView is one row's prepared paint data.
type dotRowView struct {
	dots values.DotRow
	meta string
}

type dotRowsKey struct {
	refs   []values.Ref
	config string
	meta   string
	rev    int64
}

// prepareDotRows projects every visible row's dots through the values
// projector, and resolves the metadata line (ref titles, relative times),
// so Build never reads the store.
func prepareDotRows(in values.ViewInput, region *values.Region, prep *viewPreparation) {
	if region != nil {
		row, index := region.DotFocus()
		in.Params[paramDotFocusRow], in.Params[paramDotFocusAt] = row.String(), index
	}
	cfg, ok := values.DecodeDotRowsConfig(in.Params)
	records := inputSet(in).Items()
	if !ok || len(records) == 0 {
		return
	}
	refs := make([]values.Ref, len(records))
	for i, rec := range records {
		refs[i] = rec.Ref()
	}
	metaFields := values.Args(in.Params).Strings("metaFields")
	key := dotRowsKey{refs: refs, config: fmt.Sprintf("%+v", cfg), meta: strings.Join(metaFields, ",")}
	if reader := records[0].Reader(); reader != nil {
		key.rev = reader.Rev()
	}
	in.Params[paramDotRows] = prepareValue(prep, in, paramDotRows, values.Ref{}, key, func() preparedDotRows {
		dots, err := values.ProjectDotRows(records, cfg)
		if err != nil {
			return preparedDotRows{err: err}
		}
		stamps := timestampDisplayFromParams(in.Params)
		out := make(map[values.Ref]dotRowView, len(records))
		for _, rec := range records {
			out[rec.Ref()] = dotRowView{dots: dots[rec.Ref()], meta: dotRowMeta(rec, metaFields, stamps)}
		}
		return preparedDotRows{rows: out}
	})
}

// regionDotFocusState keys cached projections on the focus inside the row.
func regionDotFocusState(r values.Region) any {
	row, index := r.DotFocus()
	return struct {
		row   values.Ref
		index int
	}{row, index}
}

// dotRowMeta joins the row's metadata fields: a ref by its record's title,
// a time relative to now.
func dotRowMeta(rec values.Record, fields []string, stamps timestampDisplay) string {
	var parts []string
	for _, name := range fields {
		field := rec.Field(name)
		text := stamps.field(field)
		if ref, ok := field.AsRef(); ok && rec.Reader() != nil {
			if target, err := rec.Reader().Load(ref); err == nil {
				text = target.HumanTitle()
			}
		}
		if text = singleLineCell(text); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " · ")
}

// buildDotRows draws each row as an optional phase line over a main line:
// the title and metadata on the left, the row's one-cell schema glyphs on
// the right. The focused row and dot carry the accent.
func buildDotRows(in values.ViewInput) (ochazukeui.ViewNode, error) {
	args := values.Args(in.Params)
	id := nodeID(in, "dot-rows")
	prepared, _ := in.Params[paramDotRows].(preparedDotRows)
	if prepared.err != nil {
		return ochazukeui.ViewNode{}, prepared.err
	}
	items := inputSet(in)
	selected := swatchSelected(in)
	focusRow, focusAt := args.String(paramDotFocusRow, ""), args.Int(paramDotFocusAt, 0)
	width := max(20, args.Int("width", 80))
	var children []ochazukeui.ViewNode
	focus := ""
	for index, rec := range items.Items() {
		view := prepared.rows[rec.Ref()]
		row := dotRowPaint{ref: rec.Ref(), title: rec.HumanTitle(), view: view, width: width, selected: index == selected}
		if row.selected && focusRow == rec.Ref().String() {
			row.focusAt = focusAt
		}
		rowID := fmt.Sprintf("%s/row/%d", id, index)
		if len(view.dots.Phases) > 0 {
			children = append(children, row.phaseLine(rowID+"/phases"))
		}
		main := row.mainLine(rowID)
		if row.selected {
			focus = main.ID
		}
		children = append(children, main)
	}
	if len(children) == 0 {
		children = append(children, textNode(id+"/empty", args.String("emptyText", "No matching items."), "muted"))
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Focusable: true, Traits: []string{"scroll", "nav"}, Children: children,
		Props: map[string]any{"focusTarget": focus},
		Facts: map[string]any{"view": "dot-rows", "rows": items.Len(), "dotIndex": focusAt},
	}, nil
}

// dotRowPaint lays out one row from its prepared view.
type dotRowPaint struct {
	ref      values.Ref
	title    string
	view     dotRowView
	width    int
	selected bool
	focusAt  int
}

// phaseLine is the pipeline strip, one cell per stage, indented under the
// row marker. Phase dots come first in focus order.
func (p dotRowPaint) phaseLine(id string) ochazukeui.ViewNode {
	runs := []ochazukeui.InlineRun{{Text: "  "}}
	for i, dot := range p.view.dots.Phases {
		runs = append(runs, p.dotRun(dot, i+1))
	}
	return dotRowLine(id, p.ref, runs)
}

// Metadata budget of a main line: its share of the room beside the glyph
// strip, its cap, and the narrowest "  meta" worth drawing.
const (
	dotRowMetaShare = 3
	dotRowMetaCap   = 32
	dotRowMetaMin   = 4
)

// mainLine is the title and metadata, padded so the glyph strip ends at the
// right edge of the row. The marker and the strip are reserved first; the
// title and the metadata share what is left, so the line never runs past the
// row's width and the strip never leaves it.
func (p dotRowPaint) mainLine(id string) ochazukeui.ViewNode {
	marker, titleTone := "  ", "text"
	if p.selected {
		marker = "▌ "
		if p.focusAt == 0 {
			titleTone = "accent"
		}
	}
	related := p.view.dots.Related
	strip := len(related)
	if strip > 0 {
		strip += 2
	}
	avail := max(1, p.width-2-strip)
	title, meta := p.budget(avail)
	metaWidth := displayWidth(meta)
	if metaWidth > 0 {
		metaWidth += 2
	}
	runs := []ochazukeui.InlineRun{
		{Text: marker, Tone: "accent"},
		{Kind: "link", Label: title, Tone: titleTone, Command: dotRowsCommand, Args: map[string]any{"row": p.ref.String(), "index": 0}},
	}
	if meta != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: "  " + meta, Tone: "muted"})
	}
	if pad := avail - displayWidth(title) - metaWidth; pad > 0 && strip > 0 {
		runs = append(runs, ochazukeui.InlineRun{Text: strings.Repeat(" ", pad)})
	}
	if strip > 0 {
		runs = append(runs, ochazukeui.InlineRun{Text: "  "})
	}
	offset := len(p.view.dots.Phases)
	for i, dot := range related {
		runs = append(runs, p.dotRun(dot, offset+i+1))
	}
	return dotRowLine(id, p.ref, runs)
}

// budget fits the title and the metadata into avail cells. The title comes
// first: the metadata takes a third of the room (at most 32 cells), or what
// a short title leaves, never pushes the title under half the room, and is
// dropped when too little is left to read it.
func (p dotRowPaint) budget(avail int) (title, meta string) {
	titleWidth := min(displayWidth(p.title), avail)
	if p.view.meta != "" {
		floor := min(titleWidth, max(4, avail/2))
		room := max(min(avail/dotRowMetaShare, dotRowMetaCap), avail-titleWidth-2)
		if room = min(room, avail-floor-2); room >= dotRowMetaMin {
			meta = truncDisplay(p.view.meta, room)
		}
	}
	if meta != "" {
		avail -= displayWidth(meta) + 2
	}
	return truncDisplay(p.title, avail), meta
}

// dotRun is one clickable glyph; the focused one takes the accent background.
func (p dotRowPaint) dotRun(dot values.Dot, index int) ochazukeui.InlineRun {
	run := ochazukeui.InlineRun{Kind: "link", Label: dot.Glyph, Tone: dot.Tone, Ref: coreRef(dot.Ref),
		Command: dotRowsCommand, Args: map[string]any{"row": p.ref.String(), "index": index}}
	if p.focusAt == index {
		run.Bg, run.Tone = "accent", "swatch.glyph"
	}
	return run
}

func dotRowLine(id string, ref values.Ref, runs []ochazukeui.InlineRun) ochazukeui.ViewNode {
	node := inlineRunsNode(id, runs)
	plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
	node.Props["text"] = plain
	node.Ref = coreRef(ref)
	node.Box = layout.Constraints{FixedH: 1}
	return node
}
