package data

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

func TestPurgeArchivedPurgeable(t *testing.T) {
	s := openTest(t)
	reg := NewRegistry()
	reg.Register(
		Schema{Kind: "custom-purge", Purgeable: true},
		Schema{Kind: "custom-keep"},
	)
	s.SetRegistry(reg)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(-DefaultArchivedPurgeAge)
	old := cutoff.Add(-time.Nanosecond)
	records := []struct {
		kind     string
		archived time.Time
		status   string
		star     string
	}{
		{"custom-purge", old, ArchiveArchived, StarUnstarred},
		{"custom-purge", cutoff, ArchiveArchived, StarUnstarred},
		{"custom-purge", old, ArchiveActive, StarUnstarred},
		{"custom-purge", old, ArchiveArchived, StarStarred},
		{"custom-keep", old, ArchiveArchived, StarUnstarred},
		{"custom-purge", time.Time{}, ArchiveArchived, StarUnstarred},
	}
	var refs []core.Ref
	for _, row := range records {
		rec := create(t, s, row.kind, nil)
		ref := rec.Ref()
		var archivedAt any
		if !row.archived.IsZero() {
			archivedAt = row.archived.UnixNano()
		}
		if _, err := s.db.Exec("UPDATE records SET archive_status = ?, archived_at = ?, star_status = ? WHERE kind = ? AND id = ?",
			row.status, archivedAt, row.star, ref.Kind, ref.ID); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, ref)
	}

	preview, err := s.PurgeArchivedPurgeable(DefaultArchivedPurgeAge, now, PurgeOptions{SkipStarred: true, DryRun: true}, agent)
	want := PurgeResult{Total: 1, ByKind: map[string]int{"custom-purge": 1}, DryRun: true}
	if err != nil || !reflect.DeepEqual(preview, want) {
		t.Fatalf("preview = %+v, %v, want %+v", preview, err, want)
	}
	if _, err := s.Get(refs[0]); err != nil {
		t.Fatalf("preview wrote data: %v", err)
	}
	result, err := s.PurgeArchivedPurgeable(DefaultArchivedPurgeAge, now, PurgeOptions{SkipStarred: true}, agent)
	want.DryRun = false
	if err != nil || !reflect.DeepEqual(result, want) {
		t.Fatalf("purge = %+v, %v, want %+v", result, err, want)
	}
	if _, err := s.Get(refs[0]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("purged record lookup: %v", err)
	}
	for _, ref := range refs[1:] {
		if _, err := s.Get(ref); err != nil {
			t.Fatalf("ineligible %s: %v", RefText(ref), err)
		}
	}
	got, err := s.PurgeArchivedPurgeable(DefaultArchivedPurgeAge, now, PurgeOptions{}, agent)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("purge with starred included = %+v, %v, want %+v", got, err, want)
	}
	if _, err := s.Get(refs[3]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("included starred record lookup: %v", err)
	}
}

func TestPurgeRecordRemovesIncidentRelationsAndOverrides(t *testing.T) {
	s := openTest(t)
	target := create(t, s, KindTask, map[string]any{"title": "target"}).Ref()
	neighbor := create(t, s, KindNote, map[string]any{"title": "neighbor"}).Ref()
	other := create(t, s, KindTask, map[string]any{"title": "other"}).Ref()
	for _, edge := range []RelateInput{
		{From: target, Kind: RelContext, To: neighbor},
		{From: neighbor, Kind: RelAbout, To: target},
		{From: neighbor, Kind: RelAbout, To: other},
	} {
		if _, _, err := s.Relate(edge, owner); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.SetLocalOverride(target, "title", "local", owner); err != nil {
		t.Fatal(err)
	}
	if err := s.PurgeRecord(target, agent); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(target); !errors.Is(err, ErrNotFound) {
		t.Fatalf("purged record lookup: %v", err)
	}
	rels, err := s.Related(neighbor, "", Both)
	if err != nil || len(rels) != 1 || rels[0].To != other {
		t.Fatalf("neighbor edges after purge = %+v, %v", rels, err)
	}
	var overrides int
	if err := s.db.QueryRow("SELECT count(*) FROM local_overrides WHERE kind = ? AND id = ?", target.Kind, target.ID).Scan(&overrides); err != nil || overrides != 0 {
		t.Fatalf("remaining local overrides = %d, %v", overrides, err)
	}
	last, err := s.ChangeSet(s.LastWrittenRev())
	if err != nil || last.Actor != agent || last.Action != OpPurge {
		t.Fatalf("purge audit = %+v, %v", last, err)
	}
	for _, change := range last.Changes {
		if change.Op == OpPurge && (change.HadOld || change.Old != nil) {
			t.Fatalf("purge action stored an undo snapshot: %+v", change)
		}
	}
	if _, err := s.Undo(last.Number, agent); err == nil {
		t.Fatal("purge unexpectedly undoable")
	}
	if _, err := s.Get(target); !errors.Is(err, ErrNotFound) {
		t.Fatalf("undo restored purged record: %v", err)
	}
}
