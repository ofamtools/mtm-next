package rendering

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

func TestCardMaxWidthCenteringAndCacheInvalidation(t *testing.T) {
	r := engineWithNounPalette(t)

	makeTree := func(width, maxW int, align string, cacheKey uint64) viewtree.ViewTree {
		card := ui.ViewNode{
			ID:        "cards/0",
			Kind:      ui.KindCard,
			CacheKey:  cacheKey,
			Title:     "Architect",
			Focusable: true,
			Facts:     map[string]any{"active": true},
			Props: map[string]any{
				"cardAccent": "accent",
				"cardIndex":  0,
				"titleRuns": []ui.InlineRun{
					{Text: "▶ ", Tone: "success"},
					{Text: "Architect", Tone: "title"},
					{Text: " · claude-fable", Tone: "muted"},
				},
			},
			Children: []ui.ViewNode{
				{
					ID:    "cards/0/prompt/0",
					Kind:  ui.KindText,
					Tone:  "heading.1",
					Box:   layout.Constraints{FixedH: 1},
					Props: map[string]any{"text": "  Design the prompt feed layout", "runs": []ui.InlineRun{{Text: "  "}, {Text: "Design the prompt feed layout", Tone: "heading.1"}}},
				},
				{
					ID:    "cards/0/response/0",
					Kind:  ui.KindText,
					Tone:  "text",
					Box:   layout.Constraints{FixedH: 1},
					Props: map[string]any{"text": "  Centered at 88 cols max width.", "runs": []ui.InlineRun{{Text: "  "}, {Text: "Centered at 88 cols max width.", Tone: "text"}}},
				},
			},
		}
		scroll := ui.ViewNode{
			ID:     "cards",
			Kind:   ui.KindScroll,
			Traits: []string{"scroll"},
			Gap:    2,
			Props: map[string]any{
				"cardStyle":    "bordered",
				"cardBorder":   "rounded",
				"cardMaxWidth": maxW,
				"cardAlign":    align,
				"focusTarget":  "cards/0",
			},
			Children: []ui.ViewNode{card},
		}
		size := values.Size{Width: width, Height: 16}
		screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "pf-maxw"}), "", size)
		return viewtree.New(scroll, "cards/0", nil, nil, screen)
	}

	// Wide viewport (120 cols): card is clamped to 88 cols and centered with (120-88)/2 = 16 leading spaces.
	wideSize := values.Size{Width: 120, Height: 16}
	frameCentered, err := r.Paint(makeTree(120, 88, "center", 501), values.RenderTarget{Surface: values.SurfaceText, Size: wideSize})
	if err != nil {
		t.Fatalf("Paint centered: %v", err)
	}
	lines := strings.Split(frameCentered.String(), "\n")
	var topLine string
	for _, ln := range lines {
		if strings.Contains(ln, "┏") || strings.Contains(ln, "╭") {
			topLine = ln
			break
		}
	}
	if topLine == "" {
		t.Fatalf("missing card top border:\n%s", frameCentered.String())
	}
	trimmed := strings.TrimRight(topLine, " ")
	leadingSpaces := len(trimmed) - len(strings.TrimLeft(trimmed, " "))
	if leadingSpaces != 16 {
		t.Fatalf("centered leading spaces = %d, want 16; topLine=%q", leadingSpaces, trimmed)
	}
	cardBorderW := ansi.StringWidth(strings.TrimSpace(trimmed))
	if cardBorderW != 88 {
		t.Fatalf("card rendered width = %d, want 88; topLine=%q", cardBorderW, trimmed)
	}

	// Changing cardMaxWidth with the same CacheKey must miss cache and render at new width (72).
	frame72, err := r.Paint(makeTree(120, 72, "center", 501), values.RenderTarget{Surface: values.SurfaceText, Size: wideSize})
	if err != nil {
		t.Fatalf("Paint 72: %v", err)
	}
	var top72 string
	for _, ln := range strings.Split(frame72.String(), "\n") {
		if strings.Contains(ln, "┏") || strings.Contains(ln, "╭") {
			top72 = strings.TrimRight(ln, " ")
			break
		}
	}
	if gotPad := len(top72) - len(strings.TrimLeft(top72, " ")); gotPad != 24 {
		t.Fatalf("72-col centered leading spaces = %d, want 24; top72=%q", gotPad, top72)
	}
	if gotW := ansi.StringWidth(strings.TrimSpace(top72)); gotW != 72 {
		t.Fatalf("72-col card width = %d, want 72", gotW)
	}

	// Changing cardAlign with the same CacheKey must miss cache and left-align (0 leading spaces).
	frameLeft, err := r.Paint(makeTree(120, 72, "left", 501), values.RenderTarget{Surface: values.SurfaceText, Size: wideSize})
	if err != nil {
		t.Fatalf("Paint left: %v", err)
	}
	var topLeft string
	for _, ln := range strings.Split(frameLeft.String(), "\n") {
		if strings.Contains(ln, "┏") || strings.Contains(ln, "╭") {
			topLeft = strings.TrimRight(ln, " ")
			break
		}
	}
	if gotPad := len(topLeft) - len(strings.TrimLeft(topLeft, " ")); gotPad != 0 {
		t.Fatalf("left-aligned leading spaces = %d, want 0; topLeft=%q", gotPad, topLeft)
	}

	// Narrow viewport (60 cols < cardMaxWidth 88): card uses full 60 cols with 0 padding.
	narrowSize := values.Size{Width: 60, Height: 16}
	frameNarrow, err := r.Paint(makeTree(60, 88, "center", 502), values.RenderTarget{Surface: values.SurfaceText, Size: narrowSize})
	if err != nil {
		t.Fatalf("Paint narrow: %v", err)
	}
	var topNarrow string
	for _, ln := range strings.Split(frameNarrow.String(), "\n") {
		if strings.Contains(ln, "┏") || strings.Contains(ln, "╭") {
			topNarrow = strings.TrimRight(ln, " ")
			break
		}
	}
	if gotW := ansi.StringWidth(strings.TrimSpace(topNarrow)); gotW != 60 {
		t.Fatalf("narrow viewport card width = %d, want 60", gotW)
	}
}

