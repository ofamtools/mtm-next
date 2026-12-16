package ui

import (
	"encoding/json"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
	"strings"
)

const preparedRichKey = "_richRows"

type preparedRichRows struct {
	rows map[values.Ref]ochazukeui.ViewNode
	err  error
}

// regionTemplateRefs discovers all row templates before pure projection.
func regionTemplateRefs(rc values.RegionConfig) []string {
	var refs []string
	if rc.Outline != nil {
		refs = append(refs, rc.Outline.TemplateRefs()...)
	}
	for _, level := range decodeRichLook(rc.ViewParams).Levels {
		if level.TemplateRef != "" {
			refs = append(refs, level.TemplateRef)
		}
	}
	if caption := values.Args(rc.ViewParams).String("captionTemplateRef", ""); caption != "" {
		refs = append(refs, caption)
	}
	return refs
}

// prepareRich shares leaf preparation with compositions and retains only painted rows.
func (r *ViewRegistry) prepareRich(in values.ViewInput, mounted *values.Region, prep *viewPreparation) {
	prepareOutlineGutters(in, mounted, prep)
	if gutters, ok := in.Params[paramOutlineGutters].(preparedOutlineGutters); ok && gutters.err != nil {
		in.Params[preparedRichKey] = preparedRichRows{err: gutters.err}
		return
	}
	c := r.compositionForInput(in)
	if c == nil {
		for _, level := range decodeRichLook(in.Params).Levels {
			if level.TemplateRef != "" {
				in.Params[preparedRichKey] = preparedRichRows{err: fmt.Errorf("rich row template %q not loaded", level.TemplateRef)}
				break
			}
		}
		return
	}
	rows := map[values.Ref]ochazukeui.ViewNode{}
	look := decodeRichLook(in.Params)
	set := inputSet(in)
	var outline values.Outline
	hasOutline := false
	selected := cursor(in)
	if in.Nav != nil {
		set = in.Nav.VisibleItems()
		outline, hasOutline = in.Nav.Outline()
		if in.Input != nil {
			if preview, anchor, ok := in.Nav.OutlineInputPreview(*in.Input); ok {
				outline, hasOutline = preview, true
				set = preview.Visible()
				for j := 0; j < set.Len(); j++ {
					rec, _ := set.At(j)
					if rec.Ref() == anchor {
						selected = j
						break
					}
				}
			}
		}
	}
	start, end := richWindow(in, set.Len(), selected)
	for i := start; i < end; i++ {
		rec, _ := set.At(i)
		row := map[string]any{"depth": 1, "leaf": true, "folded": false, "parentKind": ""}
		if hasOutline {
			row = outline.RowContext(rec)
		}
		level := look.level(values.GuardEnv(rec, row))
		if level.TemplateRef == "" {
			continue
		}
		if c.templates[level.TemplateRef] == nil {
			in.Params[preparedRichKey] = preparedRichRows{err: fmt.Errorf("rich row template %q not loaded", level.TemplateRef)}
			return
		}
		build := func(key string, leaf values.ViewInput, _ bool) (ochazukeui.ViewNode, error) {
			node, err := r.build(key, leaf, prep)
			if key == "md.paragraph" {
				node = richBody(node, richBodyWidth(in, look, row), values.Args(in.Params).Int("bodyLines", 3), i == selected)
			}
			return node, err
		}
		node, err := c.render(c.templates[level.TemplateRef], fmt.Sprintf("%s/row/%d", nodeID(in, "rich"), i), templateRecordInput(in, richRecord(rec, row)), build, true)
		if err != nil {
			in.Params[preparedRichKey] = preparedRichRows{err: err}
			return
		}
		rows[rec.Ref()] = richColumns(in, look, rec, node)
	}
	in.Params[preparedRichKey] = preparedRichRows{rows: rows}
}

// Rows have variable heights; one viewport on either side keeps focus scrolling local.
func richWindow(in values.ViewInput, count, selected int) (int, int) {
	height := in.TerminalSize.Height
	if height <= 0 {
		height = 40
	}
	start := min(count, max(0, selected-height))
	return start, min(count, start+height*2+8)
}

