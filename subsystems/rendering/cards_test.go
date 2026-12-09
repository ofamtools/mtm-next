package rendering

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

func sampleStyledCardsTree(style, border string, focusID string) viewtree.ViewTree {
	cardNode := func(id, title, kind, accent, bg, line2, line3 string, idx int) ui.ViewNode {
		return ui.ViewNode{
			ID:        id,
			Kind:      ui.KindCard,
			Title:     title,
			Focusable: true,
			Facts:     map[string]any{"active": id == focusID, "nounKind": kind},
			Props: map[string]any{
				"cardAccent": accent,
				"cardBg":     bg,
				"cardIndex":  idx,
				"titleRuns": []ui.InlineRun{
					{Text: "☐ ", Tone: accent},
					{Kind: "badge", Label: " " + kind + " ", Tone: accent + ".badge"},
					{Text: " "},
					{Text: title, Tone: "title"},
				},
			},
			Children: []ui.ViewNode{
				{ID: id + "/l2", Kind: ui.KindText, Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": "  " + line2}},
				{ID: id + "/l3", Kind: ui.KindText, Box: layout.Constraints{FixedH: 1}, Tone: "muted", Props: map[string]any{"text": "  " + line3}},
			},
		}
	}
	scroll := ui.ViewNode{
		ID:     "cards",
		Kind:   ui.KindScroll,
		Traits: []string{"scroll"},
		Gap:    1,
		Props: map[string]any{
			"cardStyle":   style,
			"cardBorder":  border,
			"focusTarget": focusID,
		},
		Children: []ui.ViewNode{
			cardNode("cards/0", "Alpha Task", "task", "noun.task", "noun.task.bg", "in_progress · high", "Build full color palette", 0),
			cardNode("cards/1", "Beta Lane", "lane", "noun.lane", "noun.lane.bg", "running · feat/work", "Add 5 card list styles", 1),
			cardNode("cards/2", "Gamma Pane", "pane", "noun.pane", "noun.pane.bg", "running · claude-opus", "Working in isolated wt", 2),
		},
	}
	size := values.Size{Width: 64, Height: 24}
	screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "cards-test"}), "", size)
	return viewtree.New(scroll, focusID, nil, nil, screen)
}

