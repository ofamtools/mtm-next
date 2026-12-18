package subsystems_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

type promptFeedPaneCtrl struct {
	spawned []subsystems.PaneSpawnRequest
	sent    []promptFeedSent
}

type promptFeedSent struct {
	paneID string
	text   string
	enter  bool
}

func (c *promptFeedPaneCtrl) SpawnPane(_ context.Context, req subsystems.PaneSpawnRequest) (subsystems.PaneSpawnOutcome, error) {
	c.spawned = append(c.spawned, req)
	return subsystems.PaneSpawnOutcome{Prompt: req.Prompt}, nil
}

func (c *promptFeedPaneCtrl) SnapshotPane(_ context.Context, _ string, _ int) (subsystems.PaneSnapshotData, error) {
	return subsystems.PaneSnapshotData{}, nil
}

func (c *promptFeedPaneCtrl) SendPane(_ context.Context, paneID, text string, enter bool) (int, error) {
	c.sent = append(c.sent, promptFeedSent{paneID: paneID, text: text, enter: enter})
	return len(text), nil
}

func (c *promptFeedPaneCtrl) PaneStatus(_ context.Context, _ string) (subsystems.PaneLiveInfo, error) {
	return subsystems.PaneLiveInfo{Live: true}, nil
}

func (c *promptFeedPaneCtrl) ClosePane(_ context.Context, _ string) error { return nil }

type promptFeedClipboard struct {
	text string
}

func (c *promptFeedClipboard) Copy(text string) error { c.text = text; return nil }
func (c *promptFeedClipboard) Read() (string, error)  { return c.text, nil }

func promptFeedPrototype(t *testing.T) (*subsystems.Prototype, *promptFeedPaneCtrl, *promptFeedClipboard, *[]string) {
	t.Helper()
	ctrl := &promptFeedPaneCtrl{}
	clip := &promptFeedClipboard{}
	var shellCalls []string
	runner := shellio.RunnerFunc(func(_ context.Context, req shellio.Request) shellio.Result {
		shellCalls = append(shellCalls, strings.Join(req.Argv, " "))
		return shellio.Result{}
	})
	p := subsystems.NewPrototype(
		openTestStore(t, "prompt-feed"),
		nil,
		subsystems.WithPaneControl(ctrl),
		subsystems.WithClipboardHost(clip),
		subsystems.WithShellRunner(runner),
	)
	return p, ctrl, clip, &shellCalls
}

func openPromptFeed(t *testing.T, p *subsystems.Prototype) values.Screen {
	t.Helper()
	page, err := p.UI().Open(values.Route{View: "prompt_feed"})
	if err != nil {
		t.Fatalf("open prompt_feed: %v", err)
	}
	return p.UI().Mount(page)
}

func promptFeedRegion(t *testing.T, s values.Screen, suffix string) values.Region {
	t.Helper()
	for _, r := range s.Top().Page().Regions() {
		if strings.HasSuffix(r.ID(), "/"+suffix) {
			return r
		}
	}
	t.Fatalf("region %q not found on page %s", suffix, s.Top().Page().Route().View)
	return values.Region{}
}

func TestPromptFeedComposerExplicitInsertMotionsAndSubmit(t *testing.T) {
	p, ctrl, _, _ := promptFeedPrototype(t)
	pane := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Architect Pane", "harness": "claude-fable"})

	// Open via z Q from another page.
	origin := mountPickerOrigin(t, p)
	s := listKeys(t, p, origin, "z", "Q")
	if s.ActiveRoute().View != "prompt_feed" {
		t.Fatalf("z Q opened %q, want prompt_feed", s.ActiveRoute().View)
	}

	composer := promptFeedRegion(t, s, "composer")
	in, ok := composer.Input()
	if !ok {
		t.Fatal("composer TextInput missing")
	}
	if in.Mode() != "prompt-composer" {
		t.Fatalf("initial composer mode = %q, want prompt-composer (explicit insert)", in.Mode())
	}

	// Tabbing away and back must NOT enter insert mode.
	s = listKeys(t, p, s, "tab", "shift+tab")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Mode() != "prompt-composer" || in.Value() != "" {
		t.Fatalf("tabbing altered composer mode=%q value=%q", in.Mode(), in.Value())
	}

	// Press i to enter insert, type two lines, Esc returns to prompt-composer keeping text.
	s = listKeys(t, p, s, "i")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Mode() != "insert" {
		t.Fatalf("i did not enter insert mode: %q", in.Mode())
	}
	s = searchType(t, p, s, "line one")
	s = listKeys(t, p, s, "shift+enter")
	s = searchType(t, p, s, "line two")
	s = listKeys(t, p, s, "esc")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Mode() != "prompt-composer" {
		t.Fatalf("Esc mode = %q, want prompt-composer", in.Mode())
	}
	if in.Value() != "line one\nline two" {
		t.Fatalf("Esc did not keep multiline text: %q", in.Value())
	}

	// Ctrl+[ also exits insert mode keeping text (Vim parity).
	s = listKeys(t, p, s, "A")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Mode() != "insert" {
		t.Fatalf("A did not enter insert mode: %q", in.Mode())
	}
	s = searchType(t, p, s, "!")
	s = listKeys(t, p, s, "ctrl+[")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Mode() != "prompt-composer" {
		t.Fatalf("ctrl+[ mode = %q, want prompt-composer", in.Mode())
	}
	if in.Value() != "line one\nline two!" {
		t.Fatalf("ctrl+[ did not keep text: %q", in.Value())
	}
	// Restore exact "line one\nline two" text via h + x before testing motions/submit.
	s = listKeys(t, p, s, "h", "x")

	// Non-insert navigation from composer: j -> controls, G -> pagination, gg -> composer.
	s = listKeys(t, p, s, "j")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
		t.Fatalf("j from prompt-composer focused %q, want controls", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "k")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/composer") {
		t.Fatalf("k from controls focused %q, want composer", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "G")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/pagination") {
		t.Fatalf("G from prompt-composer focused %q, want pagination", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "g", "g")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/composer") {
		t.Fatalf("gg from pagination focused %q, want composer", s.Top().Page().FocusID())
	}

	// Submit with no targetPane -> spawns a new pane and clears composer text.
	s = listKeys(t, p, s, "enter")
	if len(ctrl.spawned) != 1 || ctrl.spawned[0].Prompt != "line one\nline two" {
		t.Fatalf("spawned = %+v, want 1 spawn with multiline prompt", ctrl.spawned)
	}
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Value() != "" || in.Mode() != "prompt-composer" {
		t.Fatalf("composer not cleared after spawn: mode=%q value=%q", in.Mode(), in.Value())
	}

	// Target an existing pane -> submit sends via pane.send and clears composer.
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "targetPane", "value": pane.Ref().ID})
	s = listKeys(t, p, s, "i")
	s = searchType(t, p, s, "follow up")
	s = listKeys(t, p, s, "esc", "enter")
	if len(ctrl.sent) != 1 || ctrl.sent[0].paneID != pane.Ref().ID || ctrl.sent[0].text != "follow up" || !ctrl.sent[0].enter {
		t.Fatalf("sent = %+v, want pane %s text 'follow up'", ctrl.sent, pane.Ref().ID)
	}
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Value() != "" {
		t.Fatalf("composer not cleared after send: %q", in.Value())
	}
}

func TestPromptFeedFiltersSortingClearAndPagination(t *testing.T) {
	p, _, _, _ := promptFeedPrototype(t)
	paneA := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Architect Pane", "harness": "claude-fable"})
	paneB := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Reviewer Pane", "harness": "codex-sol"})
	tagUrgent := mustCreate(t, p.Records(), "tag", values.Map{"title": "urgent"})

	baseTime := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var taggedTurn values.Record
	for i := 1; i <= 13; i++ {
		paneRef := paneA.Ref()
		harness := "claude-fable"
		status := "done"
		promptText := "Design prompt"
		if i%2 == 0 {
			paneRef = paneB.Ref()
			harness = "codex-sol"
			status = "running"
			promptText = "Review diff"
		}
		if i == 13 {
			promptText = "Unique zebra query prompt"
		}
		ts := baseTime.Add(time.Duration(i) * 24 * time.Hour).Format(time.RFC3339)
		rec := mustCreate(t, p.Records(), data.KindTurn, values.Map{
			"title":      promptText,
			"prompt":     promptText,
			"response":   "Response body",
			"pane":       paneRef,
			"harness":    harness,
			"turnStatus": status,
			"startedAt":  ts,
			"createdAt":  ts,
		})
		if i == 13 {
			taggedTurn = rec
			if _, err := rec.Relate("tag", tagUrgent.Ref()); err != nil {
				t.Fatalf("relate tag: %v", err)
			}
		}
	}

	// Pagination: max 10 items on page 1, 3 items on page 2.
	setSetting(t, p, "promptFeed.viewMode", "turns")
	setSetting(t, p, "promptFeed.fitViewport", false)
	s := openPromptFeed(t, p)

	feed := promptFeedRegion(t, s, "feed")
	if feed.Nav().Items().Len() != 10 || feed.Nav().Items().TotalItems() != 13 || !feed.Nav().HasNextPage() {
		t.Fatalf("page 1 = len %d total %d hasNext %v, want 10/13/true", feed.Nav().Items().Len(), feed.Nav().Items().TotalItems(), feed.Nav().HasNextPage())
	}

	// Pagination bar shows ◀ Prev / Page 1 / 2 / Next ▶ pills.
	pagination := promptFeedRegion(t, s, "pagination")
	pItems := pagination.Nav().Items().Items()
	if len(pItems) != 3 {
		t.Fatalf("pagination pills = %d, want 3 (Prev / Page / Next)", len(pItems))
	}
	if got := pItems[0].Title(); !strings.Contains(got, "◀ Prev") {
		t.Fatalf("pagination pill[0] = %q, want ◀ Prev", got)
	}
	if got := pItems[1].Title(); !strings.Contains(got, "Page 1 / 2") {
		t.Fatalf("pagination pill[1] = %q, want Page 1 / 2", got)
	}
	if got := pItems[2].Title(); !strings.Contains(got, "Next ▶") {
		t.Fatalf("pagination pill[2] = %q, want Next ▶", got)
	}

	// Seamless vertical spill without bottom-to-top wrap (edgeWrap: false).
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/feed")
	firstSel, _ := promptFeedRegion(t, s, "feed").Selected()
	// k at top of feed spills up to controls (skipping empty activeFilters).
	sUp := listKeys(t, p, s, "k")
	if !strings.HasSuffix(sUp.Top().Page().FocusID(), "/controls") {
		t.Fatalf("k at top of feed focused %q, want controls", sUp.Top().Page().FocusID())
	}
	// j back down from controls lands on feed card 0.
	s = listKeys(t, p, sUp, "j")
	if curSel, _ := promptFeedRegion(t, s, "feed").Selected(); curSel.Ref() != firstSel.Ref() {
		t.Fatalf("j from controls landed on %s, want %s", curSel.Ref(), firstSel.Ref())
	}
	// G on multi-page feed jumps to pagination; k from pagination lands on last card of page 1.
	s = listKeys(t, p, s, "G")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/pagination") {
		t.Fatalf("G on multi-page feed focused %q, want pagination", s.Top().Page().FocusID())
	}
	// j on pagination STOPS (never wraps to composer).
	s = listKeys(t, p, s, "j", "down")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/pagination") {
		t.Fatalf("j/down at pagination wrapped to %q, want pagination", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "k")
	lastSel, _ := promptFeedRegion(t, s, "feed").Selected()
	if lastSel.Ref() == firstSel.Ref() {
		t.Fatalf("k from pagination did not move to last card on page 1")
	}
	// j on last card of feed spills cleanly to pagination.
	s = listKeys(t, p, s, "j")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/pagination") {
		t.Fatalf("j at bottom of feed focused %q, want pagination", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "k")

	// Press > (promptFeed.nextPage) for page 2 (lands on FIRST card), < (promptFeed.prevPage) back to page 1 (lands on LAST card).
	s = listKeys(t, p, s, ">")
	feed = promptFeedRegion(t, s, "feed")
	if feed.Nav().Items().Len() != 3 || !feed.Nav().HasPrevPage() {
		t.Fatalf("page 2 = len %d hasPrev %v, want 3/true", feed.Nav().Items().Len(), feed.Nav().HasPrevPage())
	}
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/feed") || feed.Nav().Window().Cursor != 0 {
		t.Fatalf("next page landing: focus=%q cursor=%d, want feed / 0", s.Top().Page().FocusID(), feed.Nav().Window().Cursor)
	}
	if status := promptFeedRegion(t, s, "pagination").Nav().Items().Items()[1].Title(); !strings.Contains(status, "Page 2 / 2") {
		t.Fatalf("page 2 pagination status = %q, want Page 2 / 2", status)
	}
	s = listKeys(t, p, s, "<")
	feed = promptFeedRegion(t, s, "feed")
	if feed.Nav().Items().Len() != 10 {
		t.Fatalf("back to page 1 len = %d, want 10", feed.Nav().Items().Len())
	}
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/feed") || feed.Nav().Window().Cursor != 9 {
		t.Fatalf("prev page landing: focus=%q cursor=%d, want feed / 9 (last card)", s.Top().Page().FocusID(), feed.Nav().Window().Cursor)
	}

	// Tab to pagination bar, select Next ▶, press Enter -> focus moves to first card of page 2.
	s = listKeys(t, p, s, "tab")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/pagination") {
		t.Fatalf("tab from feed focused %q, want pagination", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "l", "l", "enter")
	feed = promptFeedRegion(t, s, "feed")
	if feed.Nav().Items().Len() != 3 {
		t.Fatalf("activatePagination Next ▶ len = %d, want 3 (page 2)", feed.Nav().Items().Len())
	}
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/feed") || feed.Nav().Window().Cursor != 0 {
		t.Fatalf("activatePagination Next ▶ landing: focus=%q cursor=%d, want feed / 0", s.Top().Page().FocusID(), feed.Nav().Window().Cursor)
	}
	// Tab to pagination bar, select ◀ Prev, press Enter -> focus moves to last card of page 1.
	s = listKeys(t, p, s, "tab", "h", "h", "enter")
	feed = promptFeedRegion(t, s, "feed")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/feed") || feed.Nav().Window().Cursor != 9 {
		t.Fatalf("activatePagination ◀ Prev landing: focus=%q cursor=%d, want feed / 9", s.Top().Page().FocusID(), feed.Nav().Window().Cursor)
	}
	// Selecting the middle Page X / Y pill opens input pre-filled with current page ("1") and jumps on submit.
	s = listKeys(t, p, s, "tab", "l", "enter")
	_, inputReg := s.Top().Page().FocusedLeaf()
	if in, ok := inputReg.Input(); !ok || in.Value() != "1" {
		t.Fatalf("middle page pill input = ok:%v value:%q, want true/'1'", ok, in.Value())
	}
	s = listKeys(t, p, s, "backspace")
	s = searchType(t, p, s, "2")
	s = listKeys(t, p, s, "enter")
	feed = promptFeedRegion(t, s, "feed")
	if feed.Nav().Items().Len() != 3 || !strings.HasSuffix(s.Top().Page().FocusID(), "/feed") || feed.Nav().Window().Cursor != 0 {
		t.Fatalf("goToPage 2: len=%d focus=%q cursor=%d, want 3 / feed / 0", feed.Nav().Items().Len(), s.Top().Page().FocusID(), feed.Nav().Window().Cursor)
	}
	s = listKeys(t, p, s, "<")

	// Filter by search.
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "search", "value": "zebra"})
	if items := promptFeedRegion(t, s, "feed").Nav().Items().Items(); len(items) != 1 || items[0].Ref() != taggedTurn.Ref() {
		t.Fatalf("search filter items = %d, want 1 (%s)", len(items), taggedTurn.Ref())
	}

	// Clear filters restores all 13 turns (10 on page 1).
	s = runPromptFeedCmd(t, p, s, "promptFeed.clearFilters", nil)
	if total := promptFeedRegion(t, s, "feed").Nav().Items().TotalItems(); total != 13 {
		t.Fatalf("after clearFilters total = %d, want 13", total)
	}

	// Filter by pane ID and verify pane badge displays pane TITLE ("Architect Pane"), not raw ID.
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "panes", "value": []string{paneA.Ref().ID}})
	if total := promptFeedRegion(t, s, "feed").Nav().Items().TotalItems(); total != 7 {
		t.Fatalf("pane filter total = %d, want 7", total)
	}
	var paneBadgeTitle string
	for _, ctrlRec := range promptFeedRegion(t, s, "controls").Nav().Items().Items() {
		if ctrlRec.Ref().ID == "panes" {
			paneBadgeTitle = ctrlRec.Field("title").DisplayText()
		}
	}
	if !strings.Contains(paneBadgeTitle, "Architect Pane") || strings.Contains(paneBadgeTitle, paneA.Ref().ID) {
		t.Fatalf("pane badge title = %q, want pane title 'Architect Pane' (not raw ID %s)", paneBadgeTitle, paneA.Ref().ID)
	}

	// Filter by tag, harness, status, and date bounds.
	s = runPromptFeedCmd(t, p, s, "promptFeed.clearFilters", nil)
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "tags", "value": []string{tagUrgent.Ref().ID}})
	if total := promptFeedRegion(t, s, "feed").Nav().Items().TotalItems(); total != 1 {
		t.Fatalf("tag filter total = %d, want 1", total)
	}

	s = runPromptFeedCmd(t, p, s, "promptFeed.clearFilters", nil)
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "harnesses", "value": []string{"codex-sol"}})
	if total := promptFeedRegion(t, s, "feed").Nav().Items().TotalItems(); total != 6 {
		t.Fatalf("harness filter total = %d, want 6", total)
	}

	s = runPromptFeedCmd(t, p, s, "promptFeed.clearFilters", nil)
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "statuses", "value": []string{"running"}})
	if total := promptFeedRegion(t, s, "feed").Nav().Items().TotalItems(); total != 6 {
		t.Fatalf("status filter total = %d, want 6", total)
	}

	s = runPromptFeedCmd(t, p, s, "promptFeed.clearFilters", nil)
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "fromDate", "value": "2026-12-22"})
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "toDate", "value": "2026-12-23"})
	if total := promptFeedRegion(t, s, "feed").Nav().Items().TotalItems(); total != 2 {
		t.Fatalf("date range filter total = %d, want 2", total)
	}

	// Sort oldest first.
	s = runPromptFeedCmd(t, p, s, "promptFeed.clearFilters", nil)
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "sort", "value": "createdAt asc"})
	first, ok := promptFeedRegion(t, s, "feed").Nav().Items().First()
	if !ok || first.Ref() == taggedTurn.Ref() {
		t.Fatalf("oldest sort still placed newest turn first: %s", first.Ref())
	}
}

