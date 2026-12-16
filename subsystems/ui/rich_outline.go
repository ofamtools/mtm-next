package ui

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/expr"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// The rich view draws an outline as a page: each visible row's look comes
// from the region's "rich" view param, never from code. A level rule picks
// the row's base tone, the blank lines around it, and an optional block (any
// ViewNode kind and props, such as a card) the row opens. A nesting block
// holds every deeper row that follows it. Styles compose in layers:
//
//  1. depth: the level's tone, or the depth palette (cycling), as the row tone;
//  2. state: the first matching modifier tone, merged over the title; the
//     status label keeps its own status tone;
//  3. selection: the focused row's highlight, drawn last by the renderer.
//
// Adjacent blank lines collapse to the larger of the two neighbours' counts.
type richLook struct {
	Columns     []richColumn   `json:"columns"`
	Indent      int            `json:"indent"`
	DepthTones  []string       `json:"depthTones"`
	StatusField string         `json:"statusField"`
	FoldedGlyph string         `json:"foldedGlyph"`
	Levels      []richLevel    `json:"levels"`
	Modifiers   []richModifier `json:"modifiers"`
}

type richLevel struct {
	TemplateRef string     `json:"templateRef"`
	When        string     `json:"when"`
	Tone        string     `json:"tone"`
	SpaceBefore int        `json:"spaceBefore"`
	SpaceAfter  int        `json:"spaceAfter"`
	Block       *richBlock `json:"block"`
	guard       *expr.Expr
}

// richBlock is the ViewNode a row opens. Nest keeps the block open for the
// deeper rows that follow; otherwise the block holds the row alone.
type richBlock struct {
	Kind  string         `json:"kind"`
	Props map[string]any `json:"props"`
	Nest  bool           `json:"nest"`
}

type richModifier struct {
	When  string `json:"when"`
	Tone  string `json:"tone"`
	guard *expr.Expr
}

// richSection is one child of the rich view's scroll: a block or a bare row.
type richSection struct {
	node          ochazukeui.ViewNode
	before, after int
	nestDepth     int // > 0 while the block holds deeper rows
}

func decodeRichLook(params values.Map) richLook {
	var look richLook
	if raw, ok := params["rich"]; ok {
		if encoded, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(encoded, &look)
		}
	}
	for i := range look.Levels {
		look.Levels[i].guard = parseGuard(look.Levels[i].When)
	}
	for i := range look.Modifiers {
		look.Modifiers[i].guard = parseGuard(look.Modifiers[i].When)
	}
	return look
}

// parseGuard returns nil for an empty guard (always matches). A guard that
// does not parse never matches, so a typo leaves the row in its base look.
func parseGuard(src string) *expr.Expr {
	if src == "" {
		return nil
	}
	guard, err := expr.Parse(src)
	if err != nil {
		guard, _ = expr.Parse("false")
	}
	return &guard
}

func guardMatches(guard *expr.Expr, env map[string]any) bool {
	return guard == nil || guard.Eval(env)
}

func (l richLook) level(env map[string]any) richLevel {
	for _, level := range l.Levels {
		if guardMatches(level.guard, env) {
			return level
		}
	}
	return richLevel{}
}

func (l richLook) modifierTone(env map[string]any) string {
	for _, modifier := range l.Modifiers {
		if guardMatches(modifier.guard, env) {
			return modifier.Tone
		}
	}
	return ""
}

func (l richLook) depthTone(depth int) string {
	if len(l.DepthTones) == 0 {
		return ""
	}
	return l.DepthTones[(max(depth, 1)-1)%len(l.DepthTones)]
}

