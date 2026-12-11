package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
)

func drainCmds(m model, cmd tea.Cmd) model {
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == nil {
			continue
		}
		msg := cur()
		if msg == nil {
			continue
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		// Skip timers/terminal ticks; only drain async load messages.
		switch msg.(type) {
		case pageLoadedMsg, regionLoadedMsg:
			next, nextCmd := m.Update(msg)
			m = next.(model)
			if nextCmd != nil {
				queue = append(queue, nextCmd)
			}
		}
	}
	return m
}

func TestAsyncStartupShellMountAndHydration(t *testing.T) {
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
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg, subsystems.WithAsyncHost())
	seedDemo(proto)

	m, err := newModel(proto, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	if !m.screen.Top().Page().IsLoading() {
		t.Fatalf("expected async startup to mount shell in loading state")
	}
	if m.screen.ActiveRoute().Key() != "panes" {
		t.Fatalf("async startup opened %s, want panes (Live Panes)", m.screen.ActiveRoute().Key())
	}
	if !strings.Contains(m.frame.String(), "Loading Live Panes...") {
		t.Fatalf("expected loading placeholder in startup frame:\n%s", m.frame.String())
	}

	initCmd := m.Init()
	if initCmd == nil {
		t.Fatalf("expected Init() to return async load command")
	}
	m = drainCmds(m, initCmd)
	if m.screen.Top().Page().IsLoading() {
		t.Fatalf("expected Init() async load to hydrate startup page")
	}
	if frame := m.frame.String(); strings.Contains(frame, "Loading Live Panes...") || !strings.Contains(frame, "EVERYWHERE") {
		t.Fatalf("expected the hydrated Live Panes rail:\n%s", frame)
	}
	if tabs := tabIDs(m.screen); !slices.Equal(tabs, []string{"panes"}) {
		t.Fatalf("async startup tabs %v, want only panes and no portal", tabs)
	}

	tasks := startupModel(t, map[string]any{"startup.page": "outline"}, subsystems.WithAsyncHost())
	if !tasks.screen.Top().Page().IsLoading() || !strings.Contains(tasks.frame.String(), "Loading Tasks...") {
		t.Fatalf("startup.page=outline did not mount the loading Tasks shell:\n%s", tasks.frame.String())
	}
	tasks = drainCmds(tasks, tasks.Init())
	if !strings.Contains(tasks.frame.String(), "Auth token refresh") {
		t.Fatalf("expected seeded demo task after hydration:\n%s", tasks.frame.String())
	}

	// Switch to Approvals ('g A'), verify shell mount then async hydration via Bubble Tea commands.
	next, _ := m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	m = next.(model)
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
	m = next.(model)
	if !m.screen.Top().Page().IsLoading() || m.screen.ActiveRoute().View != "approvals" {
		t.Fatalf("expected loading approvals shell, got route=%s loading=%v", m.screen.ActiveRoute().Key(), m.screen.Top().Page().IsLoading())
	}
	m = drainCmds(m, cmd)
	if m.screen.Top().Page().IsLoading() {
		t.Fatalf("approvals page did not hydrate")
	}
	if !strings.Contains(m.frame.String(), "Approvals") {
		t.Fatalf("expected hydrated Approvals frame:\n%s", m.frame.String())
	}
}
