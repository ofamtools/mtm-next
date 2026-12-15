package data

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"path"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// SpecificContextInput projects a legacy context input to its specific noun.
// It keeps provenance and any other properties already carried by the input.
func SpecificContextInput(input CreateInput) (CreateInput, error) {
	if input.Kind != KindContext {
		return input, nil
	}
	fields := maps.Clone(input.Fields)
	if fields == nil {
		fields = map[string]any{}
	}
	value := Text(fields["value"])
	contextKind := ContextKindAsGiven(value, Text(fields["contextKind"]))
	var property string
	switch contextKind {
	case "url", "gdoc", "sheet", "issue":
		input.Kind, property = "link", "url"
		fields["linkKind"] = contextKind
		if u, err := url.Parse(value); err == nil && u.Hostname() != "" {
			fields["domain"] = u.Hostname()
		}
	case "code":
		input.Kind, property = "snippet", "code"
	case "file", "path", "dir":
		input.Kind, property = "file.ref", "path"
		fields["isDir"] = contextKind == "dir"
	case "image":
		input.Kind, property = "image", "uri"
	case "commit":
		input.Kind, property = "commit", "sha"
	case "error":
		input.Kind, property = "error", "message"
	case "pr":
		input.Kind, property = "pr", "url"
	case "doc":
		input.Kind, property = KindDocument, "filePath"
		if absoluteContextURL(value) != nil {
			property = "url"
		}
	case "repo":
		input.Kind, property = KindRepo, "name"
		if u := absoluteContextURL(value); u != nil {
			property = "remoteUrl"
			if name := path.Base(strings.TrimRight(u.Path, "/")); name != "." && name != "/" {
				fields["name"] = strings.TrimSuffix(name, ".git")
			}
		}
	case "branch":
		input.Kind, property = "branch", "name"
	case "command":
		input.Kind, property = KindCommand, "command"
	default:
		input.Kind, property = "reference", "value"
		fields["refKind"] = contextKind
	}

	title, canonKey := DeriveContextTitleAndCanon(value, contextKind, Text(fields["title"]), Text(fields["language"]))
	if Text(fields["canonKey"]) == "" {
		fields["canonKey"] = canonKey
	}
	if Text(fields["title"]) == "" {
		fields["title"] = title
	}
	delete(fields, "contextKind")
	delete(fields, "value")
	fields[property] = value
	input.Fields = fields
	return input, nil
}

func absoluteContextURL(value string) *url.URL {
	u, err := url.Parse(value)
	if err == nil && u.Host != "" && u.IsAbs() {
		return u
	}
	return nil
}

// ContextMigrationResult counts legacy items that changed kind, including
// those merged into an existing PR. Preview reports the same planned counts.
type ContextMigrationResult struct {
	Migrated int            `json:"migrated"`
	Merged   int            `json:"merged"`
	ByKind   map[string]int `json:"byKind"`
}

const contextMigrationBatch = 512

