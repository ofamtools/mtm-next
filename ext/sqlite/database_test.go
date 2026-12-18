package sqlite

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func testDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := Open(databaseURI(path, "rwc"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", databaseURI(path, "rw"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func execDatabase(t *testing.T, db *sql.DB, statements ...string) {
	t.Helper()
	for _, stmt := range statements {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
}

func closeDatabase(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestResolveDatabase(t *testing.T) {
	home := t.TempDir()
	canonical, legacy := databasePaths(home)
	check := func(options DatabaseOptions, wantPath, wantMode string, wantState ResolutionState) {
		t.Helper()
		options.Home = home
		got, err := ResolveDatabase(options)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(got.Cleanup)
		if got.Path != wantPath || got.Mode != wantMode || got.State != wantState {
			t.Fatalf("resolved %q in %q with %q, want %q in %q with %q", got.Path, got.Mode, got.State, wantPath, wantMode, wantState)
		}
	}
	check(DatabaseOptions{}, canonical, "matomeru", DefaultDatabase)
	if _, err := os.Stat(filepath.Dir(canonical)); !os.IsNotExist(err) {
		t.Fatalf("implicit resolution created the data directory: %v", err)
	}
	check(DatabaseOptions{Path: "selected.db", ConfiguredPath: "~/configured.db", Live: true}, "selected.db", "custom", ExplicitDatabase)
	check(DatabaseOptions{Live: true, ConfiguredPath: "~/configured.db"}, legacy, "live", ExplicitDatabase)
	check(DatabaseOptions{ConfiguredPath: "~/configured.db"}, filepath.Join(home, "configured.db"), "configured", ExplicitDatabase)

	legacyDB := testDatabase(t, legacy)
	execDatabase(t, legacyDB, `INSERT INTO records (kind,id,fields,created_at,updated_at) VALUES ('turn','legacy-turn','{}',1,1)`)
	closeDatabase(t, legacyDB)
	check(DatabaseOptions{}, legacy, "live", LegacyOnly)
	snapshot, err := ResolveDatabase(DatabaseOptions{Home: home, Snapshot: true, ConfiguredPath: "~/ignored.db"})
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Cleanup()
	if sameDatabaseFile(snapshot.Path, legacy) || snapshot.State != ExplicitDatabase {
		t.Fatalf("snapshot did not isolate the database: %+v", snapshot)
	}
	if info, err := InspectDatabase(snapshot.Path); err != nil || info.TurnCount != 1 {
		t.Fatalf("snapshot metadata = %+v, %v", info, err)
	}
	if err := copyDatabaseFile(legacy, canonical); err != nil {
		t.Fatal(err)
	}
	differentMtime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(canonical, differentMtime, differentMtime); err != nil {
		t.Fatal(err)
	}
	check(DatabaseOptions{}, canonical, "matomeru", BothExist)
	canonicalDB := testDatabase(t, canonical)
	execDatabase(t, canonicalDB, `INSERT INTO records (kind,id,fields,created_at,updated_at) VALUES ('task','only-here','{}',2,2)`)
	check(DatabaseOptions{}, canonical, "matomeru", BothOutOfSync)
	closeDatabase(t, canonicalDB)
	if err := os.Remove(legacy); err != nil {
		t.Fatal(err)
	}
	check(DatabaseOptions{}, canonical, "matomeru", DefaultDatabase)
}

func TestSnapshotDatabase(t *testing.T) {
	home := t.TempDir()
	canonical, _ := databasePaths(home)
	configured := filepath.Join(home, "custom", "configured.db")
	for path, id := range map[string]string{canonical: "default-row", configured: "configured-row"} {
		execDatabase(t, testDatabase(t, path), // left open: the row may still be in the WAL
			`INSERT INTO records (kind,id,fields,created_at,updated_at) VALUES ('task','`+id+`','{}',1,1)`)
	}
	sources := map[string]map[string]string{}
	for _, path := range []string{canonical, configured} {
		sources[path] = databaseDirectoryBytes(t, filepath.Dir(path))
	}
	out := t.TempDir()
	for name, tc := range map[string]struct {
		options DatabaseOptions
		want    string
	}{
		"configured":         {DatabaseOptions{ConfiguredPath: "~/custom/configured.db"}, "configured-row"},
		"default":            {DatabaseOptions{}, "default-row"},
		"missing configured": {DatabaseOptions{ConfiguredPath: "~/absent.db"}, "default-row"},
		"explicit":           {DatabaseOptions{Path: configured, ConfiguredPath: "~/absent.db"}, "configured-row"},
	} {
		dst := filepath.Join(out, name+".db")
		tc.options.Home = home
		if err := SnapshotDatabase(tc.options, dst); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := databaseScalar(t, dst, `SELECT group_concat(id) FROM records WHERE kind = 'task'`); got != tc.want {
			t.Errorf("%s: snapshot holds %q, want %q", name, got, tc.want)
		}
		if err := VerifyDatabase(dst); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if err := SnapshotDatabase(tc.options, dst); err == nil {
			t.Errorf("%s: a second snapshot replaced the first", name)
		}
	}
	for path, before := range sources {
		// A reader of a live WAL marks its place in the -shm index, which
		// holds locks and no rows.
		after := databaseDirectoryBytes(t, filepath.Dir(path))
		delete(after, filepath.Base(path)+"-shm")
		delete(before, filepath.Base(path)+"-shm")
		if !reflect.DeepEqual(after, before) {
			t.Errorf("the snapshot changed the files beside %s", path)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "absent.db")); !os.IsNotExist(err) {
		t.Errorf("the snapshot created its missing source: %v", err)
	}
}

func TestDiscoverDatabases(t *testing.T) {
	home := t.TempDir()
	canonical, legacy := databasePaths(home)
	custom := filepath.Join(home, "current.db")
	backup := legacy + ".bak-example"
	broken := filepath.Join(filepath.Dir(legacy), "broken.db")
	closeDatabase(t, testDatabase(t, backup))
	closeDatabase(t, testDatabase(t, custom))
	if err := os.WriteFile(broken, []byte("bad SQLite input"), 0o600); err != nil {
		t.Fatal(err)
	}
	items, err := DiscoverDatabases(home, "~/configured.db", custom)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Database{}
	for _, db := range items {
		got[db.Path] = db
	}
	if len(got) != 5 || got[canonical].Exists || got[canonical].Role != "canonical" ||
		got[backup].Role != "backup" || !got[custom].Active || !got[broken].Exists ||
		got[filepath.Join(home, "configured.db")].Exists {
		t.Fatalf("discovered %+v", got)
	}
}

func TestSyncDatabasesPreservesBothSides(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "mtm.db"), filepath.Join(dir, "matomeru.db")
	src, dst := testDatabase(t, source), testDatabase(t, target)
	execDatabase(t, src,
		`INSERT INTO change_sets (number,actor,action,changes,created_at) VALUES
			(1,'{"id":"legacy"}','patch','[]',30),
			(2,'{"id":"legacy"}','create','[]',31)`,
		`INSERT INTO change_sets (number,actor,action,undo_of,changes,created_at) VALUES
			(3,'{"id":"legacy"}','undo',2,'[]',32)`,
		`INSERT INTO change_targets (change_set,kind,id) VALUES (1,'task','task'), (2,'lane','lane')`,
		`INSERT INTO records (kind,id,fields,change_set,created_at,updated_at) VALUES
			('task','task','{"title":"newer legacy task"}',1,10,30),
			('lane','lane','{"title":"legacy lane"}',2,31,31),
			('turn','turn','{"title":"stale legacy turn"}',1,11,20)`,
		`INSERT INTO local_overrides (kind,id,field,value) VALUES ('task','task','note','"legacy edit"')`,
		`INSERT INTO relations (id,from_kind,from_id,kind,to_kind,to_id,created_at) VALUES
			('legacy-edge','task','task','track','lane','lane',31)`)
	execDatabase(t, dst,
		`INSERT INTO change_sets (number,actor,action,changes,created_at) VALUES
			(1,'{"id":"canonical"}','patch','[]',12),
			(2,'{"id":"canonical"}','patch','[]',41)`,
		`INSERT INTO records (kind,id,fields,change_set,created_at,updated_at) VALUES
			('task','task','{"title":"stale target task"}',1,10,12),
			('turn','turn','{"title":"newer target turn"}',2,11,41),
			('turn','only-target','{}',2,40,40)`)
	closeDatabase(t, src)
	closeDatabase(t, dst)

	before := databaseDirectoryBytes(t, dir)
	preview, err := SyncDatabases(source, target, SyncOptions{DryRun: true, Backup: true, Cutover: true})
	if err != nil {
		t.Fatal(err)
	}
	if after := databaseDirectoryBytes(t, dir); !reflect.DeepEqual(after, before) {
		t.Fatal("dry run changed original files or created an archive/backup")
	}
	result, err := SyncDatabases(source, target, SyncOptions{Backup: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, report := range []SyncReport{preview, result} {
		if report.Inserted != 1 || report.Updated != 1 || report.Kept != 1 ||
			report.RelationsMerged != 1 || report.ChangeSetsMerged != 3 || report.TurnsPreserved != 2 {
			t.Fatalf("unexpected sync report: %+v", report)
		}
	}
	if result.TargetBackup == "" || result.SourceBackup != "" {
		t.Fatalf("unexpected backups in %+v", result)
	}
	if stat, err := os.Stat(result.TargetBackup); err != nil || stat.Mode().Perm() != 0o600 {
		t.Fatalf("backup did not have private permissions: %v, %v", stat, err)
	}
	if got := databaseScalar(t, result.TargetBackup, `SELECT COUNT(*) FROM records`); got != "3" {
		t.Fatalf("target backup already contains merged data: %s", got)
	}

	for query, want := range map[string]string{
		`SELECT json_extract(fields,'$.title') FROM records WHERE id = 'task'`:     "newer legacy task",
		`SELECT json_extract(fields,'$.title') FROM records WHERE id = 'lane'`:     "legacy lane",
		`SELECT json_extract(fields,'$.title') FROM records WHERE id = 'turn'`:     "newer target turn",
		`SELECT COUNT(*) FROM change_targets WHERE id = 'lane' AND change_set = 4`: "1",
		`SELECT undo_of FROM change_sets WHERE action = 'undo'`:                    "4",
		`SELECT change_set FROM records WHERE id = 'task'`:                         "3",
		`SELECT value FROM local_overrides WHERE id = 'task'`:                      `"legacy edit"`,
	} {
		if got := databaseScalar(t, target, query); got != want {
			t.Errorf("%s = %q, want %q", query, got, want)
		}
	}

	second, err := SyncDatabases(source, target, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if second.Inserted != 0 || second.Updated != 0 || second.RelationsMerged != 0 ||
		second.ChangeSetsMerged != 0 || second.Kept != 3 || second.TurnsPreserved != 2 {
		t.Fatalf("second run was not idempotent: %+v", second)
	}
}

func TestSyncDatabasesMissingTargetAndLegacyColumns(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "old.db"), filepath.Join(dir, "new.db")
	db, err := sql.Open("sqlite", databaseURI(source, "rwc"))
	if err != nil {
		t.Fatal(err)
	}
	execDatabase(t, db,
		`CREATE TABLE records (kind TEXT, id TEXT, fields TEXT, created_at TEXT, updated_at TEXT, UNIQUE(kind,id))`,
		`INSERT INTO records VALUES ('task','from-old','{"title":"old layout"}','2025-03-02T01:02:03Z','2025-03-02T01:02:03Z')`)
	closeDatabase(t, db)

	preview, err := SyncDatabases(source, target, SyncOptions{DryRun: true, Backup: true})
	if err != nil || preview.Inserted != 1 {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("preview created the destination: %v", err)
	}
	report, err := SyncDatabases(source, target, SyncOptions{})
	if err != nil || report.Inserted != 1 {
		t.Fatalf("sync = %+v, %v", report, err)
	}
	if got := databaseScalar(t, target, `SELECT typeof(updated_at) || ':' || archive_status FROM records`); got != "integer:active" {
		t.Fatalf("old row was not normalized: %s", got)
	}
}

func TestSyncDatabasesRejectsAliasesAndV1WithoutWrites(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "mtm.db")
	alias := filepath.Join(dir, "alias.db")
	closeDatabase(t, testDatabase(t, source))
	if err := os.Symlink(source, alias); err != nil {
		t.Fatal(err)
	}
	_, err := SyncDatabases(source, alias, SyncOptions{Backup: true, Cutover: true})
	if err == nil || !strings.Contains(err.Error(), "same SQLite database") {
		t.Fatalf("symlink alias not rejected: %v", err)
	}
	hardLink := filepath.Join(dir, "hardlink.db")
	if err := os.Link(source, hardLink); err != nil {
		t.Fatal(err)
	}
	_, err = SyncDatabases(source, hardLink, SyncOptions{Backup: true, Cutover: true})
	if err == nil || !strings.Contains(err.Error(), "same SQLite database") {
		t.Fatalf("hardlink alias not rejected: %v", err)
	}

	old := filepath.Join(dir, "v1.db")
	db, err := sql.Open("sqlite", databaseURI(old, "rwc"))
	if err != nil {
		t.Fatal(err)
	}
	execDatabase(t, db, "CREATE TABLE tasks (id TEXT PRIMARY KEY, row TEXT)")
	closeDatabase(t, db)
	_, err = SyncDatabases(old, filepath.Join(dir, "out.db"), SyncOptions{Backup: true, Cutover: true})
	if err == nil || !strings.Contains(err.Error(), "v1 importer") {
		t.Fatalf("unexpected v1 opening result: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "out.db")); !os.IsNotExist(err) {
		t.Fatalf("incompatible schema created output: %v", err)
	}
}

func databaseDirectoryBytes(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]string{}
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		result[entry.Name()] = string(content)
	}
	return result
}

func databaseScalar(t *testing.T, path, query string) string {
	t.Helper()
	uri, cleanup, err := readDatabaseURI(path)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var value string
	if err := db.QueryRow(query).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestSyncDatabasesRepairsOlderTargetSchema(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source.db"), filepath.Join(dir, "target.db")
	src, dst := testDatabase(t, source), testDatabase(t, target)
	execDatabase(t, src, `INSERT INTO records (kind,id,created_at,updated_at,snoozed_until) VALUES ('task','source',1,2,3)`)
	execDatabase(t, dst,
		`INSERT INTO records (kind,id,created_at,updated_at) VALUES ('task','target',1,2)`,
		`ALTER TABLE records DROP COLUMN snoozed_until`,
		`DROP TABLE relations`,
		`DELETE FROM tally_versions WHERE name = 'schema'`)
	closeDatabase(t, src)
	closeDatabase(t, dst)

	report, err := SyncDatabases(source, target, SyncOptions{Backup: true})
	if err != nil || report.Inserted != 1 || report.TargetBackup == "" {
		t.Fatalf("sync into older target = %+v, %v", report, err)
	}
	if got := databaseScalar(t, target, `SELECT snoozed_until FROM records WHERE id = 'source'`); got != "3" {
		t.Fatalf("target migration lost the source value: %s", got)
	}
	if got := databaseScalar(t, report.TargetBackup, `SELECT COUNT(*) FROM pragma_table_info('records') WHERE name = 'snoozed_until'`); got != "0" {
		t.Fatalf("target was migrated before backup: schema includes snoozed_until (%s)", got)
	}
}

func TestSyncDatabasesKeepsCollidingRelationIDsAsDistinctEdges(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source.db"), filepath.Join(dir, "target.db")
	src, dst := testDatabase(t, source), testDatabase(t, target)
	execDatabase(t, src,
		`INSERT INTO relations (id,from_kind,from_id,kind,to_kind,to_id,created_at) VALUES
			('shared-id','task','a','track','lane','b',1)`,
		`INSERT INTO change_sets (number,actor,action,changes,created_at) VALUES
			(1,'{}','relate','[{"ref":{"kind":"task","id":"a"},"op":"relate","new":{"id":"shared-id","from":{"kind":"task","id":"a"},"kind":"track","to":{"kind":"lane","id":"b"}}}]',1)`)
	execDatabase(t, dst,
		`INSERT INTO relations (id,from_kind,from_id,kind,to_kind,to_id,created_at) VALUES
			('shared-id','task','a','track','lane','c',1)`)
	closeDatabase(t, src)
	closeDatabase(t, dst)

	first, err := SyncDatabases(source, target, SyncOptions{})
	if err != nil || first.RelationsMerged != 1 || first.ChangeSetsMerged != 1 {
		t.Fatalf("relation collision sync = %+v, %v", first, err)
	}
	gotID := databaseScalar(t, target, `SELECT id FROM relations WHERE to_id = 'b'`)
	if gotID == "shared-id" || gotID == "" {
		t.Fatalf("incoming edge ID was not remapped: %q", gotID)
	}
	if got := databaseScalar(t, target, `SELECT json_extract(changes,'$[0].new.id') FROM change_sets`); got != gotID {
		t.Fatalf("merged history retained the conflicting relation identity: %s", got)
	}
	second, err := SyncDatabases(source, target, SyncOptions{})
	if err != nil || second.RelationsMerged != 0 || second.ChangeSetsMerged != 0 {
		t.Fatalf("repeat with colliding IDs = %+v, %v", second, err)
	}
}
