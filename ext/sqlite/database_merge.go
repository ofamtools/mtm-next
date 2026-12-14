package sqlite

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
)

func applyDatabaseMerge(conn *sql.DB, report *SyncReport) error {
	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	tables, err := databaseTables(tx, "src")
	if err != nil {
		return err
	}
	for _, table := range []mergeTable{sourceRecordTable, sourceRelationTable, sourceOverrideTable, sourceHistoryTable, sourceTargetsTable} {
		if err := createMergeView(tx, table, tables[table.name]); err != nil {
			return err
		}
	}
	if err := createRelationAliases(tx); err != nil {
		return err
	}
	if report.ChangeSetsMerged, err = mergeDatabaseHistory(tx); err != nil {
		return err
	}
	if err := chooseRecords(tx, report); err != nil {
		return err
	}
	if err := mergeSelectedRecords(tx); err != nil {
		return err
	}
	if report.RelationsMerged, err = mergeRelations(tx); err != nil {
		return err
	}
	if err := tx.QueryRow("SELECT COUNT(*) FROM main.records WHERE kind = 'turn'").Scan(&report.TurnsPreserved); err != nil {
		return err
	}
	if err := integrityCheck(tx, "main", report.Target); err != nil {
		return err
	}
	if report.DryRun {
		return nil
	}
	return tx.Commit()
}

// Legacy integer timestamps are stored in nanoseconds. Normalize ISO dates
// encountered in older schemas before comparing or inserting into that schema.
func timestampExpression(column string) string {
	return "CASE WHEN typeof(" + column + ") = 'text' AND substr(" + column + ", 5, 1) = '-' " +
		"THEN COALESCE(CAST(unixepoch(" + column + ", 'subsec') * 1000000000 AS INTEGER), 0) " +
		"ELSE CAST(" + column + " AS INTEGER) END"
}

func chooseRecords(tx *sql.Tx, report *SyncReport) error {
	// The source number is meaningful for a tie, except when the destination
	// number already represents an imported revision from this source.
	query := `CREATE TEMP TABLE sync_record_choices AS
		SELECT s.kind, s.id, CASE
			WHEN t.id IS NULL THEN 'insert'
			WHEN ` + timestampExpression("s.updated_at") + ` > t.updated_at THEN 'update'
			WHEN ` + timestampExpression("s.updated_at") + ` = t.updated_at
				AND s.change_set > COALESCE((SELECT MAX(m.source) FROM sync_change_map m WHERE m.target = t.change_set), t.change_set)
				THEN 'update'
			ELSE 'keep'
		END AS decision
		FROM sync_src_records s LEFT JOIN main.records t ON t.kind = s.kind AND t.id = s.id`
	if _, err := tx.Exec(query); err != nil {
		return err
	}
	if _, err := tx.Exec("CREATE UNIQUE INDEX sync_record_choices_ref ON sync_record_choices(kind, id)"); err != nil {
		return err
	}
	return tx.QueryRow(`SELECT COALESCE(SUM(decision = 'insert'), 0), COALESCE(SUM(decision = 'update'), 0),
		COALESCE(SUM(decision = 'keep'), 0) FROM sync_record_choices`).
		Scan(&report.Inserted, &report.Updated, &report.Kept)
}

func mergeSelectedRecords(tx *sql.Tx) error {
	_, err := tx.Exec(`INSERT INTO main.records (kind, id, fields, read_only, archive_status, star_status, change_set,
			created_at, updated_at, archived_at, snoozed_until)
		SELECT s.kind, s.id, s.fields, s.read_only, s.archive_status, s.star_status, COALESCE(m.target, s.change_set),
			` + timestampExpression("s.created_at") + ", " + timestampExpression("s.updated_at") + ", " +
		timestampExpression("s.archived_at") + ", " + timestampExpression("s.snoozed_until") + `
		FROM sync_src_records s JOIN sync_record_choices c ON c.kind = s.kind AND c.id = s.id
		LEFT JOIN sync_change_map m ON m.source = s.change_set
		WHERE c.decision IN ('insert', 'update')
		ON CONFLICT(kind, id) DO UPDATE SET fields = excluded.fields, read_only = excluded.read_only,
		archive_status = excluded.archive_status, star_status = excluded.star_status, change_set = excluded.change_set,
		created_at = excluded.created_at, updated_at = excluded.updated_at, archived_at = excluded.archived_at,
		snoozed_until = excluded.snoozed_until`)
	if err != nil {
		return fmt.Errorf("merge records: %w", err)
	}
	_, err = tx.Exec(`INSERT INTO main.local_overrides (kind, id, field, value)
		SELECT s.kind, s.id, s.field, s.value FROM sync_src_local_overrides s WHERE 1
		ON CONFLICT(kind, id, field) DO UPDATE SET value = excluded.value
		WHERE EXISTS (SELECT 1 FROM sync_record_choices c WHERE c.kind = excluded.kind AND c.id = excluded.id
			AND c.decision IN ('insert', 'update')) AND local_overrides.value <> excluded.value`)
	return err
}

