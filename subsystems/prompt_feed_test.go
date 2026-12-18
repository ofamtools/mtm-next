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

	// Multiline Vim motions: gg -> top, G -> bottom, k -> line up, j -> line down.
	s = listKeys(t, p, s, "g", "g")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Cursor() != 0 {
		t.Fatalf("gg cursor = %d, want 0", in.Cursor())
	}
	s = listKeys(t, p, s, "G")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	wantLastLine := len([]rune("line one\n"))
	if in.Cursor() != wantLastLine {
		t.Fatalf("G cursor = %d, want %d (start of last line)", in.Cursor(), wantLastLine)
	}
	s = listKeys(t, p, s, "k")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Cursor() > len([]rune("line one")) {
		t.Fatalf("k did not move to line 1: cursor=%d", in.Cursor())
	}
	s = listKeys(t, p, s, "j")
	in, _ = promptFeedRegion(t, s, "composer").Input()
	if in.Cursor() <= len([]rune("line one")) {
		t.Fatalf("j did not move to line 2: cursor=%d", in.Cursor())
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

	// No edge spill at top or bottom of cards list (edgeWrap: false).
	s = s.FocusRegion(s.Top().Page().Route().Key() + "/feed")
	firstSel, _ := promptFeedRegion(t, s, "feed").Selected()
	s = listKeys(t, p, s, "k", "k")
	if curSel, _ := promptFeedRegion(t, s, "feed").Selected(); curSel.Ref() != firstSel.Ref() {
		t.Fatalf("k at top spilled to %s, want %s", curSel.Ref(), firstSel.Ref())
	}
	s = listKeys(t, p, s, "G")
	lastSel, _ := promptFeedRegion(t, s, "feed").Selected()
	if lastSel.Ref() == firstSel.Ref() {
		t.Fatalf("G did not move to last card on page 1")
	}
	s = listKeys(t, p, s, "j", "j")
	if curSel, _ := promptFeedRegion(t, s, "feed").Selected(); curSel.Ref() != lastSel.Ref() {
		t.Fatalf("j at bottom spilled to %s, want %s", curSel.Ref(), lastSel.Ref())
	}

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

	// Find link dot, test O (openBrowser) and y (copyTarget).
	linkIdx := slices.IndexFunc(dots, func(r values.Record) bool { return r.Field("dotKind").DisplayText() == values.DotKindLink })
	if linkIdx < 0 {
		t.Fatalf("link dot missing from %d dots", len(dots))
	}
	cur := s
	for range linkIdx {
		cur = listKeys(t, p, cur, "j")
	}
	cur = listKeys(t, p, cur, "O")
	if !slices.Contains(*shellCalls, "open https://example.com/pr/145") {
		t.Fatalf("O did not open link in browser: calls=%v", *shellCalls)
	}
	cur = listKeys(t, p, cur, "y")
	if clip.text != "https://example.com/pr/145" {
		t.Fatalf("y copied %q, want link URL", clip.text)
	}

	// Find file dot, test R (reveal) and y (copyTarget absolute path).
	fileIdx := slices.IndexFunc(dots, func(r values.Record) bool { return r.Field("dotKind").DisplayText() == values.DotKindFile })
	if fileIdx < 0 {
		t.Fatalf("file dot missing from %d dots", len(dots))
	}
	curFile := s
	for range fileIdx {
		curFile = listKeys(t, p, curFile, "j")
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
