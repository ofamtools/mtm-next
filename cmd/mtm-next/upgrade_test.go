package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/terminal"
)

type fakeDaemonUpgrader struct {
	running     bool
	panes       int
	upgradeErr  error
	upgradedBin string
}

func (f *fakeDaemonUpgrader) DaemonRunning(context.Context) (bool, int, error) {
	return f.running, f.panes, nil
}

func (f *fakeDaemonUpgrader) Upgrade(_ context.Context, binary string) (terminal.DaemonUpgradeResult, error) {
	f.upgradedBin = binary
	if f.upgradeErr != nil {
		return terminal.DaemonUpgradeResult{}, f.upgradeErr
	}
	return terminal.DaemonUpgradeResult{PID: 42, Binary: binary, PaneCount: f.panes, Generation: 2}, nil
}

func touchBin(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestResolveUpgradeBinaryAndCrossNameSwitch(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	homeBin := filepath.Join(home, "bin")
	mtmNext := filepath.Join(homeBin, "mtm-next")
	mtm := filepath.Join(homeBin, "mtm")
	touchBin(t, mtmNext)
	touchBin(t, mtm)

	noPath := func(string) (string, error) { return "", errors.New("not in PATH") }

	// 1. Auto stays on mtm-next when installed.
	got, switched, err := filesystem.ResolveUpgradeBinary("auto", mtmNext, homeBin, noPath, os.Stat)
	if err != nil || got != mtmNext || switched {
		t.Fatalf("auto mtm-next = (%q, %v, %v)", got, switched, err)
	}

	// 2. Explicit switch mtm-next -> mtm.
	got, switched, err = filesystem.ResolveUpgradeBinary("mtm", mtmNext, homeBin, noPath, os.Stat)
	if err != nil || got != mtm || !switched {
		t.Fatalf("switch to mtm = (%q, %v, %v)", got, switched, err)
	}

	// 3. Explicit switch mtm -> mtm-next.
	got, switched, err = filesystem.ResolveUpgradeBinary("mtm-next", mtm, homeBin, noPath, os.Stat)
	if err != nil || got != mtmNext || !switched {
		t.Fatalf("switch to mtm-next = (%q, %v, %v)", got, switched, err)
	}

	// 4. Auto fallback when mtm-next was renamed to mtm!
	if err := os.Remove(mtmNext); err != nil {
		t.Fatal(err)
	}
	got, switched, err = filesystem.ResolveUpgradeBinary("auto", mtmNext, homeBin, noPath, os.Stat)
	if err != nil || got != mtm || !switched {
		t.Fatalf("auto fallback mtm-next->mtm = (%q, %v, %v)", got, switched, err)
	}
}

func TestPerformUpgradeHandoffAndExec(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	homeBin := filepath.Join(home, "bin")
	mtmNext := filepath.Join(homeBin, "mtm-next")
	mtm := filepath.Join(homeBin, "mtm")
	touchBin(t, mtmNext)
	touchBin(t, mtm)

	// 1. Same binary preserves args and upgrades running daemon with zero-downtime handoff.
	var execPath string
	var execArgv []string
	daemonMock := &fakeDaemonUpgrader{running: true, panes: 3}
	hooks := upgradeHooks{
		currentExe: func() (string, error) { return mtmNext, nil },
		homeDir:    func() (string, error) { return home, nil },
		lookPath:   func(string) (string, error) { return "", errors.New("not found") },
		stat:       os.Stat,
		connect:    func(string) daemonUpgradeClient { return daemonMock },
		execFn: func(argv0 string, argv []string, _ []string) error {
			execPath = argv0
			execArgv = argv
			return nil
		},
		environ: func() []string { return []string{"HOME=" + home} },
	}
	var stderr bytes.Buffer
	err := performUpgradeWithHooks(context.Background(), upgradeRequest{Binary: "auto"}, "", []string{mtmNext, "--theme", "nord"}, &stderr, hooks)
	if err != nil {
		t.Fatalf("performUpgrade: %v", err)
	}
	if daemonMock.upgradedBin != mtmNext {
		t.Fatalf("daemon upgraded with %q, want %q", daemonMock.upgradedBin, mtmNext)
	}
	if execPath != mtmNext || !slices.Equal(execArgv, []string{mtmNext, "--theme", "nord"}) {
		t.Fatalf("exec = (%q, %v), want preserved args", execPath, execArgv)
	}

	// 2. Switching mtm-next -> mtm strips incompatible args and survives a daemon that refuses handoff without failing exec.
	daemonMock.upgradeErr = errors.New("handoff unsupported")
	stderr.Reset()
	err = performUpgradeWithHooks(context.Background(), upgradeRequest{Binary: "mtm"}, "", []string{mtmNext, "--demo"}, &stderr, hooks)
	if err != nil {
		t.Fatalf("performUpgrade switch: %v", err)
	}
	if execPath != mtm || !slices.Equal(execArgv, []string{mtm}) {
		t.Fatalf("switched exec = (%q, %v), want [%q]", execPath, execArgv, mtm)
	}
	if !strings.Contains(stderr.String(), "keeping 3 live pane(s) untouched") {
		t.Fatalf("expected non-destructive daemon handoff warning, got %q", stderr.String())
	}
}