func (s *Store) migrateSpecificContextOnOpen() error {
	// Both automatic and explicit extractors use canonKey across all targets.
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS records_context_canon
		ON records (kind, json_extract(fields, '$.canonKey'))
		WHERE json_extract(fields, '$.canonKey') IS NOT NULL`); err != nil {
		return err
	}
	_, err := s.MigrateLegacyContext(core.Actor{Kind: "system", ID: "context-migration"})
	return err
}

// MigrateLegacyContext retypes stored legacy context rows in bounded atomic
// batches. The check before taking a write transaction makes reopening an
// already migrated store a single indexed read.
func (s *Store) MigrateLegacyContext(actor core.Actor) (ContextMigrationResult, error) {
	result := ContextMigrationResult{ByKind: map[string]int{}}
	var exists bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM records WHERE kind = ?)", KindContext).Scan(&exists); err != nil || !exists {
		return result, err
	}
	for {
		batch := ContextMigrationResult{ByKind: map[string]int{}}
		err := s.writeBookkeeping(func(tx *sql.Tx) error {
			t := &txn{s: s, tx: tx, now: time.Now().UTC(), actor: actor, touched: map[core.Ref]bool{}}
			return t.migrateContextBatch(&batch)
		})
		if err != nil {
			return result, fmt.Errorf("data: migrate context: %w", err)
		}
		if batch.Migrated == 0 {
			return result, nil
		}
		result.Migrated += batch.Migrated
		result.Merged += batch.Merged
		for kind, count := range batch.ByKind {
			result.ByKind[kind] += count
		}
		s.localWriteSeq.Add(1)
	}
}

// PreviewLegacyContext reports migration without writing records or relations.
func (s *Store) PreviewLegacyContext() (ContextMigrationResult, error) {
	result := ContextMigrationResult{ByKind: map[string]int{}}
	seenPRs := map[string]bool{}
	after := ""
	for {
		items, err := legacyContextBatch(s.db, after)
		if err != nil || len(items) == 0 {
			return result, err
		}
		for _, rec := range items {
			input, err := SpecificContextInput(CreateInput{Kind: rec.Kind, ID: rec.ID, Fields: rec.Fields})
			if err != nil {
				return result, err
			}
			if target, err := matchingContextPR(s.db, input); err != nil {
				return result, err
			} else if key := Text(input.Fields["url"]); input.Kind == "pr" && strings.TrimSpace(key) != "" {
				if target.ID != "" || seenPRs[key] {
					result.Merged++
				}
				seenPRs[key] = true
			}
			result.Migrated++
			result.ByKind[input.Kind]++
			after = rec.ID
		}
	}
}

func legacyContextBatch(q querier, after string) ([]Record, error) {
	rows, err := q.Query("SELECT "+recordCols+" FROM records WHERE kind = ? AND id > ? ORDER BY id LIMIT ?", KindContext, after, contextMigrationBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Record
	for rows.Next() {
		rec, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, rec)
	}
	return items, rows.Err()
}

func matchingContextPR(q querier, input CreateInput) (core.Ref, error) {
	key := Text(input.Fields["url"])
	if input.Kind != "pr" || strings.TrimSpace(key) == "" {
		return core.Ref{}, nil
	}
	prs, err := byField(q, "pr", "url", key, "", nil)
	if err != nil {
		return core.Ref{}, err
	}
	if len(prs) == 0 {
		return core.Ref{}, nil
	}
	for _, pr := range prs {
		if !pr.IsArchived() {
			return pr.Ref(), nil
		}
	}
	return prs[0].Ref(), nil
}

func (t *txn) migrateContextBatch(result *ContextMigrationResult) error {
	items, err := legacyContextBatch(t.tx, "")
	if err != nil {
		return err
	}
	targets := make(map[core.Ref]core.Ref, len(items))
	for _, rec := range items {
		input, err := SpecificContextInput(CreateInput{Kind: rec.Kind, ID: rec.ID, Fields: rec.Fields})
		if err != nil {
			return err
		}
		to, err := matchingContextPR(t.tx, input)
		if err != nil {
			return err
		}
		merged := to.ID != ""
		if merged {
			if err := t.mergeContextFields(rec, to, input.Fields); err != nil {
				return err
			}
			result.Merged++
		} else {
			to = core.Ref{Kind: input.Kind, ID: rec.ID}
			if err := t.retypeContextRow(rec, to, input.Fields); err != nil {
				return err
			}
		}
		from := rec.Ref()
		targets[from] = to
		if err := t.moveContextEdges(from, to); err != nil {
			return err
		}
		if rec.Bool("official") {
			if err := t.addTag(to, "context"); err != nil {
				return err
			}
		}
		if _, err := t.tx.Exec(`INSERT OR IGNORE INTO change_targets (change_set, kind, id)
			SELECT change_set, ?, ? FROM change_targets WHERE kind = ? AND id = ?`,
			to.Kind, to.ID, from.Kind, from.ID); err != nil {
			return err
		}
		result.Migrated++
		result.ByKind[input.Kind]++
	}
	if len(targets) == 0 {
		return nil
	}
	if err := t.rewriteContextRefs(targets); err != nil {
		return err
	}
	for _, spec := range t.s.Registry().rollupCatalog() {
		owners, err := t.changedRollupOwners(spec)
		if err != nil {
			return err
		}
		for ref := range owners {
			if err := t.updateRelationRollup(ref, spec); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *txn) retypeContextRow(rec Record, to core.Ref, fields map[string]any) error {
	rec.Fields = fields
	t.applyKindDefaults(&rec, to.Kind, &RetypeResult{})
	if _, err := t.tx.Exec("UPDATE records SET kind = ?, fields = ? WHERE kind = ? AND id = ?",
		to.Kind, toJSON(rec.Fields), rec.Kind, rec.ID); err != nil {
		return err
	}
	_, err := t.tx.Exec("UPDATE local_overrides SET kind = ? WHERE kind = ? AND id = ?", to.Kind, rec.Kind, rec.ID)
	return err
}

func (t *txn) mergeContextFields(from Record, to core.Ref, fields map[string]any) error {
	pr, err := t.s.loadRecord(t.tx, to)
	if err != nil {
		return err
	}
	for name, value := range fields {
		if v, exists := pr.Fields[name]; !exists || v == nil || equalJSON(v, "") {
			pr.Fields[name] = value
		}
	}
	if from.Bool("official") {
		pr.Fields["official"] = true
	}
	if from.Bool("pinned") {
		pr.Fields["pinned"] = true
	}
	if from.IsStarred() {
		pr.StarStatus = StarStarred
	}
	if _, err := t.tx.Exec("UPDATE records SET fields = ?, star_status = ? WHERE kind = ? AND id = ?",
		toJSON(pr.Fields), pr.StarStatus, to.Kind, to.ID); err != nil {
		return err
	}
	if _, err := t.tx.Exec(`INSERT OR IGNORE INTO local_overrides (kind, id, field, value)
		SELECT ?, ?, field, value FROM local_overrides WHERE kind = ? AND id = ?`,
		to.Kind, to.ID, from.Kind, from.ID); err != nil {
		return err
	}
	if _, err := t.tx.Exec("DELETE FROM local_overrides WHERE kind = ? AND id = ?", from.Kind, from.ID); err != nil {
		return err
	}
	_, err = t.tx.Exec("DELETE FROM records WHERE kind = ? AND id = ?", from.Kind, from.ID)
	return err
}

func (t *txn) moveContextEdges(from, to core.Ref) error {
	edges, err := relationsOf(t.tx, from, "", Both)
	if err != nil {
		return err
	}
	for _, edge := range edges {
		moved := edge
		moved.From = retargetEnd(edge.From, from, to)
		moved.To = retargetEnd(edge.To, from, to)
		existing, err := findRelation(t.tx, moved.From, moved.Kind, moved.To)
		if err != nil {
			return err
		}
		if existing != nil {
			if err := t.mergeContextEdges(*existing, edge); err != nil {
				return err
			}
		} else {
			if _, err := t.tx.Exec(`UPDATE relations SET from_kind = ?, from_id = ?, to_kind = ?, to_id = ? WHERE id = ?`,
				moved.From.Kind, moved.From.ID, moved.To.Kind, moved.To.ID, moved.ID); err != nil {
				return err
			}
			t.changes = append(t.changes, FieldChange{Ref: moved.From, Op: OpRelate, New: moved})
		}
		t.changes = append(t.changes, FieldChange{Ref: edge.From, Op: OpUnrelate, Old: edge})
	}
	return nil
}

func (t *txn) mergeContextEdges(existing, old Relation) error {
	meta := maps.Clone(old.Meta)
	if meta == nil {
		meta = map[string]any{}
	}
	maps.Copy(meta, existing.Meta)
	if _, err := t.tx.Exec("UPDATE relations SET meta = ? WHERE id = ?", toJSON(meta), existing.ID); err != nil {
		return err
	}
	_, err := t.tx.Exec("DELETE FROM relations WHERE id = ?", old.ID)
	return err
}

func (t *txn) rewriteContextRefs(targets map[core.Ref]core.Ref) error {
	// Inspect values with a possible legacy reference once per batch. This
	// also updates context.occurrence and arbitrary embedded typed refs.
	for _, storage := range []struct{ query, update string }{
		{`SELECT kind, id, '', fields FROM records WHERE fields LIKE '%"context"%' OR fields LIKE '%context:%'`,
			"UPDATE records SET fields = ? WHERE kind = ? AND id = ?"},
		{`SELECT kind, id, field, value FROM local_overrides WHERE value LIKE '%"context"%' OR value LIKE '%context:%'`,
			"UPDATE local_overrides SET value = ? WHERE kind = ? AND id = ? AND field = ?"},
	} {
		hits, err := contextRefRewrites(t.tx, storage.query, targets)
		if err != nil {
			return err
		}
		for _, hit := range hits {
			args := []any{toJSON(hit.value), hit.ref.Kind, hit.ref.ID}
			if hit.field != "" {
				args = append(args, hit.field)
			}
			if _, err := t.tx.Exec(storage.update, args...); err != nil {
				return err
			}
		}
	}
	return nil
}

func contextRefRewrites(q querier, query string, targets map[core.Ref]core.Ref) ([]inboundHit, error) {
	rows, err := q.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []inboundHit
	for rows.Next() {
		var hit inboundHit
		var raw string
		if err := rows.Scan(&hit.ref.Kind, &hit.ref.ID, &hit.field, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &hit.value); err != nil {
			return nil, fmt.Errorf("data: references on %s: %w", RefText(hit.ref), err)
		}
		if newValue, changed := retargetContextRefs(hit.value, targets); changed {
			hit.value = newValue
			hits = append(hits, hit)
		}
	}
	return hits, rows.Err()
}

func retargetContextRefs(value any, targets map[core.Ref]core.Ref) (any, bool) {
	changed := false
	switch v := value.(type) {
	case map[string]any:
		if ref, ok := AsRef(v); ok {
			if to, found := targets[ref]; found {
				v["kind"], v["id"] = to.Kind, to.ID
				return v, true
			}
		}
		for key, item := range v {
			if next, ok := retargetContextRefs(item, targets); ok {
				v[key], changed = next, true
			}
		}
	case []any:
		for i, item := range v {
			if next, ok := retargetContextRefs(item, targets); ok {
				v[i], changed = next, true
			}
		}
	case string:
		if id, ok := strings.CutPrefix(v, KindContext+":"); ok {
			if to, found := targets[core.Ref{Kind: KindContext, ID: id}]; found {
				return RefText(to), true
			}
		}
	}
	return value, changed
}
