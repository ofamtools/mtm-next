package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"ofam.dev/mtm-next/daemon"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

const databaseUsage = `usage: mtm-next db <status|sync|cutover|switch> [flags]
  status                         show the selected and discovered databases
  sync    [--from PATH] [--to PATH] [--dry-run]
  cutover [--from PATH] [--to PATH] [--dry-run] [--socket PATH]
  switch  [--session-only] [--socket PATH] PATH
  switch persists db.path unless --session-only selects only the current daemon
  sync and cutover default to mtm.db as source and matomeru.db as target`

func runDatabase(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New(databaseUsage)
	}
	name := args[0]
	switch name {
	case "status", "sync", "cutover", "switch":
	case "help", "-h", "--help":
		_, err := fmt.Fprintln(stdout, databaseUsage)
		return err
	default:
		return fmt.Errorf("unknown db subcommand %q\n%s", name, databaseUsage)
	}
	flags := flag.NewFlagSet("mtm-next db "+name, flag.ContinueOnError)
	flags.SetOutput(stdout)
	var db databaseFlags
	if name == "status" {
		db.register(flags)
	} else {
		flags.StringVar(&db.configDir, "config-dir", "", "config overrides directory")
	}
	var source, target string
	var dryRun, sessionOnly bool
	if name == "sync" || name == "cutover" {
		flags.StringVar(&source, "from", "", "sync source path")
		flags.StringVar(&target, "to", "", "sync target path")
		flags.BoolVar(&dryRun, "dry-run", false, "preview changes without writing")
	}
	if name == "switch" {
		flags.BoolVar(&sessionOnly, "session-only", false, "switch the current daemon without writing db.path")
	}
	var socket string
	if name == "cutover" || name == "switch" {
		flags.StringVar(&socket, "socket", "", "daemon socket path")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return ignoreHelp(err)
	}
	if name == "switch" && flags.NArg() != 1 {
		return errors.New("db switch requires one database path")
	}
	if name != "switch" && flags.NArg() != 0 {
		return fmt.Errorf("db %s: unexpected argument %q", name, flags.Arg(0))
	}
	cfg, err := config.New(db.configDirectory())
	if err != nil {
		return err
	}
	resolution, err := db.resolve(cfg)
	if err != nil {
		return err
	}
	defer resolution.Cleanup()
	peer := daemon.NewClient(socket)
	switch name {
	case "status":
		home, _ := os.UserHomeDir()
		discovered, err := records.DiscoverDatabases(home, cfg.Settings().String("db.path", ""), resolution.Path)
		if err != nil {
			return err
		}
		return printJSON(stdout, struct {
			Path      string             `json:"path"`
			State     string             `json:"state"`
			Databases []records.Database `json:"databases"`
		}{resolution.Path, string(resolution.State), discovered})
	case "switch":
		path, err := verifiedDatabasePath(flags.Arg(0))
		if err != nil {
			return err
		}
		if err := selectDatabase(ctx, cfg, peer, path, !sessionOnly); err != nil {
			return err
		}
		return printJSON(stdout, values.Map{"path": path, "persisted": !sessionOnly})
	}

	if source == "" {
		source = resolution.LegacyPath
	}
	if target == "" {
		target = resolution.CanonicalPath
	}
	if source, err = absoluteDatabasePath(source); err != nil {
		return err
	}
	if target, err = absoluteDatabasePath(target); err != nil {
		return err
	}
	options := records.SyncOptions{
		DryRun: dryRun, Backup: cfg.Settings().Bool("db.backupBeforeSync", true), Cutover: name == "cutover",
	}
	if options.Cutover && !options.DryRun {
		report, err := stageDatabaseCutover(source, target, options, func(path string) error {
			return selectDatabase(ctx, cfg, peer, path, true)
		})
		if err != nil {
			return err
		}
		return printJSON(stdout, report)
	}
	report, err := records.SyncDatabases(source, target, options)
	if err != nil {
		return err
	}
	return printJSON(stdout, report)
}

