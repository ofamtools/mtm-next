package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
)

type databaseFlags struct {
	path, configDir      string
	live, demo, snapshot bool
}

func (d *databaseFlags) register(flags *flag.FlagSet) {
	flags.StringVar(&d.path, "db", "", "open a specific SQLite database")
	flags.StringVar(&d.configDir, "config-dir", "", "config overrides directory (defaults to ~/.config/matomeru-next)")
	flags.BoolVar(&d.live, "live", false, "open legacy ~/.local/share/matomeru/mtm.db directly")
	flags.BoolVar(&d.demo, "demo", false, "open an isolated temporary demo database")
	flags.BoolVar(&d.snapshot, "snapshot", false, "open a temporary snapshot of the canonical or legacy database")
}

func (d databaseFlags) configDirectory() string {
	if d.configDir != "" {
		return d.configDir
	}
	if d.demo || d.snapshot || d.path != "" {
		return ""
	}
	return defaultNextConfigDir()
}

func (d databaseFlags) resolve(cfg *config.Config) (records.DatabaseResolution, error) {
	home, _ := os.UserHomeDir()
	return records.ResolveDatabase(records.DatabaseOptions{
		Path: d.path, ConfiguredPath: cfg.Settings().String("db.path", ""), Home: home,
		Live: d.live, Demo: d.demo, Snapshot: d.snapshot,
	})
}

func prepareDatabaseDirectory(db records.DatabaseResolution) error {
	if db.Path == db.CanonicalPath {
		return os.MkdirAll(filepath.Dir(db.Path), 0o755)
	}
	return nil
}

func defaultNextConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "matomeru-next")
}

func isDatabaseFile(path string) bool {
	return path != ":memory:" && !strings.HasPrefix(path, "file:")
}

func storeDatabasePath(path string) (string, error) {
	if !isDatabaseFile(path) {
		return path, nil
	}
	return filepath.Abs(path)
}
