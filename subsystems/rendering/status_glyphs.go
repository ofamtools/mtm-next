package rendering

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"ofam.dev/ochazuke/buffer"
	"ofam.dev/ochazuke/ui"
)

type statusTextEdit struct {
	from, to int
	text     string
}

// glyphText inserts icons before status-bearing ranges and carries every style
// span into the resulting rune coordinates. Non-status text is unchanged.
func (c *recordToneCompiler) glyphText(text, token string, spans []ui.ToneSpan) (string, []ui.ToneSpan) {
	if len(c.glyphs) == 0 {
		return text, spans
	}
	semantic := strings.HasPrefix(token, "status.")
	if !semantic {
		for _, span := range spans {
			if strings.HasPrefix(span.Tone, "status.") {
				semantic = true
				break
			}
		}
	}
	if !semantic {
		return text, spans
	}
	var edits []statusTextEdit
	source := []rune(text)
	for _, span := range spans {
		if !strings.HasPrefix(span.Tone, "status.") {
			continue
		}
		from, to := max(0, min(span.From, len(source))), span.To
		if to == 0 {
			to = len(source)
		}
		to = max(from, min(to, len(source)))
		old := string(source[from:to])
		next := statusLabel(old, span.Tone, c.glyphs, c.statusIcons)
		if old != next {
			edits = append(edits, statusTextEdit{from, to, next})
		}
	}
	if len(edits) == 0 {
		next := statusLabel(text, token, c.glyphs, c.statusIcons)
		if next != text {
			edits = append(edits, statusTextEdit{0, len(source), next})
		}
	}
	if len(edits) == 0 {
		return text, spans
	}
	slices.SortStableFunc(edits, func(a, b statusTextEdit) int { return cmp.Compare(a.from, b.from) })
	var out strings.Builder
	end := 0
	applied := edits[:0]
	for _, edit := range edits {
		if edit.from < end {
			continue
		}
		out.WriteString(string(source[end:edit.from]))
		out.WriteString(edit.text)
		end = edit.to
		applied = append(applied, edit)
	}
	out.WriteString(string(source[end:]))
	shift := func(index int, ending bool) int {
		delta := 0
		for _, edit := range applied {
			replacement := utf8.RuneCountInString(edit.text)
			if index < edit.from || index == edit.from && (!ending || edit.from != edit.to) {
				break
			}
			if index < edit.to {
				return index + delta + max(0, replacement-(edit.to-edit.from))
			}
			delta += replacement - (edit.to - edit.from)
		}
		return index + delta
	}
	result := make([]ui.ToneSpan, 0, len(spans))
	for _, span := range spans {
		originalTo := span.To
		if originalTo == 0 {
			originalTo = len(source)
		}
		span.From = shift(span.From, false)
		span.To = shift(originalTo, true)
		if span.To > span.From {
			result = append(result, span)
		}
	}
	spans = result
	return out.String(), spans
}

// textCells asks the same terminal buffer used by the renderer to account for
// graphemes and wide user-supplied glyphs, without a second width implementation.
func textCells(text string) int {
	width := 2*utf8.RuneCountInString(text) + 1
	line := buffer.New(width, 1)
	line.SetLine(0, text+"x")
	rendered := StripEscapes(line.String())
	padding := len(rendered) - len(strings.TrimRight(rendered, " "))
	return width - padding - 1
}

func (c *recordToneCompiler) textCells(text string) int {
	if width, ok := c.widths[text]; ok {
		return width
	}
	width := textCells(text)
	if c.widths == nil {
		c.widths = map[string]int{}
	}
	c.widths[text] = width
	return width
}
