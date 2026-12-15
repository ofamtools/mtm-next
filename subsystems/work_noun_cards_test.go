package subsystems_test

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

var allWorkUserNouns = []string{
	// Work & Planning (9)
	"task", "project", "lane", "queue", "checklist", "checklist_item", "reminder", "refinement", "review_deck",
	// Agent & Session (8)
	"pane", "turn", "run", "question", "message", "signal", "agent.profile", "agent.role",
	// Knowledge & Context (6)
	"document", "note", "context", "capture", "clip", "tag",
	// Code & Infra (6)
	"repo", "branch", "worktree", "pr", "service", "schedule",
}

func TestWorkNounsDistinctFullPaletteColorsDarkAndLight(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())

	for _, themeName := range []string{"default", "paper-ink"} {
		th := proto.Rendering().Resolve(themeName)
		seenFg := map[string]string{}
		seenBg := map[string]string{}
		for _, kind := range allWorkUserNouns {
			fgRole := "noun." + kind
			bgRole := fgRole + ".bg"
			fg := th.Color(fgRole)
			bg := th.Color(bgRole)
			if !strings.HasPrefix(fg, "#") {
				t.Errorf("%s: missing hex color for %s (got %q)", themeName, fgRole, fg)
				continue
			}
			if !strings.HasPrefix(bg, "#") {
				t.Errorf("%s: missing hex bg tint for %s (got %q)", themeName, bgRole, bg)
				continue
			}
			if prev, dup := seenFg[fg]; dup {
				t.Errorf("%s: %s shares foreground color %s with %s", themeName, kind, fg, prev)
			}
			seenFg[fg] = kind
			if prev, dup := seenBg[bg]; dup {
				t.Errorf("%s: %s shares background tint %s with %s", themeName, kind, bg, prev)
			}
			seenBg[bg] = kind
		}
		if len(seenFg) != len(allWorkUserNouns) {
			t.Errorf("%s: got %d distinct noun colors, want %d", themeName, len(seenFg), len(allWorkUserNouns))
		}
	}
}

func TestAllWorkNounsRenderThreeLineCardsByDefault(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	views := ui.NewViewRegistry(ui.NewDecoratorRegistry())

	for _, kind := range allWorkUserNouns {
		pres := proto.Config().Presentation(kind)
		if pres == nil {
			t.Fatalf("noun %q has no loaded presentation", kind)
		}
		schema := values.Schema{
			Kind:         kind,
			Title:        kind,
			SummaryField: "title",
			Presentation: pres,
		}
		fields := values.Map{
			"title":            fmt.Sprintf("Sample %s record", kind),
			"name":             fmt.Sprintf("Sample %s record", kind),
			"prompt":           fmt.Sprintf("Sample %s prompt", kind),
			"subject":          fmt.Sprintf("Sample %s subject", kind),
			"description":      fmt.Sprintf("Detailed summary content for %s card preview", kind),
			"summary":          fmt.Sprintf("Detailed summary content for %s card preview", kind),
			"body":             fmt.Sprintf("Detailed body content for %s card preview", kind),
			"command":          "go test ./...",
			"content":          "Clipped snippet content",
			"message":          "Reminder message body",
			"notes":            "Contextual notes preview",
			"url":              "https://github.com/ofam/mtm-next/pull/42",
			"filePath":         "/tmp/example.md",
			"path":             "/tmp/repo",
			"repo":             "mtm-next",
			"branch":           "feat/work-noun-views",
			"workStatus":       "in_progress",
			"laneStatus":       "running",
			"runStatus":        "running",
			"turnStatus":       "done",
			"status":           "open",
			"state":            "open",
			"serviceStatus":    "running",
			"triageState":      "new",
			"captureStatus":    "queued",
			"refinementStatus": "pending",
			"priority":         "high",
			"harness":          "claude-opus",
			"author":           "josh",
			"source":           "cli",
			"scheduleKind":     "cron",
			"cron":             "*/15 * * * *",
			"reminderMessage":  "Check build health",
			"head":             "abc1234",
			"rejectionReason":  "Needs polish",
			"clipKind":         "code",
			"contextKind":      "file",
			"msgKind":          "report",
			"ownerKind":        "task",
			"tone":             "info",
		}
		rec := values.NewRecord(values.Ref{Kind: kind, ID: "id-1"}, schema, fields, nil, nil)
		nav := values.NewNav(kind, values.NewRecordSet([]values.Record{rec}, nil))
		node, err := views.Build("cards", values.ViewInput{
			Nav: &nav,
			Params: values.Map{
				"focused":     true,
				"cardStyle":   "bordered",
				"cardBorder":  "rounded",
				"cardLines":   3,
				"cardGap":     1,
				"cardColorBy": "noun",
				"cardPaged":   true,
			},
		})
		if err != nil {
			t.Fatalf("%s: build cards failed: %v", kind, err)
		}
		if len(node.Children) != 1 || node.Children[0].Kind != "card" {
			t.Fatalf("%s: expected 1 KindCard, got %+v", kind, node.Children)
		}
		card := node.Children[0]
		// Default 3 lines = 1 header line + 2 structured body lines!
		if len(card.Children) < 2 {
			t.Errorf("%s: expected >=2 body lines (3+ total lines), got %d children", kind, len(card.Children))
		}
		if card.Props["cardAccent"] != "noun."+kind {
			t.Errorf("%s: cardAccent = %v, want noun.%s", kind, card.Props["cardAccent"], kind)
		}
		if card.Props["cardBg"] != "noun."+kind+".bg" {
			t.Errorf("%s: cardBg = %v, want noun.%s.bg", kind, card.Props["cardBg"], kind)
		}
	}
}

