package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/terminal"
)

// launchLog records what a launch did, in order.
type launchLog struct {
	steps    []string
	snapshot string
	daemon   terminal.TrialDaemonConfig
	trial    trialProcess
}

func (l *launchLog) String() string { return strings.Join(l.steps, " ") }

// launchFixture has one fresh, one unbuilt and one loose target, and touches
// nothing but temporary folders.
func launchFixture(t *testing.T) (launchHooks, *launchLog) {
	t.Helper()
	log := &launchLog{}
	fresh, unbuilt := trialWorktree("/w/fresh", "feat/fresh"), trialWorktree("/w/unbuilt", "feat/unbuilt")
	return launchHooks{
		prefix: launchTestPrefix, tempRoot: shortTempDir(t),
		workDir: func() (string, error) { return "/w/fresh", nil },
		worktrees: func(context.Context, string) ([]filesystem.TrialWorktree, error) {
			return []filesystem.TrialWorktree{fresh, unbuilt}, nil
		},
		binaries: func(prefix string) ([]filesystem.TrialBinary, error) {
			return []filesystem.TrialBinary{
				trialBinary(filesystem.TrialPath(prefix, "/w/fresh"), "/w/fresh", "now"), trialBinary(prefix+"loose", "", ""),
			}, nil
		},
		build: func(_ context.Context, worktree filesystem.TrialWorktree, output string) error {
			if output != filesystem.TrialPath(launchTestPrefix, worktree.Path) {
				t.Errorf("build output = %s", output)
			}
			log.steps = append(log.steps, "build:"+filepath.Base(worktree.Path))
			return nil
		},
		interactive: func() bool { return false },
		color:       func() bool { return false },
		pick: func(context.Context, []launchTarget, bool) (launchTarget, bool, error) {
			t.Error("the picker opened")
			return launchTarget{}, false, nil
		},
		snapshotDB: func(dstPath string) error {
			log.steps, log.snapshot = append(log.steps, "snapshot"), dstPath
			return os.WriteFile(dstPath, []byte("snapshot"), 0o600)
		},
		startDaemon: func(_ context.Context, cfg terminal.TrialDaemonConfig) (func(context.Context) error, error) {
			log.steps, log.daemon = append(log.steps, "daemon"), cfg
			return func(context.Context) error {
				if _, err := os.Stat(cfg.ConfigDir); err != nil {
					t.Errorf("the sandbox went before its daemon: %v", err)
				}
				log.steps = append(log.steps, "stop")
				return nil
			}, nil
		},
		runTrial: func(_ context.Context, trial trialProcess, _ <-chan os.Signal) error {
			log.steps, log.trial = append(log.steps, "run"), trial
			return nil
		},
		environ: func() []string { return []string{"PATH=/bin", "MTM_SOCKET=/owner/mtm.sock"} },
	}, log
}

