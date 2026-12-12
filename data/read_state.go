package data

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"ofam.dev/ochazuke/core"
)

const (
	fieldOrder  = "order"
	fieldReadAt = "readAt"

	loadRecordSQL              = "SELECT " + recordCols + " FROM records WHERE kind = ? AND id = ?"
	loadLocalOneSQL            = "SELECT kind, id, field, value FROM local_overrides WHERE kind = ? AND id = ?"
	insertRecordSQL            = "INSERT INTO records (" + recordCols + ") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"
	updateFieldsSQL            = "UPDATE records SET fields = ? WHERE kind = ? AND id = ?"
	stampBothSQL               = "UPDATE records SET change_set = ?, updated_at = ? WHERE kind = ? AND id = ?"
	stampChangeSetSQL          = "UPDATE records SET change_set = ? WHERE kind = ? AND id = ?"
	stampUpdatedAtSQL          = "UPDATE records SET updated_at = ? WHERE kind = ? AND id = ?"
	stampUpdatedAtAndFieldsSQL = "UPDATE records SET updated_at = ?, fields = ? WHERE kind = ? AND id = ?"
	insertChangeSetSQL         = "INSERT INTO change_sets (number, actor, action, summary, undo_of, changes, conflicts, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)"
	insertChangeTargetSQL      = "INSERT OR IGNORE INTO change_targets (change_set, kind, id) VALUES (?, ?, ?)"
	nextChangeSetSQL           = "SELECT COALESCE(MAX(number), 0) + 1 FROM change_sets"
	latestChangeSetSQL         = "SELECT COALESCE(MAX(number), 0) FROM change_sets"
)

// storeStmts caches the hottest prepared statements on a Store. Statements are
// prepared strictly outside transactions (never while a single-connection
// :memory: transaction is open) and closed cleanly by Store.Close.
type storeStmts struct {
	mu         sync.Mutex
	closed     bool
	writeReady atomic.Bool
	all        []*sql.Stmt

	loadRecord              atomic.Pointer[sql.Stmt]
	loadLocalOne            atomic.Pointer[sql.Stmt]
	insertRecord            atomic.Pointer[sql.Stmt]
	updateFields            atomic.Pointer[sql.Stmt]
	stampBoth               atomic.Pointer[sql.Stmt]
	stampChangeSet          atomic.Pointer[sql.Stmt]
	stampUpdatedAt          atomic.Pointer[sql.Stmt]
	stampUpdatedAtAndFields atomic.Pointer[sql.Stmt]
	insertChangeSet         atomic.Pointer[sql.Stmt]
	insertChangeTarget      atomic.Pointer[sql.Stmt]
	nextChangeSet           atomic.Pointer[sql.Stmt]
	latestChangeSet         atomic.Pointer[sql.Stmt]
	valueTallies            atomic.Pointer[sql.Stmt]
}

func (m *storeStmts) prepareSlot(db *sql.DB, slot *atomic.Pointer[sql.Stmt], query string) *sql.Stmt {
	if st := slot.Load(); st != nil {
		return st
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	if st := slot.Load(); st != nil {
		return st
	}
	st, err := db.Prepare(query)
	if err != nil {
		return nil
	}
	slot.Store(st)
	m.all = append(m.all, st)
	return st
}

// prepareWriteStmts prepares the hot write-path statements before a write
// transaction opens so in-transaction calls reuse them without calling
// db.Prepare while a single-connection transaction is active.
func (m *storeStmts) prepareWriteStmts(db *sql.DB) {
	if m.writeReady.Load() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.writeReady.Load() {
		return
	}
	specs := []struct {
		slot  *atomic.Pointer[sql.Stmt]
		query string
	}{
		{&m.loadRecord, loadRecordSQL},
		{&m.loadLocalOne, loadLocalOneSQL},
		{&m.insertRecord, insertRecordSQL},
		{&m.updateFields, updateFieldsSQL},
		{&m.stampBoth, stampBothSQL},
		{&m.stampChangeSet, stampChangeSetSQL},
		{&m.stampUpdatedAt, stampUpdatedAtSQL},
		{&m.stampUpdatedAtAndFields, stampUpdatedAtAndFieldsSQL},
		{&m.insertChangeSet, insertChangeSetSQL},
		{&m.insertChangeTarget, insertChangeTargetSQL},
		{&m.nextChangeSet, nextChangeSetSQL},
	}
	for _, sp := range specs {
		if sp.slot.Load() != nil {
			continue
		}
		st, err := db.Prepare(sp.query)
		if err != nil {
			return
		}
		sp.slot.Store(st)
		m.all = append(m.all, st)
	}
	m.writeReady.Store(true)
}

func (m *storeStmts) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	m.writeReady.Store(false)
	for _, slot := range []*atomic.Pointer[sql.Stmt]{
		&m.loadRecord, &m.loadLocalOne, &m.insertRecord, &m.updateFields,
		&m.stampBoth, &m.stampChangeSet, &m.stampUpdatedAt, &m.stampUpdatedAtAndFields,
		&m.insertChangeSet, &m.insertChangeTarget, &m.nextChangeSet, &m.latestChangeSet,
		&m.valueTallies,
	} {
		slot.Store(nil)
	}
	for _, st := range m.all {
		_ = st.Close()
	}
	m.all = nil
}