func TestPromptFeedFlipCardOverlayDotsAndTurnActions(t *testing.T) {
	p, ctrl, clip, shellCalls := promptFeedPrototype(t)
	pane := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Builder Pane", "harness": "claude-fable"})
	turn := mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title":      "Build prompt feed",
		"prompt":     "Build the prompt feed page and overlay",
		"response":   "Implemented prompt feed with artifact dots and 70x70 overlay.",
		"pane":       pane.Ref(),
		"harness":    "claude-fable",
		"turnStatus": "done",
	})

	htmlPath := filepath.Join(t.TempDir(), "diagram.html")
	doc := mustCreate(t, p.Records(), data.KindDocument, values.Map{"title": "Audit Report", "body": "# Report", "path": filepath.Join(t.TempDir(), "report.md")})
	linkCtx := mustCreate(t, p.Records(), data.KindContext, values.Map{"title": "PR #145", "contextKind": "url", "value": "https://example.com/pr/145"})
	fileCtx := mustCreate(t, p.Records(), data.KindContext, values.Map{"title": "diagram.html", "contextKind": "file", "value": htmlPath})
	for _, artifact := range []values.Record{doc, linkCtx, fileCtx} {
		if _, err := artifact.Relate(data.RelSpawnedBy, turn.Ref()); err != nil {
			t.Fatalf("relate %s to turn: %v", artifact.Ref(), err)
		}
	}

	s := openPromptFeed(t, p)
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/feed")

	// Space flips card into 70%x70% prompt_card_overlay.
	s = listKeys(t, p, s, "space")
	assertViewLayer(t, s, "prompt_card_overlay", 1)
	if s.Top().Page().OverlayWidthPct() != 70 || s.Top().Page().OverlayHeightPct() != 70 {
		t.Fatalf("overlay size = %dx%d, want 70x70", s.Top().Page().OverlayWidthPct(), s.Top().Page().OverlayHeightPct())
	}
	// prompt_card_overlay has exactly 2 regions: single scrollable webpage (content) + sticky footer.
	overlayRegions := s.Top().Page().Regions()
	if len(overlayRegions) != 2 || !strings.HasSuffix(overlayRegions[0].ID(), "/content") || !strings.HasSuffix(overlayRegions[1].ID(), "/footer") {
		t.Fatalf("prompt_card_overlay regions = %d (%v), want exactly [content, footer]", len(overlayRegions), overlayRegions)
	}
	// Rendered single scrollable webpage includes Prompt + Response + Dots + Properties.
	overlayFrame, err := p.Rendering().Paint(p.UI().Project(s), values.RenderTarget{
		Surface: values.SurfaceText,
		Size:    values.Size{Width: 120, Height: 48},
	})
	if err != nil {
		t.Fatalf("paint prompt_card_overlay: %v", err)
	}
	renderedOverlay := overlayFrame.String()
	for _, want := range []string{
		"Build the prompt feed page and overlay",
		"Implemented prompt feed with artifact dots and 70x70 overlay.",
		"Audit Report",
		"PR #145",
		"Builder Pane",
	} {
		if !strings.Contains(renderedOverlay, want) {
			t.Errorf("prompt_card_overlay rendered view missing %q", want)
		}
	}

	// Esc flips back cleanly to the exact card on prompt_feed.
	back := listKeys(t, p, s, "esc")
	assertViewLayer(t, back, "prompt_feed", 0)
	if sel, ok := promptFeedRegion(t, back, "feed").Selected(); !ok || sel.Ref() != turn.Ref() {
		t.Fatalf("Esc did not restore selected card %s: got %v", turn.Ref(), sel.Ref())
	}

	// v opens terminal_overlay at Z=1 WITHOUT leaving prompt_feed, and Esc returns cleanly.
	termFromFeed := listKeys(t, p, back, "v")
	assertViewLayer(t, termFromFeed, "terminal_overlay", 1)
	if got := termFromFeed.Layers()[0].Page().Route().View; got != "prompt_feed" {
		t.Fatalf("underlying layer 0 = %q, want prompt_feed", got)
	}
	backFromTerm := listKeys(t, p, termFromFeed, "esc")
	assertViewLayer(t, backFromTerm, "prompt_feed", 0)

	// Re-open with f and inspect dots inside the single content region.
	s = listKeys(t, p, back, "f")
	assertViewLayer(t, s, "prompt_card_overlay", 1)
	dotsRegion := promptFeedRegion(t, s, "content")
	if values.Args(dotsRegion.ViewParams()).Bool("dotActive", true) {
		t.Fatalf("initial flip should focus hero/card first (dotActive=false), got true")
	}
	dots := dotsRegion.Nav().Items().Items()
	if len(dots) < 3 {
		t.Fatalf("expected >= 3 dots on turn, got %d", len(dots))
	}
	// Pressing f inside prompt_card_overlay flips back closed to prompt_feed.
	closedByF := listKeys(t, p, s, "f")
	assertViewLayer(t, closedByF, "prompt_feed", 0)
	// First tab enters dot #1 (dotActive=true, cursor=0).
	enteredDot := listKeys(t, p, s, "tab")
	enteredContent := promptFeedRegion(t, enteredDot, "content")
	if !values.Args(enteredContent.ViewParams()).Bool("dotActive", false) || enteredContent.Nav().Window().Cursor != 0 {
		t.Fatalf("first tab in flipped overlay = dotActive:%v cursor:%d, want true / 0",
			values.Args(enteredContent.ViewParams()).Bool("dotActive", false), enteredContent.Nav().Window().Cursor)
	}

	// v from inside prompt_card_overlay opens terminal_overlay at Z=1 over prompt_feed, Esc returns to prompt_feed.
	termFromOverlay := listKeys(t, p, s, "v")
	assertViewLayer(t, termFromOverlay, "terminal_overlay", 1)
	if got := termFromOverlay.Layers()[0].Page().Route().View; got != "prompt_feed" {
		t.Fatalf("underlying layer 0 after overlay v = %q, want prompt_feed", got)
	}
	if returned := listKeys(t, p, termFromOverlay, "esc"); returned.Top().Z() != 0 || returned.ActiveRoute().View != "prompt_feed" {
		t.Fatalf("Esc from terminal_overlay = layer %d view %q, want layer 0 prompt_feed", returned.Top().Z(), returned.ActiveRoute().View)
	}

	// Smooth webpage scrolling: j/k/ctrl+d/G/gg update scrollOffset on content.
	scrolled := listKeys(t, p, s, "j", "j")
	if off := values.Args(promptFeedRegion(t, scrolled, "content").ViewParams()).Int("scrollOffset", 0); off != 4 {
		t.Fatalf("after j,j scrollOffset = %d, want 4", off)
	}
	scrolled = listKeys(t, p, scrolled, "k")
	if off := values.Args(promptFeedRegion(t, scrolled, "content").ViewParams()).Int("scrollOffset", 0); off != 2 {
		t.Fatalf("after k scrollOffset = %d, want 2", off)
	}
	scrolled = listKeys(t, p, scrolled, "G")
	if off := values.Args(promptFeedRegion(t, scrolled, "content").ViewParams()).Int("scrollOffset", 0); off < 1000 {
		t.Fatalf("after G scrollOffset = %d, want bottom clamp", off)
	}
	scrolled = listKeys(t, p, scrolled, "g", "g")
	if off := values.Args(promptFeedRegion(t, scrolled, "content").ViewParams()).Int("scrollOffset", -1); off != 0 {
		t.Fatalf("after gg scrollOffset = %d, want 0", off)
	}

	// Find link dot via tab (1st tab enters dot 0, then linkIdx steps reach linkIdx), test O (openBrowser) and y (copyTarget).
	linkIdx := slices.IndexFunc(dots, func(r values.Record) bool { return r.Field("dotKind").DisplayText() == values.DotKindLink })
	if linkIdx < 0 {
		t.Fatalf("link dot missing from %d dots", len(dots))
	}
	cur := s
	for range linkIdx + 1 {
		cur = listKeys(t, p, cur, "tab")
	}
	cur = listKeys(t, p, cur, "O")
	if !slices.Contains(*shellCalls, "open https://example.com/pr/145") {
		t.Fatalf("O did not open link in browser: calls=%v", *shellCalls)
	}
	cur = listKeys(t, p, cur, "y")
	if clip.text != "https://example.com/pr/145" {
		t.Fatalf("y copied %q, want link URL", clip.text)
	}

	// Find file dot via tab, test R (reveal) and y (copyTarget absolute path).
	fileIdx := slices.IndexFunc(dots, func(r values.Record) bool { return r.Field("dotKind").DisplayText() == values.DotKindFile })
	if fileIdx < 0 {
		t.Fatalf("file dot missing from %d dots", len(dots))
	}
	curFile := s
	for range fileIdx + 1 {
		curFile = listKeys(t, p, curFile, "tab")
	}
	curFile = listKeys(t, p, curFile, "R")
	if !slices.Contains(*shellCalls, "open -R "+htmlPath) {
		t.Fatalf("R did not reveal file in Finder: calls=%v", *shellCalls)
	}
	curFile = listKeys(t, p, curFile, "y")
	if clip.text != htmlPath {
		t.Fatalf("y copied %q, want %q", clip.text, htmlPath)
	}

	// turn.continue (c) inside flipped overlay opens prompt_reply_overlay at Z=2 in insert mode titled "✦ Reply to Builder Pane".
	replyFromOverlay := listKeys(t, p, s, "c")
	assertViewLayer(t, replyFromOverlay, "prompt_reply_overlay", 2)
	replyComposer := promptFeedRegion(t, replyFromOverlay, "composer")
	if got := values.Args(replyComposer.ViewParams()).String("title", ""); got != "✦ Reply to Builder Pane" {
		t.Fatalf("reply overlay title = %q, want %q", got, "✦ Reply to Builder Pane")
	}
	if in, ok := replyComposer.Input(); !ok || in.Mode() != "insert" {
		t.Fatalf("reply overlay did not start in insert mode: ok=%v mode=%q", ok, in.Mode())
	}
	// Esc -> prompt-reply-composer normal keeping text; Esc again -> closes cleanly back to prompt_card_overlay.
	replyDraft := searchType(t, p, replyFromOverlay, "draft line")
	replyNormal := listKeys(t, p, replyDraft, "esc")
	assertViewLayer(t, replyNormal, "prompt_reply_overlay", 2)
	if in, _ := promptFeedRegion(t, replyNormal, "composer").Input(); in.Mode() != "prompt-reply-composer" || in.Value() != "draft line" {
		t.Fatalf("Esc in insert mode: mode=%q value=%q, want prompt-reply-composer / 'draft line'", in.Mode(), in.Value())
	}
	closedReply := listKeys(t, p, replyNormal, "esc")
	assertViewLayer(t, closedReply, "prompt_card_overlay", 1)
	if len(ctrl.sent) != 0 {
		t.Fatalf("Esc close unexpectedly sent: %+v", ctrl.sent)
	}

	// Typing + Enter inside prompt_reply_overlay (via r) sends to pane and pops back to prompt_card_overlay.
	replySent := listKeys(t, p, s, "r")
	assertViewLayer(t, replySent, "prompt_reply_overlay", 2)
	replySent = searchType(t, p, replySent, "follow up from card")
	replySent = listKeys(t, p, replySent, "enter")
	assertViewLayer(t, replySent, "prompt_card_overlay", 1)
	if len(ctrl.sent) != 1 || ctrl.sent[0].paneID != pane.Ref().ID || ctrl.sent[0].text != "follow up from card" || !ctrl.sent[0].enter {
		t.Fatalf("reply overlay enter sent = %+v, want 'follow up from card' to %s", ctrl.sent, pane.Ref().ID)
	}

	// s inside flipped overlay opens prompt_reply_overlay titled "✦ Steer Builder Pane", typing + Enter sends steer instruction.
	steerFromOverlay := listKeys(t, p, s, "s")
	assertViewLayer(t, steerFromOverlay, "prompt_reply_overlay", 2)
	if got := values.Args(promptFeedRegion(t, steerFromOverlay, "composer").ViewParams()).String("title", ""); got != "✦ Steer Builder Pane" {
		t.Fatalf("steer overlay title = %q, want %q", got, "✦ Steer Builder Pane")
	}
	steerFromOverlay = searchType(t, p, steerFromOverlay, "steer from card")
	steerFromOverlay = listKeys(t, p, steerFromOverlay, "enter")
	assertViewLayer(t, steerFromOverlay, "prompt_card_overlay", 1)
	if len(ctrl.sent) != 2 || ctrl.sent[1].paneID != pane.Ref().ID || ctrl.sent[1].text != "steer from card" {
		t.Fatalf("steer overlay enter sent = %+v, want 'steer from card' to %s", ctrl.sent, pane.Ref().ID)
	}

	// Programmatic turn.steer with explicit text sends directly to the turn's pane without opening overlay.
	_ = runPromptFeedCmd(t, p, s, "turn.steer", values.Args{"ref": turn.Ref(), "text": "focus on tests"})
	if len(ctrl.sent) == 0 || ctrl.sent[len(ctrl.sent)-1].paneID != pane.Ref().ID || ctrl.sent[len(ctrl.sent)-1].text != "focus on tests" {
		t.Fatalf("turn.steer sent = %+v, want 'focus on tests' to %s", ctrl.sent, pane.Ref().ID)
	}
}