func leftovers(t *testing.T, h launchHooks) int {
	t.Helper()
	entries, err := os.ReadDir(h.tempRoot)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestLaunchBuildsOnlyWhatIsNotFresh(t *testing.T) {
	for target, want := range map[string]string{
		"fresh": "daemon run stop", "unbuilt": "build:unbuilt daemon run stop", "mtm-next-qa-loose": "daemon run stop",
	} {
		h, log := launchFixture(t)
		var out, errs bytes.Buffer
		if err := launchWithHooks(context.Background(), launchOptions{target: target}, &out, &errs, h); err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		if log.String() != want || out.Len() != 0 {
			t.Errorf("%s: steps = %s, stdout %q, want %s", target, log, &out, want)
		}
		root := filepath.Dir(log.daemon.DBPath)
		sandbox := launchSandbox{root: root, run: root}
		if log.daemon.SocketPath != sandbox.socket() || strings.Join(log.trial.args, " ") != strings.Join(sandbox.argv(), " ") ||
			log.daemon.Binary != log.trial.path || strings.Contains(strings.Join(log.trial.env, " "), "/owner/") {
			t.Errorf("%s: daemon %+v and trial %+v do not share one sandbox", target, log.daemon, log.trial)
		}
		if n := leftovers(t, h); n != 0 {
			t.Errorf("%s: %d temporary folders left", target, n)
		}
	}
}

func TestLaunchKeepsANamedSandbox(t *testing.T) {
	h, log := launchFixture(t)
	dir := filepath.Join(h.tempRoot, "kept")
	if err := launchWithHooks(context.Background(), launchOptions{target: "fresh", sandboxDir: dir}, &bytes.Buffer{}, &bytes.Buffer{}, h); err != nil {
		t.Fatal(err)
	}
	if log.daemon.DBPath != filepath.Join(dir, "mtm.db") || leftovers(t, h) != 1 {
		t.Errorf("database = %s, %d folders", log.daemon.DBPath, leftovers(t, h))
	}
}

func TestLaunchSnapshotSeedsTheSandboxBeforeItsDaemon(t *testing.T) {
	h, log := launchFixture(t)
	var errs bytes.Buffer
	if err := launchWithHooks(context.Background(), launchOptions{target: "fresh", snapshot: true}, &bytes.Buffer{}, &errs, h); err != nil {
		t.Fatal(err)
	}
	if log.String() != "snapshot daemon run stop" || log.snapshot != log.daemon.DBPath || log.snapshot == "" ||
		!strings.Contains(errs.String(), "creating database snapshot...") || leftovers(t, h) != 0 {
		t.Errorf("steps = %s, snapshot %q, daemon database %q, stderr %q, %d folders left",
			log, log.snapshot, log.daemon.DBPath, &errs, leftovers(t, h))
	}

	h, log = launchFixture(t)
	h.interactive = func() bool { return true }
	h.pick = func(_ context.Context, targets []launchTarget, _ bool) (launchTarget, bool, error) {
		log.steps = append(log.steps, "pick")
		return targets[0], true, nil
	}
	if err := launchWithHooks(context.Background(), launchOptions{snapshot: true}, &bytes.Buffer{}, &bytes.Buffer{}, h); err != nil {
		t.Fatal(err)
	}
	if log.String() != "pick snapshot daemon run stop" || log.snapshot != log.daemon.DBPath || leftovers(t, h) != 0 {
		t.Errorf("picked: steps = %s, snapshot %q, daemon database %q", log, log.snapshot, log.daemon.DBPath)
	}
}

func TestLaunchSnapshotKeepsAnExistingDatabase(t *testing.T) {
	h, log := launchFixture(t)
	dir := filepath.Join(h.tempRoot, "kept")
	opts := launchOptions{target: "fresh", sandboxDir: dir, snapshot: true}
	if err := launchWithHooks(context.Background(), opts, &bytes.Buffer{}, &bytes.Buffer{}, h); err != nil {
		t.Fatal(err)
	}
	if log.String() != "snapshot daemon run stop" || log.snapshot != filepath.Join(dir, "mtm.db") {
		t.Fatalf("first launch: steps = %s, snapshot %q", log, log.snapshot)
	}
	if err := os.WriteFile(log.snapshot, []byte("the trial's own rows"), 0o600); err != nil {
		t.Fatal(err)
	}
	log.steps = nil
	err := launchWithHooks(context.Background(), opts, &bytes.Buffer{}, &bytes.Buffer{}, h)
	content, _ := os.ReadFile(log.snapshot)
	if err == nil || !strings.Contains(err.Error(), "--snapshot cannot overwrite an existing database") ||
		log.String() != "" || string(content) != "the trial's own rows" || leftovers(t, h) != 1 {
		t.Errorf("second launch: error %v, steps %q, database %q, %d folders", err, log, content, leftovers(t, h))
	}

	broken := errors.New("broken")
	h, log = launchFixture(t)
	h.snapshotDB = func(string) error { return broken }
	err = launchWithHooks(context.Background(), launchOptions{target: "fresh", snapshot: true}, &bytes.Buffer{}, &bytes.Buffer{}, h)
	if !errors.Is(err, broken) || log.String() != "" || leftovers(t, h) != 0 {
		t.Errorf("failed snapshot: error %v, steps %q, %d folders left", err, log, leftovers(t, h))
	}
}

func TestLaunchFailuresStopTheLaunchAndCleanUp(t *testing.T) {
	broken := errors.New("broken")
	for name, tc := range map[string]struct {
		change func(*launchHooks)
		steps  string
		want   error
	}{
		"build": {func(h *launchHooks) {
			h.build = func(context.Context, filesystem.TrialWorktree, string) error { return broken }
		}, "", broken},
		"daemon": {func(h *launchHooks) {
			h.startDaemon = func(context.Context, terminal.TrialDaemonConfig) (func(context.Context) error, error) {
				return nil, broken
			}
		}, "build:unbuilt", broken},
		"trial": {func(h *launchHooks) {
			h.runTrial = func(context.Context, trialProcess, <-chan os.Signal) error { return trialExit(7) }
		}, "build:unbuilt daemon stop", trialExit(7)},
	} {
		h, log := launchFixture(t)
		tc.change(&h)
		err := launchWithHooks(context.Background(), launchOptions{target: "unbuilt"}, &bytes.Buffer{}, &bytes.Buffer{}, h)
		if !errors.Is(err, tc.want) || log.String() != tc.steps || leftovers(t, h) != 0 {
			t.Errorf("%s: error %v, steps %q, %d folders left", name, err, log, leftovers(t, h))
		}
	}
}

func TestLaunchKeepsTheSandboxOfADaemonThatDidNotStop(t *testing.T) {
	h, _ := launchFixture(t)
	h.startDaemon = func(context.Context, terminal.TrialDaemonConfig) (func(context.Context) error, error) {
		return func(context.Context) error { return errors.New("still running") }, nil
	}
	var errs bytes.Buffer
	if err := launchWithHooks(context.Background(), launchOptions{target: "fresh"}, &bytes.Buffer{}, &errs, h); err != nil {
		t.Fatal(err)
	}
	if leftovers(t, h) != 1 || !strings.Contains(errs.String(), "kept "+h.tempRoot) {
		t.Errorf("%d folders, stderr %q", leftovers(t, h), &errs)
	}
}

func TestLaunchPicksInATerminal(t *testing.T) {
	h, log := launchFixture(t)
	h.interactive, h.color = func() bool { return true }, func() bool { return true }
	chosen, colored := 1, false
	h.pick = func(_ context.Context, targets []launchTarget, color bool) (launchTarget, bool, error) {
		colored = color
		if chosen < 0 {
			return launchTarget{}, false, nil
		}
		return targets[chosen], true, nil
	}
	if err := launchWithHooks(context.Background(), launchOptions{}, &bytes.Buffer{}, &bytes.Buffer{}, h); err != nil {
		t.Fatal(err)
	}
	if log.String() != "build:unbuilt daemon run stop" || !colored {
		t.Errorf("steps = %s, color %t", log, colored)
	}
	chosen, log.steps = -1, nil
	if err := launchWithHooks(context.Background(), launchOptions{noColor: true}, &bytes.Buffer{}, &bytes.Buffer{}, h); err != nil {
		t.Fatalf("cancelling = %v", err)
	}
	if log.String() != "" || colored {
		t.Errorf("after cancel: steps = %s, color %t", log, colored)
	}
}

func TestLaunchListAndBuildOnlyRunNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		opts  launchOptions
		steps string
		check func(out string) bool
	}{
		"list": {launchOptions{list: true}, "", func(out string) bool {
			return strings.Count(out, "\n") == 4 && strings.HasPrefix(out, "STATE") && !strings.Contains(out, "\x1b")
		}},
		"json": {launchOptions{json: true}, "", func(out string) bool {
			var rows []map[string]any
			return json.Unmarshal([]byte(out), &rows) == nil && len(rows) == 3
		}},
		"json of one target": {launchOptions{json: true, target: "unbuilt"}, "", func(out string) bool {
			var rows []map[string]any
			return json.Unmarshal([]byte(out), &rows) == nil && len(rows) == 1 && rows[0]["state"] == "missing"
		}},
		"build only": {launchOptions{buildOnly: true, target: "unbuilt"}, "build:unbuilt", func(out string) bool {
			return out == filesystem.TrialPath(launchTestPrefix, "/w/unbuilt")+"\n"
		}},
		"build only as JSON": {launchOptions{buildOnly: true, json: true, target: "fresh"}, "", func(out string) bool {
			var row struct {
				Target string
				Built  bool
			}
			return json.Unmarshal([]byte(out), &row) == nil && row.Target == "fresh" && !row.Built
		}},
	} {
		h, log := launchFixture(t)
		var out bytes.Buffer
		if err := launchWithHooks(context.Background(), tc.opts, &out, &bytes.Buffer{}, h); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if log.String() != tc.steps || !tc.check(out.String()) || leftovers(t, h) != 0 {
			t.Errorf("%s: steps %q, stdout:\n%s", name, log, &out)
		}
	}
	h, _ := launchFixture(t)
	h.color = func() bool { return true }
	var colored, plain bytes.Buffer
	_ = launchWithHooks(context.Background(), launchOptions{list: true}, &colored, &bytes.Buffer{}, h)
	_ = launchWithHooks(context.Background(), launchOptions{list: true, noColor: true}, &plain, &bytes.Buffer{}, h)
	if !strings.Contains(colored.String(), "\x1b") || strings.Contains(plain.String(), "\x1b") {
		t.Errorf("colored:\n%s\nplain:\n%s", &colored, &plain)
	}
}