func execTx(tx *sql.Tx, slot *atomic.Pointer[sql.Stmt], query string, args ...any) (sql.Result, error) {
	if st := slot.Load(); st != nil {
		ts := tx.Stmt(st)
		res, err := ts.Exec(args...)
		_ = ts.Close()
		return res, err
	}
	return tx.Exec(query, args...)
}

// isBookkeepingField reports whether a record field holds pure layout or
// read-state bookkeeping rather than content. Writing only bookkeeping fields
// moves the record's revision without bumping UpdatedAt.
func isBookkeepingField(field string) bool {
	return field == fieldOrder || field == fieldReadAt
}

// isBookkeeping reports whether field of kind is bookkeeping: order and
// readAt on every noun, and any field its schema marks bookkeeping.
func (s *Store) isBookkeeping(kind, field string) bool {
	if isBookkeepingField(field) {
		return true
	}
	if s == nil || s.reg == nil {
		return false
	}
	schema, ok := s.reg.Get(kind)
	if !ok {
		return false
	}
	f, found := schema.Field(field)
	return found && f.Bookkeeping
}

// markExplicitReadAt notes that the current transaction explicitly set or
// cleared readAt on ref, so automatic owner read-state stamping leaves it alone.
func (t *txn) markExplicitReadAt(ref core.Ref) {
	if t.explicitReadAt == nil {
		t.explicitReadAt = map[core.Ref]bool{}
	}
	t.explicitReadAt[ref] = true
}

func (t *txn) markStampedInInsert(ref core.Ref) {
	if t.stampedInInsert == nil {
		t.stampedInInsert = map[core.Ref]bool{}
	}
	t.stampedInInsert[ref] = true
}

// noteFieldWrite records whether ch explicitly writes readAt before any no-op
// short-circuit in applyValue.
func (t *txn) noteFieldWrite(ch FieldChange) {
	if ch.Op == OpField && ch.Field == fieldReadAt {
		t.markExplicitReadAt(ch.Ref)
	}
}

// prepareCreateReadState stamps readAt on owner-created tasks so they start
// read at creation time. Agent- and system-created tasks stay unread, and
// callers that explicitly pass readAt (including nil) keep their value.
func (t *txn) prepareCreateReadState(ref core.Ref, actor core.Actor, explicit, fields map[string]any) {
	if _, set := explicit[fieldReadAt]; set {
		t.markExplicitReadAt(ref)
		return
	}
	if actor.Kind != "user" || ref.Kind != KindTask {
		return
	}
	if _, set := fields[fieldReadAt]; !set {
		fields[fieldReadAt] = t.now.Format(TimeFormat)
		t.markExplicitReadAt(ref)
	}
}

// flushTouched updates revision and UpdatedAt for every record touched in t,
// and keeps owner-edited tasks marked read when readAt was not explicitly
// written in the same transaction.
func (t *txn) flushTouched(actor core.Actor) error {
	for ref, content := range t.touched {
		if err := t.stamp(ref, content); err != nil {
			return err
		}
		if content && actor.Kind == "user" && ref.Kind == KindTask && !t.explicitReadAt[ref] {
			if err := t.stampTaskReadAt(ref); err != nil {
				return err
			}
		}
	}
	if err := t.bubbleAncestorUpdatedAt(actor); err != nil {
		return err
	}
	return nil
}

// stamp writes the revision of ref, and its update time when its content
// changed, in a single UPDATE statement (zero UPDATEs when applyCreate already
// wrote both columns in INSERT), unless this change set wrote that property
// itself (keptColumns).
func (t *txn) stamp(ref core.Ref, content bool) error {
	if t.stampedInInsert[ref] {
		return nil
	}
	kept := t.keptColumns[ref]
	needCS := !kept[ColChangeSetNumber]
	needUpd := content && !kept[ColUpdatedAt]
	switch {
	case needCS && needUpd:
		_, err := execTx(t.tx, &t.s.stmts.stampBoth, stampBothSQL, t.num, t.now.UnixNano(), ref.Kind, ref.ID)
		return err
	case needCS:
		_, err := execTx(t.tx, &t.s.stmts.stampChangeSet, stampChangeSetSQL, t.num, ref.Kind, ref.ID)
		return err
	case needUpd:
		_, err := execTx(t.tx, &t.s.stmts.stampUpdatedAt, stampUpdatedAtSQL, t.now.UnixNano(), ref.Kind, ref.ID)
		return err
	default:
		return nil
	}
}

// stampTaskReadAt advances readAt to t.now on ref's stored fields JSON without
// appending a synthetic FieldChange to the user's change set.
func (t *txn) stampTaskReadAt(ref core.Ref) error {
	var raw string
	if err := t.tx.QueryRow("SELECT fields FROM records WHERE kind = ? AND id = ?", ref.Kind, ref.ID).Scan(&raw); err != nil {
		return err
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return fmt.Errorf("data: fields of %s: %w", RefText(ref), err)
	}
	if fields == nil {
		fields = map[string]any{}
	}
	stamp := t.now.Format(TimeFormat)
	if fields[fieldReadAt] == stamp {
		return nil
	}
	fields[fieldReadAt] = stamp
	_, err := execTx(t.tx, &t.s.stmts.updateFields, updateFieldsSQL, toJSON(fields), ref.Kind, ref.ID)
	return err
}