func runPromptFeedCmd(t *testing.T, p *subsystems.Prototype, s values.Screen, verb string, args values.Args) values.Screen {
	t.Helper()
	next, _ := collectionEvent(t, p, s, values.CommandEvent{Command: values.Command{Verb: verb, Args: args}})
	for _, n := range next.Notifications() {
		if n.Tone == "error" {
			t.Fatalf("%s produced error notification: %+v", verb, n)
		}
	}
	return next
}

func TestPromptFeedSettingsAndStickyFooterOptOut(t *testing.T) {
	p, _, _, _ := promptFeedPrototype(t)
	settings := p.Config().Settings()
	if got := settings.Int("promptFeed.pageSize", -1); got != 10 {
		t.Errorf("promptFeed.pageSize = %d, want 10", got)
	}
	if got := settings.Int("promptFeed.cardMaxWidth", -1); got != 88 {
		t.Errorf("promptFeed.cardMaxWidth = %d, want 88", got)
	}
	if got := settings.Int("promptFeed.cardGap", -1); got != 2 {
		t.Errorf("promptFeed.cardGap = %d, want 2", got)
	}
	if got := settings.Int("promptFeed.composerHeight", -1); got != 5 {
		t.Errorf("promptFeed.composerHeight = %d, want 5", got)
	}
	if got := settings.Bool("promptFeed.showFooter", false); !got {
		t.Errorf("promptFeed.showFooter = %v, want true", got)
	}
	if got := settings.Int("promptFeed.skeletonCards", -1); got != 3 {
		t.Errorf("promptFeed.skeletonCards = %d, want 3", got)
	}
	if got := settings.Bool("promptFeed.fitViewport", false); !got {
		t.Errorf("promptFeed.fitViewport = %v, want true", got)
	}
	if got := settings.String("promptFeed.cardColorBy", ""); got != "pane" {
		t.Errorf("promptFeed.cardColorBy = %q, want pane", got)
	}
	if got := settings.String("promptFeed.viewMode", ""); got != "panes" {
		t.Errorf("promptFeed.viewMode = %q, want panes", got)
	}

	for _, enabled := range []bool{true, false} {
		setSetting(t, p, "promptFeed.showFooter", enabled)
		s := openPromptFeed(t, p)
		var foundFooter bool
		var footerEnabled any
		for _, node := range p.UI().Project(s).Nodes() {
			if node.Facts["stickyFooter"] == true {
				foundFooter = true
				footerEnabled = node.Facts["enabled"]
			}
		}
		if !foundFooter || footerEnabled != enabled {
			t.Fatalf("promptFeed.showFooter=%v -> found=%v enabled=%v", enabled, foundFooter, footerEnabled)
		}
	}
}

func TestPromptFeedSeamlessVerticalSpillAndTopBottom(t *testing.T) {
	p, _, _, _ := promptFeedPrototype(t)
	pane := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Spill Pane", "harness": "claude-fable"})
	tag := mustCreate(t, p.Records(), "tag", values.Map{"title": "backend"})
	baseTime := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	var turns []values.Record
	for i := 1; i <= 12; i++ {
		ts := baseTime.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		rec := mustCreate(t, p.Records(), data.KindTurn, values.Map{
			"title":      "Turn " + string(rune('A'+i-1)),
			"prompt":     "Prompt",
			"response":   "Response",
			"pane":       pane.Ref(),
			"harness":    "claude-fable",
			"turnStatus": "done",
			"createdAt":  ts,
		})
		if i <= 3 {
			if _, err := rec.Relate("tag", tag.Ref()); err != nil {
				t.Fatalf("relate tag: %v", err)
			}
		}
		turns = append(turns, rec)
	}

	setSetting(t, p, "promptFeed.viewMode", "turns")
	setSetting(t, p, "promptFeed.fitViewport", false)
	s := openPromptFeed(t, p)

	// Starts on composer. k at line 0 STOPS (never wraps to pagination).
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/composer") {
		t.Fatalf("initial focus = %q, want composer", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "k", "up")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/composer") {
		t.Fatalf("k/up on empty composer wrapped to %q", s.Top().Page().FocusID())
	}

	// Multiline composer in non-insert mode: j moves straight down to controls (no trapping inside text lines).
	s = listKeys(t, p, s, "i")
	s = searchType(t, p, s, "first")
	s = listKeys(t, p, s, "shift+enter")
	s = searchType(t, p, s, "second")
	s = listKeys(t, p, s, "esc")
	s = listKeys(t, p, s, "j")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
		t.Fatalf("j from prompt-composer focused %q, want controls", s.Top().Page().FocusID())
	}

	// Step visually down through all wrapped rows of controls (1..4 presses depending on viewport width) until spilling to feed card 0.
	stepDownOutOfControls := func(sc values.Screen, wantSuffix string) values.Screen {
		t.Helper()
		for range 6 {
			sc = listKeys(t, p, sc, "j")
			if strings.HasSuffix(sc.Top().Page().FocusID(), wantSuffix) {
				return sc
			}
			if !strings.HasSuffix(sc.Top().Page().FocusID(), "/controls") {
				t.Fatalf("j from controls unexpectedly focused %q, want %s", sc.Top().Page().FocusID(), wantSuffix)
			}
		}
		t.Fatalf("j never spilled out of controls to %s (stuck at %q)", wantSuffix, sc.Top().Page().FocusID())
		return sc
	}
	stepUpOutOfControls := func(sc values.Screen, wantSuffix string) values.Screen {
		t.Helper()
		for range 6 {
			sc = listKeys(t, p, sc, "k")
			if strings.HasSuffix(sc.Top().Page().FocusID(), wantSuffix) {
				return sc
			}
			if !strings.HasSuffix(sc.Top().Page().FocusID(), "/controls") {
				t.Fatalf("k from controls unexpectedly focused %q, want %s", sc.Top().Page().FocusID(), wantSuffix)
			}
		}
		t.Fatalf("k never spilled out of controls to %s (stuck at %q)", wantSuffix, sc.Top().Page().FocusID())
		return sc
	}

	s = listKeys(t, p, s, "j")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
		t.Fatalf("first j from controls row 1 should move visually to next controls row, got %q", s.Top().Page().FocusID())
	}
	s = stepDownOutOfControls(s, "/feed")
	firstCard, _ := promptFeedRegion(t, s, "feed").Selected()
	if firstCard.Ref() != turns[len(turns)-1].Ref() {
		t.Fatalf("feed card 0 = %s, want newest %s", firstCard.Ref(), turns[len(turns)-1].Ref())
	}

	// G from controls on multi-page feed jumps to pagination; gg from pagination jumps to composer.
	s = listKeys(t, p, s, "k") // back to controls (bottom row)
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
		t.Fatalf("k from card 0 focused %q, want controls", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "G")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/pagination") {
		t.Fatalf("G from controls focused %q, want pagination", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "j", "down")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/pagination") {
		t.Fatalf("j on pagination wrapped to %q", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "g", "g")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/composer") {
		t.Fatalf("gg from pagination focused %q, want composer", s.Top().Page().FocusID())
	}

	// With active tag filter + showActiveFilterStrip enabled: full chain composer -> controls (visual rows) -> activeFilters -> feed -> pagination and back!
	setSetting(t, p, "promptFeed.showActiveFilterStrip", true)
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "tags", "value": []string{tag.Ref().ID}})
	s = listKeys(t, p, s, "g", "g") // ensure on composer
	s = listKeys(t, p, s, "j")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
		t.Fatalf("spill to controls failed: %q", s.Top().Page().FocusID())
	}
	s = stepDownOutOfControls(s, "/activeFilters")
	s = listKeys(t, p, s, "j")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/feed") {
		t.Fatalf("j from activeFilters focused %q, want feed", s.Top().Page().FocusID())
	}
	feedItems := promptFeedRegion(t, s, "feed").Nav().Items().Items()
	if len(feedItems) != 3 {
		t.Fatalf("filtered feed len = %d, want 3", len(feedItems))
	}
	// Step down through all 3 cards, then one more j spills to pagination.
	s = listKeys(t, p, s, "j", "j", "j")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/pagination") {
		t.Fatalf("j past last card focused %q, want pagination", s.Top().Page().FocusID())
	}
	// k from pagination lands on LAST card of feed.
	s = listKeys(t, p, s, "k")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/feed") {
		t.Fatalf("k from pagination focused %q, want feed", s.Top().Page().FocusID())
	}
	if sel, _ := promptFeedRegion(t, s, "feed").Selected(); sel.Ref() != feedItems[2].Ref() {
		t.Fatalf("k from pagination selected %s, want last card %s", sel.Ref(), feedItems[2].Ref())
	}
	// Walk back up: card 2 -> 1 -> 0 -> activeFilters -> controls -> composer -> stop.
	s = listKeys(t, p, s, "k", "k", "k")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/activeFilters") {
		t.Fatalf("k from card 0 with active filter focused %q, want activeFilters", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "k")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
		t.Fatalf("k from activeFilters focused %q, want controls", s.Top().Page().FocusID())
	}
	// Walk visually up through controls rows -> composer.
	s = stepUpOutOfControls(s, "/composer")
	// G from composer jumps straight to pagination.
	s = listKeys(t, p, s, "G")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/pagination") {
		t.Fatalf("G from composer focused %q, want pagination", s.Top().Page().FocusID())
	}

	// Verify 2D spatial layout-based X-axis matching across painted controls rows.
	s = listKeys(t, p, s, "g", "g")
	s, _, _, err := p.Step(s, values.KeyEvent{Key: "j"}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 48}})
	if err != nil {
		t.Fatalf("paint + step to controls: %v", err)
	}
	// Move to rightmost CLI badge (agentProfile) on row 1, then press j -> lands on closest X-axis chip on row 2 (not index 0 of row 2!).
	s, _, _, _ = p.Step(s, values.KeyEvent{Key: "l"}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 48}})
	s, _, _, _ = p.Step(s, values.KeyEvent{Key: "l"}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 48}})
	row1Sel, _ := promptFeedRegion(t, s, "controls").Selected()
	s, _, _, _ = p.Step(s, values.KeyEvent{Key: "j"}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 48}})
	row2Sel, _ := promptFeedRegion(t, s, "controls").Selected()
	if row2Sel.Field("rowGroup").DisplayText() != "filter" || row2Sel.Ref().ID == "viewMode" || row2Sel.Ref().ID == "search" {
		t.Fatalf("2D spatial j from right-side CLI badge %q landed on %q (group=%q), expected a right-side filter badge (not leftmost 'viewMode'/'search')",
			row1Sel.Ref().ID, row2Sel.Ref().ID, row2Sel.Field("rowGroup").DisplayText())
	}
}

