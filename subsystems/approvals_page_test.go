package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func approvalsPageText(t *testing.T, p *subsystems.Prototype, screen values.Screen) string {
	t.Helper()
	tree := p.UI().Project(screen)
	if warnings := tree.Warnings(); len(warnings) != 0 {
		t.Fatalf("projection warnings: %v", warnings)
	}
	frame, err := p.Rendering().Paint(tree, values.RenderTarget{
		Surface: values.SurfaceTerminal,
		Size:    values.Size{Width: 140, Height: 50},
	})
	if err != nil {
		t.Fatal(err)
	}
	return rendering.StripEscapes(frame.String())
}

func selectApprovalRecord(t *testing.T, p *subsystems.Prototype, screen values.Screen, target values.Ref) values.Screen {
	t.Helper()
	screen = listKeys(t, p, screen, "g", "g")
	total := collectionRegion(t, screen).Nav().VisibleItems().Len()
	for range total {
		if sel, ok := collectionRegion(t, screen).Selected(); ok && sel.Ref() == target {
			return screen
		}
		screen = listKeys(t, p, screen, "j")
	}
	t.Fatalf("record %s not found in approvals queue", target)
	return screen
}

func seedApprovalsFixture(t *testing.T) (*subsystems.Prototype, values.Record, values.Record, values.Record, values.Record, values.Record, values.Record) {
	t.Helper()
	_, p := openPrototypeStore(t)
	pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Codex Worker Pane"})
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Release Cutover Task"})

	perm := mustCreate(t, p.Records(), "decision", values.Map{
		"prompt":     "rm -rf .worktrees/old-branch",
		"status":     "open",
		"tool":       "Bash",
		"risk":       "HIGH",
		"alwaysRule": "Bash(rm -rf .worktrees/*)",
		"details":    "$ rm -rf .worktrees/old-branch\n# Cleans merged worktree",
		"pane":       pane.Ref(),
		"task":       task.Ref(),
	})

	ask := mustCreate(t, p.Records(), "decision", values.Map{
		"prompt":  "Default DB cutover strategy",
		"status":  "open",
		"details": "Choose how first-boot cutover behaves before running migrations.",
		"choices": []values.Map{
			{"id": "copy", "label": "Copy to matomeru.db", "description": "Keeps legacy DB untouched"},
			{"id": "direct", "label": "Read mtm.db directly", "description": "Zero copy overhead"},
			{"id": "temp", "label": "Isolated temp snapshot", "description": "Ephemeral dry-run copy"},
		},
		"pane": pane.Ref(),
		"task": task.Ref(),
	})

	sig := mustCreate(t, p.Records(), "signal", values.Map{
		"title":       "PR #412 ready for review",
		"source":      "github",
		"eventKind":   "review_request",
		"author":      "octocat",
		"triageState": "unreviewed",
		"body":        "diff --git a/main.go b/main.go\n@@ -1,2 +1,3 @@\n+fmt.Println(\"ready\")",
		"task":        task.Ref(),
	})

	history := mustCreate(t, p.Records(), "decision", values.Map{
		"prompt":  "Prior approved migration",
		"status":  "answered",
		"answer":  "allow_once",
		"verdict": "allowed",
		"pane":    pane.Ref(),
	})

	return p, pane, task, perm, ask, sig, history
}

func TestApprovalsPageInPagePickerAndShortcut(t *testing.T) {
	p, _, _, _, _, _, _ := seedApprovalsFixture(t)
	portal, err := p.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	origin := p.UI().Mount(portal)

	// Verify approvals is listed in g p Page Picker with "g A" shortcut in the key column.
	picker := listKeys(t, p, origin, "g", "p")
	rows := collectionRegion(t, picker).Nav().VisibleItems().Items()
	if !slices.ContainsFunc(rows, func(rec values.Record) bool {
		return rec.Ref() == (values.Ref{Kind: "page", ID: "approvals"})
	}) {
		t.Fatal("g p Page Picker did not list page:approvals")
	}
	table := tableNode(t, p, picker, collectionRegion(t, picker).ID())
	trows := collectionTableRows(t, table)
	refs, _ := table.props["rowRefs"].([]string)
	idx := slices.Index(refs, "page:approvals")
	if idx < 0 || len(trows[idx].Cells) != 3 || trows[idx].Cells[2] != "g A" {
		t.Fatalf("page:approvals picker keys missing g A")
	}

	// Pressing g A opens approvals directly.
	opened := listKeys(t, p, origin, "g", "A")
	if opened.ActiveRoute().View != "approvals" {
		t.Fatalf("g A route = %+v, want approvals", opened.ActiveRoute())
	}
}

