package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func focusedDotIndex(rec values.Record, dots []values.TurnDot, opts cardRenderOptions) int {
	if opts.dotFocusTurn == "" || opts.dotFocusIdx < 0 || opts.dotFocusIdx >= len(dots) {
		return -1
	}
	if opts.dotFocusTurn == rec.Ref().ID || opts.dotFocusTurn == rec.Ref().String() {
		return opts.dotFocusIdx
	}
	return -1
}

func buildCardDotsRows(cid string, dots []values.TurnDot, innerW, focusedIdx int) []ochazukeui.ViewNode {
	if len(dots) == 0 {
		return nil
	}
	maxRowW := max(12, innerW)

	type rowAccum struct {
		runs        []ochazukeui.InlineRun
		width       int
		count       int
		hasFocusDot bool
	}
	var rows []rowAccum
	cur := rowAccum{runs: []ochazukeui.InlineRun{{Text: "  "}}, width: 2}

	for i, dot := range dots {
		icon := strings.TrimSpace(dot.Icon)
		if icon == "" {
			icon = "●"
		}
		tone := strings.TrimSpace(dot.Tone)
		if tone == "" {
			tone = "accent"
		}
		isFocused := i == focusedIdx
		var run ochazukeui.InlineRun
		var itemW int
		if isFocused {
			label := "▸" + icon + " "
			run = ochazukeui.InlineRun{Kind: "badge", Label: label, Tone: "focus"}
			itemW = ansi.StringWidth(label)
		} else {
			if dot.Read {
				tone = "dim"
			}
			run = ochazukeui.InlineRun{Text: icon, Tone: tone}
			itemW = max(1, ansi.StringWidth(icon))
		}
		sep := "  "
		sepW := 2
		if cur.count > 0 && cur.width+sepW+itemW > maxRowW {
			rows = append(rows, cur)
			cur = rowAccum{runs: []ochazukeui.InlineRun{{Text: "  "}}, width: 2}
		}
		if cur.count > 0 {
			cur.runs = append(cur.runs, ochazukeui.InlineRun{Text: sep})
			cur.width += sepW
		}
		cur.runs = append(cur.runs, run)
		cur.width += itemW
		cur.count++
		if isFocused {
			cur.hasFocusDot = true
		}
	}
	if cur.count > 0 {
		rows = append(rows, cur)
	}

	nodes := make([]ochazukeui.ViewNode, 0, len(rows))
	for i, row := range rows {
		plain, _, _ := ochazukeui.CompileInlineRuns(row.runs, -1)
		facts := map[string]any{"cardPart": "dots", "dotCount": row.count}
		if row.hasFocusDot {
			facts["focusedDot"] = focusedIdx
		}
		nodes = append(nodes, ochazukeui.ViewNode{
			ID:    fmt.Sprintf("%s/dots/%d", cid, i),
			Kind:  ochazukeui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": plain, "runs": row.runs},
			Facts: facts,
		})
	}
	return nodes
}

func buildInlineDotDetails(cid string, dot values.TurnDot, innerW int) []ochazukeui.ViewNode {
	rail := ochazukeui.InlineRun{Text: "  │ ", Tone: "focus"}
	bodyW := max(10, innerW-4)

	icon := strings.TrimSpace(dot.Icon)
	if icon == "" {
		icon = "●"
	}
	label := singleLineText(dot.Label)
	if label == "" {
		label = formatDotKindLabel(dot.DotKind)
	}
	tone := strings.TrimSpace(dot.Tone)
	if tone == "" {
		tone = "accent"
	}
	title := singleLineText(dot.Title)

	// Line 1: colored Type pill + bold dot.Title + read/unread badge
	headRuns := []ochazukeui.InlineRun{
		rail,
		{Kind: "badge", Label: " " + icon + " " + label + " ", Tone: tone},
	}
	if title != "" {
		headRuns = append(headRuns, ochazukeui.InlineRun{Text: " " + title, Tone: "title"})
	}
	if dot.Read {
		headRuns = append(headRuns,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " ✓ read ", Tone: "dim"},
		)
	} else {
		headRuns = append(headRuns,
			ochazukeui.InlineRun{Text: " "},
			ochazukeui.InlineRun{Kind: "badge", Label: " ● unread ", Tone: "warning"},
		)
	}
	headPlain, _, _ := ochazukeui.CompileInlineRuns(headRuns, -1)
	nodes := []ochazukeui.ViewNode{
		{
			ID:    cid + "/dot-detail/header",
			Kind:  ochazukeui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": headPlain, "runs": headRuns},
			Facts: map[string]any{"cardPart": "dotDetail", "dotDetailPart": "header", "dotKind": dot.DotKind, "read": dot.Read},
		},
	}

	// Line 2: main content / target (Preview if non-empty, else URL / Path / Target), max 2 wrapped lines
	contentTone := "text"
	content := strings.TrimSpace(dot.Preview)
	if content == "" {
		contentTone = "muted"
		content = firstNonEmptySingleLine(dot.URL, dot.Path, dot.Target, dot.Ref.String())
	}
	if content != "" {
		for i, ln := range wrapClampLines(content, bodyW, 2) {
			runs := []ochazukeui.InlineRun{rail, {Text: ln, Tone: contentTone}}
			plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
			nodes = append(nodes, ochazukeui.ViewNode{
				ID:    fmt.Sprintf("%s/dot-detail/body/%d", cid, i),
				Kind:  ochazukeui.KindText,
				Tone:  contentTone,
				Box:   layout.Constraints{FixedH: 1},
				Props: map[string]any{"text": plain, "runs": runs},
				Facts: map[string]any{"cardPart": "dotDetail", "dotDetailPart": "body"},
			})
		}
	}

	// Line 3: compact action hints
	type hintPair struct{ key, desc string }
	hints := []hintPair{{key: "enter/o", desc: "open"}}
	if dot.URL != "" || dot.Path != "" || dot.DotKind == values.DotKindFile || dot.DotKind == values.DotKindLink {
		hints = append(hints, hintPair{key: "O", desc: "browser"})
	}
	if dot.Path != "" {
		hints = append(hints, hintPair{key: "R", desc: "reveal"})
	}
	hints = append(hints,
		hintPair{key: "u", desc: "read/unread"},
		hintPair{key: "y", desc: "copy"},
		hintPair{key: ".", desc: "actions"},
		hintPair{key: "esc", desc: "exit"},
	)
	hintRuns := []ochazukeui.InlineRun{rail}
	for i, h := range hints {
		if i > 0 {
			hintRuns = append(hintRuns, ochazukeui.InlineRun{Text: "  ", Tone: "muted"})
		}
		hintRuns = append(hintRuns,
			ochazukeui.InlineRun{Text: "[" + h.key + "]", Tone: "accent"},
			ochazukeui.InlineRun{Text: " " + h.desc, Tone: "muted"},
		)
	}
	hintPlain, _, _ := ochazukeui.CompileInlineRuns(hintRuns, -1)
	nodes = append(nodes, ochazukeui.ViewNode{
		ID:    cid + "/dot-detail/hints",
		Kind:  ochazukeui.KindText,
		Tone:  "muted",
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"text": hintPlain, "runs": hintRuns},
		Facts: map[string]any{"cardPart": "dotDetail", "dotDetailPart": "hints"},
	})
	return nodes
}