func absoluteDatabasePath(path string) (string, error) {
	if path == "" {
		return "", errors.New("database path is required")
	}
	home, _ := os.UserHomeDir()
	db, err := records.ResolveDatabase(records.DatabaseOptions{Home: home, Path: path})
	if err != nil {
		return "", err
	}
	return filepath.Abs(db.Path)
}

func verifiedDatabasePath(path string) (string, error) {
	full, err := absoluteDatabasePath(path)
	if err != nil {
		return "", err
	}
	return full, records.VerifyDatabase(full)
}

func samePath(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	a, aerr := filepath.Abs(a)
	b, berr := filepath.Abs(b)
	if aerr == nil && berr == nil && a == b {
		return true
	}
	afi, aerr := os.Stat(a)
	bfi, berr := os.Stat(b)
	return aerr == nil && berr == nil && os.SameFile(afi, bfi)
}

// selectDatabase changes only the daemon belonging to this config. The
// switch request compares against the daemon database reported by status.
func selectDatabase(ctx context.Context, cfg *config.Config, peer *daemon.Client, path string, persist bool) error {
	var status *daemon.StatusResult
	if peer != nil {
		var err error
		status, err = peer.Status(ctx)
		if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ECONNREFUSED) {
			return err
		}
	}
	if status != nil && status.ConfigDir == "" {
		return errors.New("running daemon does not report its configuration or database")
	}
	if status != nil && !samePath(status.ConfigDir, cfg.Dir()) {
		status = nil
	}
	if status == nil && !persist {
		return errors.New("no matching daemon session to switch")
	}

	var undo func() error
	if persist {
		if cfg.Dir() == "" {
			return errors.New("cannot persist database selection without a config directory")
		}
		setting, err := cfg.Load(values.Ref{Kind: "setting", ID: "db.path"})
		if err != nil {
			return err
		}
		previous := setting.Raw()["value"]
		if _, err := setting.Set("value", path); err != nil {
			return err
		}
		undo = func() error {
			_, err := setting.Set("value", previous)
			return err
		}
	}
	if status != nil && !samePath(status.DBPath, path) {
		if err := peer.SwitchDB(ctx, status.DBPath, path, status.ConfigDir); err != nil {
			current, statusErr := peer.Status(ctx)
			if statusErr == nil && current.ConfigDir == status.ConfigDir && samePath(current.DBPath, path) {
				return nil
			}
			if undo != nil && statusErr == nil && current.ConfigDir == status.ConfigDir && samePath(current.DBPath, status.DBPath) {
				return errors.Join(err, undo())
			}
			return fmt.Errorf("daemon database handoff could not be confirmed: %w", err)
		}
	}
	return nil
}

// stageDatabaseCutover builds the verified target while the old database is
// still serving. Then it switches clients off source before a final locked
// merge and archival. The final pass also carries over writes made in between.
func stageDatabaseCutover(source, target string, options records.SyncOptions, switchTo func(string) error) (records.SyncReport, error) {
	stage := options
	stage.Cutover = false
	report, err := records.SyncDatabases(source, target, stage)
	if err != nil {
		return report, err
	}
	if err := records.VerifyDatabase(target); err != nil {
		return report, err
	}
	if err := switchTo(target); err != nil {
		return report, fmt.Errorf("merged %s, but switching failed before archiving %s: %w", target, source, err)
	}
	final, err := records.SyncDatabases(source, target, options)
	if err != nil {
		return final, fmt.Errorf("switched to %s, but retained %s because cutover could not finish: %w", target, source, err)
	}
	final.Inserted += report.Inserted
	final.Updated += report.Updated
	final.RelationsMerged += report.RelationsMerged
	final.ChangeSetsMerged += report.ChangeSetsMerged
	if report.TargetBackup != "" {
		final.TargetBackup = report.TargetBackup
	}
	return final, nil
}
