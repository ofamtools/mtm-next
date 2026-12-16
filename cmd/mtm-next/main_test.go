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
	if m.screen.ActiveRoute().Key() != "panes" || m.screen.Top().Page().Title() != "Live Panes" {
		t.Fatalf("default startup opened %s (%q), want panes (Live Panes)", m.screen.ActiveRoute().Key(), m.screen.Top().Page().Title())
	}
	if tabs := tabIDs(m.screen); !slices.Equal(tabs, []string{"panes"}) {
		t.Fatalf("default startup tabs %v, want only panes and no portal", tabs)
	}
	if !strings.Contains(m.lastEvt, "ctrl+q:Quit") {
		t.Fatalf("footer missing safe-quit binding: %s", m.lastEvt)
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
	if m.screen.ActiveRoute().View != "help" || region.Kind() != values.RegionList || region.ViewKey() != "picker" {
		t.Fatalf("? did not open the help collection: %s", m.screen.FormatSummary())
	}
	if want := []string{"keys", "verb", "label", "description"}; !slices.Equal(region.Columns(), want) {
		t.Fatalf("help columns %v, want %v", region.Columns(), want)
	}
	next, _ := m.step(values.KeyEvent{Key: "down"}, "down")
	m = next.(model)
	region, _ = m.screen.Top().Page().FocusedRegion()
	if region.Nav().Window().Cursor != 1 {
		t.Fatalf("help cursor = %d after Down", region.Nav().Window().Cursor)
	}
	send('/')
	for _, ch := range "app.help" {
		send(ch)
	}
	region, _ = m.screen.Top().Page().FocusedRegion()
	row, ok := region.Selected()
	if !ok || row.Field("verb").DisplayText() != "app.help" || row.Field("keys").DisplayText() != "?" ||
		row.Field("group").DisplayText() != "app" {
		t.Fatal("help filter did not find the app.help binding in the app group")
	}
}

func tabIDs(screen values.Screen) []string {
	var ids []string
	for _, page := range screen.Tabs().Pages() {
		ids = append(ids, page.ID())
	}
	return ids
}

// startupModel opens a model over a fresh store with the given settings.
func startupModel(t *testing.T, settings map[string]any, options ...subsystems.PrototypeOption) model {
	t.Helper()
	store, err := records.OpenStore(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range settings {
		setting, err := cfg.Load(values.Ref{Kind: "setting", ID: key})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := setting.Set("value", value); err != nil {
			t.Fatal(err)
		}
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg, options...)
	seedDemo(proto)
	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStartupPageSetting(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		settings map[string]any
		route    string
		title    string
	}{
		{"default is Live Panes", nil, "panes", "Live Panes"},
		{"outline opts out", map[string]any{"startup.page": "outline"}, "outline:task", "Tasks"},
		{"page with a kind", map[string]any{"startup.page": "index:task"}, "index:task", "Tasks"},
		{"portal only when asked", map[string]any{"startup.page": "portal"}, "portal", "Portal"},
		{"classic alternate applies", map[string]any{"startup.page": "outline", "pages.preferClassic": true}, "classic_outline", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := startupModel(t, tc.settings)
			page := m.screen.Top().Page()
			if got := m.screen.ActiveRoute().Key(); got != tc.route || tc.title != "" && page.Title() != tc.title {
				t.Fatalf("startup opened %s (%q), want %s (%q)", got, page.Title(), tc.route, tc.title)
			}
			if tabs := tabIDs(m.screen); len(tabs) != 1 || tabs[0] != page.ID() {
				t.Fatalf("startup tabs %v, want only %s", tabs, page.ID())
			}
			if m.screen.Top().Z() != 0 {
				t.Fatalf("startup opened an overlay: %s", m.screen.FormatSummary())
			}
		})
	}
}

func TestCollectionCreateStatusHintFollowsLiveBinding(t *testing.T) {
	m := startupModel(t, map[string]any{"startup.page": "agent_profiles"})
	const hint = "g c:create record"
	if !strings.HasPrefix(m.lastEvt, hint) {
		t.Fatalf("collection footer did not lead with the live create chord: %s", m.lastEvt)
	}
	next, _ := m.step(values.KeyEvent{Key: "?", Text: "?"}, "?")
	help := next.(model)
	if help.screen.Top().Z() != 1 || strings.Contains(help.lastEvt, hint) {
		t.Fatalf("overlay retained the collection's status hint: %s", help.lastEvt)
	}
}

// TestPortalOpensOnlyOnRequest keeps app.openPortal registered while
// startup and the first turns leave the Portal closed.
func TestPortalOpensOnlyOnRequest(t *testing.T) {
	t.Parallel()
	m := startupModel(t, nil)
	next, _ := m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	m = next.(model)
	if tabs := tabIDs(m.screen); slices.Contains(tabs, "portal") {
		t.Fatalf("portal opened without a request: %v", tabs)
	}
	screen, _, _, err := m.proto.Step(m.screen, values.CommandEvent{Command: values.Command{Verb: "app.openPortal"}}, m.target)
	if err != nil {
		t.Fatal(err)
	}
	if tabs := tabIDs(screen); !slices.Equal(tabs, []string{"panes", "portal"}) || screen.ActiveRoute().View != "portal" {
		t.Fatalf("app.openPortal left tabs %v on %s, want panes then an active portal", tabs, screen.ActiveRoute().Key())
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

func TestViewSpecOpensPageWithoutChangingStartup(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		spec     string
		settings map[string]any
		route    string
	}{
		{"pipeline_config", nil, "pipeline_config"},
		{"index:model", nil, "index:model"},
		{"outline", map[string]any{"pages.preferClassic": true}, "classic_outline"},
	} {
		m := startupModel(t, tc.settings)
		opened, err := newModelAt(m.proto, m.proto.RouteForSpec(tc.spec), "", "demo")
		if err != nil {
			t.Fatalf("--view %s: %v", tc.spec, err)
		}
		if got := opened.screen.ActiveRoute().Key(); got != tc.route {
			t.Errorf("--view %s opened %s, want %s", tc.spec, got, tc.route)
		}
		if got := m.proto.StartupRoute().View; got != "panes" {
			t.Errorf("--view %s changed the startup page to %s", tc.spec, got)
		}
	}
	m := startupModel(t, nil)
	if _, err := newModelAt(m.proto, m.proto.RouteForSpec("no_such_page"), "", "demo"); err == nil {
		t.Error("an unknown --view page opened")
	}
}