func TestPromptFeedActiveFilterBadgesAndRemoval(t *testing.T) {
	p, _, _, _ := promptFeedPrototype(t)
	pane := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Alpha Pane", "harness": "claude-fable"})
	task := mustCreate(t, p.Records(), data.KindTask, values.Map{"title": "Ship Feed"})
	tagA := mustCreate(t, p.Records(), "tag", values.Map{"title": "urgent"})
	tagB := mustCreate(t, p.Records(), "tag", values.Map{"title": "ui"})
	turn := mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title": "Tagged turn", "prompt": "Work on feed", "response": "Done",
		"pane": pane.Ref(), "harness": "claude-fable", "turnStatus": "done",
	})
	_, _ = turn.Relate("tag", tagA.Ref())
	_, _ = turn.Relate("tag", tagB.Ref())
	_, _ = turn.Relate("task", task.Ref())

	s := openPromptFeed(t, p)

	// Default sort ("createdAt desc"), targetPane, and CLI settings emit ZERO active filter badges.
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "harness", "value": "claude-fable"})
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "reasoningLevel", "value": "high"})
	af := promptFeedRegion(t, s, "activeFilters")
	if af.Nav().Items().Len() != 0 || !af.Collapsed() {
		t.Fatalf("defaults/CLI settings emitted activeFilters len=%d collapsed=%v, want 0/true", af.Nav().Items().Len(), af.Collapsed())
	}

	// By default (promptFeed.showActiveFilterStrip == false), the separate strip stays hidden
	// and active filter selector pills themselves highlight with active=true and tone="accent".
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "panes", "value": []string{pane.Ref().ID}})
	if afDefault := promptFeedRegion(t, s, "activeFilters"); !afDefault.Collapsed() {
		t.Fatalf("activeFilters should stay collapsed by default when showActiveFilterStrip is false")
	}
	var paneCtrl values.Record
	for _, rec := range promptFeedRegion(t, s, "controls").Nav().Items().Items() {
		if rec.Ref().ID == "panes" {
			paneCtrl = rec
			break
		}
	}
	if active, _ := paneCtrl.Field("active").AsBool(); !active || paneCtrl.Field("tone").DisplayText() != "accent" {
		t.Fatalf("active pane selector pill = active:%v tone:%q, want true/'accent'", active, paneCtrl.Field("tone").DisplayText())
	}

	// Enabling promptFeed.showActiveFilterStrip shows the optional removable strip below controls.
	setSetting(t, p, "promptFeed.showActiveFilterStrip", true)
	// Apply 1 pane + 1 task + 2 tags -> 4 separate removable badges.
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "tasks", "value": []string{task.Ref().ID}})
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "tags", "value": []string{tagA.Ref().ID, tagB.Ref().ID}})
	af = promptFeedRegion(t, s, "activeFilters")
	if af.Collapsed() || af.Nav().Items().Len() != 4 {
		t.Fatalf("activeFilters collapsed=%v len=%d, want false/4", af.Collapsed(), af.Nav().Items().Len())
	}
	titles := make([]string, 0, 4)
	for _, rec := range af.Nav().Items().Items() {
		titles = append(titles, rec.Title())
	}
	for _, want := range []string{"✕ ◫ Alpha Pane", "✕ ☑ Ship Feed", "✕ # urgent", "✕ # ui"} {
		if !slices.Contains(titles, want) {
			t.Errorf("activeFilters titles = %v, missing %q", titles, want)
		}
	}

	// Verify controls height dynamically accommodates wrapped filter rows + 1 blank line before activeFilters + 1 blank line before feed.
	s, _, _, err := p.Step(s, values.LayoutEvent{}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 48}})
	if err != nil {
		t.Fatalf("layout with activeFilters: %v", err)
	}
	prefix := values.LayerNodePrefix(0) + s.Top().Page().Route().Key() + "/"
	ctrlRect, okC := s.Layout().RectOf(prefix + "controls")
	afRect, okA := s.Layout().RectOf(prefix + "activeFilters")
	feedRect, okF := s.Layout().RectOf(prefix + "feed")
	if !okC || !okA || !okF {
		t.Fatalf("missing layout rects: controls=%v activeFilters=%v feed=%v", okC, okA, okF)
	}
	if afRect.Y < ctrlRect.Y+ctrlRect.H {
		t.Fatalf("activeFilters (Y=%d) overlaps controls (Y=%d H=%d)", afRect.Y, ctrlRect.Y, ctrlRect.H)
	}
	if feedRect.Y < afRect.Y+afRect.H {
		t.Fatalf("feed (Y=%d) overlaps activeFilters (Y=%d H=%d)", feedRect.Y, afRect.Y, afRect.H)
	}
	if ctrlRect.H < 4 || afRect.H < 2 {
		t.Fatalf("expected controls H>=4 (wrapped rows + 1 blank line) and activeFilters H>=2 (rows + 1 blank line), got ctrl=%+v af=%+v", ctrlRect, afRect)
	}

	// Focus activeFilters, navigate to tagA (index 2), press Space -> removes ONLY tagA!
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/activeFilters")
	s = listKeys(t, p, s, "l", "l", "space")
	remainingTags := values.Args(s.ActiveRoute().Params).Strings("tags")
	if !slices.Equal(remainingTags, []string{tagB.Ref().ID}) {
		t.Fatalf("after Space on tagA, tags = %v, want [%s]", remainingTags, tagB.Ref().ID)
	}
	if len(values.Args(s.ActiveRoute().Params).Strings("panes")) != 1 || len(values.Args(s.ActiveRoute().Params).Strings("tasks")) != 1 {
		t.Fatalf("removing tagA unexpectedly removed pane or task filter: %+v", s.ActiveRoute().Params)
	}
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/activeFilters") {
		t.Fatalf("focus after partial removal = %q, want activeFilters", s.Top().Page().FocusID())
	}

	// Remove remaining 3 badges -> activeFilters collapses and focus moves cleanly to feed!
	s = listKeys(t, p, s, "space", "space", "space")
	af = promptFeedRegion(t, s, "activeFilters")
	if !af.Collapsed() || af.Nav().Items().Len() != 0 {
		t.Fatalf("after removing all badges: collapsed=%v len=%d, want true/0", af.Collapsed(), af.Nav().Items().Len())
	}
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/feed") {
		t.Fatalf("focus after clearing last badge = %q, want feed", s.Top().Page().FocusID())
	}

	// Non-default sort emits a badge, and Space resets sort back to "createdAt desc".
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "sort", "value": "createdAt asc"})
	af = promptFeedRegion(t, s, "activeFilters")
	if af.Nav().Items().Len() != 1 || af.Nav().Items().Items()[0].Title() != "✕ ↕ Oldest" {
		t.Fatalf("non-default sort badges = %v, want [✕ ↕ Oldest]", af.Nav().Items().Items())
	}
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/activeFilters")
	s = listKeys(t, p, s, "space")
	if got := values.Args(s.ActiveRoute().Params).String("sort", ""); got != "createdAt desc" {
		t.Fatalf("sort after badge removal = %q, want createdAt desc", got)
	}
}

func TestPromptFeedCLISettingsGroupingTaskFilterAndNoClip(t *testing.T) {
	p, ctrl, _, _ := promptFeedPrototype(t)
	profile := mustCreate(t, p.Records(), data.KindAgentProfile, values.Map{"name": "Architect", "harness": "claude-fable", "model": "opus"})
	taskA := mustCreate(t, p.Records(), data.KindTask, values.Map{"title": "Auth Refactor"})
	taskB := mustCreate(t, p.Records(), data.KindTask, values.Map{"title": "CSS Polish"})
	paneA := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Auth Worker", "harness": "claude-fable", "task": taskA.Ref()})
	paneB := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "CSS Worker", "harness": "codex-sol", "task": taskB.Ref()})
	turnA := mustCreate(t, p.Records(), data.KindTurn, values.Map{"title": "Refactor OAuth", "prompt": "Refactor OAuth", "response": "Done", "pane": paneA.Ref(), "harness": "claude-fable", "turnStatus": "done"})
	_ = mustCreate(t, p.Records(), data.KindTurn, values.Map{"title": "Polish button", "prompt": "Polish button", "response": "Done", "pane": paneB.Ref(), "harness": "codex-sol", "turnStatus": "done"})

	s := openPromptFeed(t, p)

	// Verify CLI settings are adjacent in rowGroup "cli", and filters are in rowGroup "filter".
	controls := promptFeedRegion(t, s, "controls").Nav().Items().Items()
	var cliIDs, filterIDs []string
	for _, rec := range controls {
		switch rec.Field("rowGroup").DisplayText() {
		case "cli":
			cliIDs = append(cliIDs, rec.Ref().ID)
		case "filter":
			filterIDs = append(filterIDs, rec.Ref().ID)
		}
	}
	wantCLI := []string{"targetPane", "model", "agentProfile"}
	if !slices.Equal(cliIDs, wantCLI) {
		t.Fatalf("cli rowGroup = %v, want %v", cliIDs, wantCLI)
	}
	wantFilter := []string{"viewMode", "search", "panes", "tasks", "tags", "harnesses", "statuses", "fromDate", "toDate", "sort"}
	if !slices.Equal(filterIDs, wantFilter) {
		t.Fatalf("filter rowGroup = %v, want %v", filterIDs, wantFilter)
	}

	// Render at 120x48 and 90x48: verify ALL badges (including View, Task, From, To, Newest) are visible with zero clipping!
	for _, width := range []int{120, 90} {
		frame, err := p.Rendering().Paint(p.UI().Project(s), values.RenderTarget{
			Surface: values.SurfaceText,
			Size:    values.Size{Width: width, Height: 48},
		})
		if err != nil {
			t.Fatalf("paint width %d: %v", width, err)
		}
		rendered := frame.String()
		for _, want := range []string{"Target:", "Model:", "Profile:", "View", "Search", "Pane", "Task", "Tag", "Status", "From", "To", "Newest"} {
			if !strings.Contains(rendered, want) {
				t.Errorf("width=%d rendered controls missing %q (clipped!)\n%s", width, want, rendered)
				break
			}
		}
	}

	// Filter by taskA -> matches ONLY turnA (resolved via pane's task).
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "tasks", "value": []string{taskA.Ref().ID}})
	items := promptFeedRegion(t, s, "feed").Nav().Items().Items()
	if len(items) != 1 || items[0].Ref() != turnA.Ref() {
		t.Fatalf("task filter returned %d items (%v), want 1 (%s)", len(items), items, turnA.Ref())
	}

	// Submit with reasoningLevel + agentProfile -> spawns with MTM_REASONING_LEVEL and profile ref!
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "reasoningLevel", "value": "xhigh"})
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "agentProfile", "value": profile.Ref().ID})
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/composer")
	s = listKeys(t, p, s, "i")
	s = searchType(t, p, s, "design system")
	s = listKeys(t, p, s, "esc", "enter")
	if len(ctrl.spawned) != 1 {
		t.Fatalf("spawned = %d, want 1", len(ctrl.spawned))
	}
	if ctrl.spawned[0].Env["MTM_REASONING_LEVEL"] != "xhigh" {
		t.Fatalf("spawn env = %+v, want MTM_REASONING_LEVEL=xhigh", ctrl.spawned[0].Env)
	}
	if ctrl.spawned[0].Harness != "claude-fable" || ctrl.spawned[0].Model != "opus" {
		t.Fatalf("spawn did not inherit profile harness/model: %+v", ctrl.spawned[0])
	}
}