func TestApprovalsSplitQueuePreviewZeroRawIDsAndActions(t *testing.T) {
	p, pane, task, perm, ask, sig, history := seedApprovalsFixture(t)
	page, err := p.UI().Open(values.Route{View: "approvals"})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)

	// 1. Verify split queue + preview renders human labels, risk badges, context, and ZERO raw IDs.
	screen = selectApprovalRecord(t, p, screen, perm.Ref())
	text := approvalsPageText(t, p, screen)
	for _, want := range []string{
		"HIGH", "Bash", "rm -rf .worktrees/old-branch",
		"Codex Worker Pane", "Release Cutover Task",
		"Bash(rm -rf .worktrees/*)", "Allow Once", "Allow Always", "Deny", "Feedback",
		"✓ ALLOWED", "Prior approv",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("approvals frame missing %q:\n%s", want, text)
		}
	}
	for _, rawID := range []string{pane.Ref().ID, task.Ref().ID, perm.Ref().ID, ask.Ref().ID, sig.Ref().ID, history.Ref().ID} {
		if strings.Contains(text, rawID) {
			t.Fatalf("approvals frame leaked raw ID %q:\n%s", rawID, text)
		}
	}

	// 2. Allow Once (y) on permission question saves verdict and notifies originating pane.
	screen = listKeys(t, p, screen, "y")
	savedPerm, err := p.Records().Load(perm.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if savedPerm.Field("status").DisplayText() != "answered" || savedPerm.Field("answer").DisplayText() != "allow_once" || savedPerm.Field("verdict").DisplayText() != "allowed" {
		t.Fatalf("allow once did not persist: %+v", savedPerm.Raw())
	}
	inbox, err := p.Messaging().Inbox(pane.Ref().ID, true)
	if err != nil || inbox.Len() != 1 {
		t.Fatalf("expected 1 pane mail after allow once, got %d (%v)", inbox.Len(), err)
	}

	// 3. Pick ui.ask choice #2 (key "2") on decision question.
	screen = selectApprovalRecord(t, p, screen, ask.Ref())
	askText := approvalsPageText(t, p, screen)
	if !strings.Contains(askText, "Copy to matomeru.db") || !strings.Contains(askText, "Read mtm.db directly") {
		t.Fatalf("ui.ask choices missing from preview:\n%s", askText)
	}
	screen = listKeys(t, p, screen, "2")
	savedAsk, err := p.Records().Load(ask.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if savedAsk.Field("status").DisplayText() != "answered" || savedAsk.Field("answer").DisplayText() != "direct" {
		t.Fatalf("choice 2 did not persist: %+v", savedAsk.Raw())
	}

	// 4. Signal approval actions: feedback (f) via shared inline input, then Allow Once (y) -> done.
	screen = selectApprovalRecord(t, p, screen, sig.Ref())
	sigText := approvalsPageText(t, p, screen)
	if !strings.Contains(sigText, "PR #412 ready for review") || !strings.Contains(sigText, "diff --git") {
		t.Fatalf("signal diff preview missing:\n%s", sigText)
	}
	screen = fillCanvasInput(t, p, screen, "f", "Check race test coverage")
	savedSig, err := p.Records().Load(sig.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if savedSig.Field("feedback").DisplayText() != "Check race test coverage" || savedSig.Field("triageState").DisplayText() != "actionable" {
		t.Fatalf("signal feedback did not persist: %+v", savedSig.Raw())
	}
	screen = selectApprovalRecord(t, p, screen, sig.Ref())
	screen = listKeys(t, p, screen, "y")
	savedSig, _ = p.Records().Load(sig.Ref())
	if savedSig.Field("triageState").DisplayText() != "done" {
		t.Fatalf("signal allow once did not mark done: %+v", savedSig.Raw())
	}

	// 5. Allow Always (a) and Deny (d) on fresh pending items.
	qAlways := mustCreate(t, p.Records(), "decision", values.Map{
		"prompt": "Edit data/store.go", "status": "open",
		"tool": "Edit", "alwaysRule": "Edit(data/*.go)", "pane": pane.Ref(),
	})
	qDeny := mustCreate(t, p.Records(), "decision", values.Map{
		"prompt": "Force push main", "status": "open",
		"tool": "Bash", "risk": "HIGH", "pane": pane.Ref(),
	})
	screen = selectApprovalRecord(t, p, screen, qAlways.Ref())
	screen = listKeys(t, p, screen, "a")
	savedAlways, _ := p.Records().Load(qAlways.Ref())
	if savedAlways.Field("verdict").DisplayText() != "allowed_always" || savedAlways.Field("answer").DisplayText() != "allow_always" {
		t.Fatalf("allow always did not persist: %+v", savedAlways.Raw())
	}

	screen = selectApprovalRecord(t, p, screen, qDeny.Ref())
	screen = listKeys(t, p, screen, "d")
	savedDeny, _ := p.Records().Load(qDeny.Ref())
	if savedDeny.Field("status").DisplayText() != "dismissed" || savedDeny.Field("verdict").DisplayText() != "denied" {
		t.Fatalf("deny did not persist: %+v", savedDeny.Raw())
	}

	// 6. Jump to originating pane (o) opens that pane's terminal as an inner
	// tab of the panes domain host.
	screen = selectApprovalRecord(t, p, screen, qDeny.Ref())
	jumped := listKeys(t, p, screen, "o")
	host, _ := jumped.Top().Page().RegionByID(jumped.Top().Page().InnerTabHostID())
	terminal, _ := host.InnerTabs().ActivePage()
	if jumped.Top().Page().Domain() != "panes" || terminal.Route().View != "terminal" || terminal.Route().Ref == nil || *terminal.Route().Ref != pane.Ref() {
		t.Fatalf("o did not jump to originating pane: %+v inside %+v", terminal.Route(), jumped.ActiveRoute())
	}

	// 7. Cycle scope (H) between all -> pending -> history -> all.
	qOpen := mustCreate(t, p.Records(), "decision", values.Map{"prompt": "Still waiting decision", "status": "open"})
	ownQuestion := mustCreate(t, p.Records(), "question", values.Map{"prompt": "Why is it slow?", "status": "open", "pane": pane.Ref()})
	screen = listKeys(t, p, screen, "H") // all -> pending
	pendingRows := collectionRegion(t, screen).Nav().VisibleItems().Items()
	// The owner's own open question never waits in Approvals.
	if slices.ContainsFunc(pendingRows, func(r values.Record) bool { return r.Ref() == ownQuestion.Ref() }) {
		t.Fatalf("pending scope included the owner's question")
	}
	if !slices.ContainsFunc(pendingRows, func(r values.Record) bool { return r.Ref() == qOpen.Ref() }) {
		t.Fatalf("pending scope missing open decision")
	}
	if slices.ContainsFunc(pendingRows, func(r values.Record) bool { return r.Ref() == history.Ref() }) {
		t.Fatalf("pending scope included answered history record")
	}

	screen = listKeys(t, p, screen, "H") // pending -> history
	historyRows := collectionRegion(t, screen).Nav().VisibleItems().Items()
	if slices.ContainsFunc(historyRows, func(r values.Record) bool { return r.Ref() == qOpen.Ref() }) {
		t.Fatalf("history scope included open decision")
	}
	if !slices.ContainsFunc(historyRows, func(r values.Record) bool { return r.Ref() == history.Ref() }) {
		t.Fatalf("history scope missing answered history record")
	}

	// 8. Opt-out settings: universal table + show adapters work cleanly.
	for k, v := range map[string]string{"approvals.view": "table", "approvals.detailView": "show"} {
		pref, err := p.Config().Load(values.Ref{Kind: "setting", ID: k})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pref.Set("value", v); err != nil {
			t.Fatal(err)
		}
	}
	optOutPage, err := p.UI().Open(values.Route{View: "approvals"})
	if err != nil {
		t.Fatal(err)
	}
	if optOutPage.Regions()[0].ViewKey() != "table" || optOutPage.Regions()[1].ViewKey() != "show" {
		t.Fatalf("opt-out view keys = %q / %q, want table / show", optOutPage.Regions()[0].ViewKey(), optOutPage.Regions()[1].ViewKey())
	}
	_ = approvalsPageText(t, p, p.UI().Mount(optOutPage))
}