func (r *ViewRegistry) buildRich(in values.ViewInput) (ochazukeui.ViewNode, error) {
	if prepared, ok := in.Params[preparedRichKey].(preparedRichRows); ok && prepared.err != nil {
		return ochazukeui.ViewNode{}, prepared.err
	}
	id := nodeID(in, "rich")
	look := decodeRichLook(in.Params)
	set := inputSet(in)
	var outline values.Outline
	hasOutline := false
	if in.Nav != nil {
		set = in.Nav.VisibleItems()
		outline, hasOutline = in.Nav.Outline()
	}
	selected := cursor(in)
	if in.Nav != nil && in.Input != nil {
		if preview, anchor, ok := in.Nav.OutlineInputPreview(*in.Input); ok {
			outline, hasOutline, set = preview, true, preview.Visible()
			for j := 0; j < set.Len(); j++ {
				rec, _ := set.At(j)
				if rec.Ref() == anchor {
					selected = j
					break
				}
			}
		}
	}
	var sections []richSection
	var focus string
	start, end := richWindow(in, set.Len(), selected)
	for i := start; i < end; i++ {
		rec, _ := set.At(i)
		row := map[string]any{"depth": 1, "leaf": true, "folded": false, "parentKind": ""}
		if hasOutline {
			row = outline.RowContext(rec)
		}
		env := values.GuardEnv(rec, row)
		level := look.level(env)
		depth, _ := row["depth"].(int)
		open := len(sections) > 0 && sections[len(sections)-1].nestDepth > 0 && depth > sections[len(sections)-1].nestDepth
		// Indent counts from the row's block: a block's own row starts at its
		// left edge, the rows it holds one step per level below it, and bare
		// rows one step per level below a root.
		anchor := 1
		switch {
		case level.Block != nil:
			anchor = depth
		case open:
			anchor = sections[len(sections)-1].nestDepth
		}
		node := r.richRow(in, look, rec, env, fmt.Sprintf("%s/row/%d", id, i), i, depth, level, row)
		if i == selected && in.Input != nil {
			draft := outlineDraft(*in.Input, false)
			dn := textNode(node.ID+"/draft", draft.Label, "")
			dn.Ref = node.Ref
			dn.Focusable = true
			switch in.Input.InlinePlacement() {
			case "replace":
				node = dn
			case "above":
				node = ochazukeui.ViewNode{ID: node.ID, Kind: ochazukeui.KindVStack, Children: []ochazukeui.ViewNode{dn, node}}
			case "below", "child":
				node = ochazukeui.ViewNode{ID: node.ID, Kind: ochazukeui.KindVStack, Children: []ochazukeui.ViewNode{node, dn}}
			}
		}
		if len(look.Columns) > 0 && level.TemplateRef != "" && len(node.Children) > 0 {
			node.Children[0].Padding[3] = max(0, depth-anchor) * max(0, look.Indent)
		} else {
			node.Padding[3] = max(0, depth-anchor) * max(0, look.Indent)
		}
		if i == selected {
			focus = node.ID
			node.Facts = map[string]any{"selected": true}
		}
		switch {
		case level.Block != nil:
			block := ochazukeui.ViewNode{ID: node.ID + "/block", Kind: level.Block.Kind, Props: maps.Clone(level.Block.Props), Children: []ochazukeui.ViewNode{node}}
			section := richSection{node: block, before: level.SpaceBefore, after: level.SpaceAfter}
			if level.Block.Nest {
				section.nestDepth = depth
			}
			sections = append(sections, section)
		case open:
			last := &sections[len(sections)-1]
			last.node.Children = append(last.node.Children, node)
		default:
			sections = append(sections, richSection{node: node, before: level.SpaceBefore, after: level.SpaceAfter})
		}
	}
	if set.Len() == 0 && in.Input != nil && in.Input.InlinePlacement() != "" {
		draft := outlineDraft(*in.Input, false)
		node := textNode(id+"/draft", draft.Label, "")
		sections = append(sections, richSection{node: node})
		focus = node.ID
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Traits: []string{"scroll", "nav"},
		Props:    map[string]any{"focusTarget": focus},
		Children: richSpaced(id, sections),
		Facts:    map[string]any{"rows": set.Len(), "empty": set.Len() == 0, "cursor": selected},
	}, nil
}

// richRow is one record row: an optional fold glyph, the title (layer 2
// state tone merged over the layer 1 row tone) and the status label in its
// own status tone.
func (r *ViewRegistry) richRow(in values.ViewInput, look richLook, rec values.Record, env map[string]any, id string, index, depth int, level richLevel, row map[string]any) ochazukeui.ViewNode {
	if level.TemplateRef != "" {
		if rows, ok := in.Params[preparedRichKey].(preparedRichRows); ok {
			if node, ok := rows.rows[rec.Ref()]; ok {
				node.Children = slices.Clone(node.Children)
				node.ID = id
				node.Focusable = true
				node.Ref = coreRef(rec.Ref())
				return node
			}
		}
	}
	var runs []ochazukeui.InlineRun
	if folded, _ := row["folded"].(bool); folded && look.FoldedGlyph != "" {
		runs = append(runs, ochazukeui.InlineRun{Text: look.FoldedGlyph + " "})
	}
	stateTone := look.modifierTone(env)
	if searchMatch(in, index) {
		stateTone = "match"
	}
	runs = append(runs, ochazukeui.InlineRun{Text: rec.Title(), Tone: stateTone})
	if look.StatusField != "" {
		if status := rec.Field(look.StatusField); status.DisplayText() != "" {
			runs = append(runs, ochazukeui.InlineRun{Text: " "}, ochazukeui.InlineRun{Text: status.DisplayText(), Tone: status.Tone})
		}
	}
	tone := level.Tone
	if tone == "" {
		tone = look.depthTone(depth)
	}
	node := inlineRunsNode(id, runs)
	node.Tone, node.Focusable, node.Ref = tone, true, coreRef(rec.Ref())
	return node
}

// richSpaced joins the sections with blank lines: between two neighbours,
// the larger of the first's spaceAfter and the second's spaceBefore, so
// adjacent spacing never doubles. No blank line leads or trails the view.
func richSpaced(id string, sections []richSection) []ochazukeui.ViewNode {
	var out []ochazukeui.ViewNode
	for i, section := range sections {
		if i > 0 {
			for gap := range max(sections[i-1].after, section.before) {
				blank := textNode(fmt.Sprintf("%s/gap/%d/%d", id, i, gap), "", "")
				blank.Box = layout.Constraints{FixedH: 1}
				out = append(out, blank)
			}
		}
		out = append(out, section.node)
	}
	return out
}
