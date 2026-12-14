package sqlite

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCutoverCheckpointsSourceAndRecoversArchiveName(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "mtm.db"), filepath.Join(dir, "matomeru.db")
	closeDatabase(t, testDatabase(t, source))
	wal := exec.Command(os.Args[0], "-test.run=^TestCutoverWALWriter$")
	wal.Env = append(os.Environ(), "MTM_NEXT_TEST_CUTOVER_WAL_DSN="+source)
	if output, err := wal.CombinedOutput(); err != nil {
		t.Fatalf("WAL fixture: %v: %s", err, output)
	}
	if stat, err := os.Stat(source + "-wal"); err != nil || stat.Size() == 0 {
		t.Fatalf("fixture left no WAL frames: %v, %v", stat, err)
	}
	report, err := SyncDatabases(source, target, SyncOptions{Backup: true, Cutover: true})
	if err != nil {
		t.Fatal(err)
	}
	if report.Archive == "" || report.SourceBackup == "" || report.Inserted != 1 {
		t.Fatalf("cutover details: %+v", report)
	}
	for _, path := range []string{report.Archive, report.SourceBackup, target} {
		if got := databaseScalar(t, path, `SELECT COUNT(*) FROM records WHERE id = 'only-wal'`); got != "1" {
			t.Fatalf("database %s lost the WAL record: %s", path, got)
		}
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if _, err := os.Stat(source + suffix); !os.IsNotExist(err) {
			t.Fatalf("old database path %s remains: %v", source+suffix, err)
		}
	}

	// Emulate a crash between publishing the archive's new name and
	// unlinking the original. Repeating the cutover reuses that archive.
	if err := os.Link(report.Archive, source); err != nil {
		t.Fatal(err)
	}
	second, err := SyncDatabases(source, target, SyncOptions{Cutover: true})
	if err != nil || second.Archive != report.Archive || second.Inserted != 0 {
		t.Fatalf("resumed cutover = %+v, %v", second, err)
	}
	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatalf("resumed cutover left the original name: %v", err)
	}
}

func TestCutoverWALWriter(t *testing.T) {
	path := os.Getenv("MTM_NEXT_TEST_CUTOVER_WAL_DSN")
	if path == "" {
		return
	}
	db, err := sql.Open("sqlite", databaseURI(path, "rw"))
	if err != nil {
		t.Fatal(err)
	}
	execDatabase(t, db, `INSERT INTO records (kind,id,created_at,updated_at) VALUES ('task','only-wal',1,1)`)
	// Do not close the writer. This fixture exercises recovery of committed
	// WAL frames left behind by an abruptly exited process.
	os.Exit(0)
}

func TestCutoverLeavesOpenSourceInPlace(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "mtm.db"), filepath.Join(dir, "matomeru.db")
	db := testDatabase(t, source)
	execDatabase(t, db, `INSERT INTO records (kind,id,created_at,updated_at) VALUES ('lane','live',1,1)`)
	read, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Rollback()
	var count int64
	if err := read.QueryRow("SELECT COUNT(*) FROM records").Scan(&count); err != nil {
		t.Fatal(err)
	}
	report, err := SyncDatabases(source, target, SyncOptions{Cutover: true})
	if err == nil || report.Archive != "" || !fileExists(source) || fileExists(target) {
		t.Fatalf("cutover with an open source changed files: %+v, %v", report, err)
	}

	preview, err := SyncDatabases(source, target, SyncOptions{DryRun: true})
	if err != nil || preview.Inserted != 1 {
		t.Fatalf("preview with a live WAL = %+v, %v", preview, err)
	}
	report, err = SyncDatabases(source, target, SyncOptions{})
	if err != nil || report.Inserted != 1 {
		t.Fatalf("normal sync with a live WAL = %+v, %v", report, err)
	}
}
