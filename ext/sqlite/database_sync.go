package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type SyncOptions struct {
	DryRun  bool `json:"dryRun"`
	Backup  bool `json:"backup"`
	Cutover bool `json:"cutover"`
}

type SyncReport struct {
	Source           string `json:"source"`
	Target           string `json:"target"`
	DryRun           bool   `json:"dryRun"`
	Inserted         int64  `json:"inserted"`
	Updated          int64  `json:"updated"`
	Kept             int64  `json:"kept"`
	RelationsMerged  int64  `json:"relationsMerged"`
	TurnsPreserved   int64  `json:"turnsPreserved"`
	ChangeSetsMerged int64  `json:"changeSetsMerged"`
	SourceBackup     string `json:"sourceBackup,omitempty"`
	TargetBackup     string `json:"targetBackup,omitempty"`
	Archive          string `json:"archive,omitempty"`
}

type syncFiles struct {
	source, target string
	targetExists   bool
}

func resolveSyncFiles(source, target string) (syncFiles, error) {
	source, err := diskDatabasePath(source)
	if err != nil {
		return syncFiles{}, err
	}
	target, err = diskDatabasePath(target)
	if err != nil {
		return syncFiles{}, err
	}
	src, err := filepath.EvalSymlinks(source)
	if err != nil {
		return syncFiles{}, fmt.Errorf("open sync source: %w", err)
	}
	dst, err := filepath.EvalSymlinks(target)
	targetExists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return syncFiles{}, fmt.Errorf("open sync target: %w", err)
	}
	if targetExists {
		target = dst
	}
	if sameDatabaseFile(src, target) {
		return syncFiles{}, errors.New("source and target identify the same SQLite database")
	}
	return syncFiles{source: src, target: target, targetExists: targetExists}, nil
}

// SyncDatabases merges into the target and optionally archives the source.
// A dry run applies the same rules to disposable SQLite images, leaving the
// source, target and their SQLite sidecars untouched.
func SyncDatabases(source, target string, opts SyncOptions) (SyncReport, error) {
	files, err := resolveSyncFiles(source, target)
	report := SyncReport{Source: files.source, Target: files.target, DryRun: opts.DryRun}
	if err != nil {
		return report, err
	}
	return syncDatabaseFiles(files, opts, report)
}

func syncDatabaseFiles(files syncFiles, opts SyncOptions, report SyncReport) (SyncReport, error) {
	sourcePath := files.source
	if opts.DryRun {
		copy, close, err := copyReadImage(sourcePath)
		if err != nil {
			return report, err
		}
		defer close()
		sourcePath = copy
	}
	if err := VerifyDatabase(sourcePath); err != nil {
		return report, fmt.Errorf("sync source: %w", err)
	}

	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	targetPath, closeTarget, err := prepareSyncTarget(files, opts, stamp, &report)
	if err != nil {
		return report, err
	}
	defer closeTarget()
	conn, err := sql.Open("sqlite", databaseURI(targetPath, "rw")+"&_txlock=immediate&_pragma=busy_timeout(2500)&_pragma=temp_store(MEMORY)")
	if err != nil {
		return report, err
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)

	cutover := opts.Cutover && !opts.DryRun
	closeSource, err := attachSyncSource(conn, sourcePath, cutover)
	if err != nil {
		return report, err
	}
	defer closeSource()
	if cutover && opts.Backup {
		backup := files.source + ".bak-" + stamp
		if err := vacuumDatabase(conn, "src", backup); err != nil {
			return report, fmt.Errorf("backup source: %w", err)
		}
		report.SourceBackup = backup
	}

	if err := applyDatabaseMerge(conn, &report); err != nil {
		return report, fmt.Errorf("merge %s into %s: %w", files.source, files.target, err)
	}
	if opts.DryRun {
		return report, nil
	}
	if !files.targetExists {
		// Publish a complete new target without overwriting a file a second
		// process might have created during sync.
		if err := checkpointForRename(conn, "main", targetPath); err != nil {
			return report, err
		}
		if err := os.Link(targetPath, files.target); err != nil {
			return report, fmt.Errorf("publish merged database %s: %w", files.target, err)
		}
		if err := syncDatabaseDirectory(files.target); err != nil {
			return report, fmt.Errorf("persist merged database name %s: %w", files.target, err)
		}
	}
	if !cutover {
		return report, nil
	}
	if err := VerifyDatabase(files.target); err != nil {
		return report, fmt.Errorf("verify merged database before cutover: %w", err)
	}
	archive, err := databaseArchivePath(files.source, stamp)
	if err != nil {
		return report, err
	}
	if err := archiveDatabase(files.source, archive); err != nil {
		return report, err
	}
	report.Archive = archive
	return report, nil
}

