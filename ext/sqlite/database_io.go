package sqlite

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const databaseTimeFormat = time.RFC3339Nano

type databaseSummary struct {
	records, turns, relations, revision int64
	updated                             string
	lastChange                          string
}

type databaseQueries interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

type databaseFileStamp struct {
	size, walSize   int64
	modified, walAt time.Time
}

type databaseInspection struct {
	stamp   databaseFileStamp
	summary databaseSummary
}

// databaseInspections keeps the last successful summary of each file. Counting
// a large database takes seconds, and most of the files listed beside the
// active one never change.
var databaseInspections sync.Map // path -> databaseInspection

func stampDatabase(path string) databaseFileStamp {
	var stamp databaseFileStamp
	if info, err := os.Stat(path); err == nil {
		stamp.size, stamp.modified = info.Size(), info.ModTime()
	}
	if info, err := os.Stat(path + "-wal"); err == nil {
		stamp.walSize, stamp.walAt = info.Size(), info.ModTime()
	}
	return stamp
}

// inspectDatabase reads a database's summary, or reuses the last one while
// neither the file nor its write-ahead log has changed.
func inspectDatabase(row Database) (Database, databaseSummary, error) {
	stamp := stampDatabase(row.Path)
	if known, ok := databaseInspections.Load(row.Path); ok && known.(databaseInspection).stamp == stamp {
		summary := known.(databaseInspection).summary
		return summary.describe(row), summary, nil
	}
	summary, err := readDatabaseSummary(row)
	if err != nil {
		return row, summary, err
	}
	// The stamp predates the read, so a write during it is read again.
	databaseInspections.Store(row.Path, databaseInspection{stamp: stamp, summary: summary})
	return summary.describe(row), summary, nil
}

func (s databaseSummary) describe(row Database) Database {
	row.RecordCount, row.TurnCount = s.records, s.turns
	row.LatestChangeSet, row.LatestUpdatedAt = s.revision, s.updated
	return row
}

