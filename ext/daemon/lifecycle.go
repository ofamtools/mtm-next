package daemon

import (
	"context"
	"os"
	"os/exec"
	"syscall"

	mtmdaemon "ofam.dev/mtm-next/daemon"
)

// ServeConfig names what a daemon process serves.
type ServeConfig struct {
	SocketPath    string
	MCPAddr       string
	DBPath        string
	ConfigDir     string
	DisableMCP    bool
	DBSelection   string
	DBSettingPath string
}

// Serve runs a daemon in this process until ctx is cancelled or a client
// stops it.
func Serve(ctx context.Context, cfg ServeConfig) error {
	return mtmdaemon.ServeDB(ctx, mtmdaemon.ServeOptions(cfg))
}

// DaemonInfo describes the daemon on a socket. Only Socket is set when no
// daemon answers there.
type DaemonInfo struct {
	Running       bool
	PID           int
	Version       string
	Commit        string
	Dirty         bool
	Socket        string
	MCPURL        string
	TailscaleURL  string
	PaneCount     int
	Uptime        string
	Binary        string
	Generation    int
	DBPath        string
	ConfigDir     string
	DBSelection   string
	DBSettingPath string
}

func daemonInfo(st *mtmdaemon.StatusResult) DaemonInfo {
	return DaemonInfo{
		Running: true, PID: st.PID, Version: st.Version, Commit: st.Commit, Dirty: st.Dirty,
		Socket: st.Socket, MCPURL: st.MCPURL, TailscaleURL: st.TailscaleURL,
		PaneCount: st.PaneCount, Uptime: st.Uptime, Binary: st.Binary, Generation: st.Generation,
		DBPath: st.DBPath, ConfigDir: st.ConfigDir, DBSelection: st.DBSelection, DBSettingPath: st.DBSettingPath,
	}
}

// EnsureRunning returns the daemon on socketPath, starting one when none
// answers: this executable, detached, as "daemon serve" over dbPath and
// configDir.
func EnsureRunning(ctx context.Context, socketPath, dbPath, configDir string) (DaemonInfo, error) {
	return ensureRunning(ctx, socketPath, func(socket string) error {
		return spawnDetached(serveArgs(socket, dbPath, configDir))
	})
}

func ensureRunning(ctx context.Context, socketPath string, launch func(socket string) error) (DaemonInfo, error) {
	client := mtmdaemon.NewClient(socketPath)
	client.Launcher = launch
	st, err := client.EnsureRunning(ctx)
	if err != nil {
		return DaemonInfo{Socket: client.SocketPath()}, err
	}
	return daemonInfo(st), nil
}

// serveArgs is the "daemon serve" command line both mtm and mtm-next accept.
func serveArgs(socket, dbPath, configDir string) []string {
	args := []string{"daemon", "serve", "--socket", socket}
	if dbPath != "" {
		args = append(args, "--db", dbPath)
	}
	if configDir != "" {
		args = append(args, "--config-dir", configDir)
	}
	return args
}

// spawnDetached starts this executable in its own session, so it outlives
// the terminal that started it.
func spawnDetached(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// Status describes the daemon on socketPath, or fails when none answers.
func Status(ctx context.Context, socketPath string) (DaemonInfo, error) {
	client := mtmdaemon.NewClient(socketPath)
	st, err := client.Status(ctx)
	if err != nil {
		return DaemonInfo{Socket: client.SocketPath()}, err
	}
	return daemonInfo(st), nil
}

// Stop shuts the daemon down, ending every pane it holds.
func Stop(ctx context.Context, socketPath string) error {
	return mtmdaemon.NewClient(socketPath).Shutdown(ctx)
}

// Reset ends every pane and clears pending approvals and hook telemetry; the
// daemon keeps running.
func Reset(ctx context.Context, socketPath string) error {
	return mtmdaemon.NewClient(socketPath).Reset(ctx)
}
