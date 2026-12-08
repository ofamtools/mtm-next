package subsystems_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestR7PickerSearchSpaceAndVisibleEmptyCaret(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	if _, err := proto.Records().Create("task", values.Map{"title": "Picker space test"}); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	origin := proto.UI().Mount(page)
	size := values.Size{Width: 120, Height: 38}

	// Opening Command Palette in picker-search shows a visible caret before the placeholder.
	palette, plain := stepAtSize(t, proto, origin, values.KeyEvent{Key: ":", Text: ":"}, size)
	if !strings.Contains(plain, "▏Type to filter…") {
		t.Fatalf("empty active picker-search missing caret before placeholder:\n%s", plain)
	}

	// Typing "set field" with Space appends " " into the filter query instead of dropping it.
	cur := palette
	var typedPlain string
	for _, r := range "set field" {
		ev := values.KeyEvent{Key: string(r), Text: string(r)}
		if r == ' ' {
			ev = values.KeyEvent{Key: "space", Text: " "}
		}
		cur, typedPlain = stepAtSize(t, proto, cur, ev, size)
	}
	if got := paletteRegion(t, cur).Nav().Filter().Query; got != "set field" {
		t.Fatalf("palette filter query after typing space = %q, want %q", got, "set field")
	}
	if !strings.Contains(typedPlain, "set field▏") {
		t.Fatalf("palette filter bar missing %q:\n%s", "set field▏", typedPlain)
	}

	// Page Picker also shows the visible empty caret and accepts Space in queries like "File code".
	gScreen, _ := stepAtSize(t, proto, origin, values.KeyEvent{Key: "g", Text: "g"}, size)
	picker, pickerPlain := stepAtSize(t, proto, gScreen, values.KeyEvent{Key: "p", Text: "p"}, size)
	if !strings.Contains(pickerPlain, "▏Type to filter…") {
		t.Fatalf("empty page_picker missing caret before placeholder:\n%s", pickerPlain)
	}
	cur = picker
	for _, r := range "File code" {
		ev := values.KeyEvent{Key: string(r), Text: string(r)}
		if r == ' ' {
			ev = values.KeyEvent{Key: "space", Text: " "}
		}
		cur, _ = stepAtSize(t, proto, cur, ev, size)
	}
	reg := collectionRegion(t, cur)
	if got := reg.Nav().Filter().Query; got != "File code" {
		t.Fatalf("page_picker filter query = %q, want %q", got, "File code")
	}
	if sel, ok := reg.Selected(); !ok || !strings.EqualFold(sel.Title(), "File Code") {
		t.Fatalf("page_picker selected after 'File code' = %+v, want File Code", sel)
	}
}

