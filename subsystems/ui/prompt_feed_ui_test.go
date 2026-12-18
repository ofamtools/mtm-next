package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func turnSchemaForTest() values.Schema {
	statusField := values.Field{
		Name: "turnStatus",
		Kind: values.FieldChoice,
		Choices: []values.ChoiceOption{
			{Value: "running", Label: "Running", Icon: "▶", Tone: "state.working"},
			{Value: "done", Label: "Done", Icon: "✓", Tone: "state.done.dim", Ends: true},
			{Value: "needs_input", Label: "Needs input", Icon: "?", Tone: "state.needs-input"},
		},
	}.WithPresentation(values.Map{"status": true})
	return values.Schema{
		Kind:           "turn",
		Title:          "Turn",
		DefaultColumns: []string{"turnStatus", "pane", "title"},
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "prompt", Kind: values.FieldText},
			{Name: "response", Kind: values.FieldText},
			{Name: "summary", Kind: values.FieldText},
			statusField,
			{Name: "pane", Kind: values.FieldRef, RefKind: "pane"},
			{Name: "harness", Kind: values.FieldText},
			{Name: "startedAt", Kind: values.FieldTime},
		},
	}
}

func TestPromptFeedCardTruncatedPromptResponseAndDotsRow(t *testing.T) {
	views := NewViewRegistry(nil)
	schema := turnSchemaForTest()

	dots := []values.TurnDot{
		{ID: "d1", DotKind: values.DotKindSubagent, Icon: "◆", Tone: "info", Label: "Subagent Worker A"},
		{ID: "d2", DotKind: values.DotKindDocument, Icon: "▤", Tone: "success", Label: "Architecture Report.md"},
		{ID: "d3", DotKind: values.DotKindPage, Icon: "◫", Tone: "accent", Label: "Audit Page"},
		{ID: "d4", DotKind: values.DotKindLink, Icon: "↗", Tone: "warning", Label: "PR #145"},
		{ID: "d5", DotKind: values.DotKindFile, Icon: "◉", Tone: "error", Label: "diagram.html"},
		{ID: "d6", DotKind: values.DotKindDecision, Icon: "◈", Tone: "warning", Label: "Choose storage"},
		{ID: "d7", DotKind: values.DotKindQA, Icon: "?", Tone: "muted", Label: "How cache works"},
	}

	longPrompt := strings.Repeat("Investigate how prompt feed cards wrap and clamp long prompts cleanly ", 6)
	longResponse := strings.Join([]string{
		"Line one of the response explains the architecture clearly.",
		"Line two describes the pure value pipeline for turn dots.",
		"Line three covers card max width and horizontal centering.",
		"Line four details skeleton card loading placeholders.",
		"Line five explains the sticky contextual binding footer.",
		"Line six overflows and must trigger ellipsis truncation.",
		"Line seven should never appear on the card front.",
	}, "\n")

	turnRec := values.NewRecord(
		values.Ref{Kind: "turn", ID: "t-1"},
		schema,
		values.Map{
			"title":                   "Fallback title",
			"prompt":                  longPrompt,
			"response":                longResponse,
			"turnStatus":              "running",
			"pane":                    values.Ref{Kind: "pane", ID: "p-raw-999"},
			values.TurnPaneTitleField: "Panes / Architect",
			"harness":                 "claude-fable",
			values.TurnDotsField:      dots,
		},
		nil, nil,
	)

	fallbackRec := values.NewRecord(
		values.Ref{Kind: "turn", ID: "t-2"},
		schema,
		values.Map{
			"title":                   "Short fallback prompt from title",
			"summary":                 "Short fallback response from summary",
			"turnStatus":              "done",
			values.TurnPaneTitleField: "Worker B",
		},
		nil, nil,
	)

	set := values.NewRecordSet([]values.Record{turnRec, fallbackRec}, nil)
	in := values.ViewInput{
		Set: &set,
		Params: values.Map{
			"id":            "prompt-feed",
			"width":         120,
			"cardMaxWidth":  88,
			"cardAlign":     "center",
			"cardGap":       2,
			"promptLines":   2,
			"responseLines": 5,
			"dotsRow":       true,
			"columns":       []string{"turnStatus", "pane", "title"},
		},
	}

	node, err := views.Build("cards", in)
	if err != nil {
		t.Fatalf("build cards: %v", err)
	}
	if node.Kind != ochazukeui.KindScroll {
		t.Fatalf("root kind = %s, want scroll", node.Kind)
	}
	if got, _ := node.Props["cardMaxWidth"].(int); got != 88 {
		t.Fatalf("scroll.Props[cardMaxWidth] = %v, want 88", node.Props["cardMaxWidth"])
	}
	if got, _ := node.Props["cardAlign"].(string); got != "center" {
		t.Fatalf("scroll.Props[cardAlign] = %v, want center", node.Props["cardAlign"])
	}
	if node.Gap != 2 {
		t.Fatalf("scroll.Gap = %d, want 2", node.Gap)
	}
	if len(node.Children) != 2 {
		t.Fatalf("cards count = %d, want 2", len(node.Children))
	}

	card := node.Children[0]
	titleRuns, ok := card.Props["titleRuns"].([]ochazukeui.InlineRun)
	if !ok || len(titleRuns) == 0 {
		t.Fatalf("missing titleRuns on card: %+v", card.Props)
	}
	headPlain, _, _ := ochazukeui.CompileInlineRuns(titleRuns, -1)
	if !strings.Contains(headPlain, "Panes / Architect") {
		t.Errorf("head row missing paneTitle, got %q", headPlain)
	}
	if strings.Contains(headPlain, "p-raw-999") {
		t.Errorf("head row leaked raw pane ID: %q", headPlain)
	}
	if !strings.Contains(headPlain, "▶") || !strings.Contains(headPlain, "claude-fable") {
		t.Errorf("head row missing status icon or harness: %q", headPlain)
	}

	var promptNodes, responseNodes, dotNodes []ochazukeui.ViewNode
	for _, child := range card.Children {
		switch child.Facts["cardPart"] {
		case "prompt":
			promptNodes = append(promptNodes, child)
		case "response":
			responseNodes = append(responseNodes, child)
		case "dots":
			dotNodes = append(dotNodes, child)
		}
	}

	if len(promptNodes) != 2 {
		t.Fatalf("prompt line count = %d, want 2", len(promptNodes))
	}
	lastPrompt, _ := promptNodes[1].Props["text"].(string)
	if !strings.HasSuffix(lastPrompt, "…") {
		t.Errorf("clamped prompt last line missing ellipsis: %q", lastPrompt)
	}
	if promptNodes[0].Tone != "heading.1" {
		t.Errorf("prompt tone = %q, want heading.1", promptNodes[0].Tone)
	}
	for i, pn := range promptNodes {
		txt, _ := pn.Props["text"].(string)
		if w := ansi.StringWidth(txt); w > 86 {
			t.Errorf("prompt line %d width = %d exceeds 86 (88-2 border): %q", i, w, txt)
		}
	}

	if len(responseNodes) != 5 {
		t.Fatalf("response line count = %d, want 5", len(responseNodes))
	}
	lastResp, _ := responseNodes[4].Props["text"].(string)
	if !strings.HasSuffix(lastResp, "…") {
		t.Errorf("clamped response last line missing ellipsis: %q", lastResp)
	}
	if responseNodes[0].Tone != "text" {
		t.Errorf("response tone = %q, want text", responseNodes[0].Tone)
	}
	for _, rn := range responseNodes {
		txt, _ := rn.Props["text"].(string)
		if strings.Contains(txt, "Line six") || strings.Contains(txt, "Line seven") {
			t.Errorf("overflow response text leaked into card: %q", txt)
		}
	}

	// Dots must be the last row(s) of card body, wrapped cleanly to multiple rows, each with its own tone.
	if len(dotNodes) < 2 {
		t.Fatalf("expected 7 dots to wrap into >=2 rows at 88 cols, got %d", len(dotNodes))
	}
	firstDotIdx := len(card.Children) - len(dotNodes)
	for i := firstDotIdx; i < len(card.Children); i++ {
		if card.Children[i].Facts["cardPart"] != "dots" {
			t.Errorf("child %d after dots start is %v, dots must be last row(s)", i, card.Children[i].Facts["cardPart"])
		}
	}
	seenTones := map[string]bool{}
	seenLabels := map[string]bool{}
	for rIdx, dn := range dotNodes {
		txt, _ := dn.Props["text"].(string)
		if w := ansi.StringWidth(txt); w > 86 {
			t.Errorf("dots row %d width = %d exceeds 86: %q", rIdx, w, txt)
		}
		runs, _ := dn.Props["runs"].([]ochazukeui.InlineRun)
		for _, run := range runs {
			if run.Tone != "" {
				seenTones[run.Tone] = true
				seenLabels[run.Text] = true
			}
		}
	}
	for _, wantTone := range []string{"info", "success", "accent", "warning", "error", "muted"} {
		if !seenTones[wantTone] {
			t.Errorf("missing dot tone %q in rendered runs (seen: %v)", wantTone, seenTones)
		}
	}
	if len(seenLabels) != len(dots) {
		t.Errorf("rendered dot chips = %d, want %d (%v)", len(seenLabels), len(dots), seenLabels)
	}

	// Card 2: verify prompt falls back to title, response falls back to summary.
	card2 := node.Children[1]
	if len(card2.Children) != 2 {
		t.Fatalf("fallback card children = %d, want 2 (1 prompt + 1 response)", len(card2.Children))
	}
	if txt, _ := card2.Children[0].Props["text"].(string); !strings.Contains(txt, "Short fallback prompt from title") {
		t.Errorf("prompt title fallback = %q", txt)
	}
	if txt, _ := card2.Children[1].Props["text"].(string); !strings.Contains(txt, "Short fallback response from summary") {
		t.Errorf("response summary fallback = %q", txt)
	}

	// Also verify standard eyebrow resolution uses TurnPaneTitleField instead of raw pane ID.
	regularNode, err := views.Build("cards", values.ViewInput{
		Set:    &set,
		Params: values.Map{"id": "regular", "usePresentation": true},
	})
	if err != nil {
		t.Fatalf("build regular cards: %v", err)
	}
	eyebrowText := jsonOf(t, regularNode.Children[0])
	if !strings.Contains(eyebrowText, "Panes / Architect") {
		t.Errorf("regular turn card eyebrow missing paneTitle: %s", eyebrowText)
	}
	if strings.Contains(eyebrowText, "p-raw-999") {
		t.Errorf("regular turn card eyebrow leaked raw pane ID: %s", eyebrowText)
	}
}

