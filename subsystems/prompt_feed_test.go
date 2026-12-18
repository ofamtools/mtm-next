package subsystems_test

import (
	"context"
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

	// Press > (promptFeed.nextPage) for page 2, < (promptFeed.prevPage) back to page 1.
	s = listKeys(t, p, s, ">")
	feed = promptFeedRegion(t, s, "feed")
	if feed.Nav().Items().Len() != 3 || !feed.Nav().HasPrevPage() {
		t.Fatalf("page 2 = len %d hasPrev %v, want 3/true", feed.Nav().Items().Len(), feed.Nav().HasPrevPage())
	}
	if status := promptFeedRegion(t, s, "pagination").Nav().Items().Items()[1].Title(); !strings.Contains(status, "Page 2 / 2") {
		t.Fatalf("page 2 pagination status = %q, want Page 2 / 2", status)
	}
	s = listKeys(t, p, s, "<")
	feed = promptFeedRegion(t, s, "feed")
	if feed.Nav().Items().Len() != 10 {
		t.Fatalf("back to page 1 len = %d, want 10", feed.Nav().Items().Len())
	}

	// Tab to pagination bar, select Next ▶, press Enter (promptFeed.activatePagination) -> page 2.
	s = listKeys(t, p, s, "tab")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/pagination") {
		t.Fatalf("tab from feed focused %q, want pagination", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "l", "l", "enter")
	if got := promptFeedRegion(t, s, "feed").Nav().Items().Len(); got != 3 {
		t.Fatalf("activatePagination Next ▶ len = %d, want 3 (page 2)", got)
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
	dots := dotsRegion.Nav().Items().Items()
	if len(dots) < 3 {
		t.Fatalf("expected >= 3 dots on turn, got %d", len(dots))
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

	// Find link dot via tab, test O (openBrowser) and y (copyTarget).
	linkIdx := slices.IndexFunc(dots, func(r values.Record) bool { return r.Field("dotKind").DisplayText() == values.DotKindLink })
	if linkIdx < 0 {
		t.Fatalf("link dot missing from %d dots", len(dots))
	}
	cur := s
	for range linkIdx {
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
	for range fileIdx {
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

	// turn.continue (c) inside overlay pops overlay, targets turn's pane, focuses composer in insert mode.
	continued := listKeys(t, p, s, "c")
	assertViewLayer(t, continued, "prompt_feed", 0)
	if got := values.Args(continued.ActiveRoute().Params).String("targetPane", ""); got != pane.Ref().ID {
		t.Fatalf("turn.continue targetPane = %q, want %q", got, pane.Ref().ID)
	}
	if !strings.HasSuffix(continued.Top().Page().FocusID(), "/composer") {
		t.Fatalf("turn.continue focus = %q, want composer", continued.Top().Page().FocusID())
	}
	if in, ok := promptFeedRegion(t, continued, "composer").Input(); !ok || in.Mode() != "insert" {
		t.Fatalf("turn.continue did not enter insert mode on composer: ok=%v mode=%q", ok, in.Mode())
	}

	// turn.steer sends steer instruction directly to the turn's pane.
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

	// Controls has 2 row groups (cli row 0, filter row 1): first j moves visually from cli row -> filter row, second j spills to feed card 0!
	s = listKeys(t, p, s, "j")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
		t.Fatalf("j from controls row 1 should move visually to controls row 2, got %q", s.Top().Page().FocusID())
	}
	if sel, _ := promptFeedRegion(t, s, "controls").Selected(); sel.Field("rowGroup").DisplayText() != "filter" {
		t.Fatalf("after j in controls, selected rowGroup = %q, want filter", sel.Field("rowGroup").DisplayText())
	}
	s = listKeys(t, p, s, "j")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/feed") {
		t.Fatalf("j from bottom row of controls (no filters) focused %q, want feed", s.Top().Page().FocusID())
	}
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

	// With active tag filter (3 turns = single page): full chain composer -> controls (row 1 -> row 2) -> activeFilters -> feed -> pagination and back!
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "tags", "value": []string{tag.Ref().ID}})
	s = listKeys(t, p, s, "g", "g") // ensure on composer
	s = listKeys(t, p, s, "j")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
		t.Fatalf("spill to controls failed: %q", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "j") // cli row -> filter row
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
		t.Fatalf("expected controls row 2, got %q", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "j") // bottom row of controls -> activeFilters
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/activeFilters") {
		t.Fatalf("j from bottom row of controls with active filter focused %q, want activeFilters", s.Top().Page().FocusID())
	}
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
	// Controls bottom row -> top row -> composer.
	s = listKeys(t, p, s, "k")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
		t.Fatalf("k from controls bottom row should step visually to top row, got %q", s.Top().Page().FocusID())
	}
	s = listKeys(t, p, s, "k")
	if !strings.HasSuffix(s.Top().Page().FocusID(), "/composer") {
		t.Fatalf("k from controls top row focused %q, want composer", s.Top().Page().FocusID())
	}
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
	s, _, _, _ = p.Step(s, values.KeyEvent{Key: "l"}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 48}})
	s, _, _, _ = p.Step(s, values.KeyEvent{Key: "l"}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 48}})
	row1Sel, _ := promptFeedRegion(t, s, "controls").Selected()
	s, _, _, _ = p.Step(s, values.KeyEvent{Key: "j"}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 48}})
	row2Sel, _ := promptFeedRegion(t, s, "controls").Selected()
	if row2Sel.Field("rowGroup").DisplayText() != "filter" || row2Sel.Ref().ID == "search" {
		t.Fatalf("2D spatial j from right-side CLI badge %q landed on %q (group=%q), expected a right-side filter badge (not leftmost 'search')",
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

	// Apply 1 pane + 1 task + 2 tags -> 4 separate removable badges.
	s = runPromptFeedCmd(t, p, s, "query.setParameter", values.Args{"parameter": "panes", "value": []string{pane.Ref().ID}})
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
	wantCLI := []string{"targetPane", "harness", "model", "reasoningLevel", "agentProfile"}
	if !slices.Equal(cliIDs, wantCLI) {
		t.Fatalf("cli rowGroup = %v, want %v", cliIDs, wantCLI)
	}
	wantFilter := []string{"search", "panes", "tasks", "tags", "harnesses", "statuses", "fromDate", "toDate", "sort"}
	if !slices.Equal(filterIDs, wantFilter) {
		t.Fatalf("filter rowGroup = %v, want %v", filterIDs, wantFilter)
	}

	// Render at 120x48 and 90x48: verify ALL badges (including Task, From, To, Newest) are visible with zero clipping!
	for _, width := range []int{120, 90} {
		frame, err := p.Rendering().Paint(p.UI().Project(s), values.RenderTarget{
			Surface: values.SurfaceText,
			Size:    values.Size{Width: width, Height: 48},
		})
		if err != nil {
			t.Fatalf("paint width %d: %v", width, err)
		}
		rendered := frame.String()
		for _, want := range []string{"Target:", "Harness:", "Model:", "Reasoning:", "Profile:", "Search", "Pane", "Task", "Tag", "Status", "From", "To", "Newest"} {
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
