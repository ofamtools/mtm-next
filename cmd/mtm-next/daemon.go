package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"ofam.dev/mtm-next/daemon"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

// daemonStartTimeout bounds how long a TUI launch waits for the daemon.
const daemonStartTimeout = 5 * time.Second

const daemonUsage = "usage: mtm-next daemon <serve|status|stop|reset|upgrade> [flags]"

// daemonEnabled reports whether a live TUI launch connects to, or starts, the
// local daemon: the terminal.daemon setting, unless MTM_NO_DAEMON is 1 or true.
func daemonEnabled(settings values.SettingsReader, getenv func(string) string) bool {
	if getenv != nil {
		if v := strings.TrimSpace(getenv("MTM_NO_DAEMON")); v == "1" || strings.EqualFold(v, "true") {
			return false
		}
	}
	return settings == nil || settings.Bool("terminal.daemon", true)
}

// ensureDaemon returns the daemon on socket, starting a detached one over
// dbPath and configDir when none answers.
func ensureDaemon(ctx context.Context, socket, dbPath, configDir string) (terminal.DaemonInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, daemonStartTimeout)
	defer cancel()
	return terminal.EnsureDaemon(ctx, socket, dbPath, configDir)
}

// daemonStatusOutput is the JSON form of "daemon status", matching mtm's.
type daemonStatusOutput struct {
	Running       bool   `json:"running"`
	PID           int    `json:"pid,omitempty"`
	Version       string `json:"version,omitempty"`
	Commit        string `json:"commit,omitempty"`
	Dirty         bool   `json:"dirty,omitempty"`
	Socket        string `json:"socket"`
	MCPURL        string `json:"mcpURL,omitempty"`
	TailscaleURL  string `json:"tailscaleURL,omitempty"`
	PaneCount     int    `json:"paneCount"`
	Uptime        string `json:"uptime,omitempty"`
	Binary        string `json:"binary,omitempty"`
	Generation    int    `json:"generation,omitempty"`
	DBPath        string `json:"dbPath,omitempty"`
	ConfigDir     string `json:"configDir,omitempty"`
	DBSelection   string `json:"dbSelection,omitempty"`
	DBSettingPath string `json:"dbSettingPath,omitempty"`
}

type daemonUpgradeOutput struct {
	PID        int    `json:"pid"`
	Binary     string `json:"binary,omitempty"`
	Socket     string `json:"socket"`
	PaneCount  int    `json:"paneCount"`
	Generation int    `json:"generation,omitempty"`
}

type daemonActionOutput struct {
	Action string `json:"action"`
	Socket string `json:"socket"`
}

// runDaemon dispatches "mtm-next daemon <subcommand>".
func runDaemon(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New(daemonUsage)
	}
	switch name, rest := args[0], args[1:]; name {
	case "serve":
		return runDaemonServe(ctx, rest, stdout)
	case "status":
		return runDaemonStatus(ctx, rest, stdout)
	case "stop":
		return runDaemonAction(ctx, "stop", "stopped", terminal.StopDaemon, rest, stdout)
	case "reset":
		return runDaemonAction(ctx, "reset", "reset", terminal.ResetDaemon, rest, stdout)
	case "upgrade":
		return runDaemonUpgrade(ctx, rest, stdout)
	case "help", "-h", "--help":
		_, err := fmt.Fprintln(stdout, daemonUsage)
		return err
	default:
		return fmt.Errorf("unknown daemon subcommand %q\n%s", name, daemonUsage)
	}
}

// daemonFlags is one subcommand's flag set. Every subcommand names its socket.
type daemonFlags struct {
	*flag.FlagSet
	socket *string
}

func newDaemonFlags(name string, stdout io.Writer) daemonFlags {
	flags := flag.NewFlagSet("mtm-next daemon "+name, flag.ContinueOnError)
	flags.SetOutput(stdout)
	return daemonFlags{
		FlagSet: flags,
		socket:  flags.String("socket", "", "daemon socket path (defaults to $MTM_SOCKET, then ~/.local/share/matomeru/mtm.sock)"),
	}
}

// parse reports done when the flags asked only for help.
func (f daemonFlags) parse(args []string) (done bool, err error) {
	if err := f.Parse(args); err != nil {
		return true, ignoreHelp(err)
	}
	if f.NArg() != 0 {
		return true, fmt.Errorf("%s: unexpected argument %q", f.Name(), f.Arg(0))
	}
	return false, nil
}

