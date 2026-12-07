package data

import (
	"path/filepath"
	"testing"
)

func TestOpenTestDBParityAndWAL(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "mtm.db")
	s, err := OpenTestDB(path)
	if err != nil {
		t.Fatalf("OpenTestDB: %v", err)
	}
	defer s.Close()

	if mode, err := s.JournalMode(); err != nil || mode != "wal" {
		t.Fatalf("journal mode = %q, %v; want wal", mode, err)
	}
	var schemaVer string
	if err := s.db.QueryRow("SELECT version FROM tally_versions WHERE name = 'schema'").Scan(&schemaVer); err != nil || schemaVer == "" {
		t.Fatalf("schema tally_versions = %q, %v", schemaVer, err)
	}

	rec, _, err := s.Create(CreateInput{Kind: KindTask, Fields: map[string]any{"title": "From template", "workStatus": "active"}}, owner)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := s.Get(rec.Ref())
	if err != nil || got.Text("title") != "From template" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if u, err := s.FieldUsage([]string{KindTask}); err != nil || u[KindTask]["title"].Count != 1 {
		t.Fatalf("FieldUsage = %v, %v", u, err)
	}
	if vt, err := s.ValueTallies(KindTask, "workStatus"); err != nil || vt["active"] != 1 {
		t.Fatalf("ValueTallies = %v, %v", vt, err)
	}
}
