package data

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"ofam.dev/ochazuke/core"
)

var (
	defaultSchemaVerOnce sync.Once
	defaultSchemaVer     string

	templateDBOnce  sync.Once
	templateDBBytes []byte
	templateDBErr   error
)

func (s *Store) tryFastOpen() bool {
	if s.memory {
		return false
	}
	want := s.defaultOpenSchemaVersion()
	var have string
	if err := s.db.QueryRow("SELECT version FROM tally_versions WHERE name = 'schema'").Scan(&have); err != nil || have != want {
		return false
	}
	s.markRefIndexedFields()
	st := &s.values
	st.mu.Lock()
	st.rev, st.ok = s.reg.Revision(), true
	st.mu.Unlock()
	return true
}

func (s *Store) migrateOnOpen(dsn string) error {
	if _, err := s.db.Exec(ddl); err != nil {
		return fmt.Errorf("data: create tables in %s: %w", dsn, err)
	}
	// A database made before snoozing gets the column added.
	var hasSnooze int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('records') WHERE name = 'snoozed_until'").Scan(&hasSnooze); err != nil {
		return fmt.Errorf("data: read columns of %s: %w", dsn, err)
	}
	if hasSnooze == 0 {
		if _, err := s.db.Exec("ALTER TABLE records ADD COLUMN snoozed_until INTEGER"); err != nil {
			return fmt.Errorf("data: add snoozed_until to %s: %w", dsn, err)
		}
	}
	if err := s.ensureUniqueIndexes(); err != nil {
		return err
	}
	if err := s.ensureIndexesAndTallies(); err != nil {
		return err
	}
	if !s.memory {
		ver := s.defaultOpenSchemaVersion()
		if _, err := s.db.Exec("INSERT INTO tally_versions (name, version) VALUES ('schema', ?) ON CONFLICT (name) DO UPDATE SET version = excluded.version", ver); err != nil {
			return fmt.Errorf("data: record schema version in %s: %w", dsn, err)
		}
	}
	return nil
}

func (s *Store) defaultOpenSchemaVersion() string {
	defaultSchemaVerOnce.Do(func() {
		defaultSchemaVer = s.computeOpenSchemaVersion()
	})
	return defaultSchemaVer
}

func (s *Store) computeOpenSchemaVersion() string {
	h := sha256.New()
	h.Write([]byte(ddl))
	for _, stmt := range queryIndexes {
		h.Write([]byte{0})
		h.Write([]byte(stmt))
	}
	h.Write([]byte{0})
	h.Write([]byte(tallyDDL))
	h.Write([]byte{0})
	h.Write([]byte(tallyVersion()))
	h.Write([]byte{0})
	h.Write([]byte(valueTallyDDL))
	h.Write([]byte{0})
	h.Write([]byte(valueTallyVersion(s.talliedProps())))
	schemas := s.reg.List()
	slices.SortFunc(schemas, func(a, b Schema) int { return strings.Compare(a.Kind, b.Kind) })
	for _, schema := range schemas {
		h.Write([]byte{0})
		h.Write([]byte(schema.Kind))
		for _, field := range schema.UniqueFields {
			if plainField(field) && !strings.ContainsAny(schema.Kind, "'\"") {
				h.Write([]byte{1})
				h.Write([]byte(field))
			}
		}
		for _, f := range schema.Fields {
			if f.Type != core.ParamRef || !plainField(f.Name) {
				continue
			}
			if !indexedParentFields[f.Name] {
				h.Write([]byte{2})
				h.Write([]byte(f.Name))
			}
			if safeJSONField(f.Name) {
				h.Write([]byte{3})
				h.Write([]byte(refTextIndexSQL(f.Name)))
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

func getTemplateDBBytes() ([]byte, error) {
	templateDBOnce.Do(func() {
		templateDBBytes, templateDBErr = buildTemplateDB()
	})
	return templateDBBytes, templateDBErr
}

func buildTemplateDB() ([]byte, error) {
	dir, err := os.MkdirTemp("", "mtm-template-db-*")
	if err != nil {
		return nil, fmt.Errorf("data: template temp dir: %w", err)
	}
	defer os.RemoveAll(dir)

	path := filepath.Join(dir, "template.db")
	s, err := Open(path)
	if err != nil {
		return nil, err
	}
	// Switch to DELETE journal mode before closing so the single .db file
	// holds the full checkpointed database with no -wal/-shm sidecars.
	if _, err := s.db.Exec("PRAGMA journal_mode=DELETE"); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("data: template journal_mode=DELETE: %w", err)
	}
	if err := s.Close(); err != nil {
		return nil, fmt.Errorf("data: close template: %w", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("data: read template: %w", err)
	}
	return raw, nil
}

// WriteTemplateDB writes a pre-migrated empty store database to path, creating
// the template once per process. Opening path via Open then skips redundant DDL
// when the schema version matches.
func WriteTemplateDB(path string) error {
	raw, err := getTemplateDBBytes()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("data: template parent dir %s: %w", path, err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return fmt.Errorf("data: write template %s: %w", path, err)
	}
	return nil
}

// OpenTestDB writes a pre-migrated empty store database to path and opens it.
func OpenTestDB(path string) (*Store, error) {
	if err := WriteTemplateDB(path); err != nil {
		return nil, err
	}
	return Open(path)
}
