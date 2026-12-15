package rendering

import (
	"encoding/json"
	"maps"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// alignTextNodes prepares authored fixed-width text for the shared renderer.
// Alignment applies to plain text and styled/actionable runs alike.
func alignTextNodes(node ui.ViewNode) (ui.ViewNode, bool) {
	node, changed := transformLayoutChildren(node, alignTextNodes)
	align := values.Args(node.Props).String("textAlign", "")
	if node.Kind != ui.KindText || node.Box.FixedW <= 0 || align == "" {
		return node, changed
	}
	node.Props = maps.Clone(node.Props)
	node.CacheKey = 0
	runs, ok := ui.DecodeInlineRuns(node.Props["runs"])
	if !ok || len(runs) == 0 {
		runs = []ui.InlineRun{{Text: values.Args(node.Props).String("text", "")}}
	}
	runs, left, kept := alignTextRuns(runs, node.Box.FixedW, align)
	plain, _, _ := ui.CompileInlineRuns(runs, -1)
	node.Props["text"], node.Props["runs"] = plain, runs
	if raw, exists := node.Props["spans"]; exists {
		encoded, err := json.Marshal(raw)
		var spans []ui.ToneSpan
		if err == nil && json.Unmarshal(encoded, &spans) == nil {
			for i := range spans {
				spans[i].From = left + min(spans[i].From, kept)
				spans[i].To = left + min(spans[i].To, kept)
			}
			node.Props["spans"] = spans
		}
	}
	if text, exists := node.Props["focusedText"].(string); exists {
		focused, _, _ := alignTextRuns([]ui.InlineRun{{Text: text}}, node.Box.FixedW, align)
		node.Props["focusedText"], _, _ = ui.CompileInlineRuns(focused, -1)
	}
	return node, true
}

func alignTextRuns(runs []ui.InlineRun, width int, align string) ([]ui.InlineRun, int, int) {
	normalized := make([]ui.InlineRun, len(runs))
	total := 0
	for i, run := range runs {
		text, _, _ := ui.CompileInlineRuns([]ui.InlineRun{run}, -1)
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\n", " "), "\t", " ")
		run.Text, run.Label = text, text
		normalized[i] = run
		total += ansi.StringWidth(text)
	}
	out := normalized
	if total > width {
		remaining := max(0, width-1)
		out = nil
		for _, run := range normalized {
			cells := ansi.StringWidth(run.Text)
			if cells <= remaining {
				out = append(out, run)
				remaining -= cells
				continue
			}
			run.Text = ansi.Truncate(run.Text, remaining, "") + "…"
			run.Label = run.Text
			out = append(out, run)
			break
		}
	}
	plain, _, _ := ui.CompileInlineRuns(out, -1)
	padding := max(0, width-ansi.StringWidth(plain))
	left := 0
	switch align {
	case "center":
		left = padding / 2
	case "right":
		left = padding
	}
	if len(out) == 0 {
		out = []ui.InlineRun{{}}
	}
	out[0].Text = strings.Repeat(" ", left) + out[0].Text
	out[0].Label = out[0].Text
	last := len(out) - 1
	out[last].Text += strings.Repeat(" ", padding-left)
	out[last].Label = out[last].Text
	return out, left, len([]rune(plain))
}
