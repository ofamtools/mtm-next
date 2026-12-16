package data

import (
	"fmt"
)

// migrateDecisionStatements move every legacy question an agent asked the
// owner (questionKind "decision", "approval" or "permission") to the decision
// kind, with its relations in both directions, its local overrides and its
// history index, then drop the old questionKind field from both kinds. Each statement is idempotent: once no
// question row holds questionKind, they all change nothing.
var migrateDecisionStatements = []string{
	`CREATE TEMP TABLE IF NOT EXISTS migrate_decision_ids (id TEXT PRIMARY KEY)`,
	`DELETE FROM migrate_decision_ids`,
	`INSERT OR IGNORE INTO migrate_decision_ids (id)
		SELECT id FROM records WHERE kind = '` + KindQuestion + `' AND json_extract(fields, '$.questionKind') IN ('decision', 'approval', 'permission')`,
	// A permission approval keeps what set it apart: the tool it asked about.
	`UPDATE records SET fields = json_set(fields, '$.tool', 'Permission')
		WHERE kind = '` + KindQuestion + `' AND id IN (SELECT id FROM migrate_decision_ids)
		AND json_extract(fields, '$.questionKind') IN ('approval', 'permission') AND COALESCE(json_extract(fields, '$.tool'), '') = ''`,
	`UPDATE records SET kind = '` + KindDecision + `'
		WHERE kind = '` + KindQuestion + `' AND id IN (SELECT id FROM migrate_decision_ids)`,
	`UPDATE relations SET from_kind = '` + KindDecision + `'
		WHERE from_kind = '` + KindQuestion + `' AND from_id IN (SELECT id FROM migrate_decision_ids)`,
	`UPDATE relations SET to_kind = '` + KindDecision + `'
		WHERE to_kind = '` + KindQuestion + `' AND to_id IN (SELECT id FROM migrate_decision_ids)`,
	`UPDATE OR IGNORE local_overrides SET kind = '` + KindDecision + `'
		WHERE kind = '` + KindQuestion + `' AND id IN (SELECT id FROM migrate_decision_ids)`,
	`DELETE FROM local_overrides
		WHERE kind = '` + KindQuestion + `' AND id IN (SELECT id FROM migrate_decision_ids)`,
	`UPDATE OR IGNORE change_targets SET kind = '` + KindDecision + `'
		WHERE kind = '` + KindQuestion + `' AND id IN (SELECT id FROM migrate_decision_ids)`,
	`DELETE FROM change_targets
		WHERE kind = '` + KindQuestion + `' AND id IN (SELECT id FROM migrate_decision_ids)`,
	`UPDATE records SET fields = json_remove(fields, '$.questionKind')
		WHERE kind IN ('` + KindQuestion + `', '` + KindDecision + `') AND json_extract(fields, '$.questionKind') IS NOT NULL`,
	`DELETE FROM local_overrides WHERE kind IN ('` + KindQuestion + `', '` + KindDecision + `') AND field = 'questionKind'`,
	`DROP TABLE migrate_decision_ids`,
}

const (
	legacyQuestionRows  = `SELECT COUNT(*) FROM records WHERE kind IN ('` + KindQuestion + `', '` + KindDecision + `') AND json_extract(fields, '$.questionKind') IS NOT NULL`
	legacyQuestionLocal = `SELECT COUNT(*) FROM local_overrides WHERE kind IN ('` + KindQuestion + `', '` + KindDecision + `') AND field = 'questionKind'`
)

// hasLegacyDecisionRecords reports whether any question or decision still
// holds the old questionKind field, as a value or a local override.
func (s *Store) hasLegacyDecisionRecords() bool {
	for _, q := range []string{legacyQuestionRows, legacyQuestionLocal} {
		var n int
		if err := s.db.QueryRow(q).Scan(&n); err != nil || n > 0 {
			return err == nil
		}
	}
	return false
}

// migrateDecisionRecords runs migrateDecisionStatements in one transaction, so
// a store is either wholly migrated or untouched. It runs on open, before the
// indexes and tallies are rebuilt, so they see the records under their new kind.
func (s *Store) migrateDecisionRecords() error {
	if !s.hasLegacyDecisionRecords() {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("data: begin decision migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, stmt := range migrateDecisionStatements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("data: migrate decisions: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("data: commit decision migration: %w", err)
	}
	return nil
}