func readDatabaseSummary(row Database) (databaseSummary, error) {
	var summary databaseSummary
	uri, cleanup, err := readDatabaseURI(row.Path)
	if err != nil {
		return summary, err
	}
	defer cleanup()
	conn, err := sql.Open("sqlite", uri)
	if err != nil {
		return summary, err
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	tx, err := conn.Begin()
	if err != nil {
		return summary, err
	}
	defer tx.Rollback()
	tables, err := databaseTables(tx, "main")
	if err != nil {
		return summary, err
	}
	if !tables["records"] {
		return summary, incompatibleDatabase(row.Path, tables)
	}
	columns, err := databaseColumns(tx, "main", "records")
	if err != nil {
		return summary, err
	}
	kind, revision, updated := availableColumn(columns, "kind", "''"), availableColumn(columns, "change_set", "0"), availableColumn(columns, "updated_at", "0")
	var lastUpdate any
	err = tx.QueryRow("SELECT COUNT(*), COALESCE(SUM("+kind+" = 'turn'), 0), COALESCE(MAX("+revision+"), 0), COALESCE(MAX("+updated+"), 0) FROM records").
		Scan(&summary.records, &summary.turns, &summary.revision, &lastUpdate)
	if err != nil {
		return summary, err
	}
	summary.updated = databaseTimestamp(lastUpdate)
	if tables["relations"] {
		if err := tx.QueryRow("SELECT COUNT(*) FROM relations").Scan(&summary.relations); err != nil {
			return summary, err
		}
	}
	if tables["change_sets"] {
		cols, err := databaseColumns(tx, "main", "change_sets")
		if err != nil {
			return summary, err
		}
		if cols["number"] {
			var revision int64
			if err := tx.QueryRow("SELECT COALESCE(MAX(number), 0) FROM change_sets").Scan(&revision); err != nil {
				return summary, err
			}
			summary.revision = max(summary.revision, revision)
			if cols["changes"] {
				// Compare a small tail of history as well as counters. File
				// length and mtime alone differ for logically identical copies.
				err := tx.QueryRow(`SELECT COALESCE(group_concat(number || ':' || changes, char(10)), '') FROM
					(SELECT number, changes FROM change_sets ORDER BY number DESC LIMIT 8)`).
					Scan(&summary.lastChange)
				if err != nil {
					return summary, err
				}
			}
		}
	}
	return summary, nil
}

func databaseTimestamp(value any) string {
	switch v := value.(type) {
	case int64:
		if v != 0 {
			return time.Unix(0, v).UTC().Format(databaseTimeFormat)
		}
	case string:
		return v
	}
	return ""
}

func availableColumn(columns map[string]bool, name, fallback string) string {
	if columns[name] {
		return quoteName(name)
	}
	return fallback
}

func databaseTables(q databaseQueries, schema string) (map[string]bool, error) {
	rs, err := q.Query("SELECT name FROM " + quoteName(schema) + ".sqlite_schema WHERE type = 'table'")
	return readNames(rs, err)
}

func databaseColumns(q databaseQueries, schema, table string) (map[string]bool, error) {
	rs, err := q.Query("SELECT name FROM pragma_table_info(?, ?)", table, schema)
	return readNames(rs, err)
}

func readNames(rs *sql.Rows, err error) (map[string]bool, error) {
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	names := map[string]bool{}
	for rs.Next() {
		var name string
		if err := rs.Scan(&name); err != nil {
			return nil, err
		}
		names[name] = true
	}
	return names, rs.Err()
}

func quoteName(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func incompatibleDatabase(path string, tables map[string]bool) error {
	for _, kind := range []string{"tasks", "projects", "notes"} {
		if tables[kind] {
			return fmt.Errorf("database %s uses the v1 per-kind schema; import it with the Matomeru v1 importer before syncing", path)
		}
	}
	return fmt.Errorf("database %s lacks the Matomeru records table", path)
}

func diskDatabasePath(path string) (string, error) {
	if path == "" || path == ":memory:" {
		return "", fmt.Errorf("database operation needs a SQLite file path, got %q", path)
	}
	if strings.HasPrefix(path, "file:") {
		uri, err := url.Parse(path)
		if err != nil {
			return "", err
		}
		if uri.Query().Get("mode") == "memory" || uri.Host != "" && uri.Host != "localhost" {
			return "", fmt.Errorf("database operation needs a local SQLite file, got %q", path)
		}
		switch {
		case uri.Opaque != "":
			path, err = url.PathUnescape(uri.Opaque)
			if err != nil {
				return "", err
			}
		default:
			path = uri.Path
		}
		if path == "" || path == ":memory:" {
			return "", fmt.Errorf("database operation needs a SQLite file")
		}
	}
	return filepath.Abs(path)
}

func databaseURI(path, mode string) string {
	uri := url.URL{Scheme: "file", Path: path}
	return uri.String() + "?mode=" + mode
}

// readDatabaseURI reads a live WAL via SQLite's read-only mode when its
// sidecars are available. A closed WAL database needs neither sidecar. Copy
// the existing files first when SQLite would otherwise create sidecars.
func readDatabaseURI(path string) (string, func(), error) {
	close := func() {}
	f, err := os.Open(path)
	if err != nil {
		return "", close, err
	}
	var head [20]byte
	_, err = io.ReadFull(f, head[:])
	_ = f.Close()
	if err != nil || !bytes.HasPrefix(head[:], []byte("SQLite format 3\x00")) {
		return "", close, fmt.Errorf("database %s does not have a SQLite header", path)
	}
	if head[18] != 2 || fileExists(path+"-wal") && fileExists(path+"-shm") {
		return databaseURI(path, "ro") + "&_pragma=busy_timeout(2500)", close, nil
	}
	if !fileExists(path + "-wal") {
		// With no WAL frames, an immutable connection reads the closed
		// database without creating empty sidecars beside the original.
		return databaseURI(path, "ro") + "&immutable=1", close, nil
	}
	copy, cleanup, err := copyReadImage(path)
	if err != nil {
		return "", close, err
	}
	return databaseURI(copy, "ro"), cleanup, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// copyReadImage leaves the original data and sidecars untouched, including
// the WAL index which SQLite normally updates as it acquires read snapshots.
// If a writer or checkpoint changes either input file during the copy, retry.
func copyReadImage(path string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "mtm-next-db-read-*")
	if err != nil {
		return "", nil, err
	}
	stop := func() { _ = os.RemoveAll(dir) }
	dst := filepath.Join(dir, "snapshot.db")
	for range 3 {
		ok, err := copyDatabaseFiles(path, dst)
		if err != nil {
			stop()
			return "", nil, err
		}
		if ok {
			return dst, stop, nil
		}
	}
	stop()
	return "", nil, fmt.Errorf("database %s changed during the read snapshot; retry the operation", path)
}

func copyDatabaseFiles(src, dst string) (bool, error) {
	parts := []string{"", "-wal", "-journal"}
	original := make([]os.FileInfo, len(parts))
	for i, suffix := range parts {
		var err error
		original[i], err = os.Stat(src + suffix)
		if err != nil && (suffix == "" || !errors.Is(err, os.ErrNotExist)) {
			return false, err
		}
	}
	for i, suffix := range parts {
		if original[i] == nil {
			if err := os.Remove(dst + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
				return false, err
			}
			continue
		}
		if err := copyDatabaseFile(src+suffix, dst+suffix); err != nil {
			if suffix != "" && errors.Is(err, os.ErrNotExist) {
				return false, nil
			}
			return false, err
		}
	}
	for i, suffix := range parts {
		current, err := os.Stat(src + suffix)
		if original[i] == nil && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		if current == nil || original[i] == nil || !os.SameFile(original[i], current) ||
			original[i].Size() != current.Size() || !original[i].ModTime().Equal(current.ModTime()) {
			return false, nil
		}
	}
	return true, nil
}

func copyDatabaseFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func snapshotDatabase(path string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "mtm-next-snapshot-*")
	if err != nil {
		return "", nil, err
	}
	stop := func() { _ = os.RemoveAll(dir) }
	dst := filepath.Join(dir, "mtm.db")
	if err := snapshotDatabaseTo(path, dst); err != nil {
		stop()
		return "", nil, err
	}
	return dst, stop, nil
}

// snapshotDatabaseTo writes one consistent copy of srcPath to dstPath, which
// must not exist. It reads a live WAL and writes nothing beside the source.
func snapshotDatabaseTo(srcPath, dstPath string) error {
	uri, close, err := readDatabaseURI(srcPath)
	if err != nil {
		return fmt.Errorf("snapshot source %s: %w", srcPath, err)
	}
	defer close()
	conn, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	defer conn.Close()
	return vacuumDatabase(conn, "main", dstPath)
}

// VerifyDatabase checks integrity and recognizes the Matomeru record layout.
// It never creates the path supplied by the caller.
func VerifyDatabase(path string) error {
	path, err := diskDatabasePath(path)
	if err != nil {
		return err
	}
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
	if err := verifyLayout(conn, "main", path); err != nil {
		return err
	}
	return integrityCheck(conn, "main", path)
}

func verifyLayout(conn databaseQueries, schema, path string) error {
	tables, err := databaseTables(conn, schema)
	if err != nil {
		return err
	}
	if !tables["records"] {
		return incompatibleDatabase(path, tables)
	}
	columns, err := databaseColumns(conn, schema, "records")
	if err != nil {
		return err
	}
	for _, name := range []string{"kind", "id"} {
		if !columns[name] {
			return fmt.Errorf("database %s: records table lacks identity column %s", path, name)
		}
	}
	return nil
}

func integrityCheck(q databaseQueries, schema, path string) error {
	rs, err := q.Query("PRAGMA " + quoteName(schema) + ".integrity_check")
	if err != nil {
		return fmt.Errorf("integrity check for %s: %w", path, err)
	}
	defer rs.Close()
	ok := false
	for rs.Next() {
		var result string
		if err := rs.Scan(&result); err != nil {
			return err
		}
		if result != "ok" {
			return fmt.Errorf("integrity check for %s: %s", path, result)
		}
		ok = true
	}
	if err := rs.Err(); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("integrity check returned no result for %s", path)
	}
	return nil
}