func TestPromptFeedStarCardAndFrontCardDotModeAndActionPicker(t *testing.T) {
	p, _, clip, _ := promptFeedPrototype(t)
	pane := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Dot Worker", "harness": "claude-fable"})
	turnNoDots := mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title": "Plain turn", "prompt": "Plain question", "response": "Plain answer",
		"pane": pane.Ref(), "harness": "claude-fable", "turnStatus": "done",
		"createdAt": "2026-12-15T10:00:00Z",
	})
	turnWithDots := mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title": "Artifact turn", "prompt": "Build report", "response": "Created docs and PR",
		"pane": pane.Ref(), "harness": "claude-fable", "turnStatus": "done",
		"createdAt": "2026-12-15T12:00:00Z",
	})
	doc := mustCreate(t, p.Records(), data.KindDocument, values.Map{"title": "Spec Doc", "body": "# Spec", "path": filepath.Join(t.TempDir(), "spec.md")})
	link := mustCreate(t, p.Records(), data.KindContext, values.Map{"title": "PR #200", "contextKind": "url", "value": "https://example.com/pr/200"})
	_, _ = doc.Relate(data.RelSpawnedBy, turnWithDots.Ref())
	_, _ = link.Relate(data.RelSpawnedBy, turnWithDots.Ref())

	setSetting(t, p, "promptFeed.viewMode", "turns")
	s := openPromptFeed(t, p)
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/feed")

	// * stars and unstars the focused turn card.
	selBefore, _ := promptFeedRegion(t, s, "feed").Selected()
	s = listKeys(t, p, s, "*")
	saved, err := p.Records().Load(turnWithDots.Ref())
	if err != nil || saved.Field("starStatus").DisplayText() != "starred" {
		t.Fatalf("* did not star turn: selBefore=%s want=%s err=%v starStatus=%q notes=%+v", selBefore.Ref(), turnWithDots.Ref(), err, saved.Field("starStatus").DisplayText(), s.Notifications())
	}
	// Flip card and press * inside overlay to toggle back to unstarred.
	s = listKeys(t, p, s, "space", "*")
	saved, err = p.Records().Load(turnWithDots.Ref())
	if err != nil || saved.Field("starStatus").DisplayText() != "unstarred" {
		t.Fatalf("* inside flipped overlay did not toggle starStatus: err=%v starStatus=%q", err, saved.Field("starStatus").DisplayText())
	}
	// . inside flipped overlay opens dot action picker.
	pickedOverlay := listKeys(t, p, s, ".")
	if pickedOverlay.Top().Z() < 2 || pickedOverlay.Top().Page().Route().View != "modal.picker" {
		t.Fatalf(". in overlay opened z=%d view=%q, want z>=2 modal.picker", pickedOverlay.Top().Z(), pickedOverlay.Top().Page().Route().View)
	}
	s = listKeys(t, p, s, "esc") // close flipped card back to prompt_feed

	// Front-card dot mode: i enters prompt-feed-dots, l steps to dot 1, . opens dot action picker, Esc exits back to prompt-feed-cards.
	s = listKeys(t, p, s, "i")
	if got := promptFeedRegion(t, s, "feed").LocalMode(); got != "prompt-feed-dots" {
		t.Fatalf("i mode = %q, want prompt-feed-dots", got)
	}
	if got := values.Args(s.ActiveRoute().Params).Int("dotFocusIdx", -1); got != 0 {
		t.Fatalf("initial dotFocusIdx = %d, want 0", got)
	}
	s = listKeys(t, p, s, "l")
	if got := values.Args(s.ActiveRoute().Params).Int("dotFocusIdx", -1); got != 1 {
		t.Fatalf("after l dotFocusIdx = %d, want 1", got)
	}
	// Press . to open dot action picker, find Copy action, press Enter.
	pickerScreen := listKeys(t, p, s, ".")
	assertViewLayer(t, pickerScreen, "modal.picker", 1)
	pickerItems := pickerScreen.Top().Page().Regions()[0].Nav().Items().Items()
	copyIdx := slices.IndexFunc(pickerItems, func(r values.Record) bool {
		return r.Field("command").DisplayText() == "dot.copyTarget"
	})
	if copyIdx < 0 {
		t.Fatalf("dot action picker missing dot.copyTarget: %+v", pickerItems)
	}
	for range copyIdx {
		pickerScreen = listKeys(t, p, pickerScreen, "j")
	}
	afterCopy := listKeys(t, p, pickerScreen, "enter")
	assertViewLayer(t, afterCopy, "prompt_feed", 0)
	if clip.text == "" {
		t.Fatalf("dot action picker Copy did not copy dot target to clipboard")
	}

	// Esc exits dot mode back to prompt-feed-cards on the same card.
	s = listKeys(t, p, afterCopy, "esc")
	if got := promptFeedRegion(t, s, "feed").LocalMode(); got != "prompt-feed-cards" {
		t.Fatalf("esc mode = %q, want prompt-feed-cards", got)
	}
	if got := values.Args(s.ActiveRoute().Params).Int("dotFocusIdx", 0); got != -1 {
		t.Fatalf("after esc dotFocusIdx = %d, want -1", got)
	}
	if sel, _ := promptFeedRegion(t, s, "feed").Selected(); sel.Ref() != turnWithDots.Ref() {
		t.Fatalf("esc changed selected card to %s, want %s", sel.Ref(), turnWithDots.Ref())
	}

	// On turn with 0 dots, i stays in prompt-feed-cards and shows toast.
	s = listKeys(t, p, s, "j")
	if sel, _ := promptFeedRegion(t, s, "feed").Selected(); sel.Ref() != turnNoDots.Ref() {
		t.Fatalf("expected turnNoDots selected, got %s", sel.Ref())
	}
	s = listKeys(t, p, s, "i")
	if got := promptFeedRegion(t, s, "feed").LocalMode(); got != "prompt-feed-cards" {
		t.Fatalf("i on dotless turn changed mode to %q", got)
	}
}

func TestPromptFeedAsyncLoadMountsComposerAndAllowsTyping(t *testing.T) {
	store := openTestStore(t, "prompt-feed-async")
	p := subsystems.NewPrototype(store, nil, subsystems.WithAsyncHost())
	shell, err := p.UI().OpenShell(values.Route{View: "prompt_feed"})
	if err != nil {
		t.Fatalf("OpenShell prompt_feed: %v", err)
	}
	s := p.UI().Mount(shell)
	// Composer must ALREADY be mounted on the async shell before cards finish loading!
	if in, ok := promptFeedRegion(t, s, "composer").Input(); !ok || in.Mode() != "prompt-composer" {
		t.Fatalf("composer not mounted on OpenShell: ok=%v mode=%q", ok, in.Mode())
	}
	// Complete async page load with a real token just like cmd/mtm-next.
	s = p.UI().Mount(shell.StartLoad(42))
	loaded, err := p.LoadPage(context.Background(), shell.Route(), false)
	if err != nil {
		t.Fatalf("LoadPage prompt_feed: %v", err)
	}
	s, _, _, err = p.Step(s, values.PageLoadedEvent{
		RouteKey: shell.Route().Key(),
		Token:    42,
		Page:     loaded,
	}, values.RenderTarget{Surface: "terminal", Size: values.Size{Width: 120, Height: 48}})
	if err != nil {
		t.Fatalf("Step PageLoadedEvent: %v", err)
	}
	in, ok := promptFeedRegion(t, s, "composer").Input()
	if !ok {
		t.Fatalf("composer TextInput was not preserved after async PageLoadedEvent (nil input bug)")
	}
	if in.Mode() != "prompt-composer" {
		t.Fatalf("composer mode after async load = %q, want prompt-composer", in.Mode())
	}
	// Press i, type text, press ctrl+[ -> stays in prompt-composer keeping text.
	s = listKeys(t, p, s, "i")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Mode() != "insert" {
		t.Fatalf("pressing i after async load did not enter insert mode: %q", in.Mode())
	}
	s = searchType(t, p, s, "hello async prompt")
	s = listKeys(t, p, s, "ctrl+[")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Mode() != "prompt-composer" || in.Value() != "hello async prompt" {
		t.Fatalf("after typing + ctrl+[: mode=%q value=%q", in.Mode(), in.Value())
	}
}

func TestPromptFeedPanesModeMultiSelectAndMultilineReplyOverlay(t *testing.T) {
	p, ctrl, _, _ := promptFeedPrototype(t)
	paneAlpha := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Alpha Pane", "harness": "claude-fable"})
	paneBeta := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Beta Pane", "harness": "codex-sol"})
	paneGamma := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Gamma Pane", "harness": "claude-opus"})

	baseTime := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	seedTurn := func(pane values.Record, harness, title string, offsetHours int) values.Record {
		ts := baseTime.Add(time.Duration(offsetHours) * time.Hour).Format(time.RFC3339)
		return mustCreate(t, p.Records(), data.KindTurn, values.Map{
			"title":      title,
			"prompt":     title,
			"response":   "Response for " + title,
			"pane":       pane.Ref(),
			"harness":    harness,
			"turnStatus": "done",
			"createdAt":  ts,
		})
	}

	_ = seedTurn(paneAlpha, "claude-fable", "Alpha old", 1)
	alphaNewest := seedTurn(paneAlpha, "claude-fable", "Alpha newest", 4)
	_ = seedTurn(paneBeta, "codex-sol", "Beta old", 2)
	betaNewest := seedTurn(paneBeta, "codex-sol", "Beta newest", 5)
	_ = seedTurn(paneGamma, "claude-opus", "Gamma old", 3)
	gammaNewest := seedTurn(paneGamma, "claude-opus", "Gamma newest", 6)

	setSetting(t, p, "promptFeed.fitViewport", false)
	s := openPromptFeed(t, p)

	// 1. Default promptFeed.viewMode is "panes" -> 3 panes with 2 turns each render as exactly 3 cards (newest per pane) and "3 panes" pagination.
	feedItems := promptFeedRegion(t, s, "feed").Nav().Items().Items()
	if len(feedItems) != 3 {
		t.Fatalf("default panes mode len = %d, want 3 (1 card per pane)", len(feedItems))
	}
	wantRefs := []values.Ref{gammaNewest.Ref(), betaNewest.Ref(), alphaNewest.Ref()}
	gotRefs := []values.Ref{feedItems[0].Ref(), feedItems[1].Ref(), feedItems[2].Ref()}
	if !slices.Equal(gotRefs, wantRefs) {
		t.Fatalf("panes mode cards = %v, want newest per pane %v", gotRefs, wantRefs)
	}
	if status := promptFeedRegion(t, s, "pagination").Nav().Items().Items()[1].Title(); !strings.Contains(status, "3 panes") {
		t.Fatalf("panes mode pagination status = %q, want '3 panes'", status)
	}

	// 2. Selecting 2 panes in panes multi-select filter shows BOTH selected panes simultaneously (2 cards, 2 removable active filter badges) and hides the 3rd.
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "panes", "value": []string{paneAlpha.Ref().ID, paneBeta.Ref().ID}})
	filtered := promptFeedRegion(t, s, "feed").Nav().Items().Items()
	if len(filtered) != 2 {
		t.Fatalf("multi-pane filter len = %d, want 2", len(filtered))
	}
	filteredRefs := []values.Ref{filtered[0].Ref(), filtered[1].Ref()}
	if !slices.Contains(filteredRefs, alphaNewest.Ref()) || !slices.Contains(filteredRefs, betaNewest.Ref()) || slices.Contains(filteredRefs, gammaNewest.Ref()) {
		t.Fatalf("multi-pane filter cards = %v, want Alpha+Beta without Gamma", filteredRefs)
	}
	// By default, activeFilters strip stays hidden and the Pane selector pill highlights in accent tone with both pane names.
	if af := promptFeedRegion(t, s, "activeFilters"); !af.Collapsed() {
		t.Fatalf("activeFilters should stay collapsed by default")
	}
	var panePill values.Record
	for _, rec := range promptFeedRegion(t, s, "controls").Nav().Items().Items() {
		if rec.Ref().ID == "panes" {
			panePill = rec
			break
		}
	}
	if active, _ := panePill.Field("active").AsBool(); !active || panePill.Field("tone").DisplayText() != "accent" ||
		!strings.Contains(panePill.Title(), "Alpha Pane") || !strings.Contains(panePill.Title(), "Beta Pane") {
		t.Fatalf("multi-pane selector pill = active:%v tone:%q title:%q, want active accent with Alpha Pane & Beta Pane",
			active, panePill.Field("tone").DisplayText(), panePill.Title())
	}
	// Clear filters restores all 3 panes (and preserves viewMode).
	s = runPromptFeedCmd(t, p, s, "promptFeed.clearFilters", nil)
	if got := promptFeedRegion(t, s, "feed").Nav().Items().Len(); got != 3 {
		t.Fatalf("after clearFilters len = %d, want 3 panes", got)
	}

	// 3. Pressing M toggles to "turns" mode showing all 6 turns, and M again toggles back to "panes".
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/feed")
	s = listKeys(t, p, s, "M")
	if got := promptFeedRegion(t, s, "feed").Nav().Items().TotalItems(); got != 6 {
		t.Fatalf("after M (turns mode) total = %d, want 6", got)
	}
	if status := promptFeedRegion(t, s, "pagination").Nav().Items().Items()[1].Title(); !strings.Contains(status, "6 turns") {
		t.Fatalf("turns mode pagination status = %q, want '6 turns'", status)
	}
	s = listKeys(t, p, s, "M")
	if got := promptFeedRegion(t, s, "feed").Nav().Items().TotalItems(); got != 3 {
		t.Fatalf("after second M (panes mode) total = %d, want 3", got)
	}
	if status := promptFeedRegion(t, s, "pagination").Nav().Items().Items()[1].Title(); !strings.Contains(status, "3 panes") {
		t.Fatalf("toggled back panes pagination status = %q, want '3 panes'", status)
	}

	// 4. Pressing r and s on a card opens prompt_reply_overlay (5-line primitive.input, titled "✦ Reply to ..." / "✦ Steer ...", starts in insert mode),
	//    typing multiline text + pressing Enter sends to the pane via stepPaneSend and pops the overlay.
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/feed")
	replyScreen := listKeys(t, p, s, "r")
	assertViewLayer(t, replyScreen, "prompt_reply_overlay", 1)
	composer := promptFeedRegion(t, replyScreen, "composer")
	vp := values.Args(composer.ViewParams())
	if got := vp.String("title", ""); got != "✦ Reply to Gamma Pane" {
		t.Fatalf("reply overlay title = %q, want %q", got, "✦ Reply to Gamma Pane")
	}
	if vp.Int("minHeight", 0) != 5 || vp.Int("maxHeight", 0) != 5 || !vp.Bool("allowMultiline", false) {
		t.Fatalf("reply overlay input height/multiline params = %+v", vp)
	}
	if in, ok := composer.Input(); !ok || in.Mode() != "insert" {
		t.Fatalf("reply overlay input mode = ok:%v %q, want insert", ok, in.Mode())
	}
	replyScreen = searchType(t, p, replyScreen, "line one")
	replyScreen = listKeys(t, p, replyScreen, "shift+enter")
	replyScreen = searchType(t, p, replyScreen, "line two")
	replyScreen = listKeys(t, p, replyScreen, "enter")
	assertViewLayer(t, replyScreen, "prompt_feed", 0)
	if len(ctrl.sent) != 1 || ctrl.sent[0].paneID != paneGamma.Ref().ID || ctrl.sent[0].text != "line one\nline two" || !ctrl.sent[0].enter {
		t.Fatalf("reply enter sent = %+v, want multiline reply to %s", ctrl.sent, paneGamma.Ref().ID)
	}

	steerScreen := listKeys(t, p, replyScreen, "s")
	assertViewLayer(t, steerScreen, "prompt_reply_overlay", 1)
	if got := values.Args(promptFeedRegion(t, steerScreen, "composer").ViewParams()).String("title", ""); got != "✦ Steer Gamma Pane" {
		t.Fatalf("steer overlay title = %q, want %q", got, "✦ Steer Gamma Pane")
	}
	steerScreen = searchType(t, p, steerScreen, "pivot now")
	steerScreen = listKeys(t, p, steerScreen, "ctrl+s")
	assertViewLayer(t, steerScreen, "prompt_feed", 0)
	if len(ctrl.sent) != 2 || ctrl.sent[1].paneID != paneGamma.Ref().ID || ctrl.sent[1].text != "pivot now" || !ctrl.sent[1].enter {
		t.Fatalf("steer ctrl+s sent = %+v, want 'pivot now' to %s", ctrl.sent, paneGamma.Ref().ID)
	}

	// 5. Pressing Esc in insert mode switches to prompt-reply-composer normal mode keeping text,
	//    i re-enters insert, and Esc in normal mode closes the overlay without sending.
	draft := listKeys(t, p, steerScreen, "r")
	assertViewLayer(t, draft, "prompt_reply_overlay", 1)
	draft = searchType(t, p, draft, "keep me")
	draft = listKeys(t, p, draft, "esc")
	assertViewLayer(t, draft, "prompt_reply_overlay", 1)
	if in, _ := promptFeedRegion(t, draft, "composer").Input(); in.Mode() != "prompt-reply-composer" || in.Value() != "keep me" {
		t.Fatalf("after Esc in insert: mode=%q value=%q, want prompt-reply-composer / 'keep me'", in.Mode(), in.Value())
	}
	draft = listKeys(t, p, draft, "i")
	if in, _ := promptFeedRegion(t, draft, "composer").Input(); in.Mode() != "insert" {
		t.Fatalf("after i in prompt-reply-composer: mode=%q, want insert", in.Mode())
	}
	draft = listKeys(t, p, draft, "esc", "esc")
	assertViewLayer(t, draft, "prompt_feed", 0)
	if len(ctrl.sent) != 2 {
		t.Fatalf("Esc close sent unexpected message: %+v", ctrl.sent)
	}
}

