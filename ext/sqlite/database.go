package sqlite

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ResolutionState describes the database files behind the implicit default.
type ResolutionState string

const (
	DefaultDatabase  ResolutionState = "default"
	ExplicitDatabase ResolutionState = "explicit"
	LegacyOnly       ResolutionState = "legacy-only"
	BothExist        ResolutionState = "both-exist"
	BothOutOfSync    ResolutionState = "both-out-of-sync"
)

type DatabaseOptions struct {
	Path, ConfiguredPath, Home string
	Live, Demo, Snapshot       bool
}

type DatabaseResolution struct {
	Path, Mode, CanonicalPath, LegacyPath string
	State                                 ResolutionState
	Canonical, Legacy                     Database
	Cleanup                               func()
}

// Database describes one SQLite file independently of how it was discovered.
type Database struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Path            string `json:"path"`
	Role            string `json:"role"`
	Active          bool   `json:"active"`
	Exists          bool   `json:"exists"`
	SizeBytes       int64  `json:"sizeBytes"`
	RecordCount     int64  `json:"recordCount"`
	TurnCount       int64  `json:"turnCount"`
	LatestChangeSet int64  `json:"latestChangeSet"`
	ModifiedAt      string `json:"modifiedAt"`
	LatestUpdatedAt string `json:"latestUpdatedAt"`
	SyncStatus      string `json:"syncStatus"`
}

// ResolveDatabase selects the same default for every entrypoint. Only an
// explicit demo or snapshot allocates a temporary workspace.
func ResolveDatabase(opts DatabaseOptions) (DatabaseResolution, error) {
	r := DatabaseResolution{State: ExplicitDatabase, Cleanup: func() {}}
	home := opts.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home != "" {
		r.CanonicalPath, r.LegacyPath = databasePaths(home)
	}
	switch {
	case opts.Path != "":
		r.Mode = "custom"
		path, err := expandDatabasePath(opts.Path, home)
		r.Path = path
		return r, err
	case opts.Demo:
		r.Mode = "demo"
		dir, err := os.MkdirTemp("", "mtm-next-demo-*")
		if err != nil {
			return r, err
		}
		r.Path, r.Cleanup = filepath.Join(dir, "matomeru.db"), func() { _ = os.RemoveAll(dir) }
		return r, nil
	case opts.Live:
		if home == "" {
			return r, errors.New("cannot locate home directory for --live")
		}
		r.Path, r.Mode = r.LegacyPath, "live"
		return r, nil
	case !opts.Snapshot && strings.TrimSpace(opts.ConfiguredPath) != "":
		r.Mode = "configured"
		path, err := expandDatabasePath(opts.ConfiguredPath, home)
		r.Path = path
		return r, err
	}
	if home == "" {
		return r, errors.New("cannot locate home directory for the default database")
	}
	r, err := resolveDefaultDatabase(r)
	if err != nil || !opts.Snapshot {
		return r, err
	}
	r.State = ExplicitDatabase
	r.Path, r.Cleanup, err = snapshotDatabase(r.Path)
	r.Mode = "snapshot"
	return r, err
}

// SnapshotDatabase writes a snapshot of the database ResolveDatabase selects
// for opts to dstPath, which must not exist. A configured path with no file
// behind it gives way to the default database.
func SnapshotDatabase(opts DatabaseOptions, dstPath string) error {
	opts.Demo, opts.Snapshot = false, false
	source, err := ResolveDatabase(opts)
	if err == nil && source.Mode == "configured" && !fileExists(source.Path) {
		opts.ConfiguredPath = ""
		source, err = ResolveDatabase(opts)
	}
	if err != nil {
		return err
	}
	return snapshotDatabaseTo(source.Path, dstPath)
}

func resolveDefaultDatabase(r DatabaseResolution) (DatabaseResolution, error) {
	r.State, r.Path, r.Mode = DefaultDatabase, r.CanonicalPath, "matomeru"
	var err error
	r.Canonical, err = databaseFileInfo(r.CanonicalPath)
	if err != nil {
		return r, err
	}
	r.Legacy, err = databaseFileInfo(r.LegacyPath)
	if err != nil {
		return r, err
	}
	r.Canonical.Role, r.Legacy.Role = "canonical", "legacy"
	switch {
	case r.Canonical.Exists && r.Legacy.Exists:
		var left, right databaseSummary
		var legacyErr error
		r.Canonical, left, err = inspectDatabase(r.Canonical)
		r.Legacy, right, legacyErr = inspectDatabase(r.Legacy)
		r.State = BothExist
		if err != nil || legacyErr != nil || left != right {
			r.State = BothOutOfSync
			r.Canonical.SyncStatus, r.Legacy.SyncStatus = "out-of-sync", "out-of-sync"
		} else {
			r.Canonical.SyncStatus, r.Legacy.SyncStatus = "in-sync", "in-sync"
		}
	case r.Legacy.Exists:
		r.State, r.Path, r.Mode = LegacyOnly, r.LegacyPath, "live"
		r.Legacy.SyncStatus = "legacy"
	}
	r.Canonical.Active = r.Path == r.CanonicalPath
	r.Legacy.Active = r.Path == r.LegacyPath
	return r, nil
}