func TestR7PortalFocusAllowsGlobalShortcutsWhenBadgesAbsentOrOutOfRange(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	project := createPortalRecord(t, proto, "project", values.Map{"title": "Portal Project"})
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Empty Pane", "project": project.Ref(), "runStatus": "running"})
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "portal.seedKind"}), "value", "project")

	// Case 1: pane-home in Focus has 0 activity badges — pressing 3/4/5/6 must jump to global workspaces.
	for _, tc := range []struct {
		key      string
		wantView string
	}{
		{"3", "explorer"},
		{"4", "configs"},
		{"5", "inbox"},
		{"6", "files"},
	} {
		h := mountTurns(t, proto)
		// Focus right pane (Focus -> pane-home in portal-feed mode with 0 activity badges).
		h.key("l")
		child, ok := h.region("focus").InnerTabs().ActivePage()
		if !ok || child.Route().View != "pane-home" {
			t.Fatalf("expected pane-home in focus, got %+v (ok=%t)", child.Route(), ok)
		}
		if got := len(child.Regions()[0].Nav().ActivityBadges()); got != 0 {
			t.Fatalf("pane-home badges = %d, want 0", got)
		}
		h.key(tc.key)
		if got := h.screen.ActiveRoute().View; got != tc.wantView {
			t.Fatalf("key %q from pane-home left view = %q, want %q", tc.key, got, tc.wantView)
		}
	}

	// Case 2: turns-feed with K=2 badges (Turns + Docs) toggles 1 and 2, while 3..8 fall through to global shortcuts.
	turn := createPortalRecord(t, proto, "turn", values.Map{"title": "Turn 1", "pane": pane.Ref(), "createdAt": "2026-12-08T09:00:00Z"})
	doc := createPortalRecord(t, proto, "document", values.Map{"title": "Only Doc", "body": "Doc body", "createdAt": "2026-12-08T09:00:01Z"})
	if _, err := turn.Relate("artifact", doc.Ref()); err != nil {
		t.Fatal(err)
	}
	h := mountTurns(t, proto)
	h.selectNavTitle("Turns")
	h.key("enter")
	child, ok := h.region("focus").InnerTabs().ActivePage()
	if !ok || child.Route().View != "turns-feed" {
		t.Fatalf("expected turns-feed in focus, got %+v (ok=%t)", child.Route(), ok)
	}
	feedRegion := child.Regions()[0]
	if got := len(feedRegion.Nav().ActivityBadges()); got != 2 {
		t.Fatalf("turns-feed badges = %d, want 2 (%+v)", got, feedRegion.Nav().ActivityBadges())
	}

	// Pressing 2 toggles badge 2 (Docs) without leaving Portal.
	h.key("2")
	if got := h.screen.ActiveRoute().View; got != "portal" {
		t.Fatalf("key '2' with 2 badges left portal -> %q", got)
	}
	child, _ = h.region("focus").InnerTabs().ActivePage()
	if badges := child.Regions()[0].Nav().ActivityBadges(); len(badges) != 2 || !badges[1].Selected() {
		t.Fatalf("key '2' did not toggle badge 2: %+v", badges)
	}

	// Pressing 3 (out of range for K=2 badges) falls through to global Explorer shortcut.
	h.key("3")
	if got := h.screen.ActiveRoute().View; got != "explorer" {
		t.Fatalf("key '3' with 2 badges left view = %q, want explorer", got)
	}
}

