package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/ochazuke/ui"
)

const (
	trialReadyTimeout   = 15 * time.Second
	trialCleanupTimeout = 20 * time.Second
	trialExitGrace      = 10 * time.Second
)

// trialExit is the exit code of a trial that ran and failed.
type trialExit int

func (e trialExit) Error() string { return fmt.Sprintf("the trial exited with code %d", int(e)) }

type launchOptions struct {
	list, json, buildOnly, noColor, snapshot bool
	target, sandboxDir                       string
}

// listing reports whether the command only prints targets.
func (o launchOptions) listing() bool { return o.list || (o.json && !o.buildOnly) }

func (o launchOptions) validate() error {
	switch {
	case o.list && o.buildOnly:
		return errors.New("--list and --build-only cannot be combined")
	case o.sandboxDir != "" && (o.listing() || o.buildOnly):
		return errors.New("--sandbox-dir needs a launch; it cannot be combined with --list, --json or --build-only")
	case o.snapshot && (o.listing() || o.buildOnly):
		return errors.New("--snapshot needs a launch; it cannot be combined with --list, --json or --build-only")
	case o.json && o.buildOnly && o.target == "":
		return errors.New("--json --build-only needs --target")
	}
	return nil
}

// trialProcess is the trial's command line and whole environment.
type trialProcess struct {
	path string
	args []string
	env  []string
}

// launchHooks are the command's contacts with the host.
type launchHooks struct {
	prefix, tempRoot string
	workDir          func() (string, error)
	worktrees        func(context.Context, string) ([]filesystem.TrialWorktree, error)
	binaries         func(string) ([]filesystem.TrialBinary, error)
	build            func(context.Context, filesystem.TrialWorktree, string) error
	interactive      func() bool
	color            func() bool
	pick             func(context.Context, []launchTarget, bool) (launchTarget, bool, error)
	snapshotDB       func(dstPath string) error
	startDaemon      func(context.Context, terminal.TrialDaemonConfig) (func(context.Context) error, error)
	runTrial         func(context.Context, trialProcess, <-chan os.Signal) error
	environ          func() []string
}

func defaultLaunchHooks() launchHooks {
	return launchHooks{
		prefix: filesystem.TrialPrefix, tempRoot: filepath.Dir(filesystem.TrialPrefix),
		workDir:     os.Getwd,
		worktrees:   filesystem.TrialWorktrees,
		binaries:    filesystem.TrialBinaries,
		build:       filesystem.BuildTrial,
		interactive: func() bool { return isTerminal(os.Stdin) && isTerminal(os.Stdout) },
		color: func() bool {
			return isTerminal(os.Stdout) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
		},
		pick:        pickTarget,
		snapshotDB:  snapshotActiveDatabase,
		startDaemon: terminal.StartTrialDaemon,
		runTrial:    runTrialProcess,
		environ:     os.Environ,
	}
}

// snapshotActiveDatabase copies the database this user's Matomeru opens to
// dstPath. It reads the user's own home and config, never the sandbox's.
func snapshotActiveDatabase(dstPath string) error {
	home, _ := os.UserHomeDir()
	configured := ""
	if cfg, err := config.New(defaultNextConfigDir()); err == nil {
		configured = cfg.Settings().String("db.path", "")
	}
	return records.SnapshotDatabase(records.DatabaseOptions{Home: home, ConfiguredPath: configured}, dstPath)
}

// isTerminal reports whether file is a character device other than /dev/null.
func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

