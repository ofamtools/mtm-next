package data

import (
	"path/filepath"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestChecklistProgressOnRead(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "checklists.db")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(path)
	must(err)
	defer func() { s.Close() }()
	a := create(t, s, "checklist", map[string]any{"title": "A", "doneCount": 73, "totalCount": 74, "status": "done"})
	b := create(t, s, "checklist", map[string]any{"title": "B"})
	progress := func(ref core.Ref, want string) {
		t.Helper()
		r, err := s.Get(ref)
		must(err)
		if got := r.Text("doneCount") + "/" + r.Text("totalCount") + " " + r.Text("status"); got != want {
			t.Fatalf("%s progress = %q, want %q", ref, got, want)
		}
	}
	progress(a.Ref(), "0/0 active")
	first := create(t, s, "checklist_item", map[string]any{"title": "first", "parent": b.Ref()})
	child := create(t, s, "checklist_item", map[string]any{"title": "nested", "parent": b.Ref(), "parentItem": first.Ref(), "checked": true})
	progress(b.Ref(), "1/2 active")
	_, change, err := s.Archive(first.Ref(), owner)
	must(err)
	progress(b.Ref(), "1/1 done")
	_, err = s.Undo(change.Number, owner)
	must(err)
	progress(b.Ref(), "1/2 active")
	_, err = s.Redo(change.Number, owner)
	must(err)
	for _, q := range []Query{
		{Kind: "checklist", Query: "done", FilterField: "status"},
		{Kind: "checklist", SortField: "doneCount", SortDesc: true, Limit: 1},
		{Kind: "checklist", Offset: 1, Limit: 1},
	} {
		result, err := s.Query(q)
		must(err)
		if len(result.Items) != 1 || result.Items[0].Ref() != b.Ref() || result.Items[0].Text("status") != "done" {
			t.Fatalf("query %+v = %+v", q, result)
		}
	}
	hits, err := s.SearchText("done", SearchOptions{Kinds: []string{"checklist"}})
	must(err)
	if hits.Total != 1 || hits.Hits[0].Ref != b.Ref() {
		t.Fatalf("done hits = %+v", hits)
	}
	_, err = s.PatchMany([]PatchInput{
		{Ref: child.Ref(), Fields: map[string]any{"checked": false}},
		{Ref: core.Ref{Kind: "checklist_item", ID: "missing"}, Fields: map[string]any{"checked": false}},
	}, "edit", "", owner)
	if err == nil {
		t.Fatal("expected missing item to abort transaction")
	}
	progress(b.Ref(), "1/1 done")
	_, _, err = s.Patch(PatchInput{Ref: child.Ref(), Fields: map[string]any{"parent": a.Ref()}}, owner)
	must(err)
	progress(b.Ref(), "0/0 active")
	progress(a.Ref(), "1/1 done")
	_, _, err = s.Archive(a.Ref(), owner)
	must(err)
	progress(a.Ref(), "1/1 archived")
	_, _, err = s.Restore(a.Ref(), owner)
	must(err)
	must(s.Close())
	s, err = Open(path)
	must(err)
	progress(a.Ref(), "1/1 done")
	raw, err := s.loadRecord(s.db, a.Ref())
	must(err)
	if raw.Text("doneCount") != "73" || raw.Text("totalCount") != "74" {
		t.Fatalf("reads changed legacy fields: %v", raw.Fields)
	}
	_, _, err = s.SetLocalOverride(child.Ref(), "parent", b.Ref(), owner)
	must(err)
	_, _, err = s.SetLocalOverride(child.Ref(), "checked", false, owner)
	must(err)
	progress(a.Ref(), "0/0 active")
	progress(b.Ref(), "0/1 active")
}