func TestPromptFeedComposerAttachmentsSlashSkillsAndAtPaths(t *testing.T) {
	workDir := t.TempDir()
	sampleFile := filepath.Join(workDir, "alpha_notes.md")
	if err := os.WriteFile(sampleFile, []byte("# notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(workDir, ".codex", "skills", "grill-me")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: grill-me\ndescription: Stress test a plan\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", workDir)

	p, held := attachmentPrototype(t)

	pane := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Composer Target"})
	_ = mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title":      "Seed turn",
		"prompt":     "Seed prompt",
		"response":   "Seed response",
		"pane":       pane.Ref(),
		"turnStatus": "done",
	})

	s := openPromptFeed(t, p)

	// 1. Slash skill lookup in main composer (insert mode) + FitGeometry growth + Tab accept.
	s = listKeys(t, p, s, "i")
	s = searchType(t, p, s, "/grill")
	compReg := promptFeedRegion(t, s, "composer")
	in, ok := compReg.Input()
	if !ok {
		t.Fatal("composer missing input")
	}
	choices, _ := in.Completions()
	if len(choices) == 0 || choices[0].Label != "grill-me" {
		t.Fatalf("/grill completions = %+v, want grill-me", choices)
	}
	if h, _, fitted := compReg.FitGeometry(40); !fitted || h <= 8 {
		t.Fatalf("composer FitGeometry with completions = %d (fitted=%v), want > 8 so dropdown is visible", h, fitted)
	}
	s = listKeys(t, p, s, "tab")
	if in, _ := promptFeedRegion(t, s, "composer").Input(); in.Value() != "/grill-me" {
		t.Fatalf("after Tab on /grill: value = %q, want /grill-me", in.Value())
	}

	// 2. @ path/file lookup in main composer.
	atPrefix := " @" + workDir + "/alpha"
	wantPath := workDir + "/alpha_notes.md"
	s = searchType(t, p, s, atPrefix)
	if in, _ := promptFeedRegion(t, s, "composer").Input(); func() bool {
		c, _ := in.Completions()
		return len(c) == 0 || c[0].Label != wantPath
	}() {
		c, _ := in.Completions()
		t.Fatalf("@alpha completions = %+v, want %s", c, wantPath)
	}
	s = listKeys(t, p, s, "tab")
	if in, _ := promptFeedRegion(t, s, "composer").Input(); in.Value() != "/grill-me @"+wantPath {
		t.Fatalf("after Tab on @alpha: value = %q, want '/grill-me @%s'", in.Value(), wantPath)
	}

	// 3. Clipboard attachment (alt+a) in main composer inserts @<absPath> and stores attachment record.
	held.image = []byte("\x89PNG\r\n\x1a\nprompt-feed-img")
	s = listKeys(t, p, s, "alt+a")
	if in, _ := promptFeedRegion(t, s, "composer").Input(); !strings.Contains(in.Value(), "@") || !strings.Contains(in.Value(), ".png") {
		t.Fatalf("after alt+a in main composer: value = %q, want @<absPath>.png (notes=%v)", in.Value(), s.Notifications())
	}

	// 4. File attachment (attachment.fromFile) in main composer inserts @<absPath>.
	s = runPromptFeedCmd(t, p, s, "attachment.fromFile", values.Args{"path": sampleFile})
	if in, _ := promptFeedRegion(t, s, "composer").Input(); !strings.Contains(in.Value(), "@"+sampleFile) {
		t.Fatalf("after attachment.fromFile in main composer: value = %q, want @%s", in.Value(), sampleFile)
	}

	// 5. Same /, @, and attachment support inside multiline prompt_reply_overlay!
	s = listKeys(t, p, s, "esc")
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/feed")
	reply := listKeys(t, p, s, "r")
	assertViewLayer(t, reply, "prompt_reply_overlay", 1)

	reply = searchType(t, p, reply, "/grill")
	if in, _ := promptFeedRegion(t, reply, "composer").Input(); func() bool {
		c, _ := in.Completions()
		return len(c) == 0 || c[0].Label != "grill-me"
	}() {
		c, _ := in.Completions()
		t.Fatalf("reply overlay /grill completions = %+v, want grill-me", c)
	}
	reply = listKeys(t, p, reply, "tab")
	reply = searchType(t, p, reply, atPrefix)
	reply = listKeys(t, p, reply, "tab")
	reply = listKeys(t, p, reply, "alt+a")
	if in, _ := promptFeedRegion(t, reply, "composer").Input(); !strings.Contains(in.Value(), "/grill-me @"+wantPath) || !strings.Contains(in.Value(), ".png") {
		t.Fatalf("reply overlay value = %q, want /grill-me, @%s, and pasted .png attachment", in.Value(), wantPath)
	}
}

func TestPromptFeedPanesModePerCardTurnPaging(t *testing.T) {
	t.Parallel()
	p, _, _, _ := promptFeedPrototype(t)
	setSetting(t, p, "promptFeed.fitViewport", false)

	paneA := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Alpha Pane"})
	paneB := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Beta Pane"})

	// Alpha has 3 turns (t1 oldest -> t3 newest); Beta has 1 turn at t=11:00 (between Alpha t1 and t3).
	_ = mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title": "Alpha Oldest", "prompt": "Alpha oldest prompt", "response": "Alpha oldest response",
		"pane": paneA.Ref(), "turnStatus": "done", "createdAt": "2026-12-17T10:00:00Z",
	})
	_ = mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title": "Beta Mid", "prompt": "Beta prompt", "response": "Beta response",
		"pane": paneB.Ref(), "turnStatus": "done", "createdAt": "2026-12-17T11:00:00Z",
	})
	_ = mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title": "Alpha Middle", "prompt": "Alpha middle prompt", "response": "Alpha middle response",
		"pane": paneA.Ref(), "turnStatus": "done", "createdAt": "2026-12-17T12:00:00Z",
	})
	_ = mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title": "Alpha Newest", "prompt": "Alpha newest prompt", "response": "Alpha newest response",
		"pane": paneA.Ref(), "turnStatus": "done", "createdAt": "2026-12-17T13:00:00Z",
	})

	s := openPromptFeed(t, p)
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/feed")

	// Starts on Alpha Pane at index 0 (1/3 = newest).
	sel, ok := promptFeedRegion(t, s, "feed").Selected()
	if !ok || sel.Field("prompt").DisplayText() != "Alpha newest prompt" {
		t.Fatalf("initial selected prompt = %q, want 'Alpha newest prompt'", sel.Field("prompt").DisplayText())
	}
	if idx, cnt := values.Args(sel.Raw()).Int("paneTurnIndex", -1), values.Args(sel.Raw()).Int("paneTurnCount", 0); idx != 0 || cnt != 3 {
		t.Fatalf("initial paging = (%d, %d), want (0, 3)", idx, cnt)
	}

	// h steps to older turn (2/3) while keeping Alpha at card slot 0 (does not jump below Beta!).
	s = listKeys(t, p, s, "h")
	sel, _ = promptFeedRegion(t, s, "feed").Selected()
	if sel.Field("prompt").DisplayText() != "Alpha middle prompt" || values.Args(sel.Raw()).Int("paneTurnIndex", -1) != 1 {
		t.Fatalf("after h: prompt=%q idx=%d, want 'Alpha middle prompt' idx=1", sel.Field("prompt").DisplayText(), values.Args(sel.Raw()).Int("paneTurnIndex", -1))
	}

	// h again steps to oldest turn (3/3), still at slot 0 above Beta (11:00)!
	s = listKeys(t, p, s, "h")
	sel, _ = promptFeedRegion(t, s, "feed").Selected()
	if sel.Field("prompt").DisplayText() != "Alpha oldest prompt" || values.Args(sel.Raw()).Int("paneTurnIndex", -1) != 2 {
		t.Fatalf("after second h: prompt=%q idx=%d, want 'Alpha oldest prompt' idx=2", sel.Field("prompt").DisplayText(), values.Args(sel.Raw()).Int("paneTurnIndex", -1))
	}
	if cursor := promptFeedRegion(t, s, "feed").Nav().Window().Cursor; cursor != 0 {
		t.Fatalf("card jumped out from under cursor: cursor=%d, want 0", cursor)
	}

	// l steps newer back to middle (2/3); 0 snaps straight back to newest (1/3).
	s = listKeys(t, p, s, "l")
	sel, _ = promptFeedRegion(t, s, "feed").Selected()
	if sel.Field("prompt").DisplayText() != "Alpha middle prompt" {
		t.Fatalf("after l: prompt=%q, want 'Alpha middle prompt'", sel.Field("prompt").DisplayText())
	}
	s = listKeys(t, p, s, "0")
	sel, _ = promptFeedRegion(t, s, "feed").Selected()
	if sel.Field("prompt").DisplayText() != "Alpha newest prompt" || values.Args(sel.Raw()).Int("paneTurnIndex", -1) != 0 {
		t.Fatalf("after 0: prompt=%q idx=%d, want 'Alpha newest prompt' idx=0", sel.Field("prompt").DisplayText(), values.Args(sel.Raw()).Int("paneTurnIndex", -1))
	}

	// Flipping the card (space) allows H (older), L (newer), and 0 (latest) directly inside prompt_card_overlay!
	flipped := listKeys(t, p, s, "space")
	assertViewLayer(t, flipped, "prompt_card_overlay", 1)
	flipped = listKeys(t, p, flipped, "H")
	contentReg, _ := flipped.Top().Page().RegionByID(flipped.Top().Page().Route().Key() + "/content")
	turnRec, _ := contentReg.ViewParams()["turnRecord"].(values.Record)
	if turnRec.Field("prompt").DisplayText() != "Alpha middle prompt" {
		t.Fatalf("after H in flipped overlay: prompt=%q, want 'Alpha middle prompt'", turnRec.Field("prompt").DisplayText())
	}
	flipped = listKeys(t, p, flipped, "L")
	contentReg, _ = flipped.Top().Page().RegionByID(flipped.Top().Page().Route().Key() + "/content")
	turnRec, _ = contentReg.ViewParams()["turnRecord"].(values.Record)
	if turnRec.Field("prompt").DisplayText() != "Alpha newest prompt" {
		t.Fatalf("after L in flipped overlay: prompt=%q, want 'Alpha newest prompt'", turnRec.Field("prompt").DisplayText())
	}

	// Turning on promptFeed.reverseTurnPaging flips h/l on front cards and H/L in flipped overlay.
	setSetting(t, p, "promptFeed.reverseTurnPaging", true)
	flipped = listKeys(t, p, flipped, "L")
	contentReg, _ = flipped.Top().Page().RegionByID(flipped.Top().Page().Route().Key() + "/content")
	turnRec, _ = contentReg.ViewParams()["turnRecord"].(values.Record)
	if turnRec.Field("prompt").DisplayText() != "Alpha middle prompt" {
		t.Fatalf("reversed L in flipped overlay: prompt=%q, want 'Alpha middle prompt'", turnRec.Field("prompt").DisplayText())
	}
	flipped = listKeys(t, p, flipped, "H")
	contentReg, _ = flipped.Top().Page().RegionByID(flipped.Top().Page().Route().Key() + "/content")
	turnRec, _ = contentReg.ViewParams()["turnRecord"].(values.Record)
	if turnRec.Field("prompt").DisplayText() != "Alpha newest prompt" {
		t.Fatalf("reversed H in flipped overlay: prompt=%q, want 'Alpha newest prompt'", turnRec.Field("prompt").DisplayText())
	}
	s = listKeys(t, p, flipped, "esc")
	s = listKeys(t, p, s, "l")
	if got := promptFeedRegion(t, s, "feed").Nav().Items().Items()[0].Field("prompt").DisplayText(); got != "Alpha middle prompt" {
		t.Fatalf("reversed l on front card: prompt=%q, want 'Alpha middle prompt'", got)
	}
	s = listKeys(t, p, s, "h")
	if got := promptFeedRegion(t, s, "feed").Nav().Items().Items()[0].Field("prompt").DisplayText(); got != "Alpha newest prompt" {
		t.Fatalf("reversed h on front card: prompt=%q, want 'Alpha newest prompt'", got)
	}
}

