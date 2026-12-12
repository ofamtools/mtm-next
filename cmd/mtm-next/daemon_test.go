package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

// envRunAsMain makes this test binary behave as mtm-next itself. The daemon
// autostart launches os.Executable() as "daemon serve", which under go test
// is this binary.
const envRunAsMain = "MTM_NEXT_TEST_RUN_AS_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(envRunAsMain) == "1" {
		if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type daemonTestSettings map[string]bool

func (s daemonTestSettings) String(_, fallback string) string { return fallback }
func (s daemonTestSettings) Int(_ string, fallback int) int   { return fallback }
func (s daemonTestSettings) Bool(key string, fallback bool) bool {
	if value, ok := s[key]; ok {
		return value
	}
	return fallback
}

func TestDaemonEnabled(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings values.SettingsReader
		env      string
		want     bool
	}{
		{name: "default", settings: daemonTestSettings{}, want: true},
		{name: "no settings", want: true},
		{name: "setting on", settings: daemonTestSettings{"terminal.daemon": true}, want: true},
		{name: "setting off", settings: daemonTestSettings{"terminal.daemon": false}},
		{name: "MTM_NO_DAEMON=1", settings: daemonTestSettings{"terminal.daemon": true}, env: "1"},
		{name: "MTM_NO_DAEMON=true", settings: daemonTestSettings{}, env: " TRUE "},
		{name: "MTM_NO_DAEMON=0", settings: daemonTestSettings{}, env: "0", want: true},
		{name: "MTM_NO_DAEMON=0, setting off", settings: daemonTestSettings{"terminal.daemon": false}, env: "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(key string) string {
				if key != "MTM_NO_DAEMON" {
					t.Errorf("read %s", key)
				}
				return tc.env
			}
			if got := daemonEnabled(tc.settings, getenv); got != tc.want {
				t.Fatalf("daemonEnabled = %t, want %t", got, tc.want)
			}
		})
	}
}

// daemonTestDir is a short directory: a Unix socket path has a length limit.
func daemonTestDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "mtm-next-d-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("MTM_CONFIG_DIR", dir)
	t.Setenv("MTM_SOCKET", filepath.Join(dir, "unused.sock"))
	return dir
}

func daemonCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(context.Background(), append([]string{"daemon"}, args...), &out)
	return out.String(), err
}

func daemonStatusJSON(t *testing.T, socket string) daemonStatusOutput {
	t.Helper()
	out, err := daemonCommand(t, "status", "--json", "--socket", socket)
	if err != nil {
		t.Fatalf("daemon status --json: %v", err)
	}
	var status daemonStatusOutput
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("daemon status --json printed %q: %v", out, err)
	}
	return status
}

func waitDaemonRunning(t *testing.T, socket string) daemonStatusOutput {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		if status := daemonStatusJSON(t, socket); status.Running {
			return status
		}
	}
	t.Fatalf("no daemon answered on %s", socket)
	return daemonStatusOutput{}
}

func TestDaemonServeStatusStop(t *testing.T) {
	dir := daemonTestDir(t)
	socket, db := filepath.Join(dir, "mtm.sock"), filepath.Join(dir, "matomeru.db")

	if status := daemonStatusJSON(t, socket); status.Running || status.Socket != socket || status.PID != 0 {
		t.Fatalf("status of a dead socket = %+v", status)
	}
	if out, err := daemonCommand(t, "status", "--socket", socket); err != nil || !strings.Contains(out, "running:   false") {
		t.Fatalf("status of a dead socket = %q, %v", out, err)
	}
	for _, args := range [][]string{{"stop", "--socket", socket}, {"reset", "--socket", socket}, {"upgrade", "--socket", socket}, {"restart"}, {}} {
		if out, err := daemonCommand(t, args...); err == nil {
			t.Errorf("daemon %v with no daemon succeeded: %q", args, out)
		}
	}

	served := make(chan error, 1)
	go func() {
		_, err := daemonCommand(t, "serve", "--socket", socket, "--db", db, "--config-dir", dir, "--mcp-addr", "127.0.0.1:0")
		served <- err
	}()
	status := waitDaemonRunning(t, socket)
	if status.PID != os.Getpid() || status.Socket != socket || status.MCPURL == "" || status.Generation != 1 || status.PaneCount != 0 {
		t.Fatalf("status of the served daemon = %+v", status)
	}
	mcpResp, err := http.Post(status.MCPURL+"/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	mcpResp.Body.Close()
	if mcpResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /mcp status = %d, want 200", mcpResp.StatusCode)
	}
	if out, err := daemonCommand(t, "status", "--socket", socket); err != nil || !strings.Contains(out, "running:   true") || !strings.Contains(out, socket) {
		t.Fatalf("status = %q, %v", out, err)
	}

	// A daemon that already answers is used as it is: nothing is spawned.
	info, err := ensureDaemon(context.Background(), socket, db, dir)
	if err != nil || !info.Running || info.PID != os.Getpid() {
		t.Fatalf("ensureDaemon with a running daemon = %+v, %v", info, err)
	}

	if out, err := daemonCommand(t, "reset", "--socket", socket); err != nil || !strings.Contains(out, "reset daemon on "+socket) {
		t.Fatalf("reset = %q, %v", out, err)
	}
	if out, err := daemonCommand(t, "stop", "--json", "--socket", socket); err != nil || !strings.Contains(out, `"action": "stop"`) {
		t.Fatalf("stop = %q, %v", out, err)
	}
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("daemon serve returned %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("daemon serve did not return after stop")
	}
	if status := daemonStatusJSON(t, socket); status.Running {
		t.Fatalf("status after stop = %+v", status)
	}
}

// With no daemon on the socket, the TUI's autostart spawns this binary as
// "daemon serve" over the TUI's DB, and that daemon's first act is to mark
// the panes of the daemon before it dead.
func TestEnsureDaemonSpawnsADaemonThatReconcilesStalePanes(t *testing.T) {
	dir := daemonTestDir(t)
	t.Setenv(envRunAsMain, "1")
	socket, db := filepath.Join(dir, "mtm.sock"), filepath.Join(dir, "matomeru.db")

	store, err := records.OpenStore(db)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := records.New(store).Create("pane", values.Map{"title": "Before the restart", "runStatus": "running"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	// A cold start of a race-built test binary can outlast the TUI's timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	info, err := terminal.EnsureDaemon(ctx, socket, db, dir)
	t.Cleanup(func() { _, _ = daemonCommand(t, "stop", "--socket", socket) })
	if err != nil || !info.Running || info.PID == os.Getpid() || info.PID <= 0 || info.Socket != socket {
		t.Fatalf("EnsureDaemon with no daemon = %+v, %v", info, err)
	}
	again, err := ensureDaemon(context.Background(), socket, db, dir)
	if err != nil || again.PID != info.PID {
		t.Fatalf("second ensureDaemon = %+v, %v, want the spawned daemon %d", again, err, info.PID)
	}

	store, err = records.OpenStore(db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pane, err := records.New(store).Load(stale.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if got := pane.Field("runStatus").DisplayText(); got != "dead" {
		t.Fatalf("stale pane runStatus after the daemon's boot = %q, want dead", got)
	}
}