func TestLaunchOutsideARepositoryStillListsBinaries(t *testing.T) {
	h, _ := launchFixture(t)
	h.worktrees = func(context.Context, string) ([]filesystem.TrialWorktree, error) {
		return nil, errors.New("not a git repository")
	}
	var out, errs bytes.Buffer
	if err := launchWithHooks(context.Background(), launchOptions{list: true}, &out, &errs, h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "mtm-next-qa-loose") || !strings.Contains(out.String(), "built from /w/fresh") || !strings.Contains(errs.String(), "not a git repository") {
		t.Errorf("stdout:\n%s\nstderr:\n%s", &out, &errs)
	}
}

func TestLaunchCommandLine(t *testing.T) {
	var help bytes.Buffer
	if err := run(context.Background(), []string{"launch", "--help"}, &help); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"-list", "-json", "-target", "-build-only", "-sandbox-dir", "-snapshot", "-no-color"} {
		if !strings.Contains(help.String(), flag) {
			t.Errorf("help lacks %s:\n%s", flag, &help)
		}
	}
	for _, args := range [][]string{
		{"launch", "stray"}, {"launch", "--list", "--build-only"}, {"launch", "--list", "--sandbox-dir", "x"},
		{"launch", "--json", "--build-only"}, {"launch", "--unknown"},
		{"launch", "--snapshot", "--list"}, {"launch", "--snapshot", "--json"},
		{"launch", "--snapshot", "--build-only", "--target", "fresh"},
	} {
		if err := run(context.Background(), args, &bytes.Buffer{}); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	h, log := launchFixture(t)
	if err := launchWithHooks(context.Background(), launchOptions{}, &bytes.Buffer{}, &bytes.Buffer{}, h); err == nil ||
		!strings.Contains(err.Error(), "--target") || log.String() != "" {
		t.Errorf("without a terminal: %v, steps %s", err, log)
	}
}

