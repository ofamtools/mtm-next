package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestSmokeWalksAllPagesAndPalette(t *testing.T) {
	dir := t.TempDir()
	filesystem.Register(filesystem.DefaultKey, filesystem.New(dir))
	t.Cleanup(func() { filesystem.Remove(filesystem.DefaultKey) })

	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	seedDemo(proto)

	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	if m.screen.ActiveRoute().Key() != "outline:task" || m.screen.Top().Page().Title() != "Tasks" {
		t.Fatalf("default startup opened %s (%q), want outline:task (Tasks)", m.screen.ActiveRoute().Key(), m.screen.Top().Page().Title())
	}
	if !strings.Contains(m.lastEvt, "Ctrl+Q Quit") || !strings.Contains(m.lastEvt, "? Help") {
		t.Fatalf("footer missing safe-quit or help hint: %s", m.lastEvt)
	}
	for _, noise := range []string{"key=", "Z=", "route="} {
		if strings.Contains(m.lastEvt, noise) {
			t.Fatalf("default user footer leaked debug telemetry %q: %s", noise, m.lastEvt)
		}
	}
	if w := utf8.RuneCountInString(m.lastEvt); w > 120 {
		t.Fatalf("120-col footer overflowed width: %d chars (%s)", w, m.lastEvt)
	}
	if err := runSmoke(m); err != nil {
		t.Fatalf("runSmoke: %v", err)
	}

	send := func(ch rune) {
		next, _ := m.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m = next.(model)
	}
	send('?')
	region, _ := m.screen.Top().Page().FocusedRegion()
	if m.screen.ActiveRoute().View != "help" || region.Kind() != values.RegionList || region.ViewKey() != "table" {
		t.Fatalf("? did not open the help collection: %s", m.screen.FormatSummary())
	}
	if want := []string{"key", "hint", "scope", "verb"}; !slices.Equal(region.Columns(), want) {
		t.Fatalf("help columns %v, want %v", region.Columns(), want)
	}
	send('j')
	region, _ = m.screen.Top().Page().FocusedRegion()
	if region.Nav().Window().Cursor != 1 {
		t.Fatalf("help cursor = %d after j", region.Nav().Window().Cursor)
	}
	send('/')
	for _, ch := range "app.help" {
		send(ch)
	}
	region, _ = m.screen.Top().Page().FocusedRegion()
	if n := region.Nav().VisibleItems().Len(); n != 1 {
		t.Fatalf("help filter returned %d rows, want 1", n)
	}
}

func TestNewModelHonorsTasksDefaultViewSetting(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	setting, err := cfg.Load(values.Ref{Kind: "setting", ID: "tasks.defaultView"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setting.Set("value", "table"); err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	if m.screen.ActiveRoute().Key() != "index:task" || m.screen.Top().Page().Title() != "Tasks" {
		t.Fatalf("newModel with tasks.defaultView=table opened %s (%q), want index:task (Tasks)",
			m.screen.ActiveRoute().Key(), m.screen.Top().Page().Title())
	}
}

func TestStatusBarWidthAwareAndDebugFlag(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	seedDemo(proto)

	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}

	// Default mode at 120 cols, 80 cols, and 60 cols must never overflow or leak telemetry.
	for _, width := range []int{120, 80, 60} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		resized := next.(model)
		bar := resized.lastEvt
		if got := utf8.RuneCountInString(bar); got > width {
			t.Errorf("width %d: status bar length %d exceeds width: %q", width, got, bar)
		}
		if !strings.Contains(bar, "? Help") {
			t.Errorf("width %d: status bar missing ? Help: %q", width, bar)
		}
		for _, noise := range []string{"key=", "Z=", "route="} {
			if strings.Contains(bar, noise) {
				t.Errorf("width %d: default status bar leaked %q: %q", width, noise, bar)
			}
		}
	}

	// Debug mode exposes raw telemetry (key=, Z=, route=).
	dbg := m.withDebug(true)
	for _, want := range []string{"mtm-next[demo]", "key=ready", "Z=0", "route=outline:task"} {
		if !strings.Contains(dbg.lastEvt, want) {
			t.Errorf("debug footer missing %q: %q", want, dbg.lastEvt)
		}
	}
}

