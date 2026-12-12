package subsystems

import (
	"path/filepath"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// Drafts take part in what the sandbox lists and follows, under either the
// drafted identity or the one the store knows.
func TestSandboxFollowsDrafts(t *testing.T) {
	t.Parallel()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	p := NewPrototype(store, nil)
	create := func(kind string, fields values.Map) values.Record {
		rec, err := p.records.Create(kind, fields)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	parent := create("task", values.Map{"title": "Parent", "workStatus": "todo"})
	child := create("task", values.Map{"title": "Child", "workStatus": "todo"})
	lane := create("lane", values.Map{"title": "Lane"})
	if _, err := lane.Relate("track", child.Ref()); err != nil {
		t.Fatal(err)
	}

	s := designSandbox{GraphReader: p.reader}
	s = s.edit(child, values.Map{"parent": parent.Ref(), "workStatus": "done", "note": "undeclared"})
	draft, err := s.Load(child.Ref())
	if err != nil {
		t.Fatal(err)
	}
	s = s.edit(draft, values.Map{"id": "renamed"})
	renamed := values.Ref{Kind: "task", ID: "renamed"}
	for _, ref := range []values.Ref{renamed, child.Ref()} {
		rec, err := s.Load(ref)
		if err != nil || rec.Ref() != renamed || rec.Raw()["note"] != "undeclared" {
			t.Fatalf("%s loads %v, %v", ref, rec.Raw(), err)
		}
		if lanes, err := s.Related(ref, "lane"); err != nil || len(lanes) != 1 || lanes[0].Ref() != lane.Ref() {
			t.Fatalf("%s lost its lane: %v, %v", ref, lanes, err)
		}
	}
	for _, from := range []values.Ref{lane.Ref(), parent.Ref()} {
		if tasks, err := s.Related(from, "task"); err != nil || len(tasks) != 1 || tasks[0].Ref() != renamed {
			t.Fatalf("%s follows to %v, %v", from, tasks, err)
		}
	}
	done, err := s.Query(values.QuerySpec{Kind: "task", Where: values.Map{"workStatus": "done"}})
	if first, ok := done.First(); err != nil || !ok || done.Len() != 1 || first.Ref() != renamed {
		t.Fatalf("done tasks are %v, %v", done.Items(), err)
	}
	if live, err := p.records.Load(child.Ref()); err != nil || live.Raw()["workStatus"] != "todo" {
		t.Fatalf("the sandbox wrote %v, %v", live.Raw(), err)
	}
}