func engineWithNounPalette(t *testing.T) *Rendering {
	t.Helper()
	r := New()
	rec := values.NewRecord(
		values.Ref{Kind: "theme", ID: "default"},
		values.Schema{Kind: "theme"},
		values.Map{
			"name": "default",
			"mode": "dark",
			"palette": values.Map{
				"primary": "accent", "secondary": "magenta", "text": "text", "dim": "muted",
				"surface": "surface", "surface.raised": "surface.focus", "border": "border",
			},
			"signals": []any{"focus", "success", "warning", "error", "info"},
			"roles": values.Map{
				"accent": "#82aaff", "border": "#4a5278", "error": "#ff757f", "focus": "#f59e0b",
				"info": "#86e1fc", "magenta": "#c099ff", "muted": "#8a93b8", "selection": "surface.focus",
				"success": "#c3e88d", "surface": "#1e2030", "surface.focus": "#2d3352", "surface.input": "surface",
				"text": "#c8d3f5", "warning": "#ffc777",
				"card.bg": "#1b1f30", "card.bg.alt": "#23283d", "card.divider": "#4a5278",
				"card.focus.bg": "#30385e", "card.focus.fg": "#ffffff",
				"noun.task": "#38bdf8", "noun.task.bg": "#152536",
				"noun.lane": "#34d399", "noun.lane.bg": "#142a24",
				"noun.pane": "#22d3ee", "noun.pane.bg": "#122830",
			},
		},
		nil, nil,
	)
	if err := r.SetThemes([]values.Record{rec}, nil); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAllFiveCardListStylesRenderDistinctlyWithFocusContrast(t *testing.T) {
	r := engineWithNounPalette(t)
	theme := r.Resolve("default")
	focusBorderSGR := rgbSGR(t, "38", theme.Tone("focus.border").Fg)
	focusBgSGR := rgbSGR(t, "48", theme.Color("card.focus.bg"))
	taskBgSGR := rgbSGR(t, "48", theme.Color("noun.task.bg"))
	laneBgSGR := rgbSGR(t, "48", theme.Color("noun.lane.bg"))

	size := values.Size{Width: 64, Height: 24}
	renders := map[string]string{}

	for _, style := range []string{"bordered", "joined", "stacked-bg", "borderless", "divider"} {
		tree := sampleStyledCardsTree(style, "rounded", "cards/1")
		frame, err := r.Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: size})
		if err != nil {
			t.Fatalf("%s: Paint error: %v", style, err)
		}
		ansi := frame.String()
		plain := StripEscapes(ansi)
		renders[style] = plain

		// Every card's 3 lines of content must be visible.
		for _, want := range []string{"Alpha Task", "Build full color palette", "Beta Lane", "Add 5 card list styles", "Gamma Pane", "Working in isolated wt"} {
			if !strings.Contains(plain, want) {
				t.Errorf("%s: missing card text %q:\n%s", style, want, plain)
			}
		}

		// Focus contrast invariant: focused card (cards/1) MUST carry focus.border color and ▸ marker!
		rect, ok := frame.Layout().RectOf("cards/1")
		if !ok || rect.H < 3 {
			t.Fatalf("%s: bad solved rect for cards/1: %+v ok=%v", style, rect, ok)
		}
		lines := frame.Lines()
		var sawFocusColor, sawFocusMarker bool
		for y := rect.Y; y < rect.Y+rect.H && y < len(lines); y++ {
			if strings.Contains(lines[y], focusBorderSGR) {
				sawFocusColor = true
			}
			if strings.Contains(StripEscapes(lines[y]), "▸") {
				sawFocusMarker = true
			}
		}
		if !sawFocusColor || !sawFocusMarker {
			t.Errorf("%s: focused card lacks unmistakable focus contrast (color=%v marker=%v):\n%s", style, sawFocusColor, sawFocusMarker, plain)
		}

		switch style {
		case "bordered":
			if !strings.Contains(plain, "╭") || !strings.Contains(plain, "╰") {
				t.Errorf("bordered: missing rounded box corners:\n%s", plain)
			}
			r0, _ := frame.Layout().RectOf("cards/0")
			r1, _ := frame.Layout().RectOf("cards/1")
			if r1.Y != r0.Y+r0.H+1 {
				t.Errorf("bordered: expected 1 blank gap row between cards, r0=%+v r1=%+v", r0, r1)
			}

		case "joined":
			// Single shared horizontal border line with T-junctions, ZERO doubled bottom+top borders!
			if !strings.Contains(plain, "┣") && !strings.Contains(plain, "├") {
				t.Errorf("joined: missing shared T-junction seam:\n%s", plain)
			}
			r0, _ := frame.Layout().RectOf("cards/0")
			r1, _ := frame.Layout().RectOf("cards/1")
			if r1.Y != r0.Y+r0.H {
				t.Errorf("joined: expected zero gap between joined cards, r0=%+v r1=%+v", r0, r1)
			}
			plainLines := strings.Split(plain, "\n")
			for i := 0; i+1 < len(plainLines); i++ {
				if (strings.Contains(plainLines[i], "╰") || strings.Contains(plainLines[i], "┗")) &&
					(strings.Contains(plainLines[i+1], "╭") || strings.Contains(plainLines[i+1], "┏")) {
					t.Errorf("joined: found doubled bottom+top border on rows %d/%d:\n%s", i, i+1, plain)
				}
			}

		case "stacked-bg":
			// Zero box borders, zero gap, distinct background fills, and strong focus bg!
			for _, forbidden := range []string{"╭", "╮", "╰", "╯", "┌", "┐", "└", "┘", "├", "┤"} {
				if strings.Contains(plain, forbidden) {
					t.Errorf("stacked-bg: unexpected border glyph %q:\n%s", forbidden, plain)
				}
			}
			r0, _ := frame.Layout().RectOf("cards/0")
			r1, _ := frame.Layout().RectOf("cards/1")
			if r1.Y != r0.Y+r0.H {
				t.Errorf("stacked-bg: cards should butt directly against each other (gap=0), r0=%+v r1=%+v", r0, r1)
			}
			if !strings.Contains(ansi, taskBgSGR) {
				t.Errorf("stacked-bg: unfocused task card missing noun.task.bg fill (%s)", taskBgSGR)
			}
			if !strings.Contains(ansi, focusBgSGR) {
				t.Errorf("stacked-bg: focused card missing strong card.focus.bg fill (%s)", focusBgSGR)
			}
			_ = laneBgSGR

		case "borderless":
			for _, forbidden := range []string{"╭", "╮", "╰", "╯", "┌", "┐", "└", "┘", "├", "┤"} {
				if strings.Contains(plain, forbidden) {
					t.Errorf("borderless: unexpected border glyph %q:\n%s", forbidden, plain)
				}
			}
			if !strings.Contains(plain, "▎") || !strings.Contains(plain, "┃") {
				t.Errorf("borderless: missing accent/focus left bars:\n%s", plain)
			}
			r0, _ := frame.Layout().RectOf("cards/0")
			r1, _ := frame.Layout().RectOf("cards/1")
			if r1.Y <= r0.Y+r0.H {
				t.Errorf("borderless: expected whitespace gap between cards, r0=%+v r1=%+v", r0, r1)
			}

		case "divider":
			for _, forbidden := range []string{"╭", "╮", "╰", "╯", "┌", "┐", "└", "┘", "├", "┤"} {
				if strings.Contains(plain, forbidden) {
					t.Errorf("divider: unexpected box corner %q:\n%s", forbidden, plain)
				}
			}
			if !strings.Contains(plain, strings.Repeat("─", 10)) {
				t.Errorf("divider: missing horizontal hairline rule:\n%s", plain)
			}
		}
	}

	// Confirm all 5 styles produce visually distinct plain outputs (or ANSI fills for stacked-bg vs borderless).
	if renders["bordered"] == renders["joined"] || renders["joined"] == renders["divider"] || renders["borderless"] == renders["divider"] {
		t.Fatalf("card styles did not produce distinct layouts")
	}
}