func selectModalPickerItemByID(t *testing.T, p *subsystems.Prototype, s values.Screen, id string) values.Screen {
	t.Helper()
	items := s.Top().Page().Regions()[0].Nav().Items().Items()
	idx := slices.IndexFunc(items, func(r values.Record) bool {
		return r.Ref().ID == id
	})
	if idx < 0 {
		ids := make([]string, 0, len(items))
		for _, r := range items {
			ids = append(ids, r.Ref().ID)
		}
		t.Fatalf("picker missing item %q; available = %v", id, ids)
	}
	for range idx {
		s = listKeys(t, p, s, "j")
	}
	return listKeys(t, p, s, "enter")
}

func TestPromptFeedPaneFilterOnlyNonEmptyAndAutoAddOnSubmit(t *testing.T) {
	p, ctrl, _, _ := promptFeedPrototype(t)
	paneAlpha := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Alpha", "harness": "claude"})
	paneBeta := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Beta", "harness": "codex"})
	paneEmpty := mustCreate(t, p.Records(), data.KindPane, values.Map{"title": "Empty Pane", "harness": "claude"})

	_ = mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title": "Alpha turn", "prompt": "Alpha prompt", "response": "Alpha response",
		"pane": paneAlpha.Ref(), "harness": "claude", "turnStatus": "done",
		"createdAt": "2026-12-17T10:00:00Z",
	})
	_ = mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title": "Beta turn", "prompt": "Beta prompt", "response": "Beta response",
		"pane": paneBeta.Ref(), "harness": "codex", "turnStatus": "done",
		"createdAt": "2026-12-17T11:00:00Z",
	})

	s := openPromptFeed(t, p)

	// 1. Open Pane filter picker -> Alpha and Beta appear; Empty Pane (0 turns) is excluded.
	controls := promptFeedRegion(t, s, "controls")
	paneCtrlIdx := slices.IndexFunc(controls.Nav().Items().Items(), func(r values.Record) bool {
		return r.Ref().ID == "panes"
	})
	if paneCtrlIdx < 0 {
		t.Fatal("panes control not found")
	}
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/controls")
	for range paneCtrlIdx {
		s = listKeys(t, p, s, "l")
	}
	pickerScreen := listKeys(t, p, s, "enter")
	assertViewLayer(t, pickerScreen, "multi_picker", 1)
	pickerItems := pickerScreen.Top().Page().Regions()[0].Nav().Items().Items()
	var pickerIDs []string
	for _, rec := range pickerItems {
		val := strings.TrimSpace(rec.Field("value").DisplayText())
		if val == "" {
			val = rec.Ref().ID
		}
		pickerIDs = append(pickerIDs, val)
	}
	if !slices.Equal(pickerIDs, []string{paneBeta.Ref().ID, paneAlpha.Ref().ID}) {
		t.Fatalf("pane filter picker order = %v, want [%s, %s] (most recent prompt first)", pickerIDs, paneBeta.Ref().ID, paneAlpha.Ref().ID)
	}
	if slices.Contains(pickerIDs, paneEmpty.Ref().ID) {
		t.Fatalf("pane filter picker included empty pane %s: %v", paneEmpty.Ref().ID, pickerIDs)
	}
	s = listKeys(t, p, pickerScreen, "esc")

	// 2. Filter panes to [Alpha] -> 1 card visible.
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "panes", "value": []string{paneAlpha.Ref().ID}})
	if got := promptFeedRegion(t, s, "feed").Nav().Items().Len(); got != 1 {
		t.Fatalf("filtered feed len = %d, want 1", got)
	}

	// 3. Target Beta in composer and submit -> Beta is auto-added to route.Params["panes"]!
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "targetPane", "value": paneBeta.Ref().ID})
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/composer")
	s = listKeys(t, p, s, "i")
	s = searchType(t, p, s, "ping beta")
	s = listKeys(t, p, s, "esc", "enter")
	gotPanes := values.Args(s.ActiveRoute().Params).Strings("panes")
	if !slices.Equal(gotPanes, []string{paneAlpha.Ref().ID, paneBeta.Ref().ID}) {
		t.Fatalf("after submitting to Beta, panes = %v, want [%s %s]", gotPanes, paneAlpha.Ref().ID, paneBeta.Ref().ID)
	}

	// 4. Submit to New Pane while panes filter is active -> newly spawned pane ID is auto-added!
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "targetPane", "value": ""})
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/composer")
	s = listKeys(t, p, s, "i")
	s = searchType(t, p, s, "spawn fresh worker")
	s = listKeys(t, p, s, "esc", "enter")
	if len(ctrl.spawned) != 1 || ctrl.spawned[0].PaneID == "" {
		t.Fatalf("expected 1 spawned pane with ID, got %+v", ctrl.spawned)
	}
	spawnedID := ctrl.spawned[0].PaneID
	gotPanes = values.Args(s.ActiveRoute().Params).Strings("panes")
	if !slices.Equal(gotPanes, []string{paneAlpha.Ref().ID, paneBeta.Ref().ID, spawnedID}) {
		t.Fatalf("after spawning new pane, panes = %v, want [%s %s %s]", gotPanes, paneAlpha.Ref().ID, paneBeta.Ref().ID, spawnedID)
	}
}

func TestPromptFeedNestedModelPickerHarnessModelSettings(t *testing.T) {
	p, _, _, _ := promptFeedPrototype(t)
	s := openPromptFeed(t, p)

	openModelPicker := func(sc values.Screen) values.Screen {
		t.Helper()
		return runPromptFeedCmd(t, p, sc, "promptFeed.pickModel", nil)
	}
	modelControlPill := func(sc values.Screen) values.Record {
		t.Helper()
		for _, rec := range promptFeedRegion(t, sc, "controls").Nav().Items().Items() {
			if rec.Ref().ID == "model" {
				return rec
			}
		}
		t.Fatal("model control pill not found")
		return values.Record{}
	}

	// 1. Activate model control -> opens Level 1 nested picker ("Model · Choose Harness").
	picker := openModelPicker(s)
	assertViewLayer(t, picker, "modal.picker", 1)
	if title := values.Args(picker.Top().Page().Route().Params).String("title", ""); title != "Model · Choose Harness" {
		t.Fatalf("Level 1 title = %q, want 'Model · Choose Harness'", title)
	}

	// 2. Drill into Claude Code -> Level 2 shows Claude models and excludes GPT-6.2 Sol.
	picker = selectModalPickerItemByID(t, p, picker, "claude")
	assertViewLayer(t, picker, "modal.picker", 1)
	l2Items := picker.Top().Page().Regions()[0].Nav().Items().Items()
	var l2IDs []string
	for _, r := range l2Items {
		l2IDs = append(l2IDs, r.Ref().ID)
	}
	for _, want := range []string{"claude-opus-5-5", "claude-fable-5-2", "claude-haiku-5-5", "claude-sonnet"} {
		if !slices.Contains(l2IDs, want) {
			t.Fatalf("Claude Level 2 models = %v, missing %q", l2IDs, want)
		}
	}
	if slices.Contains(l2IDs, "gpt-6.2-sol") {
		t.Fatalf("Claude Level 2 models unexpectedly included Codex model gpt-6.2-sol: %v", l2IDs)
	}

	// 3. Drill into Claude Opus 5.5 -> Level 3 shows Claude Effort options (low/medium/high/max) without xhigh.
	picker = selectModalPickerItemByID(t, p, picker, "claude-opus-5-5")
	assertViewLayer(t, picker, "modal.picker", 1)
	l3Items := picker.Top().Page().Regions()[0].Nav().Items().Items()
	var l3IDs []string
	for _, r := range l3Items {
		l3IDs = append(l3IDs, r.Ref().ID)
	}
	for _, want := range []string{"low", "medium", "high", "max"} {
		if !slices.Contains(l3IDs, want) {
			t.Fatalf("Claude Opus Level 3 options = %v, missing %q", l3IDs, want)
		}
	}
	if slices.Contains(l3IDs, "xhigh") {
		t.Fatalf("Claude Opus Level 3 unexpectedly included Codex-only xhigh: %v", l3IDs)
	}
	s = selectModalPickerItemByID(t, p, picker, "high")
	assertViewLayer(t, s, "prompt_feed", 0)
	params := values.Args(s.ActiveRoute().Params)
	if params.String("harness", "") != "claude" || params.String("model", "") != "claude-opus-5-5" || params.String("reasoningLevel", "") != "high" {
		t.Fatalf("after selecting Claude Opus high: params = %+v", s.ActiveRoute().Params)
	}
	pill := modelControlPill(s)
	if active, _ := pill.Field("active").AsBool(); !active {
		t.Fatalf("model pill active = false, want true (title=%q)", pill.Title())
	}
	for _, want := range []string{"Claude Code", "Claude Opus 5.5", "high"} {
		if !strings.Contains(pill.Title(), want) {
			t.Fatalf("model pill title = %q, missing %q", pill.Title(), want)
		}
	}

	// 4. Open again -> Claude Code -> Claude Haiku 5.5 -> finishes IMMEDIATELY at Level 2 (no Level 3!).
	picker = openModelPicker(s)
	picker = selectModalPickerItemByID(t, p, picker, "claude")
	s = selectModalPickerItemByID(t, p, picker, "claude-haiku-5-5")
	assertViewLayer(t, s, "prompt_feed", 0)
	params = values.Args(s.ActiveRoute().Params)
	if params.String("harness", "") != "claude" || params.String("model", "") != "claude-haiku-5-5" || params.String("reasoningLevel", "") != "" {
		t.Fatalf("after selecting Haiku: params = %+v", s.ActiveRoute().Params)
	}

	// 5. Open again -> Codex -> GPT-6.2 Sol -> Level 3 shows xhigh -> select xhigh!
	picker = openModelPicker(s)
	picker = selectModalPickerItemByID(t, p, picker, "codex")
	picker = selectModalPickerItemByID(t, p, picker, "gpt-6.2-sol")
	assertViewLayer(t, picker, "modal.picker", 1)
	s = selectModalPickerItemByID(t, p, picker, "xhigh")
	assertViewLayer(t, s, "prompt_feed", 0)
	params = values.Args(s.ActiveRoute().Params)
	if params.String("harness", "") != "codex" || params.String("model", "") != "gpt-6.2-sol" || params.String("reasoningLevel", "") != "xhigh" {
		t.Fatalf("after selecting Codex GPT-6.2 Sol xhigh: params = %+v", s.ActiveRoute().Params)
	}

	// 6. Open again -> select Default (auto) -> clears harness, model, reasoningLevel!
	picker = openModelPicker(s)
	s = selectModalPickerItemByID(t, p, picker, "__default__")
	assertViewLayer(t, s, "prompt_feed", 0)
	params = values.Args(s.ActiveRoute().Params)
	if params.String("harness", "") != "" || params.String("model", "") != "" || params.String("reasoningLevel", "") != "" {
		t.Fatalf("after Default (auto): params = %+v, want all empty", s.ActiveRoute().Params)
	}
}