func runLaunch(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var opts launchOptions
	flags := flag.NewFlagSet("mtm-next launch", flag.ContinueOnError)
	flags.SetOutput(stdout)
	flags.BoolVar(&opts.list, "list", false, "print the targets and exit")
	flags.BoolVar(&opts.json, "json", false, "print JSON; alone, it implies --list")
	flags.StringVar(&opts.target, "target", "", "worktree or trial `name`, branch, path or unique prefix")
	flags.BoolVar(&opts.buildOnly, "build-only", false, "build the target if needed, print the binary's path and exit")
	flags.StringVar(&opts.sandboxDir, "sandbox-dir", "", "keep the trial's data in this `folder` (defaults to a temporary one, removed afterwards)")
	flags.BoolVar(&opts.snapshot, "snapshot", false, "seed the sandbox database with a snapshot of your active database")
	flags.BoolVar(&opts.noColor, "no-color", false, "draw without color, as NO_COLOR does")
	flags.Usage = func() {
		fmt.Fprint(stdout, "Usage: mtm-next launch [flags]\n\n"+
			"Pick a git worktree or a "+filesystem.TrialPrefix+"* binary and run it in a sandbox.\n"+
			"A missing or stale build is built first. The trial gets its own database,\n"+
			"config, home folder and daemon; yours are not touched. --snapshot starts\n"+
			"the trial on a copy of your database.\n\nFlags:\n")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return ignoreHelp(err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("mtm-next launch: unexpected argument %q; name a target with --target", flags.Arg(0))
	}
	return launchWithHooks(ctx, opts, stdout, stderr, defaultLaunchHooks())
}

func launchWithHooks(parent context.Context, opts launchOptions, stdout, stderr io.Writer, h launchHooks) error {
	if err := opts.validate(); err != nil {
		return err
	}
	if !opts.listing() && opts.target == "" && !h.interactive() {
		return errors.New("mtm-next launch needs a terminal to pick a target; use --target, --list or --json")
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	targets, err := readTargets(ctx, stderr, h)
	if err != nil {
		return err
	}
	color := !opts.noColor && h.color()
	var target launchTarget
	if opts.target != "" {
		if target, err = matchTarget(targets, opts.target, resolvePath(opts.target)); err != nil {
			return err
		}
		targets = []launchTarget{target}
	}
	if opts.listing() {
		return writeTargets(stdout, targets, opts.json, color)
	}
	if opts.target == "" {
		if len(targets) == 0 {
			return errors.New("nothing to launch: no worktrees and no " + h.prefix + "* binaries")
		}
		picked, ok, err := h.pick(ctx, targets, color)
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(stderr, "launch cancelled")
			return nil
		}
		target = picked
	}

	built := target.NeedsBuild()
	switch {
	case built:
		fmt.Fprintf(stderr, "building %s (%s)\n", target.slug, target.reason)
		if err := h.build(ctx, *target.worktree, target.binaryPath); err != nil {
			return err
		}
	case !target.Runnable():
		return fmt.Errorf("cannot launch %s: %s", target.slug, target.reason)
	case target.state != stateFresh:
		fmt.Fprintf(stderr, "running %s as it is: %s\n", target.slug, target.reason)
	}
	if opts.buildOnly {
		if opts.json {
			return printJSON(stdout, map[string]any{"target": target.slug, "binary": target.binaryPath, "built": built})
		}
		_, err := fmt.Fprintln(stdout, target.binaryPath)
		return err
	}
	return runSandboxed(parent, ctx, stop, target.binaryPath, opts.sandboxDir, opts.snapshot, stderr, h)
}

// readTargets discovers everything that can be launched from here. Outside a
// repository the trial binaries are still listed.
func readTargets(ctx context.Context, stderr io.Writer, h launchHooks) ([]launchTarget, error) {
	dir, err := h.workDir()
	if err != nil {
		return nil, err
	}
	worktrees, err := h.worktrees(ctx, dir)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		fmt.Fprintf(stderr, "no worktrees from %s: %v\n", dir, err)
	}
	binaries, err := h.binaries(h.prefix)
	if err != nil {
		return nil, err
	}
	return discoverTargets(h.prefix, worktrees, binaries), nil
}

