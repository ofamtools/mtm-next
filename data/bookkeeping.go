package data

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"time"

	"ofam.dev/ochazuke/core"
)

// BookkeepingInput updates measured properties on an ordinary stored record.
// Initial provides the record's descriptive properties when it is first seen.
type BookkeepingInput struct {
	Ref     core.Ref
	Initial map[string]any
	Update  func(fields map[string]any) map[string]any
}

// RecordBookkeeping applies one batch of observations atomically. As with
// occurrence capture, observing the graph leaves content revisions and undo
// history alone. Users can still edit the records through ApplyProps.
func (s *Store) RecordBookkeeping(at time.Time, inputs []BookkeepingInput) error {
	if len(inputs) == 0 {
		return nil
	}
	return s.writeBookkeeping(func(tx *sql.Tx) error {
		actor := core.Actor{Kind: "system", ID: "bookkeeping"}
		t := &txn{s: s, tx: tx, now: at.UTC(), actor: actor, touched: make(map[core.Ref]bool)}
		for _, input := range inputs {
			if err := t.recordBookkeeping(input); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) writeBookkeeping(write func(*sql.Tx) error) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.writeOpen.Store(true)
	defer s.writeOpen.Store(false)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := write(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (t *txn) recordBookkeeping(input BookkeepingInput) error {
	ref := input.Ref
	if ref.Kind == "" || ref.ID == "" || input.Update == nil {
		return fmt.Errorf("data: bookkeeping requires a record ref and an update")
	}
	if t.s.ServesKind(ref.Kind) {
		return fmt.Errorf("data: bookkeeping writes require a stored noun, got %s", ref.Kind)
	}
	rec, err := t.s.loadRecord(t.tx, ref)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if rec == nil {
		rec = &Record{}
	}
	fields := input.Update(rec.MergedFields())
	for field := range fields {
		if !t.s.isBookkeeping(ref.Kind, field) {
			return fmt.Errorf("data: %s.%s is not a bookkeeping property", ref.Kind, field)
		}
	}
	if errors.Is(err, ErrNotFound) {
		initial := make(map[string]any, len(input.Initial)+len(fields))
		maps.Copy(initial, input.Initial)
		maps.Copy(initial, fields)
		return t.createRouted(ref, CreateInput{Kind: ref.Kind, ID: ref.ID, Fields: initial}, t.actor)
	}
	return t.patch(PatchInput{Ref: ref, Fields: fields})
}