func TestLoadingRegionSkeletonCardsAndFallback(t *testing.T) {
	// Skeleton cards when skeletonCards > 0.
	skeletonRegion := values.NewRegion(values.RegionSpec{
		ID:      "feed",
		Kind:    values.RegionList,
		Title:   "Prompt Feed",
		ViewKey: "cards",
		Loading: true,
		ViewParams: values.Map{
			"skeletonCards": 4,
			"cardGap":       2,
			"cardMaxWidth":  88,
			"cardAlign":     "center",
		},
	})

	node := loadingRegion("z0/feed/view", skeletonRegion)
	if node.Kind != ochazukeui.KindScroll {
		t.Fatalf("skeleton loading kind = %s, want scroll", node.Kind)
	}
	if node.Facts["loading"] != true || node.Facts["skeleton"] != true {
		t.Fatalf("skeleton scroll facts = %+v", node.Facts)
	}
	if node.Props["cardStyle"] != "bordered" || node.Props["cardBorder"] != "rounded" {
		t.Fatalf("skeleton scroll style props = %+v", node.Props)
	}
	if node.Props["cardMaxWidth"] != 88 || node.Props["cardAlign"] != "center" {
		t.Fatalf("skeleton scroll width/align props = %+v", node.Props)
	}
	if node.Gap != 2 {
		t.Fatalf("skeleton scroll gap = %d, want 2", node.Gap)
	}
	if len(node.Children) != 4 {
		t.Fatalf("skeleton card count = %d, want 4", len(node.Children))
	}
	for i, card := range node.Children {
		if card.Kind != ochazukeui.KindCard {
			t.Errorf("skeleton child %d kind = %s, want card", i, card.Kind)
		}
		if card.Facts["loading"] != true || card.Facts["skeleton"] != true {
			t.Errorf("skeleton card %d facts = %+v", i, card.Facts)
		}
		if card.Focusable {
			t.Errorf("skeleton card %d should not be focusable", i)
		}
		serialized := jsonOf(t, card)
		if !strings.Contains(serialized, "▓") || !strings.Contains(serialized, "○") {
			t.Errorf("skeleton card %d missing placeholder bars or muted dots: %s", i, serialized)
		}
	}

	// Default 1-line fallback when skeletonCards is unset.
	plainRegion := values.NewRegion(values.RegionSpec{
		ID:      "tasks",
		Kind:    values.RegionList,
		Title:   "Tasks",
		ViewKey: "table",
		Loading: true,
	})
	plain := loadingRegion("z0/tasks/view", plainRegion)
	if plain.Kind != ochazukeui.KindText {
		t.Fatalf("plain loading kind = %s, want text", plain.Kind)
	}
	if got, _ := plain.Props["text"].(string); got != "Loading Tasks..." {
		t.Fatalf("plain loading text = %q, want %q", got, "Loading Tasks...")
	}
	if plain.Facts["loading"] != true || plain.Facts["skeleton"] != nil {
		t.Fatalf("plain loading facts = %+v", plain.Facts)
	}
}

