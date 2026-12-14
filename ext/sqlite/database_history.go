package sqlite

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"

	"ofam.dev/mtm-next/data"
)

type syncHistoryRow struct {
	number, undoOf, createdAt                  int64
	actor, action, summary, changes, conflicts string
}

func (r *syncHistoryRow) scan(rows *sql.Rows) error {
	return rows.Scan(&r.number, &r.actor, &r.action, &r.summary, &r.undoOf, &r.changes, &r.conflicts, &r.createdAt)
}

func (r syncHistoryRow) fingerprint() [32]byte {
	encoded, _ := json.Marshal([]any{r.actor, r.action, r.summary, r.undoOf, r.changes, r.conflicts, r.createdAt})
	return sha256.Sum256(encoded)
}

const historyColumns = "number, actor, action, summary, undo_of, changes, conflicts, created_at"

func mergeDatabaseHistory(tx *sql.Tx) (int64, error) {
	if _, err := tx.Exec(`CREATE TEMP TABLE sync_change_map (source INTEGER PRIMARY KEY, target INTEGER NOT NULL);
		CREATE INDEX sync_change_map_target ON sync_change_map(target)`); err != nil {
		return 0, err
	}
	fingerprints, last, err := existingHistory(tx)
	if err != nil {
		return 0, err
	}
	aliases, err := relationAliases(tx)
	if err != nil {
		return 0, err
	}
	h := historyMerge{fingerprints: fingerprints, revisions: map[int64]int64{}, last: last, aliases: aliases}
	if err := h.addSourceHistory(tx); err != nil {
		return 0, err
	}
	_, err = tx.Exec(`INSERT OR IGNORE INTO main.change_targets (change_set, kind, id)
		SELECT m.target, s.kind, s.id FROM sync_src_change_targets s JOIN sync_change_map m ON m.source = s.change_set`)
	return h.inserted, err
}

func existingHistory(tx *sql.Tx) (map[[32]byte]int64, int64, error) {
	fingerprints := map[[32]byte]int64{}
	rows, err := tx.Query("SELECT " + historyColumns + " FROM main.change_sets ORDER BY number")
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var last int64
	for rows.Next() {
		var r syncHistoryRow
		if err := r.scan(rows); err != nil {
			return nil, 0, err
		}
		fingerprints[r.fingerprint()] = r.number
		last = r.number
	}
	return fingerprints, last, rows.Err()
}

func relationAliases(tx *sql.Tx) (map[string]string, error) {
	aliases := map[string]string{}
	rows, err := tx.Query("SELECT source, target FROM sync_relation_aliases")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var source, target string
		if err := rows.Scan(&source, &target); err != nil {
			return nil, err
		}
		aliases[source] = target
	}
	return aliases, rows.Err()
}

type historyMerge struct {
	fingerprints   map[[32]byte]int64
	revisions      map[int64]int64
	aliases        map[string]string
	last, inserted int64
}

func (h *historyMerge) addSourceHistory(tx *sql.Tx) error {
	insert, err := tx.Prepare("INSERT INTO main.change_sets (" + historyColumns + ") VALUES (?, ?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer insert.Close()
	mapping, err := tx.Prepare("INSERT INTO sync_change_map (source, target) VALUES (?, ?)")
	if err != nil {
		return err
	}
	defer mapping.Close()
	target, err := tx.Prepare("INSERT OR IGNORE INTO main.change_targets (change_set, kind, id) VALUES (?, ?, ?)")
	if err != nil {
		return err
	}
	defer target.Close()
	rows, err := tx.Query("SELECT number, actor, action, summary, undo_of, changes, conflicts, " +
		timestampExpression("created_at") + " FROM sync_src_change_sets ORDER BY number")
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var r syncHistoryRow
		if err := r.scan(rows); err != nil {
			return err
		}
		if err := h.addRevision(r, insert, mapping, target); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (h *historyMerge) addRevision(r syncHistoryRow, insert, mapping, target *sql.Stmt) error {
	// Independent stores can allocate the same revision number. Append new
	// history, reuse identical history, then map undo and record revisions.
	r.undoOf = h.revisions[r.undoOf]
	var history data.ChangeSet
	if err := json.Unmarshal([]byte(r.changes), &history.Changes); err != nil {
		return fmt.Errorf("read source change set %d: %w", r.number, err)
	}
	if remapHistoryRelations(history.Changes, h.aliases) {
		changes, err := json.Marshal(history.Changes)
		if err != nil {
			return err
		}
		r.changes = string(changes)
	}

	key := r.fingerprint()
	newNumber, already := h.fingerprints[key]
	if !already {
		if h.last == math.MaxInt64 {
			return fmt.Errorf("target change history has exhausted the SQLite revision range")
		}
		newNumber = h.last + 1
		if _, err := insert.Exec(newNumber, r.actor, r.action, r.summary, r.undoOf, r.changes, r.conflicts, r.createdAt); err != nil {
			return err
		}
		h.last, h.fingerprints[key] = newNumber, newNumber
		h.inserted++
	}
	h.revisions[r.number] = newNumber
	if _, err := mapping.Exec(r.number, newNumber); err != nil {
		return err
	}
	history.Number = newNumber
	for _, ref := range history.Targets() {
		if _, err := target.Exec(ref.ChangeSet, ref.Ref.Kind, ref.Ref.ID); err != nil {
			return err
		}
	}
	return nil
}

func remapHistoryRelations(changes []data.FieldChange, aliases map[string]string) bool {
	changed := false
	for _, change := range changes {
		if change.Op != data.OpRelate && change.Op != data.OpUnrelate {
			continue
		}
		for _, value := range []any{change.Old, change.New} {
			relation, ok := value.(map[string]any)
			if !ok {
				continue
			}
			id, ok := relation["id"].(string)
			if mapped := aliases[id]; ok && mapped != "" {
				relation["id"] = mapped
				changed = true
			}
		}
	}
	return changed
}
