package data

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestBoundedRefTextQuerySeeksBothEncodings(t *testing.T) {
	t.Parallel()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ref := core.Ref{Kind: "context", ID: "selected"}
	q := Query{
		Kind: "context.occurrence", Parent: &ref, ParentField: "context",
		MatchRefText: true, SortDesc: true, Limit: 2,
	}
	assertIndexed := func(local map[core.Ref]map[string]any) {
		t.Helper()
		pushParent := canPushParent(q, q.ParentField, local)
		if !pushParent || !canPushLimit(q) {
			t.Fatal("ref predicate and limit must both run in SQLite")
		}
		query, args := buildCurrentQuerySQL(q, q.ParentField, pushParent, local)
		query = strings.TrimSuffix(query, queryOrderAsc) + pushedLimitOrder(q) + " LIMIT ? OFFSET ?"
		plan := explainPlan(t, s, query, append(args, q.Limit, q.Offset)...)
		for _, index := range []string{"idx_records_kind_ref_context", "idx_records_legacy_ref_context"} {
			if !strings.Contains(plan, "SEARCH records USING INDEX "+index+" (kind=? AND <expr>=?)") {
				t.Fatalf("query plan did not seek %s:\n%s", index, plan)
			}
		}
	}
	assertIndexed(nil)
	for _, row := range []struct {
		id       string
		field    any
		created  int64
		archived bool
	}{
		{"oldest", ref, 1, false},
		{"typed", ref, 2, false},
		{"legacy", RefText(ref), 2, false},
		{"object", map[string]any{"kind": ref.Kind, "id": ref.ID, "extra": true}, 3, false},
		{"other", core.Ref{Kind: "other", ID: ref.ID}, 3, false},
		{"archived", ref, 4, true},
	} {
		status := ArchiveActive
		if row.archived {
			status = ArchiveArchived
		}
		if _, err := s.db.Exec("INSERT INTO records (kind,id,fields,archive_status,created_at,updated_at) VALUES (?,?,?,?,?,?)",
			q.Kind, row.id, toJSON(map[string]any{"context": row.field}), status, row.created, row.created); err != nil {
			t.Fatal(err)
		}
	}
	assertPage := func(want ...string) {
		t.Helper()
		page, err := s.QueryCurrent(q)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, rec := range page.Items {
			ids = append(ids, rec.ID)
		}
		if !slices.Equal(ids, want) || page.Total != 3 {
			t.Fatalf("page %d = %v, total %d, want %v, total 3", q.Offset, ids, page.Total, want)
		}
	}
	// SQLite accepts this JSON, while record projection expects an object.
	// The unrelated row must stay outside the scan even with local edits.
	if _, err := s.db.Exec("INSERT INTO records (kind,id,fields,created_at,updated_at) VALUES (?,?,'[]',5,5)",
		q.Kind, "outside-filter"); err != nil {
		t.Fatal(err)
	}
	assertPage("legacy", "typed")
	q.Offset = 2
	assertPage("oldest")

	// A local override replaces the source value before filtering and paging.
	if _, err := s.db.Exec("INSERT INTO local_overrides(kind,id,field,value) VALUES (?,?,?,?), (?,?,?,?), (?,?,?,?)",
		q.Kind, "object", q.ParentField, toJSON(ref),
		q.Kind, "legacy", q.ParentField, toJSON("other:else"),
		q.Kind, "typed", q.ParentField, toJSON(RefText(ref))); err != nil {
		t.Fatal(err)
	}
	local, err := loadLocal(s.db, q.Kind, "")
	if err != nil {
		t.Fatal(err)
	}
	q.Offset = 0
	assertIndexed(local)
	assertPage("object", "typed")
	q.Offset = 2
	assertPage("oldest")
}