func attachSyncSource(conn *sql.DB, source string, cutover bool) (func(), error) {
	uri, cleanup := databaseURI(source, "rw"), func() {}
	if !cutover {
		var err error
		uri, cleanup, err = readDatabaseURI(source)
		if err != nil {
			return cleanup, err
		}
	}
	if _, err := conn.Exec("ATTACH DATABASE ? AS src", uri); err != nil {
		cleanup()
		return func() {}, err
	}
	close := func() {
		_, _ = conn.Exec("DETACH DATABASE src")
		cleanup()
	}
	if !cutover {
		return close, nil
	}

	// Keep the source's SQLite-exclusive lock through archiving. Leaving
	// WAL mode needs an exclusive file lock even if a peer is only reading.
	// An open daemon/TUI therefore cannot silently keep writing to the old
	// inode after it has been archived.
	if _, err := conn.Exec("PRAGMA src.locking_mode=EXCLUSIVE"); err != nil {
		close()
		return func() {}, err
	}
	if err := checkpointForRename(conn, "src", source); err != nil {
		close()
		return func() {}, err
	}
	// A source already in rollback journal mode may not have needed a lock
	// to change the mode. An exclusive transaction acquires it in both cases.
	for _, statement := range []string{"BEGIN EXCLUSIVE", "COMMIT"} {
		if _, err := conn.Exec(statement); err != nil {
			_, _ = conn.Exec("ROLLBACK")
			close()
			return func() {}, fmt.Errorf("acquire exclusive access to database %s: %w", source, err)
		}
	}
	return close, nil
}

func checkpointForRename(conn *sql.DB, schema, path string) error {
	var busy, frames, checkpointed int
	err := conn.QueryRow("PRAGMA "+quoteName(schema)+".wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &checkpointed)
	switch {
	case err != nil:
		return fmt.Errorf("checkpoint database %s: %w", path, err)
	case busy != 0 || checkpointed < frames:
		return fmt.Errorf("database %s is in use and its WAL could not be checkpointed", path)
	}
	var mode string
	if err := conn.QueryRow("PRAGMA " + quoteName(schema) + ".journal_mode=DELETE").Scan(&mode); err != nil {
		return fmt.Errorf("acquire exclusive access to database %s: %w", path, err)
	}
	if mode != "delete" {
		return fmt.Errorf("database %s remains in %s journal mode", path, mode)
	}
	return nil
}

func prepareSyncTarget(files syncFiles, opts SyncOptions, stamp string, report *SyncReport) (string, func(), error) {
	targetPath := files.target
	close := func() {}
	if opts.DryRun || !files.targetExists {
		var err error
		targetPath, close, err = temporarySyncTarget(files, opts.DryRun)
		if err != nil {
			return "", close, err
		}
	}
	if files.targetExists {
		if err := VerifyDatabase(targetPath); err != nil {
			close()
			return "", func() {}, fmt.Errorf("sync target: %w", err)
		}
		if opts.Backup && !opts.DryRun {
			backup := files.target + ".bak-" + stamp
			if err := backupDatabase(targetPath, backup); err != nil {
				close()
				return "", func() {}, fmt.Errorf("backup target: %w", err)
			}
			report.TargetBackup = backup
		}
	}

	// Use the store's existing schema initializer for new databases and
	// its normal migrations for compatible older target databases.
	store, err := Open(databaseURI(targetPath, "rwc"))
	if err != nil {
		close()
		return "", func() {}, fmt.Errorf("open sync target %s: %w", files.target, err)
	}
	if err := store.Close(); err != nil {
		close()
		return "", func() {}, err
	}
	return targetPath, close, nil
}

func temporarySyncTarget(files syncFiles, dryRun bool) (string, func(), error) {
	if dryRun && files.targetExists {
		return copyReadImage(files.target)
	}
	dir := ""
	if !dryRun {
		dir = filepath.Dir(files.target)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", func() {}, err
		}
	}
	root, err := os.MkdirTemp(dir, ".mtm-next-db-sync-")
	if err != nil {
		return "", func() {}, err
	}
	stop := func() { _ = os.RemoveAll(root) }
	db := filepath.Join(root, "target.db")
	f, err := os.OpenFile(db, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		stop()
		return "", func() {}, err
	}
	if err := f.Close(); err != nil {
		stop()
		return "", func() {}, err
	}
	return db, stop, nil
}

func backupDatabase(path, backup string) error {
	uri, close, err := readDatabaseURI(path)
	if err != nil {
		return err
	}
	defer close()
	conn, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	defer conn.Close()
	return vacuumDatabase(conn, "main", backup)
}