// resolvePath is want as an absolute path without links, as git prints it.
func resolvePath(want string) string {
	path, err := filepath.Abs(want)
	if err != nil {
		return want
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

func writeTargets(w io.Writer, targets []launchTarget, asJSON, color bool) error {
	if asJSON {
		return printJSON(w, targets)
	}
	theme := ui.DefaultDarkTheme()
	for i, line := range alignTargets(targets, false) {
		tone := "muted"
		if i > 0 {
			tone = launchPickerData.Tones[targets[i-1].state]
		}
		if color {
			line = theme.SGR(tone) + line + "\x1b[0m"
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

// runSandboxed runs binary with its own daemon, then stops the daemon and
// removes a temporary sandbox. ctx covers the start only: once the trial owns
// the terminal, signals are passed on to it, so cleanup always runs. With
// snapshot the daemon and the trial open a copy of the user's database.
func runSandboxed(parent, ctx context.Context, stopStart context.CancelFunc, binary, dir string, snapshot bool, stderr io.Writer, h launchHooks) (err error) {
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, os.Interrupt, syscall.SIGQUIT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)

	sandbox, err := openSandbox(dir, h.tempRoot)
	if err != nil {
		return err
	}
	stopped := true
	defer func() {
		if !stopped {
			fmt.Fprintf(stderr, "kept %s: its daemon may still be running\n", sandbox.run)
			return
		}
		if closeErr := sandbox.close(); closeErr != nil {
			fmt.Fprintf(stderr, "could not remove the sandbox: %v\n", closeErr)
		}
	}()

	if snapshot {
		if _, statErr := os.Lstat(sandbox.database()); statErr == nil {
			return errors.New("--snapshot cannot overwrite an existing database in --sandbox-dir; remove it or use a new folder")
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return statErr
		}
		fmt.Fprint(stderr, "creating database snapshot...\n")
		if err := h.snapshotDB(sandbox.database()); err != nil {
			return fmt.Errorf("--snapshot: %w", err)
		}
	}
	env := sandbox.environ(h.environ())
	readyCtx, cancel := context.WithTimeout(ctx, trialReadyTimeout)
	defer cancel()
	stopDaemon, err := h.startDaemon(readyCtx, terminal.TrialDaemonConfig{
		Binary: binary, Env: env, SocketPath: sandbox.socket(), DBPath: sandbox.database(),
		ConfigDir: sandbox.configDir(), LogPath: sandbox.daemonLog(),
	})
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(parent), trialCleanupTimeout)
		defer cancel()
		if stopErr := stopDaemon(cleanup); stopErr != nil {
			stopped = false
			fmt.Fprintln(stderr, stopErr)
		}
	}()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	stopStart()
	return h.runTrial(parent, trialProcess{path: binary, args: sandbox.argv(), env: env}, signals)
}

// runTrialProcess runs the trial in this terminal and returns its exit code
// as a trialExit. The terminal already sends SIGINT and SIGQUIT to the trial;
// SIGTERM and SIGHUP are passed on, and a trial that ignores them is killed.
func runTrialProcess(ctx context.Context, trial trialProcess, signals <-chan os.Signal) error {
	cmd := exec.Command(trial.path, trial.args...)
	cmd.Env = trial.env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	done := ctx.Done()
	var kill <-chan time.Time
	end := func(sig os.Signal) {
		_ = cmd.Process.Signal(sig)
		if kill == nil {
			kill = time.After(trialExitGrace)
		}
	}
	for {
		select {
		case err := <-exited:
			return trialResult(err)
		case sig := <-signals:
			if sig == syscall.SIGTERM || sig == syscall.SIGHUP {
				end(sig)
			}
		case <-done:
			done = nil
			end(syscall.SIGTERM)
		case <-kill:
			_ = cmd.Process.Kill()
		}
	}
}

// trialResult gives a trial ended by a signal the shell's code for it.
func trialResult(err error) error {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return trialExit(128 + int(status.Signal()))
	}
	return trialExit(exit.ExitCode())
}
