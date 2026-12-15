package daemon

import (
	"context"
	"net/http"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panehost"
)

// ServeOptions names what a daemon process serves: its socket, HTTP MCP
// address, record store and config directory.
type ServeOptions struct {
	// SocketPath is the Unix socket. Empty resolves as ResolveSocketPath("").
	SocketPath string
	// MCPAddr is the HTTP MCP listen address. Empty uses Config.MCPAddr's default.
	MCPAddr string
	// DBPath is the SQLite store. Empty serves PTYs and hooks without a store.
	DBPath string
	// ConfigDir holds harnesses.json, hooks.json and settings.json. Empty
	// uses DefaultConfigDir().
	ConfigDir string
	// DisableMCP leaves the HTTP MCP server off.
	DisableMCP bool
	// DBSelection and DBSettingPath describe what chose DBPath.
	DBSelection   string
	DBSettingPath string
}

// ServeDB opens opts.DBPath and serves a daemon over it until ctx is
// cancelled or a client asks it to shut down.
func ServeDB(ctx context.Context, opts ServeOptions) error {
	return ServeDBWithMCP(ctx, opts, nil)
}

// ServeDBWithMCP opens opts.DBPath and serves a daemon over it, mounting
// newMCPHandler (when non-nil) on the loopback HTTP listener.
func ServeDBWithMCP(ctx context.Context, opts ServeOptions, newMCPHandler func(panehost.MCPHostDeps) http.Handler) error {
	return ServeDBWithMCPAndSettings(ctx, opts, newMCPHandler, nil)
}

// ServeDBWithMCPAndSettings serves the daemon with settings supplied to
// its scheduler.
func ServeDBWithMCPAndSettings(ctx context.Context, opts ServeOptions, newMCPHandler func(panehost.MCPHostDeps) http.Handler, settings func() (SettingsReader, error)) error {
	var store *data.Store
	if opts.DBPath != "" {
		opened, err := data.Open(opts.DBPath)
		if err != nil {
			return err
		}
		defer opened.Close()
		store = opened
	}
	cfgDir := opts.ConfigDir
	if cfgDir == "" {
		cfgDir = DefaultConfigDir()
	}
	srv, err := New(Config{
		SocketPath:  ResolveSocketPath(opts.SocketPath),
		MCPAddr:     opts.MCPAddr,
		DisableMCP:  opts.DisableMCP,
		Store:       store,
		DBSelection: opts.DBSelection, DBSettingPath: opts.DBSettingPath,
		NewMCPHandler:     newMCPHandler,
		Settings:          settings,
		HooksPath:         HooksPath(cfgDir),
		ConfigDir:         cfgDir,
		PaneHandoffRunner: NewHarnessHandoffRunner(cfgDir),
	})
	if err != nil {
		return err
	}
	return srv.Serve(ctx)
}