func TestPerCardFlippingIndependentAnchorAndExpand(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())

	taskA, err := proto.Records().Create("task", values.Map{
		"title":          "Anchor Card Alpha",
		"description":    "Front summary for Alpha",
		"workStatus":     "in_progress",
		"priority":       "high",
		"repo":           "mtm-next",
		"defaultDir":     "/tmp/alpha-dir",
		"defaultHarness": "claude-opus",
		"queueName":      "priority-q",
	})
	if err != nil {
		t.Fatal(err)
	}
	taskB, err := proto.Records().Create("task", values.Map{
		"title":          "Anchor Card Beta",
		"description":    "Front summary for Beta",
		"workStatus":     "todo",
		"priority":       "low",
		"repo":           "ochazuke",
		"defaultDir":     "/tmp/beta-dir",
		"defaultHarness": "codex-sol",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Switch index view to cards so index opens with real configured records in cards mode.
	setSetting(t, proto, "cards.back.hideEmpty", false)
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "index.view"}), "value", "cards")
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	renderPlain := func(s values.Screen) string {
		tree := proto.UI().Project(s)
		frame, err := proto.Rendering().Paint(tree, values.RenderTarget{
			Surface: values.SurfaceText,
			Size:    values.Size{Width: 110, Height: 40},
		})
		if err != nil {
			t.Fatal(err)
		}
		return frame.String()
	}

	// Select our newly created taskA so Card A is focused and Card B is right below it.
	reg, _ := screen.Top().Page().FocusedRegion()
	items := reg.Nav().VisibleItems().Items()
	var taskAIdx int = -1
	for i, item := range items {
		if item.Ref() == taskA.Ref() {
			taskAIdx = i
			break
		}
	}
	if taskAIdx < 0 {
		t.Fatalf("taskA %s not found in index items", taskA.Ref())
	}
	for range taskAIdx {
		screen = prototypeKey(t, proto, screen, "j", "")
	}

	// Initially both cards are on Front 1/2.
	frontOut := renderPlain(screen)
	if !strings.Contains(frontOut, "Anchor Card Alpha") || !strings.Contains(frontOut, "Front 1/2") {
		t.Fatalf("initial Front card missing anchor or page indicator:\n%s", frontOut)
	}

	// Flip ONLY Card A (now focused) via space -> card.flip.
	screen = prototypeKey(t, proto, screen, "space", "")
	reg, _ = screen.Top().Page().FocusedRegion()
	if reg.Nav().CardPage(taskA.Ref()) != 1 {
		t.Fatalf("Card A page = %d, want 1 (Back)", reg.Nav().CardPage(taskA.Ref()))
	}
	if reg.Nav().CardPage(taskB.Ref()) != 0 {
		t.Fatalf("Card B page = %d, want 0 (Front — independent of Card A!)", reg.Nav().CardPage(taskB.Ref()))
	}

	// Verify Card A keeps its constant anchor title on Back 2/2 and shows back-face details,
	// while Card B still shows Front 1/2!
	flippedOut := renderPlain(screen)
	for _, want := range []string{"Anchor Card Alpha", "Back 2/2", "/tmp/alpha-dir"} {
		if !strings.Contains(flippedOut, want) {
			t.Errorf("flipped cards output missing %q:\n%s", want, flippedOut)
		}
	}

	// Flipping Card A again wraps cleanly back to Front (0).
	screen = prototypeKey(t, proto, screen, "f", "")
	reg, _ = screen.Top().Page().FocusedRegion()
	if reg.Nav().CardPage(taskA.Ref()) != 0 {
		t.Fatalf("Card A did not wrap back to Front (0), got %d", reg.Nav().CardPage(taskA.Ref()))
	}

	// Expand ONLY Card A inline via E -> card.toggleExpand: unfolds ALL properties of Card A while Card B stays compact!
	screen = prototypeKey(t, proto, screen, "E", "")
	reg, _ = screen.Top().Page().FocusedRegion()
	if !reg.Nav().CardExpanded(taskA.Ref()) || reg.Nav().CardExpanded(taskB.Ref()) {
		t.Fatalf("expand state = A:%v B:%v, want true/false", reg.Nav().CardExpanded(taskA.Ref()), reg.Nav().CardExpanded(taskB.Ref()))
	}
	expandedTree := proto.UI().Project(screen)
	cardAChildren, cardBChildren := -1, -1
	for _, n := range expandedTree.Nodes() {
		if n.Kind == "card" && n.Ref != nil {
			if n.Ref.ID == taskA.Ref().ID {
				cardAChildren = len(n.Children)
			} else if n.Ref.ID == taskB.Ref().ID {
				cardBChildren = len(n.Children)
			}
		}
	}
	if cardAChildren < 0 || cardBChildren < 0 {
		t.Fatalf("could not locate both cards in projected tree")
	}
	if cardAChildren < len(taskA.DetailFields()) {
		t.Errorf("expanded Card A has %d rows, want all %d properties", cardAChildren, len(taskA.DetailFields()))
	}
	if cardBChildren >= cardAChildren {
		t.Errorf("Card B should stay compact (%d rows) while Card A is expanded (%d rows)", cardBChildren, cardAChildren)
	}

	// Collapse Card A back to its crisp 3-line height.
	screen = prototypeKey(t, proto, screen, "E", "")
	reg, _ = screen.Top().Page().FocusedRegion()
	if reg.Nav().CardExpanded(taskA.Ref()) {
		t.Fatalf("Card A did not collapse on second E")
	}

	// Opt-out setting cards.paged=false hides page indicators.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "cards.paged"}), "value", false)
	noPageOut := renderPlain(screen)
	if strings.Contains(noPageOut, "Front 1/2") || strings.Contains(noPageOut, "Back 2/2") {
		t.Fatalf("cards.paged=false still rendered page indicators:\n%s", noPageOut)
	}
}