func TestCardBodyMultiRunColoredDotsPreserveDistinctTones(t *testing.T) {
	r := engineWithNounPalette(t)
	theme := r.Resolve("default")

	dotRuns := []ui.InlineRun{
		{Text: "  "},
		{Text: "◆ Subagent", Tone: "info"},
		{Text: "  "},
		{Text: "▤ Report.md", Tone: "success"},
		{Text: "  "},
		{Text: "↗ PR #145", Tone: "warning"},
		{Text: "  "},
		{Text: "◉ diagram.html", Tone: "error"},
	}
	plainDots, _, _ := ui.CompileInlineRuns(dotRuns, -1)

	card := ui.ViewNode{
		ID:        "cards/0",
		Kind:      ui.KindCard,
		Title:     "Architect",
		Focusable: true,
		Props: map[string]any{
			"cardAccent": "accent",
			"cardIndex":  0,
			"titleRuns":  []ui.InlineRun{{Text: "▶ ", Tone: "success"}, {Text: "Architect", Tone: "title"}},
		},
		Children: []ui.ViewNode{
			{
				ID:    "cards/0/dots/0",
				Kind:  ui.KindText,
				Box:   layout.Constraints{FixedH: 1},
				Props: map[string]any{"text": plainDots, "runs": dotRuns},
			},
		},
	}
	scroll := ui.ViewNode{
		ID:       "cards",
		Kind:     ui.KindScroll,
		Traits:   []string{"scroll"},
		Props:    map[string]any{"cardStyle": "bordered", "cardBorder": "rounded", "cardMaxWidth": 88, "cardAlign": "center"},
		Children: []ui.ViewNode{card},
	}
	size := values.Size{Width: 100, Height: 12}
	screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "dots-color"}), "", size)
	frame, err := r.Paint(viewtree.New(scroll, "", nil, nil, screen), values.RenderTarget{Surface: values.SurfaceTerminal, Size: size})
	if err != nil {
		t.Fatalf("Paint dots: %v", err)
	}

	var dotsLine string
	for _, ln := range frame.Lines() {
		if strings.Contains(StripEscapes(ln), "Subagent") {
			dotsLine = ln
			break
		}
	}
	if dotsLine == "" {
		t.Fatalf("missing dots row in output:\n%s", StripEscapes(frame.String()))
	}
	plain := StripEscapes(dotsLine)
	for _, want := range []string{"◆ Subagent", "▤ Report.md", "↗ PR #145", "◉ diagram.html"} {
		if !strings.Contains(plain, want) {
			t.Errorf("dots row missing %q: %q", want, plain)
		}
	}
	for _, tone := range []string{"info", "success", "warning", "error"} {
		wantSGR := rgbSGR(t, "38", theme.Color(tone))
		if !strings.Contains(dotsLine, wantSGR) {
			t.Errorf("dots row missing distinct ANSI color for tone %q (%s)", tone, wantSGR)
		}
	}
}

