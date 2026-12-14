package ui

import (
	"strings"

	ochazukeui "ofam.dev/ochazuke/ui"
)

// inlineMarkdownRuns reuses Ochazuke's parser. Strike markers are interpreted
// in its text runs, so code and link content keep their own syntax.
func inlineMarkdownRuns(text string) []ochazukeui.InlineRun {
	runs := ochazukeui.MarkdownInlineRuns(text)
	pairs := 0
	for _, run := range runs {
		if strikeable(run) {
			pairs += strings.Count(run.Text, "~~")
		}
	}
	if pairs >= 2 {
		runs = strikeMarkdownRuns(runs, pairs/2*2)
	}
	if len(runs) == 1 && runs[0].Text == text && runs[0].Tone == "" {
		return nil
	}
	return runs
}

func strikeable(run ochazukeui.InlineRun) bool {
	return run.Tone != ochazukeui.ToneMdCode && run.Kind != "link"
}

func strikeMarkdownRuns(runs []ochazukeui.InlineRun, markers int) []ochazukeui.InlineRun {
	var out []ochazukeui.InlineRun
	strike := false
	for _, run := range runs {
		if !strikeable(run) {
			out = append(out, run)
			continue
		}
		text := run.Text
		for text != "" {
			part, rest, found := strings.Cut(text, "~~")
			if markers == 0 || !found {
				part, rest, found = text, "", false
			}
			if part != "" {
				segment := run
				segment.Text = part
				if strike {
					segment.Tone = "md.strike"
				}
				out = append(out, segment)
			}
			if found {
				strike = !strike
				markers--
			}
			text = rest
		}
	}
	return out
}

func withInlineMarkdown(node ochazukeui.ViewNode, text string) ochazukeui.ViewNode {
	if runs := inlineMarkdownRuns(text); len(runs) > 0 {
		plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
		node.Props["text"], node.Props["runs"] = plain, runs
	}
	return node
}