func TestAllCardStylesThroughConfiguredPrototype(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	for i := range 3 {
		if _, err := proto.Records().Create("task", values.Map{
			"title":       fmt.Sprintf("Task %d", i+1),
			"description": fmt.Sprintf("Work item %d summary", i+1),
			"workStatus":  "in_progress",
			"priority":    "high",
		}); err != nil {
			t.Fatal(err)
		}
	}
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "index.view"}), "value", "cards")
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	styleSetting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "cards.style"})

	for _, style := range []string{"bordered", "joined", "stacked-bg", "borderless", "divider"} {
		mustSet(t, styleSetting, "value", style)
		tree := proto.UI().Project(screen)
		frame, err := proto.Rendering().Paint(tree, values.RenderTarget{
			Surface: values.SurfaceTerminal,
			Size:    values.Size{Width: 110, Height: 46},
		})
		if err != nil {
			t.Fatalf("style %s: Paint error: %v", style, err)
		}
		plain := rendering.StripEscapes(frame.String())
		for _, want := range []string{"Task 1", "Work item 1 summary", "Task 2", "Task 3"} {
			if !strings.Contains(plain, want) {
				t.Errorf("style %s missing %q:\n%s", style, want, plain)
			}
		}
		if style == "joined" && !strings.Contains(plain, "┣") && !strings.Contains(plain, "├") {
			t.Errorf("style joined missing shared seam:\n%s", plain)
		}
		if style == "stacked-bg" {
			// Verify the cards region itself draws zero box corners (the sibling Detail panel has its own frame).
			var cardID string
			for _, n := range tree.Nodes() {
				if n.Kind == "card" {
					cardID = n.ID
					break
				}
			}
			rect, ok := frame.Layout().RectOf(cardID)
			if !ok {
				t.Fatalf("style stacked-bg: missing layout rect for card %q", cardID)
			}
			lines := frame.Lines()
			for y := rect.Y; y < rect.Y+rect.H && y < len(lines); y++ {
				rowPlain := rendering.StripEscapes(lines[y])
				runes := []rune(rowPlain)
				if rect.X < len(runes) {
					end := min(len(runes), rect.X+rect.W)
					seg := string(runes[rect.X:end])
					if strings.ContainsAny(seg, "╭╮╰╯┌┐└┘├┤") {
						t.Errorf("style stacked-bg drew box border inside card rect: %q", seg)
					}
				}
			}
		}
	}
}