func TestBindingFooterViewAndProjectorStatusHints(t *testing.T) {
	views := NewViewRegistry(nil)
	if _, ok := views.Lookup("binding.footer"); !ok {
		t.Fatal("binding.footer not registered in ViewRegistry")
	}

	projector := NewProjector(views, nil)
	liveHints := []values.Hint{
		{Key: "space", Label: "Flip"},
		{Key: "r", Label: "Reply"},
		{Key: "s", Label: "Steer"},
		{Key: "v", Label: "Live Term"},
		{Key: ">", Label: "Next Page"},
	}
	projector.SetStatusHints(func(values.Screen) []values.Hint {
		return liveHints
	})

	page := values.NewPage(values.PageSpec{
		ID:     "prompt_feed",
		Title:  "Prompt Feed",
		Layout: "rows",
		Regions: []values.Region{
			values.NewRegion(values.RegionSpec{
				ID:      "feed",
				Kind:    values.RegionList,
				Title:   "Feed",
				ViewKey: "cards",
			}),
			values.NewRegion(values.RegionSpec{
				ID:      "footer",
				Kind:    values.RegionDetail,
				Title:   "Bindings",
				ViewKey: "binding.footer",
				ViewParams: values.Map{
					"regionBorder": false,
					"maxRows":      2,
					"extraHints":   []map[string]any{{"key": "?", "label": "Help"}},
				},
			}),
		},
	}).Focus("feed")

	screen := values.NewScreen(page, "", values.Size{Width: 100, Height: 30})
	tree := projector.Project(screen)
	footer, ok := findNode(tree.Root(), "z0/footer/view")
	if !ok {
		t.Fatal("missing projected binding.footer node")
	}
	if footer.Kind != ochazukeui.KindVStack {
		t.Fatalf("footer kind = %s, want vstack", footer.Kind)
	}
	if footer.Focusable {
		t.Fatal("footer must not be focusable")
	}
	for _, tr := range footer.Traits {
		if tr == "scroll" {
			t.Fatal("footer must not be scrollable")
		}
	}
	if len(footer.Children) != 2 {
		t.Fatalf("footer children = %d, want 2 (divider + grid)", len(footer.Children))
	}
	if footer.Children[0].Tone != "border" || !strings.Contains(fmt.Sprint(footer.Children[0].Props["text"]), "─") {
		t.Errorf("footer divider = %+v", footer.Children[0])
	}
	grid := footer.Children[1]
	if grid.Kind != ochazukeui.KindGrid {
		t.Fatalf("footer grid kind = %s, want grid", grid.Kind)
	}
	serialized := jsonOf(t, grid)
	for _, want := range []string{"space", "Flip", "Reply", "Steer", "Live Term", "Help"} {
		if !strings.Contains(serialized, want) {
			t.Errorf("footer grid missing %q: %s", want, serialized)
		}
	}

	// Updating live hints updates the projected footer (cache invalidates via FooterHints).
	liveHints = []values.Hint{{Key: "esc", Label: "Normal Mode"}}
	tree2 := projector.Project(screen)
	footer2, _ := findNode(tree2.Root(), "z0/footer/view")
	if got := jsonOf(t, footer2); !strings.Contains(got, "Normal Mode") || strings.Contains(got, "Flip") {
		t.Errorf("updated live hints did not refresh footer: %s", got)
	}

	// MaxRows bounds overflow with "+N more".
	many := make([]values.Hint, 12)
	for i := range many {
		many[i] = values.Hint{Key: fmt.Sprintf("%d", i), Label: fmt.Sprintf("Action %d", i)}
	}
	bounded, err := views.Build("binding.footer", values.ViewInput{
		FooterHints: many,
		Params:      values.Map{"id": "bounded", "width": 60, "maxRows": 2},
	})
	if err != nil {
		t.Fatalf("bounded footer: %v", err)
	}
	if overflow, _ := bounded.Facts["overflow"].(int); overflow <= 0 {
		t.Errorf("expected overflow > 0 for 12 hints at width 60 maxRows 2, facts=%+v", bounded.Facts)
	}

	// Opt-out setting (enabled: false) returns an empty 0-height node.
	disabled, err := views.Build("binding.footer", values.ViewInput{
		FooterHints: liveHints,
		Params:      values.Map{"id": "off", "enabled": false},
	})
	if err != nil {
		t.Fatalf("disabled footer: %v", err)
	}
	if disabled.Box.FixedH != 0 || len(disabled.Children) != 0 || disabled.Facts["enabled"] != false {
		t.Fatalf("disabled footer = %+v, want empty 0-height node", disabled)
	}
}
