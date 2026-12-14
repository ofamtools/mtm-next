package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/daemon"
	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

func setDatabaseTestSetting(t *testing.T, cfg *config.Config, key string, value any) {
	t.Helper()
	rec, err := cfg.Load(values.Ref{Kind: "setting", ID: key})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Set("value", value); err != nil {
		t.Fatal(err)
	}
}

func databaseFixture(t *testing.T, path, title string) {
	t.Helper()
	store, err := records.OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := records.New(store).Create("task", values.Map{"id": "switch-record", "title": title, "workStatus": "open"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseEntryPointsUseConfiguredPath(t *testing.T) {
	home := daemonTestDir(t)
	t.Setenv("HOME", home)
	path := filepath.Join(home, "configured.db")
	cfg, err := config.New(defaultNextConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	setDatabaseTestSetting(t, cfg, "db.path", "~/configured.db")
	databaseFixture(t, path, "Configured path task")

	if err := runClip([]string{"put", "configured path clip"}, strings.NewReader(""), io.Discard, nil); err != nil {
		t.Fatalf("clip: %v", err)
	}
	const mcpNewTask = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"data.create","arguments":{"kind":"task","fields":{"title":"Configured MCP task"}}}}`
	var stdout bytes.Buffer
	if err := runMCP(context.Background(), []string{"serve"}, strings.NewReader(mcpNewTask+"\n"), &stdout); err != nil {
		t.Fatalf("MCP: %v", err)
	}
	if !strings.Contains(stdout.String(), "Configured MCP task") {
		t.Fatalf("MCP: %s", stdout.String())
	}

	address := startHeadless(t, []string{"--serve-only", "--serve-mcp", "127.0.0.1:0"})
	id, _ := createHeadlessDeck(t, address)
	socket := filepath.Join(home, "configured.sock")
	served := make(chan error, 1)
	go func() {
		_, err := daemonCommand(t, "serve", "--socket", socket, "--disable-mcp")
		served <- err
	}()
	t.Cleanup(func() {
		if _, err := daemonCommand(t, "stop", "--socket", socket); err != nil {
			t.Error(err)
			return
		}
		select {
		case err := <-served:
			if err != nil {
				t.Errorf("daemon serve: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("daemon did not exit")
		}
	})
	_ = waitDaemonRunning(t, socket)
	status, err := daemon.NewClient(socket).Status(context.Background())
	if err != nil || status.DBPath != path || status.ConfigDir != cfg.Dir() || status.DBSelection != daemon.DBResolved || status.DBSettingPath != "~/configured.db" {
		t.Fatalf("daemon resolved %+v, %v; want %s + %s", status, err, path, cfg.Dir())
	}

	store, err := records.OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rec := records.New(store)
	if _, err := rec.Load(values.Ref{Kind: "review_deck", ID: id}); err != nil {
		t.Fatalf("headless entrypoint did not write configured DB: %v", err)
	}
	var clip bytes.Buffer
	if err := runClip([]string{"get", "--db", path}, strings.NewReader(""), &clip, nil); err != nil ||
		strings.TrimSpace(clip.String()) != "configured path clip" {
		t.Fatalf("configured clip output %q: %v", clip.String(), err)
	}
}

func TestDatabaseSwitchRefreshesActivePageAndRetiresOldSession(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "a.db"), filepath.Join(dir, "b.db")
	databaseFixture(t, first, "Only the first database")
	databaseFixture(t, second, "Only the second database")
	cfg, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	setDatabaseTestSetting(t, cfg, "startup.page", "index:task")
	store, err := records.OpenStore(first)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	host := databaseHostOptions{}
	initial := newDatabaseSession(ctx, store, cfg, host)
	manager := &databaseManager{ctx: ctx, cfg: cfg, host: host, current: initial}
	defer manager.close()
	t.Cleanup(func() { terminal.Remove(terminal.DefaultKey) })
	m, err := newModel(initial.proto, "", "custom")
	if err != nil {
		t.Fatal(err)
	}
	m.session, m.databases = initial, manager
	if !strings.Contains(m.frame.String(), "Only the first database") {
		t.Fatalf("first DB did not render: %s", m.frame.String())
	}
	bad := filepath.Join(dir, "missing.db")
	if _, err := m.switchDatabase(bad, false, ""); err == nil || m.session != initial {
		t.Fatalf("switch to missing DB returned %v with session %p, expected %p", err, m.session, initial)
	}
	if _, err := os.Stat(bad); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed switch created target: %v", err)
	}
	oldRoute := m.screen.ActiveRoute().Key()
	if _, err := m.switchDatabase(second, true, ""); err != nil {
		t.Fatal(err)
	}
	if m.screen.ActiveRoute().Key() != oldRoute || !strings.Contains(m.frame.String(), "Only the second database") ||
		strings.Contains(m.frame.String(), "Only the first database") {
		t.Fatalf("switched route %s rendered %s", m.screen.ActiveRoute().Key(), m.frame.String())
	}
	if _, err := initial.store.LatestChangeSetNumber(); err == nil || initial.ctx.Err() == nil {
		t.Fatal("initial database store and effect context remained live")
	}
	if got := cfg.Settings().String("db.path", ""); got != second {
		t.Fatalf("persisted database path = %q, want %q", got, second)
	}
	if next, cmd := m.Update(databaseMessage{session: initial, message: tea.WindowSizeMsg{Width: 1, Height: 1}}); cmd != nil || next.(model).target.Size != m.target.Size {
		t.Fatal("a stale database completion reached the new model")
	}
}

func TestDatabaseSwitchHandsOffDaemonAndKeepsPane(t *testing.T) {
	dir := daemonTestDir(t)
	first, second := filepath.Join(dir, "a.db"), filepath.Join(dir, "b.db")
	databaseFixture(t, first, "Daemon DB A")
	databaseFixture(t, second, "Daemon DB B")
	cfg, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	setDatabaseTestSetting(t, cfg, "db.path", first)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	socket := filepath.Join(dir, "switch.sock")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, exe, "daemon", "serve", "--socket", socket, "--config-dir", dir, "--disable-mcp")
	child.Env = append(os.Environ(), envRunAsMain+"=1")
	child.Stderr = os.Stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	peer := daemon.NewClient(socket)
	defer func() {
		_ = peer.Shutdown(context.Background())
		_ = child.Wait()
	}()
	start := waitDaemonRunning(t, socket)
	if err := peer.OpenCommand(ctx, daemon.OpenRequest{ID: "switch-pane", Cwd: dir}, []string{"sh", "-c", "sleep 60"}); err != nil {
		t.Fatal(err)
	}
	if err := runDatabase(ctx, []string{"switch", "--config-dir", dir, "--socket", socket, second}, io.Discard); err != nil {
		t.Fatal(err)
	}
	finish, err := peer.Status(ctx)
	if err != nil || finish.DBPath != second || finish.PID != start.PID || finish.Generation <= start.Generation || finish.DBSelection != daemon.DBSession || finish.DBSettingPath != second {
		t.Fatalf("daemon handoff returned %+v, %v", finish, err)
	}
	panes, err := peer.List(ctx)
	if err != nil || len(panes) != 1 || panes[0].ID != "switch-pane" {
		t.Fatalf("daemon lost pane across database switch: %+v, %v", panes, err)
	}
}

func TestAutomaticDatabaseAlignmentRespectsDaemonSelection(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "current.db")
	selected := filepath.Join(dir, "selected.db")
	for _, want := range []struct {
		name, selection, setting, currentSetting string
		otherConfig                              bool
		align                                    bool
	}{
		{name: "resolved", selection: daemon.DBResolved, align: true},
		{name: "manual flags", selection: daemon.DBExplicit},
		{name: "old daemon without provenance"},
		{name: "session selection", selection: daemon.DBSession, setting: current, currentSetting: current},
		{name: "later persisted selection", selection: daemon.DBSession, setting: current, currentSetting: selected, align: true},
		{name: "another config", selection: daemon.DBResolved, otherConfig: true},
	} {
		t.Run(want.name, func(t *testing.T) {
			configDir := dir
			if want.otherConfig {
				configDir = filepath.Join(dir, "other")
			}
			info := terminal.DaemonInfo{
				DBPath: current, ConfigDir: configDir, DBSelection: want.selection, DBSettingPath: want.setting,
			}
			if got := shouldAlignDaemonDatabase(info, dir, want.currentSetting, selected); got != want.align {
				t.Fatalf("automatic alignment = %v, want %v", got, want.align)
			}
		})
	}
}

func TestDatabaseSessionUsesSharedPaneControl(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := records.OpenStore(filepath.Join(dir, "session.db"))
	if err != nil {
		t.Fatal(err)
	}
	session := newDatabaseSession(context.Background(), store, cfg, databaseHostOptions{
		panes: true, socket: filepath.Join(dir, "missing.sock"),
	})
	defer session.close()
	response := session.proto.Serving().HandleJSON([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pane.send","arguments":{"pane":"worker","text":"hello"}}}`))
	if !strings.Contains(string(response), "terminal: send worker:") {
		t.Fatalf("live session did not route through terminal pane control: %s", response)
	}
}