func TestExitCodePassesTheTrialsCodeOn(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   int
		stderr string
	}{{nil, 0, ""}, {trialExit(7), 7, ""}, {errors.New("failed"), 1, "failed\n"}} {
		var errs bytes.Buffer
		if code := exitCode(tc.err, &errs); code != tc.code || errs.String() != tc.stderr {
			t.Errorf("exitCode(%v) = %d, %q", tc.err, code, &errs)
		}
	}
}

// trialScript stands in for a trial binary.
func trialScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "trial")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunTrialProcessUsesOnlyTheGivenEnvironment(t *testing.T) {
	t.Setenv("MTM_SOCKET", "/owner/mtm.sock")
	seen := filepath.Join(t.TempDir(), "seen")
	script := trialScript(t, `echo "$1|$SEEN|$MTM_SOCKET" > "$SEEN"; exit 7`)
	err := runTrialProcess(context.Background(), trialProcess{path: script, args: []string{"one arg"}, env: []string{"SEEN=" + seen}}, nil)
	if !errors.Is(err, trialExit(7)) {
		t.Errorf("error = %v, want exit code 7", err)
	}
	if content, readErr := os.ReadFile(seen); readErr != nil || string(content) != "one arg|"+seen+"|\n" {
		t.Errorf("the trial saw %q, %v", content, readErr)
	}
}