func TestBorderStyleVariants(t *testing.T) {
	r := engineWithNounPalette(t)
	size := values.Size{Width: 64, Height: 24}
	cases := []struct {
		border string
		glyph  string
	}{
		{"rounded", "╭"},
		{"normal", "┌"},
		{"thick", "┏"},
		{"double", "╔"},
	}
	for _, tc := range cases {
		tree := sampleStyledCardsTree("bordered", tc.border, "cards/1")
		frame, err := r.Paint(tree, values.RenderTarget{Surface: values.SurfaceText, Size: size})
		if err != nil {
			t.Fatalf("%s: %v", tc.border, err)
		}
		if !strings.Contains(frame.String(), tc.glyph) {
			t.Errorf("border %s did not draw %q:\n%s", tc.border, tc.glyph, frame.String())
		}
	}
}

func TestColorNormalizationAndDirectHexANSI256(t *testing.T) {
	if got := NormalizeColor("#f80"); got != "#ff8800" {
		t.Fatalf("NormalizeColor(#f80) = %q, want #ff8800", got)
	}
	if got := NormalizeColor("ansi:208"); got != "208" {
		t.Fatalf("NormalizeColor(ansi:208) = %q, want 208", got)
	}
	if !IsDirectColor("#38bdf8") || !IsDirectColor("#f80") || !IsDirectColor("208") || !IsDirectColor("ansi:42") {
		t.Fatalf("IsDirectColor rejected valid direct color")
	}
	if IsDirectColor("noun.task") {
		t.Fatalf("IsDirectColor accepted role name as direct color")
	}

	r := engineWithNounPalette(t)
	theme := r.Resolve("default")
	if got := ResolveColor(theme, "noun.task"); got != "#38bdf8" {
		t.Fatalf("ResolveColor(noun.task) = %q, want #38bdf8", got)
	}
	if got := ResolveColor(theme, "#f0a"); got != "#ff00aa" {
		t.Fatalf("ResolveColor(#f0a) = %q, want #ff00aa", got)
	}
	if got := ResolveColor(theme, "ansi:196"); got != "196" {
		t.Fatalf("ResolveColor(ansi:196) = %q, want 196", got)
	}
	if ts := theme.Tone("noun.task.badge"); ts.Bg != "#38bdf8" || !ts.Bold {
		t.Fatalf("synthesized noun.task.badge tone = %+v", ts)
	}
	if ts := theme.Tone("noun.task.bg"); ts.Bg != "#152536" {
		t.Fatalf("synthesized noun.task.bg tone = %+v", ts)
	}
}