func createRelationAliases(tx *sql.Tx) error {
	// Independent writes can give the same logical edge different IDs. Keep
	// the target's identity and point imported undo/redo data at that edge.
	_, err := tx.Exec(`CREATE TEMP TABLE sync_relation_aliases (source TEXT PRIMARY KEY, target TEXT NOT NULL);
		INSERT INTO sync_relation_aliases (source, target)
		SELECT s.id, t.id FROM sync_src_relations s
		JOIN main.relations t ON t.from_kind = s.from_kind AND t.from_id = s.from_id AND t.kind = s.kind
			AND t.to_kind = s.to_kind AND t.to_id = s.to_id
		WHERE s.id <> t.id`)
	if err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT s.id, s.from_kind, s.from_id, s.kind, s.to_kind, s.to_id
		FROM sync_src_relations s JOIN main.relations t ON t.id = s.id
		LEFT JOIN sync_relation_aliases a ON a.source = s.id
		WHERE a.source IS NULL AND (t.from_kind, t.from_id, t.kind, t.to_kind, t.to_id)
			<> (s.from_kind, s.from_id, s.kind, s.to_kind, s.to_id)
		ORDER BY s.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var edge [6]string
		if err := rows.Scan(&edge[0], &edge[1], &edge[2], &edge[3], &edge[4], &edge[5]); err != nil {
			return err
		}
		if err := aliasCollidingRelation(tx, edge); err != nil {
			return err
		}
	}
	return rows.Err()
}

func aliasCollidingRelation(tx *sql.Tx, edge [6]string) error {
	for salt := 0; ; salt++ {
		digest := sha256.Sum256(fmt.Appendf(nil, "%q:%d", edge, salt))
		id := fmt.Sprintf("%x", digest[:6])
		var used int
		err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM main.relations WHERE id = ?
			UNION ALL SELECT 1 FROM sync_src_relations WHERE id = ?
			UNION ALL SELECT 1 FROM sync_relation_aliases WHERE target = ?)`, id, id, id).Scan(&used)
		if err != nil {
			return err
		}
		if used == 0 {
			_, err := tx.Exec("INSERT INTO sync_relation_aliases VALUES (?, ?)", edge[0], id)
			return err
		}
	}
}

func mergeRelations(tx *sql.Tx) (int64, error) {
	result, err := tx.Exec(`INSERT INTO main.relations (id, from_kind, from_id, kind, to_kind, to_id, position, meta, created_at)
		SELECT COALESCE(a.target, s.id), s.from_kind, s.from_id, s.kind, s.to_kind, s.to_id, s.position, s.meta, ` + timestampExpression("s.created_at") + `
		FROM sync_src_relations s LEFT JOIN sync_relation_aliases a ON a.source = s.id WHERE 1
		ON CONFLICT(from_kind, from_id, kind, to_kind, to_id) DO UPDATE SET
			position = excluded.position, meta = excluded.meta, created_at = excluded.created_at
		WHERE (excluded.created_at > relations.created_at OR EXISTS (
			SELECT 1 FROM sync_record_choices c WHERE c.kind = excluded.from_kind AND c.id = excluded.from_id
			AND c.decision = 'update'
		)) AND (relations.position <> excluded.position OR relations.meta <> excluded.meta
			OR relations.created_at <> excluded.created_at)`)
	if err != nil {
		return 0, fmt.Errorf("merge relations: %w", err)
	}
	return result.RowsAffected()
}