func databasePaths(home string) (canonical, legacy string) {
	dir := filepath.Join(home, ".local", "share", "matomeru")
	return filepath.Join(dir, "matomeru.db"), filepath.Join(dir, "mtm.db")
}

func expandDatabasePath(path, home string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home == "" {
			return "", fmt.Errorf("cannot expand database path %q without a home directory", path)
		}
		if path == "~" {
			return home, nil
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

// InspectDatabase reports live counts, visible file metadata and the latest
// recorded revision. An absent path is reported without opening or creating it.
func InspectDatabase(path string) (Database, error) {
	path, err := diskDatabasePath(path)
	if err != nil {
		return Database{}, err
	}
	db, err := databaseFileInfo(path)
	if err != nil || !db.Exists {
		return db, err
	}
	db, _, err = inspectDatabase(db)
	return db, err
}

// DiscoverDatabases reports standard files, archives, backups, and the
// configured and active paths, even when the latter files do not yet exist.
func DiscoverDatabases(home, configured, active string) ([]Database, error) {
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, err
		}
	}
	canonical, legacy := databasePaths(home)
	pinned := []string{canonical}
	for _, path := range []string{configured, active} {
		path, err := expandDatabasePath(path, home)
		if err != nil {
			return nil, err
		}
		if diskPath, err := diskDatabasePath(path); err == nil {
			pinned = append(pinned, diskPath)
		}
	}
	active, _ = expandDatabasePath(active, home)
	active, _ = diskDatabasePath(active)
	entries, err := os.ReadDir(filepath.Dir(canonical))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && databaseFilename(name) {
			pinned = append(pinned, filepath.Join(filepath.Dir(canonical), name))
		}
	}
	slices.Sort(pinned)
	pinned = slices.Compact(pinned)

	var rows []Database
	summaries := make(map[string]databaseSummary, len(pinned))
	for _, path := range pinned {
		row, err := databaseFileInfo(path)
		if err != nil {
			return nil, err
		}
		if row.Exists {
			var summary databaseSummary
			row, summary, err = inspectDatabase(row)
			if err == nil {
				summaries[path] = summary
			}
		}
		row.Role = databaseRole(path, canonical, legacy)
		row.Active = path == active || sameDatabaseFile(path, active)
		rows = append(rows, row)
	}

	left, leftOK := summaries[canonical]
	right, rightOK := summaries[legacy]
	for i := range rows {
		row := &rows[i]
		row.SyncStatus = databaseSyncStatus(*row, leftOK && rightOK, left == right)
	}
	return rows, nil
}

func databaseFilename(name string) bool {
	return (strings.HasSuffix(name, ".db") || strings.Contains(name, ".db.bak-") ||
		strings.Contains(name, ".db.migrated-")) &&
		!strings.HasSuffix(name, "-wal") && !strings.HasSuffix(name, "-shm") && !strings.HasSuffix(name, "-journal")
}

func databaseRole(path, canonical, legacy string) string {
	switch {
	case path == canonical:
		return "canonical"
	case path == legacy:
		return "legacy"
	case strings.Contains(filepath.Base(path), ".db.bak-"), strings.Contains(filepath.Base(path), ".db.migrated-"):
		return "backup"
	default:
		return "custom"
	}
}

func databaseSyncStatus(row Database, both, equal bool) string {
	switch {
	case row.Active:
		return "active"
	case row.Role == "backup":
		return "backup"
	case both && (row.Role == "legacy" || row.Role == "canonical"):
		if equal {
			return "in-sync"
		}
		return "out-of-sync"
	case row.Role == "legacy":
		return "legacy"
	default:
		return ""
	}
}

func databaseFileInfo(path string) (Database, error) {
	id := sha256.Sum256([]byte(path))
	row := Database{ID: hex.EncodeToString(id[:12]), Name: filepath.Base(path), Path: path}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return row, nil
	}
	if err != nil {
		return row, fmt.Errorf("inspect database %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return row, fmt.Errorf("database %s is not a regular file", path)
	}
	row.Exists, row.SizeBytes = true, info.Size()
	row.ModifiedAt = info.ModTime().UTC().Format(databaseTimeFormat)
	return row, nil
}

func sameDatabaseFile(left, right string) bool {
	if left == "" || right == "" {
		return false
	}
	if left == right {
		return true
	}
	a, errA := os.Stat(left)
	b, errB := os.Stat(right)
	return errA == nil && errB == nil && os.SameFile(a, b)
}
