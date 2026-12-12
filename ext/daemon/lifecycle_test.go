package daemon

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	mtmdaemon "ofam.dev/mtm-next/daemon"
)

func TestEnsureRunningStartsADaemonOnlyWhenNoneAnswers(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "mtm-ensure-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "mtm.sock")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if info, err := Status(ctx, socket); err == nil || info.Running || info.Socket != socket {
		t.Fatalf("Status with no daemon = %+v, %v", info, err)
	}

	served := make(chan error, 1)
	launches := 0
	launch := func(got string) error {
		launches++
		if got != socket {
			t.Errorf("launcher socket = %q, want %q", got, socket)
		}
		go func() {
			served <- Serve(context.Background(), ServeConfig{SocketPath: got, ConfigDir: dir, DisableMCP: true})
		}()
		return nil
	}
	started, err := ensureRunning(ctx, socket, launch)
	if err != nil || !started.Running || started.PID != os.Getpid() || started.Socket != socket || launches != 1 {
		t.Fatalf("first EnsureRunning = %+v, %v after %d launches", started, err, launches)
	}
	again, err := ensureRunning(ctx, socket, launch)
	if err != nil || again.PID != started.PID || launches != 1 {
		t.Fatalf("second EnsureRunning = %+v, %v after %d launches, want the running daemon", again, err, launches)
	}

	if err := Reset(ctx, socket); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if info, err := Status(ctx, socket); err != nil || !info.Running {
		t.Fatalf("Status after Reset = %+v, %v", info, err)
	}
	if err := Stop(ctx, socket); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-served; err != nil {
		t.Fatalf("Serve returned %v", err)
	}
	if _, err := Status(ctx, socket); err == nil {
		t.Fatal("daemon still answers after Stop")
	}
}

func TestServeArgsMatchTheDaemonServeCommandLine(t *testing.T) {
	for _, tc := range []struct {
		db, configDir string
		want          []string
	}{
		{want: []string{"daemon", "serve", "--socket", "/s"}},
		{db: "/d.db", configDir: "/cfg", want: []string{"daemon", "serve", "--socket", "/s", "--db", "/d.db", "--config-dir", "/cfg"}},
	} {
		if got := serveArgs("/s", tc.db, tc.configDir); !slices.Equal(got, tc.want) {
			t.Errorf("serveArgs(%q, %q) = %v, want %v", tc.db, tc.configDir, got, tc.want)
		}
	}
	// HarnessCommand and the probe stay one implementation with the daemon's.
	t.Setenv("MTM_CONFIG_DIR", t.TempDir())
	if got, want := HarnessCommand("codex"), mtmdaemon.HarnessCommand(mtmdaemon.DefaultConfigDir(), "codex"); got != want {
		t.Errorf("HarnessCommand = %q, want the daemon's %q", got, want)
	}
}