func TestR7EmptyTurnsFeedRendersEmptyState(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	project := createPortalRecord(t, proto, "project", values.Map{"title": "Empty Turns Project"})
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Quiet Pane", "project": project.Ref(), "runStatus": "running"})
	ref := pane.Ref()

	page, err := proto.UI().Open(values.Route{View: "turns-feed", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	for _, size := range []values.Size{{Width: 120, Height: 38}, {Width: 80, Height: 23}} {
		frame, err := proto.Rendering().Paint(proto.UI().Project(screen), values.RenderTarget{Surface: values.SurfaceTerminal, Size: size})
		if err != nil {
			t.Fatal(err)
		}
		plain := rendering.StripEscapes(frame.String())
		if !strings.Contains(plain, "No turns yet") {
			t.Fatalf("empty turns-feed at %dx%d missing empty state:\n%s", size.Width, size.Height, plain)
		}
	}

	// Default cards empty state falls back to "No items yet" when emptyText is unset.
	views := ui.NewViewRegistry(nil)
	emptyNav := values.NewNav("Cards", values.RecordSet{})
	node, err := views.Build("cards", values.ViewInput{Nav: &emptyNav})
	if err != nil {
		t.Fatal(err)
	}
	if len(node.Children) != 1 || node.Children[0].Props["text"] != "No items yet" {
		t.Fatalf("empty cards children = %+v, want single 'No items yet' text node", node.Children)
	}
}

func TestR7FilesEnterSubdirResetsCursorAndRefreshesPreview(t *testing.T) {
	root := t.TempDir()
	files := filesystem.New(root)
	root = files.Root()
	sub := filepath.Join(root, "sub")
	empty := filepath.Join(root, "empty")
	for _, dir := range []string{
		filepath.Join(root, "dir1"),
		filepath.Join(root, "dir2"),
		filepath.Join(root, "dir3"),
		empty,
		sub,
	} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("root "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sub, "alpha.go"), []byte("package alpha\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "beta.go"), []byte("package beta\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	prev, hadPrev := filesystem.Get(filesystem.DefaultKey)
	filesystem.Register(filesystem.DefaultKey, files)
	t.Cleanup(func() {
		if hadPrev {
			filesystem.Register(filesystem.DefaultKey, prev)
		} else {
			filesystem.Remove(filesystem.DefaultKey)
		}
	})

	proto, _ := openConfiguredPrototype(t, t.TempDir())
	base, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(base)
	size := values.Size{Width: 140, Height: 35}

	press := func(keys ...string) string {
		t.Helper()
		var plain string
		for _, k := range keys {
			screen, plain = stepAtSize(t, proto, screen, values.KeyEvent{Key: k}, size)
		}
		return plain
	}

	press("6")
	entries := screen.Top().Page().Regions()[0]
	items := entries.Nav().VisibleItems().Items()
	subIdx := -1
	for i, item := range items {
		if item.Title() == "sub/" {
			subIdx = i
			break
		}
	}
	if subIdx < 4 {
		t.Fatalf("expected sub/ at index >= 4 (larger than sub/'s 2 items), got idx=%d in %v", subIdx, items)
	}
	// Move down to sub/ (row >= 4, which exceeds sub/'s 2 items).
	for range subIdx {
		press("j")
	}
	if got := screen.Top().Page().Regions()[0].Nav().Window().Cursor; got != subIdx {
		t.Fatalf("cursor before enter = %d, want %d", got, subIdx)
	}

	// Entering sub/ from row >= 4 resets cursor to 0 (not clamped to 1) and refreshes right preview to alpha.go.
	plain := press("enter")
	page := screen.Top().Page()
	entries, preview := page.Regions()[0], page.Regions()[1]
	if files.CurrentDir() != sub {
		t.Fatalf("CurrentDir = %q, want %q", files.CurrentDir(), sub)
	}
	if got := entries.Nav().Window().Cursor; got != 0 {
		t.Fatalf("cursor after entering sub/ = %d, want 0", got)
	}
	if sel, ok := entries.Selected(); !ok || sel.Title() != "alpha.go" {
		t.Fatalf("selected after entering sub/ = %+v, want alpha.go", sel)
	}
	child, ok := preview.InnerTabs().ActivePage()
	if !ok || !strings.Contains(child.Title(), "alpha.go") {
		t.Fatalf("right preview after entering sub/ = %+v (ok=%t), want alpha.go (not stale sub/)", child.Title(), ok)
	}
	if !strings.Contains(plain, "[alpha.go *]") || !strings.Contains(plain, "sub/alpha.go") || strings.Contains(plain, "[sub/ *]") {
		t.Fatalf("right preview frame did not refresh to alpha.go:\n%s", plain)
	}

	// Move to row 1 (beta.go) and press '-' (parentDir): cursor resets to 0 and preview updates to parent's first entry.
	press("j")
	if got := screen.Top().Page().Regions()[0].Nav().Window().Cursor; got != 1 {
		t.Fatalf("cursor on beta.go = %d, want 1", got)
	}
	press("-")
	page = screen.Top().Page()
	entries, preview = page.Regions()[0], page.Regions()[1]
	if files.CurrentDir() != root {
		t.Fatalf("CurrentDir after '-' = %q, want %q", files.CurrentDir(), root)
	}
	if got := entries.Nav().Window().Cursor; got != 0 {
		t.Fatalf("cursor after '-' = %d, want 0", got)
	}
	firstParent, _ := entries.Selected()
	child, ok = preview.InnerTabs().ActivePage()
	if !ok || !strings.Contains(child.Title(), strings.TrimSuffix(firstParent.Title(), "/")) {
		t.Fatalf("right preview after '-' = %q (ok=%t), want %q", child.Title(), ok, firstParent.Title())
	}

	// Entering empty/ clears the stale preview tab instead of leaving the parent's preview visible.
	// Find empty/ and enter it.
	emptyIdx := -1
	for i, item := range entries.Nav().VisibleItems().Items() {
		if item.Title() == "empty/" {
			emptyIdx = i
			break
		}
	}
	for range emptyIdx {
		press("j")
	}
	emptyPlain := press("enter")
	page = screen.Top().Page()
	entries, preview = page.Regions()[0], page.Regions()[1]
	if files.CurrentDir() != empty || entries.Nav().VisibleItems().Len() != 0 {
		t.Fatalf("expected empty dir %s, got %s (%d items)", empty, files.CurrentDir(), entries.Nav().VisibleItems().Len())
	}
	if preview.InnerTabs().Len() != 0 {
		t.Fatalf("empty dir retained stale preview tab: %+v", preview.InnerTabs().Pages())
	}
	if !strings.Contains(emptyPlain, "Select a file or folder to inspect") {
		t.Fatalf("empty dir right pane missing empty prompt:\n%s", emptyPlain)
	}
}

func TestR7CommandPaletteContextRankingAndDistinctTitles(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	if _, err := proto.Records().Create("task", values.Map{"title": "Palette ranking task"}); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	origin := proto.UI().Mount(page)
	size := values.Size{Width: 120, Height: 38}

	palette, _ := stepAtSize(t, proto, origin, values.KeyEvent{Key: ":", Text: ":"}, size)
	allRows := paletteRegion(t, palette).Nav().Items().Items()
	allCatalog := proto.Catalog().Open().AllVerbs()
	if len(allRows) < len(allCatalog) {
		t.Fatalf("palette hid catalog verbs: got %d rows, catalog has %d (Law #1 violation)", len(allRows), len(allCatalog))
	}

	byVerb := map[string]values.Record{}
	for _, row := range allRows {
		verb := row.Field("verb").DisplayText()
		if _, seen := byVerb[verb]; !seen {
			byVerb[verb] = row
		}
	}

	// Distinct titles and "Other scope · " prefix for out-of-context verbs.
	wantTitles := map[string]string{
		"bindings.open": "Open bindings",
		"captures.open": "Open captures",
		"change.open":   "Open change",
	}
	for verb, wantTitle := range wantTitles {
		rec, ok := byVerb[verb]
		if !ok {
			t.Fatalf("palette missing catalog verb %q", verb)
		}
		if got := rec.Title(); got != wantTitle {
			t.Errorf("%s title = %q, want %q", verb, got, wantTitle)
		}
		if inCtx, ok := rec.Field("inContext").AsBool(); !ok || inCtx {
			t.Errorf("%s inContext = (%v, %v), want (false, true)", verb, inCtx, ok)
		}
		if desc := rec.Field("description").DisplayText(); !strings.HasPrefix(desc, "Other scope · ") {
			t.Errorf("%s description = %q, want prefix %q", verb, desc, "Other scope · ")
		}
	}

	// Active-context verbs are tagged inContext=true and keep their scope label.
	for _, activeVerb := range []string{"route.open", "task.openLane"} {
		rec, ok := byVerb[activeVerb]
		if !ok {
			t.Fatalf("palette missing active verb %q", activeVerb)
		}
		if inCtx, ok := rec.Field("inContext").AsBool(); !ok || !inCtx {
			t.Errorf("%s inContext = (%v, %v), want (true, true)", activeVerb, inCtx, ok)
		}
		if desc := rec.Field("description").DisplayText(); strings.HasPrefix(desc, "Other scope · ") {
			t.Errorf("%s description unexpectedly marked Other scope: %q", activeVerb, desc)
		}
	}

	// Typing "open" puts active-context matches strictly ahead of out-of-context catalog verbs.
	cur := palette
	for _, ch := range []string{"o", "p", "e", "n"} {
		cur, _ = stepAtSize(t, proto, cur, values.KeyEvent{Key: ch, Text: ch}, size)
	}
	visible := paletteRegion(t, cur).Nav().VisibleItems().Items()
	if len(visible) == 0 {
		t.Fatal("typing 'open' returned 0 matches")
	}
	if got := visible[0].Field("verb").DisplayText(); got != "route.open" {
		t.Fatalf("row 0 after typing 'open' = %q (%q), want active-context route.open", got, visible[0].Title())
	}
	seenOutOfContext := false
	for i, row := range visible {
		inCtx, _ := row.Field("inContext").AsBool()
		if !inCtx {
			seenOutOfContext = true
		} else if seenOutOfContext {
			t.Fatalf("active-context verb %q at row %d ranked after out-of-context verbs", row.Field("verb").DisplayText(), i)
		}
	}
	if !seenOutOfContext {
		t.Fatal("expected out-of-context 'open' catalog verbs to remain inspectable below active matches")
	}

	// Clearing and typing "open bindings" finds bindings.open at row 0.
	cur, _ = stepAtSize(t, proto, cur, values.KeyEvent{Key: "ctrl+u"}, size)
	for _, r := range "open bindings" {
		ev := values.KeyEvent{Key: string(r), Text: string(r)}
		if r == ' ' {
			ev = values.KeyEvent{Key: "space", Text: " "}
		}
		cur, _ = stepAtSize(t, proto, cur, ev, size)
	}
	if sel, ok := paletteRegion(t, cur).Selected(); !ok || sel.Field("verb").DisplayText() != "bindings.open" {
		t.Fatalf("selected after typing 'open bindings' = %+v, want bindings.open", sel)
	}
}
