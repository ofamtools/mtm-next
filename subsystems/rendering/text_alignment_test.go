package rendering

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

func TestTextAlignmentPreservesCellsStylesAndLinks(t *testing.T) {
	for _, tc := range []struct {
		text, align string
		width       int
		want        string
	}{
		{"A", "center", 3, " A "}, {"界", "center", 3, "界 "}, {"e\u0301", "center", 3, " e\u0301 "}, {"abcd", "left", 3, "ab…"}, {"界界", "center", 3, "界…"}, {"", "center", 3, "   "}, {"A\nB", "center", 3, "A B"}, {"A", "right", 3, "  A"},
	} {
		t.Run(tc.text+tc.align, func(t *testing.T) {
			command := "open"
			if tc.text == "" {
				command = ""
			}
			node := ui.ViewNode{Kind: ui.KindText, Box: layout.Constraints{FixedW: tc.width}, Props: map[string]any{"textAlign": tc.align, "runs": []ui.InlineRun{{Text: tc.text, Tone: "text", Bg: "accent", Command: command}}}}
			aligned, changed := alignTextNodes(node)
			runs := aligned.Props["runs"].([]ui.InlineRun)
			text, _, links := ui.CompileInlineRuns(runs, -1)
			if !changed || text != tc.want || ansi.StringWidth(text) != tc.width || runs[0].Bg != "accent" {
				t.Fatalf("aligned=%q runs=%+v links=%+v", text, runs, links)
			}
			if command != "" && (len(links) != 1 || links[0].Command != command) {
				t.Fatalf("links=%+v", links)
			}
		})
	}
	runs, _, _ := alignTextRuns([]ui.InlineRun{{Text: "AB", Tone: "red"}, {Text: "CD", Tone: "blue"}}, 3, "center")
	text, _, _ := ui.CompileInlineRuns(runs, -1)
	if text != "AB…" || len(runs) != 2 || runs[0].Tone != "red" || runs[1].Tone != "blue" {
		t.Fatalf("multi-run=%q %+v", text, runs)
	}
}
