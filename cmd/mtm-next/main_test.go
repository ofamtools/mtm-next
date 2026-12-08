package main

import (
	"context"
	"encoding/json"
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
	if want := []string{"scope", "key", "verb", "owner", "hint"}; !slices.Equal(region.Columns(), want) {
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
