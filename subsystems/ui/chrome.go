package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func chordBar(c values.Chord, size values.Size) ochazukeui.ViewNode {
	width := size.Width
	if width <= 0 {
		width = 80
	}
	maxRows := 3
	if size.Height > 0 && size.Height < 12 {
		maxRows = 1
	}
	prefix := strings.Join(c.Keys(), " ")
	hints := c.Hints()
	if len(hints) == 0 {
		runs := []ochazukeui.InlineRun{{Text: prefix, Tone: "accent"}}
		return ochazukeui.ViewNode{
			ID:    "chord",
			Kind:  ochazukeui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": prefix, "runs": runs},
			Facts: map[string]any{"chord": true},
		}
	}

	const sep = " │ "
	const gap = "  "
	prefixW := len([]rune(prefix)) + len([]rune(sep))
	indent := strings.Repeat(" ", prefixW)
	if prefixW >= width/2 {
		indent = "  "
	}
	indentW := len([]rune(indent))
	gapW := len([]rune(gap))

	type chordRow struct {
		items []values.Hint
		width int
		more  int
	}
	hintWidth := func(h values.Hint) int {
		w := len([]rune(h.Key))
		if lbl := strings.TrimSpace(h.Label); lbl != "" {
			w += 1 + len([]rune(lbl))
		}
		return w
	}

	rows := []chordRow{{width: prefixW}}
	rowIdx := 0
	for i, h := range hints {
		h.Label = strings.TrimSpace(h.Label)
		itemW := hintWidth(h)
		cur := &rows[rowIdx]
		addW := itemW
		if len(cur.items) > 0 {
			addW += gapW
		}
		if len(cur.items) > 0 && cur.width+addW > width {
			if rowIdx+1 < maxRows {
				rowIdx++
				rows = append(rows, chordRow{width: indentW})
				cur = &rows[rowIdx]
				addW = itemW
			} else {
				cur.more = len(hints) - i
				for len(cur.items) > 0 {
					moreText := fmt.Sprintf("+%d more", cur.more)
					if cur.width+gapW+len([]rune(moreText)) <= width {
						break
					}
					last := cur.items[len(cur.items)-1]
					cur.items = cur.items[:len(cur.items)-1]
					cur.width -= hintWidth(last)
					if len(cur.items) > 0 {
						cur.width -= gapW
					}
					cur.more++
				}
				break
			}
		}
		avail := width - cur.width
		if len(cur.items) > 0 {
			avail -= gapW
		}
		if itemW > avail && h.Label != "" {
			keyW := len([]rune(h.Key))
			maxLabel := avail - keyW - 1
			if maxLabel >= 2 {
				r := []rune(h.Label)
				h.Label = string(r[:maxLabel-1]) + "…"
				itemW = keyW + 1 + maxLabel
			} else {
				h.Label = ""
				itemW = keyW
			}
			addW = itemW
			if len(cur.items) > 0 {
				addW += gapW
			}
		}
		cur.items = append(cur.items, h)
		cur.width += addW
	}

	var runs []ochazukeui.InlineRun
	var plain strings.Builder
	appendRun := func(text, tone string) {
		if text == "" {
			return
		}
		runs = append(runs, ochazukeui.InlineRun{Text: text, Tone: tone})
		plain.WriteString(text)
	}
	for ri, r := range rows {
		if ri > 0 {
			appendRun("\n", "")
			appendRun(indent, "")
		} else {
			appendRun(prefix, "accent")
			appendRun(sep, "muted")
		}
		for hi, h := range r.items {
			if hi > 0 {
				appendRun(gap, "")
			}
			appendRun(h.Key, "accent")
			if h.Label != "" {
				appendRun(" "+h.Label, "muted")
			}
		}
		if r.more > 0 {
			if len(r.items) > 0 {
				appendRun(gap, "")
			}
			appendRun(fmt.Sprintf("+%d more", r.more), "muted")
		}
	}
	return ochazukeui.ViewNode{
		ID:    "chord",
		Kind:  ochazukeui.KindText,
		Box:   layout.Constraints{FixedH: len(rows)},
		Props: map[string]any{"text": plain.String(), "runs": runs},
		Facts: map[string]any{"chord": true, "rows": len(rows), "hints": len(hints)},
	}
}

func (p *Projector) toastStack(toasts []values.Toast, overlay bool) ochazukeui.ViewNode {
	kids := make([]ochazukeui.ViewNode, 0, len(toasts))
	for i, t := range toasts {
		in := values.ViewInput{Params: values.Map{"id": fmt.Sprintf("toasts/%d", i), "message": t.Message, "tone": t.Tone}}
		node, err := p.views.Build("toast", in)
		if err != nil {
			node = textNode(fmt.Sprintf("toasts/%d", i), t.Message, "error")
		}
		kids = append(kids, node)
	}
	if overlay {
		tone := toastTone(toasts[len(toasts)-1].Tone)
		return ochazukeui.ViewNode{
			ID: "toasts", Kind: ochazukeui.KindOverlay, Tone: tone, Border: true,
			Box:   layout.Constraints{FixedH: len(toasts) + 2},
			Props: map[string]any{"placement": layout.PlacementBottom, "widthPct": 100},
			Facts: map[string]any{"notifications": len(toasts)}, Children: kids,
		}
	}
	return ochazukeui.ViewNode{ID: "toasts", Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedH: len(toasts)}, Facts: map[string]any{"notifications": len(toasts)}, Children: kids}
}