func ignoreHelp(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// runDaemonServe runs the daemon in the foreground. It accepts the flags of
// "mtm daemon serve", so an exec handoff between the two binaries keeps its
// command line.
func runDaemonServe(ctx context.Context, args []string, stdout io.Writer) error {
	flags := newDaemonFlags("serve", stdout)
	mcpAddr := flags.String("mcp-addr", "", "TCP listen address for the shared HTTP MCP server")
	var db databaseFlags
	db.register(flags.FlagSet)
	sessionDB := flags.String("session-db", "", "session database override preserved by daemon handoff")
	disableMCP := flags.Bool("disable-mcp", false, "do not start the HTTP MCP server")
	if done, err := flags.parse(args); done {
		return err
	}
	selection := daemon.DBResolved
	explicit := db.path != "" || db.live || db.demo || db.snapshot
	switch {
	case *sessionDB != "":
		if explicit {
			return errors.New("--session-db cannot be combined with another database flag")
		}
		db.path = *sessionDB
		selection = daemon.DBSession
	case explicit:
		selection = daemon.DBExplicit
	}
	cfgDir := db.configDirectory()
	if cfgDir == "" && !db.demo && !db.snapshot {
		cfgDir = defaultNextConfigDir()
	}
	cfg, err := config.New(cfgDir)
	if err != nil {
		return err
	}
	resolution, err := db.resolve(cfg)
	if err != nil {
		return err
	}
	defer resolution.Cleanup()
	if err := prepareDatabaseDirectory(resolution); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	return daemon.ServeDBWithMCPAndSettings(ctx, daemon.ServeOptions{
		SocketPath: *flags.socket, MCPAddr: *mcpAddr, DBPath: resolution.Path, ConfigDir: cfgDir, DisableMCP: *disableMCP,
		DBSelection: selection, DBSettingPath: cfg.Settings().String("db.path", ""),
	}, newDaemonMCPHandler, func() (daemon.SettingsReader, error) {
		if err := cfg.Reload(); err != nil {
			return nil, err
		}
		return cfg.Settings(), nil
	})
}

func runDaemonStatus(ctx context.Context, args []string, stdout io.Writer) error {
	flags := newDaemonFlags("status", stdout)
	asJSON := flags.Bool("json", false, "emit JSON")
	if done, err := flags.parse(args); done {
		return err
	}
	// A daemon that does not answer is a status, not a failure.
	info, _ := terminal.DaemonStatus(ctx, *flags.socket)
	if *asJSON {
		return printJSON(stdout, daemonStatusOutput(info))
	}
	if !info.Running {
		_, err := fmt.Fprintf(stdout, "running:   false\nsocket:    %s\n", info.Socket)
		return err
	}
	version := info.Version
	if info.Commit != "" {
		version += " (" + info.Commit + ")"
	}
	if info.Dirty {
		version += " [dirty]"
	}
	rows := [][2]string{
		{"running", "true"}, {"pid", fmt.Sprint(info.PID)}, {"version", strings.TrimSpace(version)},
		{"binary", info.Binary}, {"socket", info.Socket}, {"mcp", info.MCPURL}, {"tailscale", info.TailscaleURL},
		{"panes", fmt.Sprint(info.PaneCount)}, {"uptime", info.Uptime}, {"generation", fmt.Sprint(info.Generation)},
		{"database", info.DBPath}, {"db source", info.DBSelection}, {"db.path", info.DBSettingPath}, {"config", info.ConfigDir},
	}
	for _, row := range rows {
		if row[1] == "" {
			continue
		}
		if _, err := fmt.Fprintf(stdout, "%-10s %s\n", row[0]+":", row[1]); err != nil {
			return err
		}
	}
	return nil
}

// runDaemonAction runs a daemon request that answers only success: stop, reset.
func runDaemonAction(ctx context.Context, name, done string, act func(context.Context, string) error, args []string, stdout io.Writer) error {
	flags := newDaemonFlags(name, stdout)
	asJSON := flags.Bool("json", false, "emit JSON")
	if helped, err := flags.parse(args); helped {
		return err
	}
	socket, _ := terminal.DaemonSocket(*flags.socket)
	if err := act(ctx, *flags.socket); err != nil {
		return fmt.Errorf("daemon %s: %w", name, err)
	}
	if *asJSON {
		return printJSON(stdout, daemonActionOutput{Action: name, Socket: socket})
	}
	_, err := fmt.Fprintf(stdout, "%s daemon on %s\n", done, socket)
	return err
}

func runDaemonUpgrade(ctx context.Context, args []string, stdout io.Writer) error {
	flags := newDaemonFlags("upgrade", stdout)
	asJSON := flags.Bool("json", false, "emit JSON")
	binary := flags.String("binary", "", "binary the daemon re-execs (defaults to the daemon's own choice)")
	if done, err := flags.parse(args); done {
		return err
	}
	res, err := terminal.NewDaemonUpgrader(*flags.socket).Upgrade(ctx, *binary)
	if err != nil {
		return fmt.Errorf("daemon upgrade: %w", err)
	}
	if *asJSON {
		return printJSON(stdout, daemonUpgradeOutput(res))
	}
	_, err = fmt.Fprintf(stdout, "upgraded daemon on %s: pid %d, generation %d, %d live pane(s) kept\n",
		res.Socket, res.PID, res.Generation, res.PaneCount)
	return err
}

func shouldAlignDaemonDatabase(info terminal.DaemonInfo, configDir, configured, path string) bool {
	if info.DBPath == "" || !samePath(info.ConfigDir, configDir) || samePath(info.DBPath, path) {
		return false
	}
	// Manual flags stay pinned. A deliberate session override stays until
	// a subsequent change to the persistent setting chooses a new store.
	return info.DBSelection == daemon.DBResolved ||
		(info.DBSelection == daemon.DBSession && info.DBSettingPath != configured)
}
