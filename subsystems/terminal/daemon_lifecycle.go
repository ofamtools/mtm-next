package terminal

import (
	"context"

	"ofam.dev/mtm-next/ext/daemon"
)

// DaemonServeConfig names what a daemon process serves: its socket, HTTP MCP
// address, record store and config directory. Empty fields use the daemon's
// own defaults.
type DaemonServeConfig struct {
	SocketPath    string
	MCPAddr       string
	DBPath        string
	ConfigDir     string
	DisableMCP    bool
	DBSelection   string
	DBSettingPath string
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

// ServeDaemon runs the daemon in this process until ctx is cancelled or a
// client stops it.
func ServeDaemon(ctx context.Context, cfg DaemonServeConfig) error {
	return daemon.Serve(ctx, daemon.ServeConfig(cfg))
}

// EnsureDaemon returns the daemon on socketPath, starting a detached one over
// dbPath and configDir when none answers.
func EnsureDaemon(ctx context.Context, socketPath, dbPath, configDir string) (DaemonInfo, error) {
	info, err := daemon.EnsureRunning(ctx, socketPath, dbPath, configDir)
	return DaemonInfo(info), err
}

// DaemonStatus describes the daemon on socketPath, or fails when none answers.
func DaemonStatus(ctx context.Context, socketPath string) (DaemonInfo, error) {
	info, err := daemon.Status(ctx, socketPath)
	return DaemonInfo(info), err
}

// StopDaemon shuts the daemon down, ending every pane it holds.
func StopDaemon(ctx context.Context, socketPath string) error {
	return daemon.Stop(ctx, socketPath)
}

// ResetDaemon ends every pane and clears pending approvals and hook
// telemetry; the daemon keeps running.
func ResetDaemon(ctx context.Context, socketPath string) error {
	return daemon.Reset(ctx, socketPath)
}