type richColumn struct {
	ID           string `json:"id"`
	Flex         int    `json:"flex"`
	Width        int    `json:"width"`
	MinWidth     int    `json:"minWidth"`
	MinPageWidth int    `json:"minPageWidth"`
	Gutter       *int   `json:"gutter"`
	Field        string `json:"field"`
}

func richColumns(in values.ViewInput, look richLook, rec values.Record, body ochazukeui.ViewNode) ochazukeui.ViewNode {
	if len(look.Columns) == 0 {
		return body
	}
	width := in.TerminalSize.Width
	if width <= 0 {
		width = 80
	}
	remaining, flex := width, 0
	for _, col := range look.Columns {
		if width < col.MinPageWidth {
			continue
		}
		remaining -= col.Width
		flex += col.Flex
	}
	result := ochazukeui.ViewNode{ID: body.ID, Kind: ochazukeui.KindHStack, Ref: body.Ref}
	available := width
	for _, col := range look.Columns {
		if width < col.MinPageWidth {
			continue
		}
		w := col.Width
		if col.Flex > 0 && flex > 0 {
			w = max(col.MinWidth, remaining*col.Flex/flex)
		}
		w = min(max(0, w), available)
		available -= w
		node := body
		node.ID = body.ID + "/" + col.ID
		if col.Field != "" {
			f := rec.Field(col.Field)
			node = textNode(body.ID+"/"+col.ID, truncDisplay(f.DisplayText(), w), f.Tone)
		}
		if col.Gutter != nil {
			node = textNode(body.ID+"/"+col.ID, "", "")
			if p, ok := in.Params[paramOutlineGutters].(preparedOutlineGutters); ok {
				var runs []ochazukeui.InlineRun
				var cols []values.OutlineGutterColumn
				encoded, _ := outlineGutterConfig(in)
				_ = json.Unmarshal(encoded, &cols)
				start, end := 0, 0
				for j, c := range cols {
					if !c.On() || c.Side == "right" {
						if j == *col.Gutter {
							end = start
							break
						}
						continue
					}
					if j == *col.Gutter {
						end = start + c.Width
						break
					}
					start += c.Width + 1
				}
				cells := p.cells[rec.Ref()]
				for _, cell := range cells[min(start, len(cells)):min(max(start, end), len(cells))] {
					runs = append(runs, ochazukeui.InlineRun{Text: cell.Glyph, Tone: cell.Tone})
				}
				node = inlineRunsNode(node.ID, runs)
			}
		}
		node.Box = layout.Constraints{FixedW: max(0, w)}
		result.Children = append(result.Children, node)
	}
	return result
}

func richRecord(rec values.Record, row map[string]any) values.Record {
	props := rec.Raw()
	props["row"] = row
	return rec.WithProperties(props)
}

func richBody(node ochazukeui.ViewNode, width, limit int, focused bool) ochazukeui.ViewNode {
	text, _ := node.Props["markdown"].(string)
	lines := strings.Split(ansi.Wrap(text, width, ""), "\n")
	if !focused && limit >= 0 && len(lines) > limit {
		lines = lines[:limit]
		if limit > 0 {
			lines[limit-1] = ansi.Truncate(lines[limit-1], max(0, width-1), "") + "…"
		}
	}
	node.Props["markdown"] = strings.Join(lines, "\n")
	return node
}

func richBodyWidth(in values.ViewInput, look richLook, row map[string]any) int {
	width := in.TerminalSize.Width
	if width <= 0 {
		width = 80
	}
	if len(look.Columns) > 0 {
		remaining, flex := width, 0
		for _, col := range look.Columns {
			if width < col.MinPageWidth {
				continue
			}
			remaining -= col.Width
			flex += col.Flex
		}
		for _, col := range look.Columns {
			if width < col.MinPageWidth || col.Field != "" || col.Gutter != nil {
				continue
			}
			if col.Flex > 0 && flex > 0 {
				width = max(col.MinWidth, remaining*col.Flex/flex)
			} else {
				width = col.Width
			}
			break
		}
	}
	depth, _ := row["depth"].(int)
	return max(1, width-max(0, depth-1)*max(0, look.Indent))
}