func TestShowDossierAlignedToggleBadgeGridAndZeroHiddenProps(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	task, err := proto.Records().Create("task", values.Map{
		"title":       "Aligned Show Record",
		"description": "Verify dossier layout and uniform toggle badges",
		"workStatus":  "in_progress",
		"priority":    "high",
		"forAgent":    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := task.Ref()
	page, err := proto.UI().Open(values.Route{View: "show", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	tree := proto.UI().Project(screen)

	var toggleWidths []int
	seenFields := map[string]bool{}
	for _, n := range tree.Nodes() {
		if fname, ok := n.Facts["field"].(string); ok {
			seenFields[fname] = true
			if n.Facts["toggle"] == true {
				text, _ := n.Props["text"].(string)
				trimmed := strings.TrimSpace(text)
				if !strings.HasPrefix(trimmed, "● ") && !strings.HasPrefix(trimmed, "○ ") {
					t.Errorf("toggle %s lacks consistent ●/○ glyph: %q", fname, text)
				}
				toggleWidths = append(toggleWidths, n.Box.FixedW)
			}
		}
	}
	if len(toggleWidths) < 2 {
		t.Fatalf("expected >=2 toggle badges, got %d", len(toggleWidths))
	}
	for i := 1; i < len(toggleWidths); i++ {
		if toggleWidths[i] != toggleWidths[0] {
			t.Errorf("toggle badges have ragged widths %v; want uniform grid width %d", toggleWidths, toggleWidths[0])
		}
	}
	// Law 1: every single property on the record must appear in Show!
	for _, f := range task.Fields() {
		if !seenFields[f.Name] {
			t.Errorf("Show dossier omitted property %q", f.Name)
		}
	}
}

func TestEditFormUsesStyledBadgesAndDropdownsWithoutRadios(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	task, err := proto.Records().Create("task", values.Map{
		"title":      "Styled Edit Form Task",
		"workStatus": "in_progress",
		"priority":   "high",
		"forAgent":   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := task.Ref()
	page, err := proto.UI().Open(values.Route{View: "edit", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	tree := proto.UI().Project(screen)

	var formProps map[string]any
	for _, n := range tree.Nodes() {
		if n.Kind == "form" {
			formProps = n.Props
			break
		}
	}
	if formProps == nil {
		t.Fatalf("no KindForm in edit route")
	}
	if formProps["boolStyle"] != "badge" || formProps["enumStyle"] != "value" {
		t.Fatalf("form styles = boolStyle=%v enumStyle=%v, want badge/value", formProps["boolStyle"], formProps["enumStyle"])
	}
	if _, ok := formProps["fieldStyles"]; !ok {
		t.Fatalf("form missing fieldStyles prop")
	}

	frame, err := proto.Rendering().Paint(tree, values.RenderTarget{
		Surface: values.SurfaceText,
		Size:    values.Size{Width: 100, Height: 40},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := frame.String()
	if strings.Contains(out, "(•)") || strings.Contains(out, "( )") {
		t.Fatalf("default Edit form still rendered ugly radio buttons:\n%s", out)
	}
	if !strings.Contains(out, "▾") {
		t.Fatalf("default Edit form missing dropdown ▾ cue:\n%s", out)
	}

	// Opt-out settings restore checkbox and radio controls.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "form.enumStyle"}), "value", "radio")
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "form.boolStyle"}), "value", "checkbox")
	optOutFrame, err := proto.Rendering().Paint(proto.UI().Project(screen), values.RenderTarget{
		Surface: values.SurfaceText,
		Size:    values.Size{Width: 100, Height: 40},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(optOutFrame.String(), "(•)") {
		t.Fatalf("form.enumStyle=radio opt-out did not render radio buttons:\n%s", optOutFrame.String())
	}
}