func TestSkeletonCardsRenderWithRoundedBordersAndCentering(t *testing.T) {
	r := engineWithNounPalette(t)
	skeleton := func(i int) ui.ViewNode {
		return ui.ViewNode{
			ID:        "feed/skeleton/" + string(rune('0'+i)),
			Kind:      ui.KindCard,
			Focusable: false,
			Tone:      "muted",
			Facts:     map[string]any{"loading": true, "skeleton": true},
			Props: map[string]any{
				"cardAccent": "muted",
				"cardIndex":  i,
				"titleRuns":  []ui.InlineRun{{Text: "◌ ", Tone: "muted"}, {Text: "▓▓▓▓▓▓▓▓▓▓▓▓", Tone: "muted"}},
			},
			Children: []ui.ViewNode{
				{ID: "p" + string(rune('0'+i)), Kind: ui.KindText, Tone: "muted", Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": "  ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓"}},
				{ID: "d" + string(rune('0'+i)), Kind: ui.KindText, Tone: "muted", Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": "  ○  ○  ○"}},
			},
		}
	}
	scroll := ui.ViewNode{
		ID:       "feed",
		Kind:     ui.KindScroll,
		Traits:   []string{"scroll"},
		Gap:      1,
		Props:    map[string]any{"cardStyle": "bordered", "cardBorder": "rounded", "cardMaxWidth": 88, "cardAlign": "center"},
		Children: []ui.ViewNode{skeleton(0), skeleton(1)},
	}
	size := values.Size{Width: 120, Height: 20}
	screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "skeleton-test"}), "", size)
	frame, err := r.Paint(viewtree.New(scroll, "", nil, nil, screen), values.RenderTarget{Surface: values.SurfaceText, Size: size})
	if err != nil {
		t.Fatalf("Paint skeleton: %v", err)
	}
	plain := frame.String()
	if strings.Count(plain, "╭") != 2 || strings.Count(plain, "╰") != 2 {
		t.Errorf("expected 2 rounded bordered skeleton cards:\n%s", plain)
	}
	if !strings.Contains(plain, "▓▓▓▓▓▓▓▓▓▓▓▓") || !strings.Contains(plain, "○  ○  ○") {
		t.Errorf("skeleton cards missing placeholder bars or muted dots:\n%s", plain)
	}
}

func TestCardPerCardDoubleBorderOverrideForWorkingTurns(t *testing.T) {
	r := engineWithNounPalette(t)

	workingCard := ui.ViewNode{
		ID:        "cards/0",
		Kind:      ui.KindCard,
		CacheKey:  701,
		Title:     "Active Worker",
		Focusable: true,
		Props: map[string]any{
			"cardAccent": "success",
			"cardBorder": "double",
			"cardIndex":  0,
			"titleRuns": []ui.InlineRun{
				{Kind: "badge", Label: " ▶ Working… ", Tone: "success"},
				{Text: " "},
				{Text: "Active Worker", Tone: "title"},
				{Text: " "},
				{Kind: "badge", Label: " 4 turns ", Tone: "muted"},
			},
		},
		Children: []ui.ViewNode{
			{
				ID:    "cards/0/prompt/0",
				Kind:  ui.KindText,
				Tone:  "heading.1",
				Box:   layout.Constraints{FixedH: 1},
				Props: map[string]any{"text": "❯ Running tests"},
			},
		},
	}
	idleCard := ui.ViewNode{
		ID:        "cards/1",
		Kind:      ui.KindCard,
		CacheKey:  702,
		Title:     "Idle Worker",
		Focusable: true,
		Props: map[string]any{
			"cardAccent": "accent",
			"cardIndex":  1,
			"titleRuns": []ui.InlineRun{
				{Kind: "badge", Label: " ✓ ", Tone: "success"},
				{Text: " "},
				{Text: "Idle Worker", Tone: "title"},
			},
		},
		Children: []ui.ViewNode{
			{
				ID:    "cards/1/prompt/0",
				Kind:  ui.KindText,
				Tone:  "heading.1",
				Box:   layout.Constraints{FixedH: 1},
				Props: map[string]any{"text": "❯ Done task"},
			},
		},
	}

	scroll := ui.ViewNode{
		ID:       "cards",
		Kind:     ui.KindScroll,
		Traits:   []string{"scroll"},
		Gap:      1,
		Props:    map[string]any{"cardStyle": "bordered", "cardBorder": "rounded", "cardMaxWidth": 88, "cardAlign": "center"},
		Children: []ui.ViewNode{workingCard, idleCard},
	}
	size := values.Size{Width: 100, Height: 20}
	screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "working-border"}), "", size)
	frame, err := r.Paint(viewtree.New(scroll, "", nil, nil, screen), values.RenderTarget{Surface: values.SurfaceText, Size: size})
	if err != nil {
		t.Fatalf("Paint working border: %v", err)
	}
	plain := frame.String()
	for _, want := range []string{"╔", "╚", "║", "▶ Working…", "4 turns"} {
		if !strings.Contains(plain, want) {
			t.Errorf("working card missing %q:\n%s", want, plain)
		}
	}
	if !strings.Contains(plain, "╭") || !strings.Contains(plain, "╰") {
		t.Errorf("idle sibling card should keep rounded borders:\n%s", plain)
	}

	// Clearing cardBorder override (updated card state) reverts cleanly to the scroll's rounded border.
	delete(workingCard.Props, "cardBorder")
	workingCard.CacheKey = 703
	scroll.Children[0] = workingCard
	frameAfter, err := r.Paint(viewtree.New(scroll, "", nil, nil, screen), values.RenderTarget{Surface: values.SurfaceText, Size: size})
	if err != nil {
		t.Fatalf("Paint after clearing cardBorder: %v", err)
	}
	if strings.Contains(frameAfter.String(), "╔") || strings.Count(frameAfter.String(), "╭") != 2 {
		t.Errorf("cleared cardBorder should revert to rounded border on both cards:\n%s", frameAfter.String())
	}
}