func vacuumDatabase(conn *sql.DB, schema, backup string) error {
	handle, err := os.OpenFile(backup, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err = handle.Close(); err == nil {
		_, err = conn.Exec("VACUUM "+quoteName(schema)+" INTO ?", backup)
	}
	if err != nil {
		_ = os.Remove(backup)
	}
	return err
}

// databaseArchivePath recovers the archive name if an earlier cutover
// persisted the new name but stopped just before unlinking the old name.
func databaseArchivePath(source, stamp string) (string, error) {
	dir, prefix := filepath.Dir(source), filepath.Base(source)+".migrated-"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, prefix) && databaseFilename(name) {
			path := filepath.Join(dir, name)
			if sameDatabaseFile(source, path) {
				return path, nil
			}
		}
	}
	return source + ".migrated-" + stamp, nil
}

func archiveDatabase(source, archive string) error {
	// Journal mode was changed only after truncating the WAL. SQLite
	// normally removes both sidecars then. Move any remaining ones before
	// the main file, and restore them if moving the main file fails.
	var moved []string
	restore := func(err error) error {
		for _, suffix := range moved {
			err = errors.Join(err, moveDatabaseName(archive+suffix, source+suffix))
		}
		return err
	}
	for _, suffix := range []string{"-wal", "-shm", ""} {
		oldPath, newPath := source+suffix, archive+suffix
		if suffix != "" && !fileExists(oldPath) {
			continue
		}
		if err := moveDatabaseName(oldPath, newPath); err != nil {
			return restore(fmt.Errorf("archive database %s: %w", source, err))
		}
		moved = append(moved, suffix)
	}
	return nil
}

func moveDatabaseName(source, target string) error {
	// A hard link publishes the archive atomically without replacing a file
	// at that name. Sync its directory entry before unlinking the original.
	if !sameDatabaseFile(source, target) {
		if err := os.Link(source, target); err != nil {
			return err
		}
	}
	if err := syncDatabaseDirectory(target); err != nil {
		return err
	}
	return os.Remove(source)
}

func syncDatabaseDirectory(path string) error {
	directory, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

type mergeColumn struct {
	name, fallback string
}

type mergeTable struct {
	name    string
	columns []mergeColumn
}

var sourceRecordTable = mergeTable{"records", []mergeColumn{
	{"kind", ""}, {"id", ""}, {"fields", "'{}'"}, {"read_only", "'{}'"},
	{"archive_status", "'active'"}, {"star_status", "'unstarred'"}, {"change_set", "0"},
	{"created_at", "0"}, {"updated_at", "0"}, {"archived_at", "NULL"}, {"snoozed_until", "NULL"},
}}

var sourceRelationTable = mergeTable{"relations", []mergeColumn{
	{"id", ""}, {"from_kind", ""}, {"from_id", ""}, {"kind", ""}, {"to_kind", ""}, {"to_id", ""},
	{"position", "0"}, {"meta", "'{}'"}, {"created_at", "0"},
}}

var sourceOverrideTable = mergeTable{"local_overrides", []mergeColumn{
	{"kind", ""}, {"id", ""}, {"field", ""}, {"value", ""},
}}

var sourceHistoryTable = mergeTable{"change_sets", []mergeColumn{
	{"number", ""}, {"actor", "'{}'"}, {"action", "''"}, {"summary", "''"}, {"undo_of", "0"},
	{"changes", "'[]'"}, {"conflicts", "'[]'"}, {"created_at", "0"},
}}

var sourceTargetsTable = mergeTable{"change_targets", []mergeColumn{
	{"change_set", ""}, {"kind", ""}, {"id", ""},
}}

func createMergeView(tx *sql.Tx, table mergeTable, present bool) error {
	columns := map[string]bool{}
	if present {
		var err error
		columns, err = databaseColumns(tx, "src", table.name)
		if err != nil {
			return err
		}
	}
	expressions := make([]string, 0, len(table.columns))
	for _, col := range table.columns {
		fallback := col.fallback
		if !present {
			fallback = "NULL"
		}
		if !columns[col.name] && fallback == "" {
			return fmt.Errorf("%s table lacks required column %s", table.name, col.name)
		}
		expressions = append(expressions, availableColumn(columns, col.name, fallback)+" AS "+quoteName(col.name))
	}
	query := "CREATE TEMP VIEW " + quoteName("sync_src_"+table.name) + " AS SELECT " + strings.Join(expressions, ", ")
	if present {
		query += " FROM src." + quoteName(table.name)
	} else {
		query += " WHERE 0"
	}
	_, err := tx.Exec(query)
	return err
}
