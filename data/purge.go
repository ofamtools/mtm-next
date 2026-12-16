package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ofam.dev/ochazuke/core"
)

// DefaultArchivedPurgeAge is the retention period when a caller supplies none.
const DefaultArchivedPurgeAge = 48 * time.Hour

// OpPurge records a hard deletion without a recoverable record snapshot.
const OpPurge = "purge"

// NewActor identifies the caller credited on a data change.
func NewActor(kind, id, label string) core.Actor {
	return core.Actor{Kind: kind, ID: id, Label: label}
}

// PurgeOptions controls which candidates are eligible and whether to delete them.
type PurgeOptions struct {
	SkipStarred bool
	DryRun      bool
}

// PurgeResult counts purged records by kind. A dry run reports candidates.
type PurgeResult struct {
	Total  int            `json:"total"`
	ByKind map[string]int `json:"byKind"`
	DryRun bool           `json:"dryRun"`
}

// PurgeArchivedPurgeable permanently deletes archived records older than the
// cutoff if their schema declares Purgeable. A dry run uses the same selection.
func (s *Store) PurgeArchivedPurgeable(olderThan time.Duration, now time.Time, opts PurgeOptions, actor core.Actor) (PurgeResult, error) {
	result := PurgeResult{ByKind: map[string]int{}, DryRun: opts.DryRun}
	if olderThan < 0 {
		return result, errors.New("data: archive retention must be nonnegative")
	}
	var kinds []string
	for _, schema := range s.Registry().List() {
		if schema.Purgeable {
			kinds = append(kinds, schema.Kind)
		}
	}
	if len(kinds) == 0 {
		return result, nil
	}

	cutoff := unixNano(now.Add(-olderThan))
	where := "kind = ? AND archive_status = ? AND archived_at < ?"
	if opts.SkipStarred {
		where += " AND star_status <> 'starred'"
	}
	if opts.DryRun {
		err := s.previewArchivedPurge(kinds, where, cutoff, &result)
		return result, err
	}
	_, err := s.write(actor, OpPurge, "purge archived records", 0, false, func(t *txn) error {
		for _, kind := range kinds {
			ids, err := archivedPurgeIDs(t, kind, where, cutoff)
			if err != nil {
				return err
			}
			for _, id := range ids {
				if err := t.purgeRecord(core.Ref{Kind: kind, ID: id}); err != nil {
					return err
				}
			}
			result.add(kind, len(ids))
		}
		return nil
	})
	if err != nil {
		return PurgeResult{ByKind: map[string]int{}}, err
	}
	return result, nil
}

// CheckpointWAL runs PRAGMA wal_checkpoint(TRUNCATE) on file-backed stores so
// long-lived daemons do not let the SQLite WAL file grow unboundedly on disk.
func (s *Store) CheckpointWAL(ctx context.Context) (busy, logFrames, checkpointed int, err error) {
	if s == nil || s.memory || s.db == nil {
		return 0, 0, 0, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := s.db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed); err != nil {
		return 0, 0, 0, fmt.Errorf("data: wal checkpoint: %w", err)
	}
	return busy, logFrames, checkpointed, nil
}

func (r *PurgeResult) add(kind string, count int) {
	if count == 0 {
		return
	}
	r.Total += count
	r.ByKind[kind] = count
}

func (s *Store) previewArchivedPurge(kinds []string, where string, cutoff int64, result *PurgeResult) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no writes to commit
	for _, kind := range kinds {
		var count int
		err := tx.QueryRow("SELECT count(*) FROM records WHERE "+where, kind, ArchiveArchived, cutoff).Scan(&count)
		if err != nil {
			return err
		}
		result.add(kind, count)
	}
	return nil
}

func archivedPurgeIDs(t *txn, kind, where string, cutoff int64) ([]string, error) {
	rows, err := t.tx.Query("SELECT id FROM records WHERE "+where+" ORDER BY id", kind, ArchiveArchived, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// PurgeRecord permanently deletes a stored record and its incident relations.
func (s *Store) PurgeRecord(ref core.Ref, actor core.Actor) error {
	_, err := s.write(actor, OpPurge, "purge "+RefText(ref), 0, false, func(t *txn) error {
		return t.purgeRecord(ref)
	})
	return err
}

func (t *txn) purgeRecord(ref core.Ref) error {
	rels, err := relationsOf(t.tx, ref, "", Both)
	if err != nil {
		return err
	}
	for _, rel := range rels {
		// Keep the edge footprint for relation consumers without copying metadata.
		rel.Meta = nil
		if _, err := t.tx.Exec("DELETE FROM relations WHERE id = ?", rel.ID); err != nil {
			return err
		}
		t.changes = append(t.changes, FieldChange{Ref: rel.From, Op: OpUnrelate, Old: rel, HadOld: true})
	}
	if err := t.applyDelete(FieldChange{Ref: ref, Op: OpDelete}); err != nil {
		return err
	}
	t.changes[len(t.changes)-1] = FieldChange{Ref: ref, Op: OpPurge}
	return nil
}