func TestServeOnlyHostsMCPAndReviewDeckOnSamePort(t *testing.T) {
	for _, base := range []string{"", "https://review.example.invalid/"} {
		name, bind := "listener origin", ":0"
		if base != "" {
			name, bind = "public origin", "127.0.0.1:0"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Cleanup(func() { terminal.Remove(terminal.DefaultKey) })
			address := startHeadless(t, []string{
				"--db", filepath.Join(dir, "mtm.db"), "--socket", filepath.Join(dir, "no-daemon.sock"),
				"--serve-mcp", bind, "--serve-only", "--base-url", base,
			})
			id, deckURL := createHeadlessDeck(t, address)
			origin := address
			if base != "" {
				origin = strings.TrimRight(base, "/")
			}
			if want := origin + "/deck/" + id; deckURL != want {
				t.Fatalf("created deck URL = %q, want %q", deckURL, want)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/deck/"+id, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			html, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != http.StatusOK ||
				!strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") || !strings.Contains(string(html), "Headless Deck") {
				t.Fatalf("GET deck got %s (%v)", res.Status, err)
			}
		})
	}
}

type headlessOutput chan string

func (out headlessOutput) Write(p []byte) (int, error) {
	out <- string(p)
	return len(p), nil
}

func startHeadless(t *testing.T, args []string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	output := make(headlessOutput, 2)
	stopped := make(chan error, 1)
	go func() { stopped <- run(ctx, args, output) }()
	t.Cleanup(func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Errorf("headless mtm-next: %v", err)
		}
	})
	select {
	case line := <-output:
		address, ok := strings.CutPrefix(strings.TrimSpace(line), "serving mtm-next on ")
		if !ok || !strings.HasPrefix(address, "http://127.0.0.1:") && !strings.HasPrefix(address, "http://[::1]:") {
			t.Fatalf("invalid startup line: %q", line)
		}
		return address
	case <-ctx.Done():
		t.Fatal("headless mtm-next did not announce its listening URL")
		return ""
	}
}

