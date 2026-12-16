package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

type purgeSettings map[string]any

func (s purgeSettings) Bool(key string, fallback bool) bool {
	if v, ok := s[key].(bool); ok {
		return v
	}
	return fallback
}

func (s purgeSettings) String(key string, fallback string) string {
	if v, ok := s[key].(string); ok {
		return v
	}
	return fallback
}

func TestPurgeSchedulerUsesSettingsAndThrottle(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now().UTC()
	actor := core.Actor{Kind: "user", ID: "owner"}
	makeArchived := func(title string, starred bool) core.Ref {
		t.Helper()
		rec, _, err := store.Create(data.CreateInput{Kind: "link", Fields: map[string]any{"title": title, "url": "https://example.org/" + title}}, actor)
		if err != nil {
			t.Fatal(err)
		}
		ref := rec.Ref()
		if _, _, err := store.Archive(ref, actor); err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Patch(data.PatchInput{Ref: ref, Fields: map[string]any{
			"archivedAt": now.Add(-24 * time.Hour).Format(time.RFC3339Nano),
		}}, actor); err != nil {
			t.Fatal(err)
		}
		if starred {
			if _, _, err := store.Star(ref, actor); err != nil {
				t.Fatal(err)
			}
		}
		return ref
	}
	settings := purgeSettings{"records.autoPurgeArchived": false, "records.purgeArchivedAfter": "12h"}
	var reads int
	srv := &Server{cfg: Config{Store: store, Settings: func() (SettingsReader, error) {
		reads++
		return settings, nil
	}}}
	regular := makeArchived("regular", false)
	starred := makeArchived("starred", true)
	srv.pollArchivedPurge(context.Background(), now)
	if _, err := store.Get(regular); err != nil {
		t.Fatalf("disabled purge removed a record: %v", err)
	}
	settings["records.autoPurgeArchived"] = true
	srv.pollArchivedPurge(context.Background(), now.Add(archivePurgeInterval-time.Nanosecond))
	if reads != 1 {
		t.Fatalf("settings read %d times inside one interval", reads)
	}
	srv.pollArchivedPurge(context.Background(), now.Add(archivePurgeInterval))
	if _, err := store.Get(regular); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("configured age did not purge regular record: %v", err)
	}
	if _, err := store.Get(starred); err != nil {
		t.Fatalf("default star protection removed a record: %v", err)
	}
	settings["records.purgeSkipStarred"] = false
	srv.pollArchivedPurge(context.Background(), now.Add(2*archivePurgeInterval))
	if _, err := store.Get(starred); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("explicitly included starred record was retained: %v", err)
	}
}

func TestWALCheckpointTruncatesAndRespectsSetting(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "wal-test.db")
	store, err := data.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	actor := core.Actor{Kind: "user", ID: "owner"}
	for i := 0; i < 10; i++ {
		if _, _, err := store.Create(data.CreateInput{
			Kind:   "note",
			Fields: map[string]any{"title": "wal test", "body": string(make([]byte, 4096))},
		}, actor); err != nil {
			t.Fatal(err)
		}
	}
	walPath := dbPath + "-wal"
	before, err := os.Stat(walPath)
	if err != nil || before.Size() == 0 {
		t.Fatalf("expected nonempty WAL file before checkpoint, err=%v stat=%v", err, before)
	}

	settings := purgeSettings{"records.autoCheckpointWAL": false}
	var reads int
	srv := &Server{cfg: Config{Store: store, Settings: func() (SettingsReader, error) {
		reads++
		return settings, nil
	}}}
	now := time.Now().UTC()

	// Disabled setting skips truncation.
	srv.pollWALCheckpoint(context.Background(), now)
	if after, err := os.Stat(walPath); err != nil || after.Size() == 0 {
		t.Fatalf("disabled checkpoint truncated WAL unexpectedly: err=%v stat=%v", err, after)
	}

	// Throttled within one interval.
	settings["records.autoCheckpointWAL"] = true
	srv.pollWALCheckpoint(context.Background(), now.Add(walCheckpointInterval-time.Nanosecond))
	if reads != 1 {
		t.Fatalf("settings read %d times inside one interval, want 1", reads)
	}

	// Enabled after interval truncates the WAL to zero bytes.
	srv.pollWALCheckpoint(context.Background(), now.Add(walCheckpointInterval))
	if after, err := os.Stat(walPath); err == nil && after.Size() != 0 {
		t.Fatalf("WAL size after checkpoint = %d, want 0", after.Size())
	}
}