func TestPromptFeedActiveFiltersReadUnreadAndCardActions(t *testing.T) {
	p, _, clip, _ := promptFeedPrototype(t)

	rootTask := mustCreate(t, p.Records(), data.KindTask, values.Map{"title": "Platform Root"})
	childTask := mustCreate(t, p.Records(), data.KindTask, values.Map{"title": "Child Subtask", "parent": rootTask.Ref()})
	emptyTask := mustCreate(t, p.Records(), data.KindTask, values.Map{"title": "Unused Empty Task"})

	usedTag := mustCreate(t, p.Records(), data.KindTag, values.Map{"title": "active-tag"})
	unusedTag := mustCreate(t, p.Records(), data.KindTag, values.Map{"title": "unused-tag"})
	unusedHarness := mustCreate(t, p.Records(), "harness", values.Map{"title": "Unused Harness"})

	paneRunning := mustCreate(t, p.Records(), data.KindPane, values.Map{
		"title":   "Working Pane",
		"harness": "claude-fable",
		"task":    childTask.Ref(),
	})
	paneDone := mustCreate(t, p.Records(), data.KindPane, values.Map{
		"title":   "Finished Pane",
		"harness": "codex-sol",
	})

	runningTurn := mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title":      "Still running",
		"prompt":     "Implement feature",
		"response":   "Working on it...",
		"pane":       paneRunning.Ref(),
		"harness":    "claude-fable",
		"turnStatus": "running",
		"createdAt":  "2026-12-17T10:00:00Z",
	})
	if _, err := runningTurn.Relate(data.RelTag, usedTag.Ref()); err != nil {
		t.Fatalf("relate usedTag: %v", err)
	}

	doneTurn := mustCreate(t, p.Records(), data.KindTurn, values.Map{
		"title":      "Completed work",
		"prompt":     "Audit prompt feed",
		"response":   "Completed audit and opened PR.",
		"pane":       paneDone.Ref(),
		"harness":    "codex-sol",
		"turnStatus": "done",
		"createdAt":  "2026-12-17T12:00:00Z",
	})
	linkCtx := mustCreate(t, p.Records(), data.KindContext, values.Map{
		"title":       "PR #501",
		"contextKind": "url",
		"value":       "https://example.com/pr/501",
	})
	if _, err := linkCtx.Relate(data.RelSpawnedBy, doneTurn.Ref()); err != nil {
		t.Fatalf("relate linkCtx: %v", err)
	}

	setSetting(t, p, "promptFeed.fitViewport", false)
	s := openPromptFeed(t, p)

	openFilterValues := func(sc values.Screen, controlID string) []string {
		t.Helper()
		controls := promptFeedRegion(t, sc, "controls")
		idx := slices.IndexFunc(controls.Nav().Items().Items(), func(r values.Record) bool {
			return r.Ref().ID == controlID
		})
		if idx < 0 {
			t.Fatalf("control %q not found", controlID)
		}
		sc = sc.FocusRegion(sc.Top().Page().Route().Key() + "/controls")
		cur := promptFeedRegion(t, sc, "controls").Nav().Window().Cursor
		for cur < idx {
			sc = listKeys(t, p, sc, "l")
			cur++
		}
		for cur > idx {
			sc = listKeys(t, p, sc, "h")
			cur--
		}
		picker := listKeys(t, p, sc, "enter")
		assertViewLayer(t, picker, "multi_picker", 1)
		var ids []string
		for _, rec := range picker.Top().Page().Regions()[0].Nav().Items().Items() {
			val := strings.TrimSpace(rec.Field("value").DisplayText())
			if val == "" {
				val = rec.Ref().ID
			}
			ids = append(ids, val)
		}
		return ids
	}

	// 1. Non-empty filters: tasks (root only; child & empty excluded; root matches child-task turn), tags, harnesses, statuses.
	taskVals := openFilterValues(s, "tasks")
	if !slices.Contains(taskVals, rootTask.Ref().ID) {
		t.Fatalf("tasks filter missing root task %s: %v", rootTask.Ref().ID, taskVals)
	}
	if slices.Contains(taskVals, emptyTask.Ref().ID) || slices.Contains(taskVals, childTask.Ref().ID) {
		t.Fatalf("tasks filter should exclude empty (%s) and child (%s) tasks: %v", emptyTask.Ref().ID, childTask.Ref().ID, taskVals)
	}
	filteredByRoot := runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "tasks", "value": []string{rootTask.Ref().ID}})
	rootFeedItems := promptFeedRegion(t, filteredByRoot, "feed").Nav().Items().Items()
	if len(rootFeedItems) != 1 || rootFeedItems[0].Ref() != runningTurn.Ref() {
		t.Fatalf("selecting root task returned %v, want only child-task turn %s", rootFeedItems, runningTurn.Ref())
	}

	tagVals := openFilterValues(s, "tags")
	if !slices.Contains(tagVals, usedTag.Ref().ID) || slices.Contains(tagVals, unusedTag.Ref().ID) {
		t.Fatalf("tags filter = %v, want %s and exclude %s", tagVals, usedTag.Ref().ID, unusedTag.Ref().ID)
	}

	harnessVals := openFilterValues(s, "harnesses")
	if !slices.Contains(harnessVals, "claude-fable") || !slices.Contains(harnessVals, "codex-sol") {
		t.Fatalf("harnesses filter = %v, want claude-fable and codex-sol", harnessVals)
	}
	if slices.Contains(harnessVals, "gemini") || slices.Contains(harnessVals, unusedHarness.Ref().ID) {
		t.Fatalf("harnesses filter unexpectedly included unused harness: %v", harnessVals)
	}

	statusVals := openFilterValues(s, "statuses")
	if !slices.Contains(statusVals, "running") || !slices.Contains(statusVals, "done") {
		t.Fatalf("statuses filter = %v, want running and done", statusVals)
	}
	if slices.Contains(statusVals, "interrupted") || slices.Contains(statusVals, "needs_input") {
		t.Fatalf("statuses filter unexpectedly included unused status: %v", statusVals)
	}

	// 2. Turn read/unread lifecycle.
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/feed")
	// Card 0 is doneTurn (12:00), Card 1 is runningTurn (10:00).
	sel0, _ := promptFeedRegion(t, s, "feed").Selected()
	if sel0.Ref() != doneTurn.Ref() {
		t.Fatalf("card 0 = %s, want doneTurn %s", sel0.Ref(), doneTurn.Ref())
	}
	// Running turn is NOT marked read when toggled (u).
	onRunning := listKeys(t, p, s, "j", "u")
	if savedRunning, err := p.Records().Load(runningTurn.Ref()); err != nil || strings.EqualFold(savedRunning.Field("readStatus").DisplayText(), "read") {
		t.Fatalf("running turn was marked read on u: err=%v readStatus=%q", err, savedRunning.Field("readStatus").DisplayText())
	}
	s = listKeys(t, p, onRunning, "k") // back to doneTurn

	// Finished turn starts unread.
	if initialDone, err := p.Records().Load(doneTurn.Ref()); err != nil || strings.EqualFold(initialDone.Field("readStatus").DisplayText(), "read") {
		t.Fatalf("doneTurn should start unread: err=%v readStatus=%q", err, initialDone.Field("readStatus").DisplayText())
	}
	// Flipping (f) marks turn read AND opens with dotActive=false (hero focused); f again flips back closed.
	flipped := listKeys(t, p, s, "f")
	assertViewLayer(t, flipped, "prompt_card_overlay", 1)
	if values.Args(promptFeedRegion(t, flipped, "content").ViewParams()).Bool("dotActive", true) {
		t.Fatalf("flipped overlay should open with dotActive=false (hero focused)")
	}
	if afterFlip, err := p.Records().Load(doneTurn.Ref()); err != nil || afterFlip.Field("readStatus").DisplayText() != "read" {
		t.Fatalf("flip (f) did not mark doneTurn read: err=%v readStatus=%q", err, afterFlip.Field("readStatus").DisplayText())
	}
	s = listKeys(t, p, flipped, "f")
	assertViewLayer(t, s, "prompt_feed", 0)

	// u toggles read -> unread, and u again toggles unread -> read!
	s = listKeys(t, p, s, "u")
	if rec, err := p.Records().Load(doneTurn.Ref()); err != nil || rec.Field("readStatus").DisplayText() != "unread" {
		t.Fatalf("first u did not mark doneTurn unread: err=%v readStatus=%q", err, rec.Field("readStatus").DisplayText())
	}
	s = listKeys(t, p, s, "u")
	if rec, err := p.Records().Load(doneTurn.Ref()); err != nil || rec.Field("readStatus").DisplayText() != "read" {
		t.Fatalf("second u did not mark doneTurn read: err=%v readStatus=%q", err, rec.Field("readStatus").DisplayText())
	}
	// Toggle back to unread, then open live terminal (v) -> marks read!
	s = listKeys(t, p, s, "u")
	termOverlay := listKeys(t, p, s, "v")
	assertViewLayer(t, termOverlay, "terminal_overlay", 1)
	if rec, err := p.Records().Load(doneTurn.Ref()); err != nil || rec.Field("readStatus").DisplayText() != "read" {
		t.Fatalf("v (viewTerminal) did not mark unread turn read: err=%v readStatus=%q", err, rec.Field("readStatus").DisplayText())
	}
	s = listKeys(t, p, termOverlay, "esc")
	assertViewLayer(t, s, "prompt_feed", 0)

	// 3. Dot read/unread lifecycle.
	dotOverlay := listKeys(t, p, s, "f", "tab")
	assertViewLayer(t, dotOverlay, "prompt_card_overlay", 1)
	content := promptFeedRegion(t, dotOverlay, "content")
	if !values.Args(content.ViewParams()).Bool("dotActive", false) {
		t.Fatalf("tab in flipped overlay did not activate dot focus")
	}
	dotRec, ok := content.Selected()
	if !ok {
		t.Fatalf("expected dot selected after tab")
	}
	if isRead, _ := dotRec.Field("read").AsBool(); isRead {
		t.Fatalf("dot should start unread")
	}
	dotID := dotRec.Ref().ID
	// y (copy) marks dot read!
	dotOverlay = listKeys(t, p, dotOverlay, "y")
	if clip.text != "https://example.com/pr/501" {
		t.Fatalf("y copied %q, want PR URL", clip.text)
	}
	if rec, err := p.Records().Load(doneTurn.Ref()); err != nil || !slices.Contains(values.Args(rec.Raw()).Strings("readDots"), dotID) {
		t.Fatalf("y did not persist dot %q in readDots: err=%v readDots=%v", dotID, err, values.Args(rec.Raw()).Strings("readDots"))
	}
	if selDot, _ := promptFeedRegion(t, dotOverlay, "content").Selected(); func() bool { r, _ := selDot.Field("read").AsBool(); return !r }() {
		t.Fatalf("dot record in overlay not refreshed as read=true after y")
	}
	// u toggles dot read -> unread, and u again toggles unread -> read!
	dotOverlay = listKeys(t, p, dotOverlay, "u")
	if rec, err := p.Records().Load(doneTurn.Ref()); err != nil || slices.Contains(values.Args(rec.Raw()).Strings("readDots"), dotID) {
		t.Fatalf("u did not remove dot %q from readDots: err=%v readDots=%v", dotID, err, values.Args(rec.Raw()).Strings("readDots"))
	}
	if selDot, _ := promptFeedRegion(t, dotOverlay, "content").Selected(); func() bool { r, _ := selDot.Field("read").AsBool(); return r }() {
		t.Fatalf("dot record in overlay still read=true after u")
	}
	dotOverlay = listKeys(t, p, dotOverlay, "u")
	if rec, err := p.Records().Load(doneTurn.Ref()); err != nil || !slices.Contains(values.Args(rec.Raw()).Strings("readDots"), dotID) {
		t.Fatalf("second u did not re-add dot %q to readDots: err=%v readDots=%v", dotID, err, values.Args(rec.Raw()).Strings("readDots"))
	}
	s = listKeys(t, p, dotOverlay, "f")
	assertViewLayer(t, s, "prompt_feed", 0)

	// 4. Card actions: e (rename pane), A (assign root task), T (Task Outline), m (mark), a (archive).
	renameModal := listKeys(t, p, s, "e")
	assertViewLayer(t, renameModal, "arguments", 1)
	renameModal = listKeys(t, p, renameModal, "ctrl+u")
	renameModal = searchType(t, p, renameModal, "Renamed Worker")
	s = listKeys(t, p, renameModal, "enter")
	assertViewLayer(t, s, "prompt_feed", 0)
	if renamedPane, err := p.Records().Load(paneDone.Ref()); err != nil || renamedPane.Field("title").DisplayText() != "Renamed Worker" {
		t.Fatalf("e did not rename pane: err=%v title=%q", err, renamedPane.Field("title").DisplayText())
	}

	assignPicker := listKeys(t, p, s, "A")
	assertViewLayer(t, assignPicker, "modal.picker", 1)
	if title := values.Args(assignPicker.Top().Page().Route().Params).String("title", ""); !strings.HasPrefix(title, "Assign root task") {
		t.Fatalf("A picker title = %q, want prefix 'Assign root task'", title)
	}
	s = listKeys(t, p, assignPicker, "esc")
	assertViewLayer(t, s, "prompt_feed", 0)

	outlineModal := listKeys(t, p, s, "T")
	assertViewLayer(t, outlineModal, "modal_outline", 1)
	s = listKeys(t, p, outlineModal, "esc")
	assertViewLayer(t, s, "prompt_feed", 0)

	s = listKeys(t, p, s, "m")
	if rec, err := p.Records().Load(doneTurn.Ref()); err != nil || rec.Field("markStatus").DisplayText() != "marked" {
		t.Fatalf("m did not mark doneTurn: err=%v markStatus=%q", err, rec.Field("markStatus").DisplayText())
	}
	s = listKeys(t, p, s, "m")
	if rec, err := p.Records().Load(doneTurn.Ref()); err != nil || rec.Field("markStatus").DisplayText() != "unmarked" {
		t.Fatalf("second m did not unmark doneTurn: err=%v markStatus=%q", err, rec.Field("markStatus").DisplayText())
	}

	confirm := listKeys(t, p, s, "a")
	if confirm.Top().Z() == 1 && confirm.ActiveRoute().View == "modal.picker" {
		s = listKeys(t, p, confirm, "j", "enter")
	} else {
		s = confirm
	}
	if rec, err := p.Records().Load(doneTurn.Ref()); err != nil || rec.Field("archiveStatus").DisplayText() != "archived" {
		t.Fatalf("a did not archive doneTurn: err=%v archiveStatus=%q", err, rec.Field("archiveStatus").DisplayText())
	}
}