func createHeadlessDeck(t *testing.T, address string) (id, webURL string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body := strings.NewReader(`{"jsonrpc":"2.0","id":"create","method":"tools/call","params":{"name":"decks.create","arguments":{"title":"Headless Deck"}}}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address+"/mcp", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var reply struct {
		Error  json.RawMessage
		Result struct {
			IsError           bool
			StructuredContent struct {
				Result struct {
					ID     string
					WebURL string
				}
			}
		}
	}
	if err := json.NewDecoder(res.Body).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	deck := reply.Result.StructuredContent.Result
	if res.StatusCode != http.StatusOK || reply.Error != nil || reply.Result.IsError || deck.ID == "" {
		t.Fatalf("decks.create got %s: %+v", res.Status, reply)
	}
	return deck.ID, deck.WebURL
}

func TestStatusHintsModesAndNarrowModalPinning(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	seedDemo(proto)

	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	stepKey := func(cur model, key string) model {
		next, _ := cur.step(values.KeyEvent{Key: key, Text: key}, key)
		return next.(model)
	}

	// 1. Text insert mode: Enter Submit · Esc Normal (never Esc Cancel or ? Help).
	filtering := stepKey(m, "/")
	if !strings.Contains(filtering.lastEvt, "Enter Submit") || !strings.Contains(filtering.lastEvt, "Esc Normal") {
		t.Errorf("insert status bar missing submit/normal hints: %q", filtering.lastEvt)
	}
	for _, forbidden := range []string{"Esc Cancel", "? Help"} {
		if strings.Contains(filtering.lastEvt, forbidden) {
			t.Errorf("insert status bar leaked %q: %q", forbidden, filtering.lastEvt)
		}
	}
	// Pressing Esc moves text input into normal mode where Esc Cancel applies.
	normal := stepKey(filtering, "esc")
	if !strings.Contains(normal.lastEvt, "Esc Cancel") || !strings.Contains(normal.lastEvt, "? Help") {
		t.Errorf("text normal status bar missing cancel/help hints: %q", normal.lastEvt)
	}

	// 2. Help overlay suppresses ? Help while keeping / Filter and Esc Close.
	help := stepKey(m, "?")
	if strings.Contains(help.lastEvt, "? Help") {
		t.Errorf("help overlay should suppress ? Help: %q", help.lastEvt)
	}
	for _, want := range []string{"Enter Select", "/ Filter", "Esc Close"} {
		if !strings.Contains(help.lastEvt, want) {
			t.Errorf("help overlay missing %q: %q", want, help.lastEvt)
		}
	}

	// 3. confirm_quit 2-option dialog suppresses / Filter while keeping Esc Close.
	confirm := stepKey(m, "ctrl+q")
	if confirm.screen.ActiveRoute().View != "confirm_quit" {
		t.Fatalf("ctrl+q opened %s, want confirm_quit", confirm.screen.ActiveRoute().Key())
	}
	if strings.Contains(confirm.lastEvt, "/ Filter") {
		t.Errorf("confirm_quit should suppress / Filter: %q", confirm.lastEvt)
	}
	for _, want := range []string{"Enter Select", "Esc Close", "? Help"} {
		if !strings.Contains(confirm.lastEvt, want) {
			t.Errorf("confirm_quit missing %q: %q", want, confirm.lastEvt)
		}
	}

	// 4. Command palette in picker-search shows Type filter · ↓/↑ Move · Enter Select · / Query · Esc Close
	// and suppresses ? Help (since ? is captured as filter text). At 60 cols Esc Close stays pinned.
	palette := stepKey(m, ":")
	for _, want := range []string{"Type filter", "↓/↑ Move", "Enter Select", "/ Query", "Esc Close"} {
		if !strings.Contains(palette.lastEvt, want) {
			t.Errorf("picker-search status bar missing %q: %q", want, palette.lastEvt)
		}
	}
	if strings.Contains(palette.lastEvt, "? Help") {
		t.Errorf("picker-search status bar leaked ? Help: %q", palette.lastEvt)
	}
	resized, _ := palette.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	narrow := resized.(model)
	if got := utf8.RuneCountInString(narrow.lastEvt); got > 60 {
		t.Errorf("60-col modal status bar overflowed (%d): %q", got, narrow.lastEvt)
	}
	if !strings.Contains(narrow.lastEvt, "Esc Close") {
		t.Errorf("60-col modal dropped Esc Close: %q", narrow.lastEvt)
	}
	if strings.Contains(narrow.lastEvt, "/ Filter") || strings.Contains(narrow.lastEvt, "? Help") {
		t.Errorf("60-col picker-search modal leaked stale hint: %q", narrow.lastEvt)
	}

	// 5. Error status line strips redundant err: prefix, collapses newlines, and clamps to width.
	longErr := errors.New("err: line one\nline two " + strings.Repeat("x", 120))
	formatted := formatStatusError(longErr, 60)
	if !strings.HasPrefix(formatted, "✖ line one line two ") || strings.Contains(formatted, "\n") || strings.Contains(formatted, "err:") {
		t.Errorf("unexpected formatted error: %q", formatted)
	}
	if got := utf8.RuneCountInString(formatted); got > 60 || !strings.HasSuffix(formatted, "…") {
		t.Errorf("formatted error did not clamp to 60 cols (%d): %q", got, formatted)
	}
}

func TestStatusHintsMultiSelectQueryShowEditChordAndTitleClamp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	seedDemo(proto)
	task, err := proto.Records().Create("task", values.Map{"title": "Verify status chrome"})
	if err != nil {
		t.Fatal(err)
	}

	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	stepKey := func(cur model, key string) model {
		next, _ := cur.step(values.KeyEvent{Key: key, Text: key}, key)
		return next.(model)
	}

	// 1. Active chord suppresses normal root hints and shows only Esc Cancel chord.
	chord := stepKey(m, "g")
	if chord.screen.Chord().Idle() {
		t.Fatal("expected g to start an active chord")
	}
	if !strings.Contains(chord.lastEvt, "Esc Cancel chord") {
		t.Errorf("active chord status bar missing Esc Cancel chord: %q", chord.lastEvt)
	}
	for _, forbidden := range []string{"Enter Open", "; Act", ": Palette", "? Help", "Ctrl+Q Quit"} {
		if strings.Contains(chord.lastEvt, forbidden) {
			t.Errorf("active chord status bar duplicated %q: %q", forbidden, chord.lastEvt)
		}
	}

	// 2. Show and Edit pages on Z=0 display Enter Edit instead of Enter Open.
	for _, view := range []string{"show", "edit"} {
		page, err := proto.UI().Open(task.Route(view))
		if err != nil {
			t.Fatalf("open %s: %v", view, err)
		}
		target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 30}}
		vm, err := mountModel(proto, page, target, "demo")
		if err != nil {
			t.Fatalf("mount %s: %v", view, err)
		}
		if !strings.Contains(vm.lastEvt, "Enter Edit") {
			t.Errorf("%s status bar missing Enter Edit: %q", view, vm.lastEvt)
		}
		if strings.Contains(vm.lastEvt, "Enter Open") {
			t.Errorf("%s status bar leaked Enter Open: %q", view, vm.lastEvt)
		}
	}

	// 3. Index table -> multi-select (V columns picker) and multi-select-browse.
	idxPage, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	idx, err := mountModel(proto, idxPage, values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 30}}, "demo")
	if err != nil {
		t.Fatal(err)
	}
	multi := stepKey(idx, "V")
	if multi.screen.Top().Z() == 0 {
		t.Fatalf("V did not open multi-select modal: %s", multi.screen.FormatSummary())
	}
	for _, want := range []string{"Type filter", "Space Toggle", "Ctrl+S Apply", "Esc Browse"} {
		if !strings.Contains(multi.lastEvt, want) {
			t.Errorf("multi-select status bar missing %q: %q", want, multi.lastEvt)
		}
	}
	for _, forbidden := range []string{"Enter Select", "/ Filter", "? Help"} {
		if strings.Contains(multi.lastEvt, forbidden) {
			t.Errorf("multi-select status bar leaked %q: %q", forbidden, multi.lastEvt)
		}
	}
	multiBrowse := stepKey(multi, "esc")
	for _, want := range []string{"Space Toggle", "Enter Apply", "/ Filter", "Esc Close"} {
		if !strings.Contains(multiBrowse.lastEvt, want) {
			t.Errorf("multi-select-browse status bar missing %q: %q", want, multiBrowse.lastEvt)
		}
	}

	// 4. Query modal: query-input, query-badges, query-config, and query-pattern modes.
	qInput := stepKey(stepKey(idx, "g"), "f")
	if qInput.screen.Top().Z() == 0 {
		t.Fatalf("g f did not open query modal: %s", qInput.screen.FormatSummary())
	}
	for _, want := range []string{"Tab Zone", "#f/#s/#g/#v Mode", "Enter Apply", "Esc Close"} {
		if !strings.Contains(qInput.lastEvt, want) {
			t.Errorf("query-input status bar missing %q: %q", want, qInput.lastEvt)
		}
	}
	for _, forbidden := range []string{"Tab Mode", "? Help"} {
		if strings.Contains(qInput.lastEvt, forbidden) {
			t.Errorf("query-input status bar leaked %q: %q", forbidden, qInput.lastEvt)
		}
	}
	// Narrow width compacts query status hints to Tab Zone · Enter Apply · Esc Close.
	narrowQuery := userStatusBar("demo", qInput.screen, 60)
	if got := utf8.RuneCountInString(narrowQuery); got > 60 {
		t.Errorf("60-col query status bar overflowed (%d): %q", got, narrowQuery)
	}
	for _, want := range []string{"Tab Zone", "Enter Apply", "Esc Close"} {
		if !strings.Contains(narrowQuery, want) {
			t.Errorf("60-col query status bar missing %q: %q", want, narrowQuery)
		}
	}
	if strings.Contains(narrowQuery, "#f/#s/#g/#v Mode") {
		t.Errorf("60-col query status bar did not compact long mode hint: %q", narrowQuery)
	}
	qTypedNext, _ := qInput.step(values.KeyEvent{Key: "paste", Text: "#f:title"}, "paste")
	qTyped := qTypedNext.(model)
	qBadges := stepKey(qTyped, "tab")
	qBadges = stepKey(qBadges, "space")
	qConfig := stepKey(qBadges, "tab")
	if _, region := qConfig.screen.Top().Page().FocusedLeaf(); region.LocalMode() != "query-config" {
		t.Fatalf("expected query-config mode, got %q", region.LocalMode())
	}
	for _, want := range []string{"Tab Zone", "#f/#s/#g/#v Mode", "Enter Apply", "Esc Close"} {
		if !strings.Contains(qConfig.lastEvt, want) {
			t.Errorf("query-config status bar missing %q: %q", want, qConfig.lastEvt)
		}
	}
	if strings.Contains(qConfig.lastEvt, "Tab Mode") {
		t.Errorf("query-config status bar leaked Tab Mode: %q", qConfig.lastEvt)
	}
	qPattern := stepKey(qConfig, "i")
	if _, region := qPattern.screen.Top().Page().FocusedLeaf(); region.LocalMode() != "query-pattern" {
		t.Fatalf("expected query-pattern mode, got %q", region.LocalMode())
	}
	for _, want := range []string{"Enter Apply", "Esc Back"} {
		if !strings.Contains(qPattern.lastEvt, want) {
			t.Errorf("query-pattern status bar missing %q: %q", want, qPattern.lastEvt)
		}
	}
	if strings.Contains(qPattern.lastEvt, "? Help") {
		t.Errorf("query-pattern status bar leaked ? Help: %q", qPattern.lastEvt)
	}

	// 5. Long page titles at width >= 100 are clamped so hints are never starved.
	longTitle := strings.Repeat("VeryLongProjectWorkspaceTitle", 4)
	longPage := values.NewPage(values.PageSpec{ID: "long-title", Title: longTitle})
	longScreen := proto.UI().Mount(longPage)
	for _, width := range []int{100, 120} {
		bar := userStatusBar("demo", longScreen, width)
		if got := utf8.RuneCountInString(bar); got > width {
			t.Errorf("width %d: long title status bar overflowed (%d): %q", width, got, bar)
		}
		if !strings.Contains(bar, "…") {
			t.Errorf("width %d: long title was not clamped with ellipsis: %q", width, bar)
		}
		for _, want := range []string{"Enter Open", "? Help"} {
			if !strings.Contains(bar, want) {
				t.Errorf("width %d: long title starved hint %q: %q", width, want, bar)
			}
		}
	}
}

func TestStatusHintsTerminalInputAndLeaderModes(t *testing.T) {
	dir := t.TempDir()
	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	peer := terminal.New(&terminalTestClient{})
	terminal.Register("", peer)
	t.Cleanup(func() { terminal.Remove("") })

	proto := subsystems.NewPrototype(store, nil)
	pane, err := proto.Records().Create("pane", values.Map{"title": "Shell"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(pane.Route("terminal"))
	if err != nil {
		t.Fatal(err)
	}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 24}}
	m, err := mountModel(proto, page, target, "demo")
	if err != nil {
		t.Fatal(err)
	}
	defer m.terminal.cancelTick()

	// Terminal browse mode shows i Input · n Shell · ; Act · ? Help (not Enter Open).
	for _, want := range []string{"i Input", "n Shell", "; Act", "? Help"} {
		if !strings.Contains(m.lastEvt, want) {
			t.Errorf("terminal browse status bar missing %q: %q", want, m.lastEvt)
		}
	}
	if strings.Contains(m.lastEvt, "Enter Open") {
		t.Errorf("terminal browse status bar leaked Enter Open: %q", m.lastEvt)
	}

	// Enter live terminal INPUT mode with 'i'.
	next, _ := m.step(values.KeyEvent{Key: "i", Text: "i"}, "i")
	typing := next.(model)
	for _, want := range []string{"Ctrl+A Esc Exit input", "Ctrl+A q Browse", "Ctrl+A h/l Focus"} {
		if !strings.Contains(typing.lastEvt, want) {
			t.Errorf("terminal INPUT status bar missing %q: %q", want, typing.lastEvt)
		}
	}
	for _, forbidden := range []string{"Enter Open", "? Help", "Ctrl+Q Quit"} {
		if strings.Contains(typing.lastEvt, forbidden) {
			t.Errorf("terminal INPUT status bar leaked PTY-swallowed %q: %q", forbidden, typing.lastEvt)
		}
	}

	// Press Ctrl+A to enter terminal-leader mode.
	next, _ = typing.step(values.KeyEvent{Key: "ctrl+a"}, "ctrl+a")
	leader := next.(model)
	for _, want := range []string{"Esc/q Browse", "z Zoom", "[ Scroll", "1-9 Tabs"} {
		if !strings.Contains(leader.lastEvt, want) {
			t.Errorf("terminal-leader status bar missing %q: %q", want, leader.lastEvt)
		}
	}
	for _, forbidden := range []string{"Esc Input", "? Help"} {
		if strings.Contains(leader.lastEvt, forbidden) {
			t.Errorf("terminal-leader status bar leaked %q: %q", forbidden, leader.lastEvt)
		}
	}
}

func TestStatusHintsThemePickerAndActPicker(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	seedDemo(proto)

	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	stepKey := func(cur model, key string) model {
		next, _ := cur.step(values.KeyEvent{Key: key, Text: key}, key)
		return next.(model)
	}

	// Theme Picker (g C) opens as a Z=1 overlay with Enter Apply · f Focus · Esc Close and Esc closes back to Z=0.
	themes := stepKey(stepKey(m, "g"), "C")
	if themes.screen.ActiveRoute().View != "theme_picker" || themes.screen.Top().Z() != 1 {
		t.Fatalf("g C opened %s (Z=%d), want theme_picker at Z=1", themes.screen.ActiveRoute().Key(), themes.screen.Top().Z())
	}
	for _, want := range []string{"Enter Apply", "f Focus", "Esc Close"} {
		if !strings.Contains(themes.lastEvt, want) {
			t.Errorf("theme_picker status bar missing %q: %q", want, themes.lastEvt)
		}
	}
	if strings.Contains(themes.lastEvt, "Enter Open") {
		t.Errorf("theme_picker status bar leaked Enter Open: %q", themes.lastEvt)
	}
	if closed := stepKey(themes, "esc"); closed.screen.Top().Z() != 0 {
		t.Fatalf("Esc did not close theme_picker overlay: Z=%d", closed.screen.Top().Z())
	}

	// Act Picker (;) distinguishes act-actions (Key Run) from act-context (Enter Actions, no Key Run).
	act := stepKey(m, ";")
	if act.screen.Top().Z() == 0 || act.screen.ActiveRoute().View != "act_picker" {
		t.Fatalf("; opened %s (Z=%d), want act_picker overlay", act.screen.ActiveRoute().Key(), act.screen.Top().Z())
	}
	for _, want := range []string{"Key Run", "Enter Select", "/ Filter", "Esc Close"} {
		if !strings.Contains(act.lastEvt, want) {
			t.Errorf("act_picker actions status bar missing %q: %q", want, act.lastEvt)
		}
	}
	actCtx := stepKey(act, "h")
	for _, want := range []string{"Enter Actions", "/ Filter", "Esc Close"} {
		if !strings.Contains(actCtx.lastEvt, want) {
			t.Errorf("act_picker context status bar missing %q: %q", want, actCtx.lastEvt)
		}
	}
	if strings.Contains(actCtx.lastEvt, "Key Run") {
		t.Errorf("act_picker context status bar leaked Key Run: %q", actCtx.lastEvt)
	}

	// Details Modal (g i) shows Enter Inspect on left context chain and switches to Enter Edit on right Show pane.
	details := stepKey(stepKey(m, "g"), "i")
	if details.screen.Top().Z() != 1 || details.screen.ActiveRoute().View != "details_modal" {
		t.Fatalf("g i opened %s (Z=%d), want details_modal at Z=1", details.screen.ActiveRoute().Key(), details.screen.Top().Z())
	}
	for _, want := range []string{"Enter Inspect", "Tab Panes", "Esc Close"} {
		if !strings.Contains(details.lastEvt, want) {
			t.Errorf("details_modal left status bar missing %q: %q", want, details.lastEvt)
		}
	}
	if strings.Contains(details.lastEvt, "/ Filter") || strings.Contains(details.lastEvt, "Enter Edit") {
		t.Errorf("details_modal left status bar leaked unexpected hint: %q", details.lastEvt)
	}
	detailsRight := stepKey(details, "tab")
	for _, want := range []string{"Enter Edit", "Tab Panes", "Esc Close"} {
		if !strings.Contains(detailsRight.lastEvt, want) {
			t.Errorf("details_modal right status bar missing %q: %q", want, detailsRight.lastEvt)
		}
	}
	if strings.Contains(detailsRight.lastEvt, "Enter Inspect") {
		t.Errorf("details_modal right status bar leaked Enter Inspect: %q", detailsRight.lastEvt)
	}
}

func TestIdleToastExpiryTickSchedulesPrunesAndStops(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := records.OpenStore(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg, subsystems.WithClock(func() time.Time { return now }))
	seedDemo(proto)

	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	m.toastTickInterval = time.Millisecond

	// Idle without toasts: no tick scheduled.
	if cmd := m.Init(); cmd != nil {
		t.Fatal("Init() scheduled a command when no toasts or terminals are active")
	}
	if m.toastTicking {
		t.Fatal("toastTicking should start false")
	}

	// Star a task to emit an info toast -> schedules a toast tick.
	next, cmd := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	m = next.(model)
	if len(m.screen.Notifications()) == 0 {
		t.Fatal("expected star action to emit a toast")
	}
	if !m.toastTicking || cmd == nil {
		t.Fatalf("active toast did not schedule expiry tick: ticking=%v cmd=%v", m.toastTicking, cmd != nil)
	}
	tok := m.toastTickToken

	// Stale token tick is ignored.
	next, staleCmd := m.Update(toastTickMsg{token: tok - 1})
	m = next.(model)
	if staleCmd != nil || !m.toastTicking {
		t.Fatalf("stale toast tick should be ignored: ticking=%v cmd=%v", m.toastTicking, staleCmd != nil)
	}

	// Tick before TTL expires keeps the toast and schedules the next tick.
	now = now.Add(2 * time.Second)
	next, cmd = m.Update(toastTickMsg{token: tok})
	m = next.(model)
	if len(m.screen.Notifications()) == 0 {
		t.Fatal("toast pruned prematurely at +2s")
	}
	if !m.toastTicking || cmd == nil {
		t.Fatalf("unexpired toast did not reschedule tick: ticking=%v cmd=%v", m.toastTicking, cmd != nil)
	}
	tok = m.toastTickToken

	// Tick after TTL expires prunes the toast while idle and stops ticking.
	now = now.Add(values.DefaultInfoToastTTL)
	next, cmd = m.Update(toastTickMsg{token: tok})
	m = next.(model)
	if got := m.screen.Notifications(); len(got) != 0 {
		t.Fatalf("expired toast not pruned on idle tick: %+v", got)
	}
	if m.toastTicking || cmd != nil {
		t.Fatalf("tick did not stop after all toasts expired: ticking=%v cmd=%v", m.toastTicking, cmd != nil)
	}
}