func TestRunTrialProcessPassesTerminationOn(t *testing.T) {
	ready := filepath.Join(t.TempDir(), "ready")
	script := trialScript(t, `trap 'exit 9' TERM; : > "$READY"; while :; do sleep 0.05; done`)
	signals := make(chan os.Signal, 2)
	done := make(chan error, 1)
	go func() {
		done <- runTrialProcess(context.Background(), trialProcess{path: script, env: []string{"READY=" + ready, "PATH=" + os.Getenv("PATH")}}, signals)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the trial did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	signals <- os.Interrupt // the terminal's business, not the launcher's
	signals <- syscall.SIGTERM
	select {
	case err := <-done:
		if !errors.Is(err, trialExit(9)) {
			t.Errorf("error = %v, want exit code 9", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the trial did not end")
	}
}

// TestTrialDaemonStaysInItsSandbox runs this test binary as a real daemon.
func TestTrialDaemonStaysInItsSandbox(t *testing.T) {
	sandbox, err := openSandbox("", shortTempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := terminal.TrialDaemonConfig{
		Binary: exe, Env: append(sandbox.environ(os.Environ()), envRunAsMain+"=1"), SocketPath: sandbox.socket(),
		DBPath: sandbox.database(), ConfigDir: sandbox.configDir(), LogPath: sandbox.daemonLog(),
	}
	stop, err := terminal.StartTrialDaemon(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stop(context.Background()) })
	info, err := terminal.DaemonStatus(ctx, sandbox.socket())
	if err != nil || info.DBPath != sandbox.database() || info.ConfigDir != sandbox.configDir() || info.MCPURL == "" || strings.HasSuffix(info.MCPURL, ":4388") {
		t.Errorf("daemon = %+v, %v", info, err)
	}
	if _, err := terminal.StartTrialDaemon(ctx, cfg); err == nil {
		t.Error("a second daemon took the socket")
	}
	if again, err := terminal.DaemonStatus(ctx, sandbox.socket()); err != nil || again.PID != info.PID {
		t.Errorf("the first daemon after a failed second start = %+v, %v", again, err)
	}
	if err := stop(ctx); err != nil {
		t.Fatal(err)
	}
	if syscall.Kill(info.PID, 0) == nil {
		t.Errorf("daemon %d survived stop", info.PID)
	}
	if err := sandbox.close(); err != nil {
		t.Errorf("the sandbox could not be removed: %v", err)
	}

	cfg.Env, cfg.LogPath = nil, filepath.Join(t.TempDir(), "log")
	if _, err := terminal.StartTrialDaemon(ctx, cfg); err == nil || !strings.Contains(err.Error(), "environment") {
		t.Errorf("a daemon without an explicit environment = %v", err)
	}
}
