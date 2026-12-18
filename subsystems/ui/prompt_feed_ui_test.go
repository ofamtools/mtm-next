package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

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

	// Compact colored dots must be the last row(s) of card body, icon-only without verbose text labels.
	if len(dotNodes) < 1 {
		t.Fatalf("expected >=1 compact dot rows, got %d", len(dotNodes))
	}
	firstDotIdx := len(card.Children) - len(dotNodes)
	for i := firstDotIdx; i < len(card.Children); i++ {
		if card.Children[i].Facts["cardPart"] != "dots" {
			t.Errorf("child %d after dots start is %v, dots must be last row(s)", i, card.Children[i].Facts["cardPart"])
		}
	}
	seenTones := map[string]bool{}
	dotRunCount := 0
	for rIdx, dn := range dotNodes {
		txt, _ := dn.Props["text"].(string)
		if w := ansi.StringWidth(txt); w > 86 {
			t.Errorf("dots row %d width = %d exceeds 86: %q", rIdx, w, txt)
		}
		if strings.Contains(txt, "Architecture Report") {
			t.Errorf("compact front dot row should show icons only, not verbose label: %q", txt)
		}
		runs, _ := dn.Props["runs"].([]ochazukeui.InlineRun)
		for _, run := range runs {
			if run.Tone != "" && strings.TrimSpace(run.Text+run.Label) != "" {
				seenTones[run.Tone] = true
				dotRunCount++
			}
		}
	}
	for _, wantTone := range []string{"info", "success", "accent", "warning", "error", "muted"} {
		if !seenTones[wantTone] {
			t.Errorf("missing dot tone %q in rendered compact dot runs (seen: %v)", wantTone, seenTones)
		}
	}
	if dotRunCount != len(dots) {
		t.Errorf("rendered compact dot runs = %d, want %d", dotRunCount, len(dots))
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
	if len(node.Children) != 5 {
		t.Fatalf("skeleton children count = %d, want 5 (1 loading banner + 4 cards)", len(node.Children))
	}
	if node.Children[0].Facts["loadingBanner"] != true {
		t.Fatalf("first skeleton child should be loading banner, got facts=%+v", node.Children[0].Facts)
	}
	for i, card := range node.Children[1:] {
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
	bar := footer.Children[1]
	if bar.Kind != ochazukeui.KindVStack {
		t.Fatalf("footer bar kind = %s, want vstack", bar.Kind)
	}
	if len(bar.Children) == 0 || bar.Children[0].Kind != ochazukeui.KindText {
		t.Fatalf("footer bar rows = %+v, want text rows", bar.Children)
	}
	serialized := jsonOf(t, bar)
	for _, want := range []string{"space", "Flip", "Reply", "Steer", "Live Term", "Help"} {
		if !strings.Contains(serialized, want) {
			t.Errorf("footer bar missing %q: %s", want, serialized)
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
	if !strings.Contains(jsonOf(t, bounded), "more") {
		t.Errorf("bounded footer missing +N more overflow pill: %s", jsonOf(t, bounded))
	}

	// Loading indicator renders a vivid info pill on the right of the sticky footer.
	loadingFooter, err := views.Build("binding.footer", values.ViewInput{
		FooterHints: liveHints,
		Params:      values.Map{"id": "loading", "width": 80, "pageLoading": true, "loadingLabel": "◌ Filtering…"},
	})
	if err != nil {
		t.Fatalf("loading footer: %v", err)
	}
	if loadingFooter.Facts["loading"] != true {
		t.Errorf("loading footer facts.loading = %v, want true", loadingFooter.Facts["loading"])
	}
	if !strings.Contains(jsonOf(t, loadingFooter), "◌ Filtering…") {
		t.Errorf("loading footer missing loading pill: %s", jsonOf(t, loadingFooter))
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

func TestComposerModeHeaderAndInsertFocus(t *testing.T) {
	views := NewViewRegistry(nil)

	// Normal mode: shows NORMAL pill badge and bordered focusable input without focus tone override.
	normalNode, err := views.Build("primitive.input", values.ViewInput{
		Params: values.Map{
			"id":                 "composer/view",
			"title":              "✦ Prompt",
			"showModeBadge":      true,
			"activationExplicit": true,
			"inactiveMode":       "prompt-composer",
			"border":             true,
		},
	})
	if err != nil {
		t.Fatalf("build normal composer: %v", err)
	}
	if len(normalNode.Children) < 2 {
		t.Fatalf("expected header + input children, got %d", len(normalNode.Children))
	}
	header := normalNode.Children[0]
	input := normalNode.Children[1]
	if header.Kind != ochazukeui.KindHStack || header.Facts["composerHeader"] != true {
		t.Fatalf("normal header = %+v", header)
	}
	if !strings.Contains(jsonOf(t, header), "NORMAL · i/a to type") || !strings.Contains(jsonOf(t, header), "✦ Prompt") {
		t.Errorf("normal header missing title or NORMAL pill: %s", jsonOf(t, header))
	}
	if input.Kind != ochazukeui.KindInput || !input.Focusable || !input.Border || input.Tone == "focus" {
		t.Errorf("normal input = %+v, want focusable bordered input without insert focus tone", input)
	}

	// Insert mode: shows green INSERT pill badge and sets input.Tone = "focus".
	liveInput := values.NewTextInput("composer/view/input", "Prompt", "hello", "insert", nil, nil).
		WithPlacement("/view")
	insertNode, err := views.Build("primitive.input", values.ViewInput{
		Input: &liveInput,
		Params: values.Map{
			"id":            "composer/view",
			"title":         "✦ Prompt",
			"showModeBadge": true,
			"border":        true,
		},
	})
	if err != nil {
		t.Fatalf("build insert composer: %v", err)
	}
	insHeader := insertNode.Children[0]
	insInput := insertNode.Children[1]
	if !strings.Contains(jsonOf(t, insHeader), "INSERT · Esc/Ctrl+[") {
		t.Errorf("insert header missing INSERT pill: %s", jsonOf(t, insHeader))
	}
	if insInput.Tone != "focus" || !insInput.Focusable || !insInput.Border {
		t.Errorf("insert input tone=%q focusable=%v border=%v, want focus/true/true", insInput.Tone, insInput.Focusable, insInput.Border)
	}
}

func TestPillStyleChipsStatesAndCenteredPacking(t *testing.T) {
	views := NewViewRegistry(nil)
	rows := []values.Record{
		values.NewRecord(values.Ref{Kind: "control", ID: "c1"}, values.Schema{}, values.Map{"title": "Pane · Architect ▾", "active": true}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "c2"}, values.Schema{}, values.Map{"title": "Status: Active ▾", "active": true, "tone": "warning"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "c3"}, values.Schema{}, values.Map{"title": "◀ Prev", "disabled": true}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "c4"}, values.Schema{}, values.Map{"title": "Sort: Newest ▾"}, nil, nil),
	}
	nav := values.NewNav("Controls", values.NewRecordSet(rows, nil))

	node, err := views.Build("chips", values.ViewInput{
		Nav: &nav,
		Params: values.Map{
			"id":           "controls",
			"pillStyle":    true,
			"chipsPerRow":  4,
			"contentWidth": 88,
			"contentAlign": "center",
			"focused":      true,
		},
	})
	if err != nil {
		t.Fatalf("build pill chips: %v", err)
	}
	if node.Kind != ochazukeui.KindVStack || len(node.Children) != 1 {
		t.Fatalf("expected 1 centered row, got %+v", node)
	}
	outerRow := node.Children[0]
	if len(outerRow.Children) != 3 || outerRow.Children[0].Box.Flex != 1 || outerRow.Children[2].Box.Flex != 1 {
		t.Fatalf("expected centered flex spacers around pills row, got %+v", outerRow.Children)
	}
	pills := outerRow.Children[1].Children
	if len(pills) != 4 {
		t.Fatalf("pills count = %d, want 4", len(pills))
	}
	wantTones := []string{"focus", "warning", "dim", "muted"}
	for i, want := range wantTones {
		if pills[i].Tone != want {
			t.Errorf("pill %d tone = %q, want %q", i, pills[i].Tone, want)
		}
		if pills[i].Box.FixedW <= 0 || pills[i].Box.Flex != 0 {
			t.Errorf("pill %d box = %+v, want FixedW > 0 and Flex == 0", i, pills[i].Box)
		}
		runs, _ := pills[i].Props["runs"].([]ochazukeui.InlineRun)
		if len(runs) != 1 || runs[0].Kind != "badge" {
			t.Errorf("pill %d runs = %+v, want single badge run", i, runs)
		}
	}
	if txt, _ := pills[0].Props["text"].(string); !strings.Contains(txt, "▸ ") {
		t.Errorf("cursor pill missing ▸ marker: %q", txt)
	}
}

func TestPromptFeedCardStylingNoToolCallRelativeTimeAndPaneColor(t *testing.T) {
	views := NewViewRegistry(nil)
	schema := turnSchemaForTest()
	now := time.Date(2026, 12, 18, 1, 13, 46, 0, time.UTC)

	recA1 := values.NewRecord(values.Ref{Kind: "turn", ID: "t-a1"}, schema, values.Map{
		"prompt":                  "Check relative timestamps and NO_TOOL_CALL suppression",
		"summary":                 "NO_TOOL_CALL",
		"turnStatus":              "done",
		"pane":                    values.Ref{Kind: "pane", ID: "pane-alpha"},
		values.TurnPaneTitleField: "Alpha Worker",
		"harness":                 "antigravity",
		"agentModel":              "gemini-2.5",
		"startedAt":               "2026-12-18T01:11:46Z",
	}, nil, nil)
	recA2 := values.NewRecord(values.Ref{Kind: "turn", ID: "t-a2"}, schema, values.Map{
		"prompt":                  "Second turn on same pane",
		"response":                "NO_TOOL_CALL",
		"summary":                 "Real summary survives",
		"turnStatus":              "needs_input",
		"pane":                    values.Ref{Kind: "pane", ID: "pane-alpha"},
		values.TurnPaneTitleField: "Alpha Worker",
	}, nil, nil)
	recB := values.NewRecord(values.Ref{Kind: "turn", ID: "t-b1"}, schema, values.Map{
		"prompt":                  "Turn on a different pane",
		"response":                "Completed cleanly",
		"turnStatus":              "interrupted",
		"pane":                    values.Ref{Kind: "pane", ID: "pane-beta"},
		values.TurnPaneTitleField: "Beta Worker",
	}, nil, nil)

	nav := values.NewNav("Feed", values.NewRecordSet([]values.Record{recA1, recA2, recB}, nil))
	node, err := views.Build("cards", values.ViewInput{
		Nav: &nav,
		Params: values.Map{
			"id":            "pf",
			"now":           now,
			"cardPaged":     false,
			"cardColorBy":   "pane",
			"promptLines":   2,
			"responseLines": 5,
			"dotsRow":       true,
			"focused":       true,
		},
	})
	if err != nil {
		t.Fatalf("build cards: %v", err)
	}
	cardA1, cardA2, cardB := node.Children[0], node.Children[1], node.Children[2]

	// cardPaged: false must NEVER render Front 1/2 ●○ even when Nav != nil.
	headA1 := jsonOf(t, ochazukeui.ViewNode{Props: map[string]any{"runs": cardA1.Props["titleRuns"]}})
	if strings.Contains(headA1, "Front 1/") || strings.Contains(headA1, "●○") {
		t.Errorf("cardPaged=false leaked page indicator: %s", headA1)
	}
	// Relative timestamp rendered instead of raw ISO.
	if strings.Contains(headA1, "2026-12-18T01:11:46Z") || !strings.Contains(headA1, "2m ago") {
		t.Errorf("expected relative timestamp 2m ago (no raw ISO), got: %s", headA1)
	}
	// Rich header pills: status ✓, harness antigravity, model gemini-2.5.
	for _, want := range []string{"✓", "Alpha Worker", "antigravity", "gemini-2.5"} {
		if !strings.Contains(headA1, want) {
			t.Errorf("rich header missing %q: %s", want, headA1)
		}
	}

	// Prompt line 1 starts with crisp accent ❯ prefix; NO_TOOL_CALL response replaced with dim placeholder.
	if txt, _ := cardA1.Children[0].Props["text"].(string); !strings.HasPrefix(txt, "❯ ") {
		t.Errorf("prompt line 0 missing ❯ prefix: %q", txt)
	}
	respA1 := cardA1.Children[1]
	if txt, _ := respA1.Props["text"].(string); strings.Contains(txt, "NO_TOOL_CALL") || !strings.Contains(txt, "No response recorded yet") || respA1.Tone != "dim" {
		t.Errorf("expected dim empty placeholder instead of NO_TOOL_CALL, got tone=%q text=%q", respA1.Tone, txt)
	}

	// Card A2 skips NO_TOOL_CALL response and uses valid summary.
	if txt, _ := cardA2.Children[1].Props["text"].(string); !strings.Contains(txt, "Real summary survives") {
		t.Errorf("expected fallback to valid summary when response is NO_TOOL_CALL, got %q", txt)
	}

	// cardColorBy: "pane" gives identical deterministic accent to same pane, valid theme tokens for all.
	if cardA1.Props["cardAccent"] != cardA2.Props["cardAccent"] {
		t.Errorf("same pane produced different cardAccent: %v vs %v", cardA1.Props["cardAccent"], cardA2.Props["cardAccent"])
	}
	if cardA1.Props["cardAccent"] == "" || cardB.Props["cardAccent"] == "" {
		t.Errorf("pane cardAccent should be non-empty: a=%v b=%v", cardA1.Props["cardAccent"], cardB.Props["cardAccent"])
	}
}

func TestPromptCardDetailSingleScrollWebpage(t *testing.T) {
	views := NewViewRegistry(nil)
	schema := turnSchemaForTest()
	now := time.Date(2026, 12, 18, 1, 13, 46, 0, time.UTC)

	fullPrompt := strings.Repeat("Full unwrapped prompt sentence that must never be truncated on the flipped card webpage. ", 6)
	fullResponse := "## Architecture\n\nEverything renders in **one** single scrollable webpage.\n\n- Hero banner\n- Full prompt\n- Markdown response"
	turnRec := values.NewRecord(values.Ref{Kind: "turn", ID: "t-detail-1"}, schema, values.Map{
		"title":                   "Single scroll webpage",
		"prompt":                  fullPrompt,
		"response":                fullResponse,
		"summary":                 "Built the single-scroll webpage detail view.",
		"turnStatus":              "done",
		"starStatus":              "starred",
		"pinStatus":               "pinned",
		"sequence":                4,
		"pane":                    values.Ref{Kind: "pane", ID: "p1"},
		values.TurnPaneTitleField: "Architect Pane",
		"harness":                 "claude-fable",
		"agentModel":              "opus-4",
		"reasoningLevel":          "high",
		"topic":                   "prompt-feed",
		"topics":                  []string{"prompt-feed"},
		values.TurnTagsField:      []string{"urgent", "ui-polish"},
		"sessionId":               "sess-xyz",
		"startedAt":               "2026-12-18T01:11:46Z",
	}, nil, nil)

	dotRecords := []values.Record{
		values.DotToRecord(values.TurnDot{ID: "d1", DotKind: values.DotKindDocument, Icon: "▤", Tone: "success", Label: "Design.md", Title: "Design.md", Path: "/tmp/design.md", Ref: values.Ref{Kind: "document", ID: "doc-1"}}),
		values.DotToRecord(values.TurnDot{ID: "d2", DotKind: values.DotKindLink, Icon: "↗", Tone: "info", Label: "PR #99", Title: "PR #99", URL: "https://example.com/pr/99"}),
	}
	nav, _ := values.NewNav("Dots", values.NewRecordSet(dotRecords, nil)).
		ApplyMotion(values.Motion{Direction: values.DirDown, Unit: values.UnitItem})

	node, err := views.Build("prompt.card.detail", values.ViewInput{
		Nav: &nav,
		Params: values.Map{
			"id":         "detail",
			"now":        now,
			"width":      96,
			"turnRecord": turnRec,
		},
	})
	if err != nil {
		t.Fatalf("build prompt.card.detail: %v", err)
	}
	if node.Kind != ochazukeui.KindScroll || node.Box.Flex != 1 {
		t.Fatalf("root = kind:%s flex:%d, want scroll flex:1", node.Kind, node.Box.Flex)
	}
	if node.Props["focusTarget"] != "detail/dot/1" {
		t.Fatalf("focusTarget = %v, want detail/dot/1 (selected dot)", node.Props["focusTarget"])
	}

	serialized := jsonOf(t, node)
	for _, want := range []string{
		"★ Starred", "◈ Pinned", "✓ Done", "Architect Pane", "#4",
		"claude-fable", "opus-4", "high", "2m ago", "prompt-feed", "#urgent", "#ui-polish",
		"PROMPT", strings.TrimSpace(fullPrompt),
		"RESPONSE", "## Architecture",
		"SUMMARY", "Built the single-scroll webpage detail view.",
		"Design.md", "PR #99", "— https://example.com/pr/99",
	} {
		if !strings.Contains(serialized, want) {
			t.Errorf("prompt.card.detail missing %q", want)
		}
	}
	for _, unwanted := range []string{"PROPERTIES", "sess-xyz", "detail/properties"} {
		if strings.Contains(serialized, unwanted) {
			t.Errorf("prompt.card.detail should not dump raw properties (%q found)", unwanted)
		}
	}
	dotsHeading, ok := findNode(node, "detail/dots/heading")
	if !ok || dotsHeading.Props["text"] != "ARTIFACTS & SUBAGENTS (2)" {
		t.Errorf("dots heading = %+v (found=%v), want ARTIFACTS & SUBAGENTS (2)", dotsHeading, ok)
	}

	dot1, ok := findNode(node, "detail/dot/1")
	if !ok || !dot1.Focusable || dot1.Facts["selected"] != true {
		t.Fatalf("selected dot row = %+v (found=%v)", dot1, ok)
	}
	if dot1.Tone != "selected" {
		t.Errorf("selected dot row tone = %q, want selected", dot1.Tone)
	}
	if txt, _ := dot1.Props["text"].(string); !strings.Contains(txt, "▸ ") || !strings.Contains(txt, "Link") || !strings.Contains(txt, "— https://example.com/pr/99") {
		t.Errorf("selected dot row missing focus indicator, kind label, or target separator: %q", txt)
	}
	respBody, ok := findNode(node, "detail/response/body")
	if !ok || respBody.Kind != ochazukeui.KindMarkdown {
		t.Fatalf("response body = %+v (found=%v), want KindMarkdown", respBody, ok)
	}

	// Zero dots falls back focusTarget to hero top of scroll, and route.Params["turnRecord"] resolves cleanly.
	emptyNav := values.NewNav("Dots", values.NewRecordSet(nil, nil))
	route := values.Route{View: "prompt_card_overlay", Params: values.Map{"turnRecord": turnRec}}
	noDots, err := views.Build("prompt.card.detail", values.ViewInput{
		Nav:    &emptyNav,
		Route:  &route,
		Params: values.Map{"id": "nodots"},
	})
	if err != nil {
		t.Fatalf("build zero-dot detail: %v", err)
	}
	if noDots.Props["focusTarget"] != "nodots/hero/title" {
		t.Errorf("zero-dot focusTarget = %v, want nodots/hero/title", noDots.Props["focusTarget"])
	}
	if !strings.Contains(jsonOf(t, noDots), "Architect Pane") {
		t.Errorf("route.Params[turnRecord] was not resolved into hero banner")
	}
	if !strings.Contains(jsonOf(t, noDots), "No artifacts or subagents recorded on this turn.") {
		t.Errorf("zero-dot detail missing muted empty note")
	}
}

func TestPromptFeedFrontCardStarredPinnedBadgesAndDotFocus(t *testing.T) {
	views := NewViewRegistry(nil)
	schema := turnSchemaForTest()
	now := time.Date(2026, 12, 18, 1, 13, 46, 0, time.UTC)

	dots := []values.TurnDot{
		{
			ID:      "d-sub",
			DotKind: values.DotKindSubagent,
			Icon:    "◆",
			Tone:    "info",
			Label:   "Subagent",
			Title:   "Worker A",
			Preview: "Implemented multiline cursor facts and tag hydration cleanly.",
			Ref:     values.Ref{Kind: "pane", ID: "p-sub-1"},
		},
		{
			ID:      "d-file",
			DotKind: values.DotKindFile,
			Icon:    "◉",
			Tone:    "success",
			Label:   "File",
			Title:   "cards.go",
			Path:    "/Users/dev/subsystems/ui/cards.go",
			URL:     "file:///Users/dev/subsystems/ui/cards.go",
		},
	}

	starredTurn := values.NewRecord(values.Ref{Kind: "turn", ID: "t-star"}, schema, values.Map{
		"prompt":                  "Review starred visual pop and dot focus panel",
		"response":                "Starred cards pop in gold with rich badges.",
		"turnStatus":              "done",
		"starStatus":              "starred",
		"pinStatus":               "pinned",
		"pane":                    values.Ref{Kind: "pane", ID: "p-1"},
		values.TurnPaneTitleField: "Architect",
		"harness":                 "claude-fable",
		"agentModel":              "opus",
		"reasoningLevel":          "high",
		"topic":                   "Very Long Architecture Topic Name That Truncates",
		values.TurnTagsField:      []string{"urgent", "ui", "v2", "overflow-fourth-tag"},
		"startedAt":               "2026-12-18T01:11:46Z",
		values.TurnDotsField:      dots,
	}, nil, nil)

	plainTurn := values.NewRecord(values.Ref{Kind: "turn", ID: "t-plain"}, schema, values.Map{
		"prompt":                  "Plain turn without dot focus",
		"response":                "Normal card response.",
		"turnStatus":              "done",
		"pane":                    values.Ref{Kind: "pane", ID: "p-2"},
		values.TurnPaneTitleField: "Worker",
		values.TurnDotsField:      dots,
	}, nil, nil)

	nav := values.NewNav("Feed", values.NewRecordSet([]values.Record{starredTurn, plainTurn}, nil))
	node, err := views.Build("cards", values.ViewInput{
		Nav: &nav,
		Params: values.Map{
			"id":            "pf",
			"now":           now,
			"width":         100,
			"cardMaxWidth":  88,
			"cardPaged":     false,
			"cardColorBy":   "pane",
			"promptLines":   2,
			"responseLines": 5,
			"dotsRow":       true,
			"dotFocusTurn":  "t-star",
			"dotFocusIdx":   1,
		},
	})
	if err != nil {
		t.Fatalf("build cards: %v", err)
	}
	starCard, plainCard := node.Children[0], node.Children[1]

	// Starred card pops with gold warning accent.
	if got := starCard.Props["cardAccent"]; got != "warning" {
		t.Fatalf("starred cardAccent = %v, want warning", got)
	}
	titleRuns, _ := starCard.Props["titleRuns"].([]ochazukeui.InlineRun)
	if len(titleRuns) == 0 || titleRuns[0].Kind != "badge" || titleRuns[0].Label != " ★ " || titleRuns[0].Tone != "warning" {
		t.Fatalf("first title run on starred card = %+v, want gold ★ badge", titleRuns)
	}
	headPlain, _, _ := ochazukeui.CompileInlineRuns(titleRuns, -1)
	for _, want := range []string{"★", "◈ pin", "✓", "Architect", "claude-fable", "opus", "high", "#urgent", "#ui", "#v2", "2m ago"} {
		if !strings.Contains(headPlain, want) {
			t.Errorf("starred card header missing %q: %q", want, headPlain)
		}
	}
	if strings.Contains(headPlain, "overflow-fourth-tag") {
		t.Errorf("header should cap tags at 3 pills: %q", headPlain)
	}
	if strings.Count(headPlain, "★") != 1 {
		t.Errorf("duplicate ★ badge in header: %q", headPlain)
	}
	if strings.Contains(headPlain, "▲") {
		t.Errorf("redundant flag_gutter ▲ badge should not duplicate ◈ pin: %q", headPlain)
	}
	foundWarningTitle := false
	for _, run := range titleRuns {
		if run.Text == "Architect" && run.Tone == "warning" {
			foundWarningTitle = true
		}
	}
	if !foundWarningTitle {
		t.Errorf("starred pane title should render in warning tone, runs=%+v", titleRuns)
	}
	// Topic pill should be truncated to <= 22 display cols.
	for _, run := range titleRuns {
		if run.Kind == "badge" && strings.Contains(run.Label, "Very Long") {
			trimmed := strings.TrimSpace(run.Label)
			if ansi.StringWidth(trimmed) > 22 || !strings.HasSuffix(trimmed, "…") {
				t.Errorf("topic badge = %q (width=%d), want <= 22 cols with ellipsis", trimmed, ansi.StringWidth(trimmed))
			}
		}
	}

	// Dot focus highlights dot index 1 with focus tone + ▸ prefix and appends inline dot details.
	var dotRow ochazukeui.ViewNode
	var detailNodes []ochazukeui.ViewNode
	for _, ch := range starCard.Children {
		if ch.Facts["cardPart"] == "dots" {
			dotRow = ch
		}
		if ch.Facts["cardPart"] == "dotDetail" {
			detailNodes = append(detailNodes, ch)
		}
	}
	dotRuns, _ := dotRow.Props["runs"].([]ochazukeui.InlineRun)
	foundFocusedDot := false
	for _, r := range dotRuns {
		if r.Kind == "badge" && r.Tone == "focus" && strings.Contains(r.Label, "▸◉") {
			foundFocusedDot = true
		}
	}
	if !foundFocusedDot {
		t.Errorf("focused dot index 1 missing focus tone + ▸ prefix, runs=%+v", dotRuns)
	}
	if len(detailNodes) < 3 {
		t.Fatalf("expected inline dot detail header + body + hints (>=3 nodes), got %d", len(detailNodes))
	}
	detailJSON := jsonOf(t, ochazukeui.ViewNode{Children: detailNodes})
	for _, want := range []string{"◉ File", "cards.go", "/Users/dev/subsystems/ui/cards.go", "[enter/o]", "open", "[O]", "browser", "[R]", "reveal", "[y]", "copy", "[.]", "actions", "[esc]", "exit"} {
		if !strings.Contains(detailJSON, want) {
			t.Errorf("inline dot detail missing %q: %s", want, detailJSON)
		}
	}

	// Unfocused card must NOT render inline dot details.
	for _, ch := range plainCard.Children {
		if ch.Facts["cardPart"] == "dotDetail" {
			t.Errorf("unfocused card should not render inline dot details: %+v", ch)
		}
	}
}

func TestPillChipGroupedRowsAndRemovableFilterBadges(t *testing.T) {
	views := NewViewRegistry(nil)

	// Semantic rowGroup keeps CLI settings and Filter badges on separate centered rows,
	// and wraps cleanly within contentWidth so no badge (like ◷ To ▾ or ☑ Task ▾) clips.
	rows := []values.Record{
		values.NewRecord(values.Ref{Kind: "control", ID: "target"}, values.Schema{}, values.Map{"title": "◎ Target: New Pane ▾", "rowGroup": "cli"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "harness"}, values.Schema{}, values.Map{"title": "⚙ Harness: default ▾", "rowGroup": "cli"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "model"}, values.Schema{}, values.Map{"title": "✦ Model: opus ▾", "active": true, "rowGroup": "cli"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "search"}, values.Schema{}, values.Map{"title": "⌕ Search ▾", "rowGroup": "filter"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "pane"}, values.Schema{}, values.Map{"title": "◫ Pane ▾", "rowGroup": "filter"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "tag"}, values.Schema{}, values.Map{"title": "# Tag ▾", "rowGroup": "filter"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "harnesses"}, values.Schema{}, values.Map{"title": "⚡ Harness ▾", "rowGroup": "filter"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "task"}, values.Schema{}, values.Map{"title": "☑ Task ▾", "rowGroup": "filter"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "from"}, values.Schema{}, values.Map{"title": "◷ From ▾", "rowGroup": "filter"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "control", ID: "to"}, values.Schema{}, values.Map{"title": "◷ To ▾", "rowGroup": "filter"}, nil, nil),
	}
	nav := values.NewNav("Controls", values.NewRecordSet(rows, nil))

	node, err := views.Build("chips", values.ViewInput{
		Nav: &nav,
		Params: values.Map{
			"id":           "controls",
			"pillStyle":    true,
			"chipsPerRow":  8,
			"contentWidth": 72,
			"contentAlign": "center",
			"focused":      false,
		},
	})
	if err != nil {
		t.Fatalf("build grouped pill chips: %v", err)
	}
	if len(node.Children) < 3 {
		t.Fatalf("expected >=3 rows (1 cli + >=2 wrapped filter rows at width 72), got %d", len(node.Children))
	}
	for rIdx, outer := range node.Children {
		group, _ := outer.Facts["rowGroup"].(string)
		if group == "" {
			t.Errorf("row %d missing rowGroup fact", rIdx)
		}
		if len(outer.Children) != 3 {
			t.Fatalf("row %d expected 3 centered children, got %d", rIdx, len(outer.Children))
		}
		inner := outer.Children[1]
		if inner.Box.FixedW > 72 {
			t.Errorf("row %d width = %d exceeds contentWidth 72 (would clip badges!)", rIdx, inner.Box.FixedW)
		}
		for _, pill := range inner.Children {
			if pill.Facts["rowGroup"] != group {
				t.Errorf("row %d mixed rowGroup %v inside %q row", rIdx, pill.Facts["rowGroup"], group)
			}
		}
	}
	if node.Children[0].Facts["rowGroup"] != "cli" {
		t.Errorf("first row should be cli group, got %v", node.Children[0].Facts["rowGroup"])
	}
	for _, r := range node.Children[1:] {
		if r.Facts["rowGroup"] != "filter" {
			t.Errorf("subsequent rows should be filter group, got %v", r.Facts["rowGroup"])
		}
	}

	// Removable active filter badges render with ✕ prefix, vivid info tone, and focus when cursor-selected.
	activeFilters := []values.Record{
		values.NewRecord(values.Ref{Kind: "filter.badge", ID: "f1"}, values.Schema{}, values.Map{"title": "◫ Architect", "removable": true}, nil, nil),
		values.NewRecord(values.Ref{Kind: "filter.badge", ID: "f2"}, values.Schema{}, values.Map{"title": "# urgent", "removable": true}, nil, nil),
	}
	fNav := values.NewNav("Active Filters", values.NewRecordSet(activeFilters, nil))
	fNode, err := views.Build("chips", values.ViewInput{
		Nav: &fNav,
		Params: values.Map{
			"id":           "active-filters",
			"pillStyle":    true,
			"contentWidth": 88,
			"contentAlign": "center",
			"focused":      true,
		},
	})
	if err != nil {
		t.Fatalf("build removable pills: %v", err)
	}
	pills := fNode.Children[0].Children[1].Children
	if len(pills) != 2 {
		t.Fatalf("removable pills count = %d, want 2", len(pills))
	}
	if pills[0].Tone != "focus" || !strings.Contains(fmt.Sprint(pills[0].Props["text"]), "▸ ✕ ◫ Architect") {
		t.Errorf("cursor-selected removable pill = tone:%q text:%v", pills[0].Tone, pills[0].Props["text"])
	}
	if pills[1].Tone != "info" || !strings.Contains(fmt.Sprint(pills[1].Props["text"]), "✕ # urgent") {
		t.Errorf("unfocused removable pill = tone:%q text:%v", pills[1].Tone, pills[1].Props["text"])
	}
}

func TestComposerLinePositionFacts(t *testing.T) {
	views := NewViewRegistry(nil)

	check := func(name, value string, cursor int, wantFirst, wantLast bool) {
		t.Helper()
		live := values.NewTextInput("composer/view/input", "Prompt", value, "insert", nil, nil).
			WithPlacement("/view").WithMultiline(true).WithCursor(cursor)
		node, err := views.Build("primitive.input", values.ViewInput{
			Input:  &live,
			Params: values.Map{"id": "composer/view", "allowMultiline": true},
		})
		if err != nil {
			t.Fatalf("%s: build input: %v", name, err)
		}
		inNode := node.Children[0]
		if got := inNode.Facts["atFirstLine"]; got != wantFirst {
			t.Errorf("%s: Facts[atFirstLine] = %v, want %v", name, got, wantFirst)
		}
		if got := inNode.Facts["atLastLine"]; got != wantLast {
			t.Errorf("%s: Facts[atLastLine] = %v, want %v", name, got, wantLast)
		}
	}

	check("empty", "", 0, true, true)
	check("single-line", "hello world", 5, true, true)
	check("multiline-first", "line1\nline2\nline3", 2, true, false)
	check("multiline-middle", "line1\nline2\nline3", 8, false, false)
	check("multiline-last", "line1\nline2\nline3", 14, false, true)
}

func TestPromptFeedWorkingBorderBadgeAndPaneTurnCount(t *testing.T) {
	views := NewViewRegistry(nil)
	schema := turnSchemaForTest()
	now := time.Date(2026, 12, 18, 1, 13, 46, 0, time.UTC)

	workingTurn := values.NewRecord(values.Ref{Kind: "turn", ID: "t-work"}, schema, values.Map{
		"prompt":                  "Run live pane feed verification",
		"response":                "",
		"turnStatus":              "running",
		"pane":                    values.Ref{Kind: "pane", ID: "p-work"},
		values.TurnPaneTitleField: "Active Worker",
		"harness":                 "claude-fable",
		"startedAt":               "2026-12-18T01:12:46Z",
		"paneTurnCount":           4,
	}, nil, nil)

	doneUnreadTurn := values.NewRecord(values.Ref{Kind: "turn", ID: "t-done"}, schema, values.Map{
		"prompt":                  "Completed single turn",
		"response":                "Finished cleanly.",
		"turnStatus":              "done",
		"pane":                    values.Ref{Kind: "pane", ID: "p-done"},
		values.TurnPaneTitleField: "Idle Worker",
		"paneTurnCount":           1,
	}, nil, nil)

	doneReadTurn := values.NewRecord(values.Ref{Kind: "turn", ID: "t-read"}, schema, values.Map{
		"prompt":                  "Already read turn",
		"response":                "Read and acknowledged.",
		"turnStatus":              "done",
		"readStatus":              "read",
		"pane":                    values.Ref{Kind: "pane", ID: "p-read"},
		values.TurnPaneTitleField: "Quiet Worker",
		"paneTurnCount":           1,
	}, nil, nil)

	set := values.NewRecordSet([]values.Record{workingTurn, doneUnreadTurn, doneReadTurn}, nil)
	node, err := views.Build("cards", values.ViewInput{
		Set: &set,
		Params: values.Map{
			"id":            "pf",
			"now":           now,
			"cardColorBy":   "pane",
			"promptLines":   2,
			"responseLines": 5,
		},
	})
	if err != nil {
		t.Fatalf("build cards: %v", err)
	}
	if len(node.Children) != 3 {
		t.Fatalf("cards count = %d, want 3", len(node.Children))
	}

	workCard := node.Children[0]
	if got := workCard.Props["cardAccent"]; got != "success" {
		t.Errorf("working cardAccent = %v, want success", got)
	}
	if got := workCard.Props["cardBorder"]; got != "double" {
		t.Errorf("working cardBorder = %v, want double", got)
	}
	workRuns, _ := workCard.Props["titleRuns"].([]ochazukeui.InlineRun)
	foundWorkingBadge := false
	foundTurnCountBadge := false
	for _, r := range workRuns {
		if r.Kind == "badge" && r.Label == " ▶ Working… " && r.Tone == "success" {
			foundWorkingBadge = true
		}
		if r.Kind == "badge" && r.Label == " ● Unread " {
			t.Errorf("working card must NOT show ● Unread badge (mutually exclusive): %+v", workRuns)
		}
		if r.Kind == "badge" && r.Label == " ◀ 1/4 " && r.Tone == "muted" {
			foundTurnCountBadge = true
		}
	}
	if !foundWorkingBadge {
		t.Errorf("working card missing ' ▶ Working… ' success badge, runs=%+v", workRuns)
	}
	if !foundTurnCountBadge {
		t.Errorf("working card missing ' ◀ 1/4 ' muted paging badge, runs=%+v", workRuns)
	}
	if lbl, tone, ok := paneTurnPagingBadge(values.NewRecord(values.Ref{Kind: "turn", ID: "t-mid"}, schema, values.Map{"paneTurnCount": 4, "paneTurnIndex": 1}, nil, nil)); !ok || lbl != " ◀ 2/4 ▶ " || tone != "info" {
		t.Errorf("mid-history paging badge = (%q, %q, %v), want (' ◀ 2/4 ▶ ', 'info', true)", lbl, tone, ok)
	}
	if lbl, tone, ok := paneTurnPagingBadge(values.NewRecord(values.Ref{Kind: "turn", ID: "t-old"}, schema, values.Map{"paneTurnCount": 4, "paneTurnIndex": 3}, nil, nil)); !ok || lbl != " 4/4 ▶ " || tone != "info" {
		t.Errorf("oldest-history paging badge = (%q, %q, %v), want (' 4/4 ▶ ', 'info', true)", lbl, tone, ok)
	}
	if lbl, tone, ok := paneTurnPagingBadgeWithDirection(values.NewRecord(values.Ref{Kind: "turn", ID: "t-new"}, schema, values.Map{"paneTurnCount": 4, "paneTurnIndex": 0}, nil, nil), true); !ok || lbl != " 1/4 ▶ " || tone != "muted" {
		t.Errorf("reversed newest paging badge = (%q, %q, %v), want (' 1/4 ▶ ', 'muted', true)", lbl, tone, ok)
	}
	if lbl, tone, ok := paneTurnPagingBadgeWithDirection(values.NewRecord(values.Ref{Kind: "turn", ID: "t-old"}, schema, values.Map{"paneTurnCount": 4, "paneTurnIndex": 3}, nil, nil), true); !ok || lbl != " ◀ 4/4 " || tone != "info" {
		t.Errorf("reversed oldest paging badge = (%q, %q, %v), want (' ◀ 4/4 ', 'info', true)", lbl, tone, ok)
	}

	unreadCard := node.Children[1]
	if got := unreadCard.Props["cardBorder"]; got != "thick" {
		t.Errorf("unread done cardBorder = %v, want thick", got)
	}
	if got := unreadCard.Props["cardFillBg"]; got != "card.bg.alt" {
		t.Errorf("unread done cardFillBg = %v, want card.bg.alt", got)
	}
	unreadRuns := unreadCard.Props["titleRuns"].([]ochazukeui.InlineRun)
	unreadHead, _, _ := ochazukeui.CompileInlineRuns(unreadRuns, -1)
	if strings.Contains(unreadHead, "Working…") {
		t.Errorf("done card should not show Working… badge: %q", unreadHead)
	}
	foundUnreadWarningBadge := false
	for _, r := range unreadRuns {
		if r.Kind == "badge" && r.Label == " ● Unread " && r.Tone == "warning" {
			foundUnreadWarningBadge = true
		}
	}
	if !foundUnreadWarningBadge {
		t.Errorf("unread done card missing high-contrast ● Unread warning badge, runs=%+v", unreadRuns)
	}
	if strings.Contains(unreadHead, "1 turns") {
		t.Errorf("single-turn pane should omit turns pill: %q", unreadHead)
	}

	readCard := node.Children[2]
	if got, exists := readCard.Props["cardBorder"]; exists {
		t.Errorf("read done card should not set cardBorder override, got %v", got)
	}
	if got, exists := readCard.Props["cardFillBg"]; exists && got != "" {
		t.Errorf("read done card should not set cardFillBg, got %v", got)
	}
	if got := readCard.Props["cardAccent"]; got != "border" {
		t.Errorf("read done cardAccent = %v, want subdued border", got)
	}
	readRuns := readCard.Props["titleRuns"].([]ochazukeui.InlineRun)
	readHead, _, _ := ochazukeui.CompileInlineRuns(readRuns, -1)
	if strings.Contains(readHead, "● Unread") {
		t.Errorf("read done card should not show ● Unread badge: %q", readHead)
	}
	foundMutedTitle := false
	for _, r := range readRuns {
		if r.Text == "Quiet Worker" && r.Tone == "muted" {
			foundMutedTitle = true
		}
	}
	if !foundMutedTitle {
		t.Errorf("read done card title should render in muted tone, runs=%+v", readRuns)
	}
	for _, child := range readCard.Children {
		switch child.Facts["cardPart"] {
		case "prompt":
			if child.Tone != "muted" {
				t.Errorf("read card prompt tone = %q, want muted", child.Tone)
			}
		case "response":
			if child.Tone != "dim" {
				t.Errorf("read card response tone = %q, want dim", child.Tone)
			}
		}
	}
}

func TestPromptFeedDotReadDimmingAndDetailHeroFirstFocus(t *testing.T) {
	views := NewViewRegistry(nil)
	schema := turnSchemaForTest()

	dots := []values.TurnDot{
		{ID: "d-unread", DotKind: values.DotKindDocument, Icon: "D", Tone: "success", Label: "Document", Title: "Fresh Spec.md", Read: false},
		{ID: "d-read", DotKind: values.DotKindLink, Icon: "↗", Tone: "info", Label: "Link", Title: "Old PR", URL: "https://example.com/pr/1", Read: true},
	}
	turnRec := values.NewRecord(values.Ref{Kind: "turn", ID: "t-dots"}, schema, values.Map{
		"prompt":                  "Review dots read/unread state",
		"response":                "Attached two artifacts.",
		"turnStatus":              "done",
		"readStatus":              "read",
		values.TurnPaneTitleField: "Worker",
		values.TurnDotsField:      dots,
	}, nil, nil)

	set := values.NewRecordSet([]values.Record{turnRec}, nil)
	cardsNode, err := views.Build("cards", values.ViewInput{
		Set: &set,
		Params: values.Map{
			"id":            "pf",
			"width":         100,
			"promptLines":   2,
			"responseLines": 3,
			"dotsRow":       true,
		},
	})
	if err != nil {
		t.Fatalf("build cards: %v", err)
	}
	var dotRuns []ochazukeui.InlineRun
	for _, ch := range cardsNode.Children[0].Children {
		if ch.Facts["cardPart"] == "dots" {
			dotRuns, _ = ch.Props["runs"].([]ochazukeui.InlineRun)
		}
	}
	var sawUnreadVivid, sawReadDim bool
	for _, r := range dotRuns {
		if r.Text == "D" && r.Tone == "success" {
			sawUnreadVivid = true
		}
		if r.Text == "↗" && r.Tone == "dim" {
			sawReadDim = true
		}
	}
	if !sawUnreadVivid || !sawReadDim {
		t.Errorf("dot row tones: unreadVivid=%v readDim=%v, runs=%+v", sawUnreadVivid, sawReadDim, dotRuns)
	}

	// Focused read dot shows ✓ read badge and [u] read/unread hint in inline detail panel.
	focusedCards, err := views.Build("cards", values.ViewInput{
		Set: &set,
		Params: values.Map{
			"id":            "pf",
			"width":         100,
			"promptLines":   2,
			"responseLines": 3,
			"dotsRow":       true,
			"dotFocusTurn":  "t-dots",
			"dotFocusIdx":   1,
		},
	})
	if err != nil {
		t.Fatalf("build focused cards: %v", err)
	}
	focusedJSON := jsonOf(t, focusedCards.Children[0])
	if !strings.Contains(focusedJSON, "✓ read") || !strings.Contains(focusedJSON, "[u]") || !strings.Contains(focusedJSON, "read/unread") {
		t.Errorf("inline dot detail missing read badge or [u] hint: %s", focusedJSON)
	}

	// prompt.card.detail with dotActive: false focuses hero (selectedDot == -1) instead of dot 0,
	// and dims read dots while keeping unread dots vivid.
	dotRecords := []values.Record{values.DotToRecord(dots[0]), values.DotToRecord(dots[1])}
	nav := values.NewNav("Dots", values.NewRecordSet(dotRecords, nil))
	detailNode, err := views.Build("prompt.card.detail", values.ViewInput{
		Nav: &nav,
		Params: values.Map{
			"id":         "detail",
			"width":      96,
			"turnRecord": turnRec,
			"dotActive":  false,
		},
	})
	if err != nil {
		t.Fatalf("build prompt.card.detail dotActive=false: %v", err)
	}
	if detailNode.Props["focusTarget"] != "detail/hero/title" {
		t.Errorf("dotActive=false focusTarget = %v, want detail/hero/title", detailNode.Props["focusTarget"])
	}
	if detailNode.Facts["selectedDot"] != -1 {
		t.Errorf("dotActive=false selectedDot = %v, want -1", detailNode.Facts["selectedDot"])
	}
	dot0, ok0 := findNode(detailNode, "detail/dot/0")
	dot1, ok1 := findNode(detailNode, "detail/dot/1")
	if !ok0 || !ok1 {
		t.Fatalf("missing detail dot rows: ok0=%v ok1=%v", ok0, ok1)
	}
	if dot0.Facts["selected"] != false || dot1.Facts["selected"] != false {
		t.Errorf("no dot should be selected when dotActive=false: dot0=%v dot1=%v", dot0.Facts, dot1.Facts)
	}
	if txt0, _ := dot0.Props["text"].(string); !strings.Contains(txt0, "● unread") {
		t.Errorf("unread detail dot missing ● unread badge: %q", txt0)
	}
	if txt1, _ := dot1.Props["text"].(string); !strings.Contains(txt1, "✓ read") {
		t.Errorf("read detail dot missing ✓ read badge: %q", txt1)
	}
	runs1, _ := dot1.Props["runs"].([]ochazukeui.InlineRun)
	foundDimBadge := false
	for _, r := range runs1 {
		if r.Kind == "badge" && strings.Contains(r.Label, "Link") && r.Tone == "dim" {
			foundDimBadge = true
		}
	}
	if !foundDimBadge {
		t.Errorf("read detail dot kind badge should be dimmed to tone=dim, runs=%+v", runs1)
	}
}
