package data

import (
	"path/filepath"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestSlackThreadUnreadRollup(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	root := create(t, s, "slack.message", map[string]any{"threadKey": "C1:10.1"})
	thread := slackLinkedRecord(t, s, root.Ref(), "thread")
	reply := create(t, s, "slack.message", map[string]any{"threadKey": "C1:10.1"})
	assertRollup(t, s, thread.Ref(), "unreadCount", "hasUnread", "2", true)

	_, markedRead, err := s.Patch(PatchInput{Ref: root.Ref(), Fields: map[string]any{"readAt": WriteTime{}}}, owner)
	if err != nil {
		t.Fatal(err)
	}
	rolled := assertRollup(t, s, thread.Ref(), "unreadCount", "hasUnread", "1", true)
	if rolled.ChangeSetNumber != markedRead.Number {
		t.Fatalf("rollup revision = %d, read revision = %d", rolled.ChangeSetNumber, markedRead.Number)
	}
	for _, step := range []struct {
		name string
		run  func() (*ChangeSet, error)
		want string
	}{
		{"undo read", func() (*ChangeSet, error) { return s.Undo(markedRead.Number, owner) }, "2"},
		{"redo read", func() (*ChangeSet, error) { return s.Redo(markedRead.Number, owner) }, "1"},
		{"archive reply", func() (*ChangeSet, error) {
			_, cs, err := s.Archive(reply.Ref(), owner)
			return cs, err
		}, "0"},
		{"restore reply", func() (*ChangeSet, error) {
			_, cs, err := s.Restore(reply.Ref(), owner)
			return cs, err
		}, "1"},
		{"dismiss reply", func() (*ChangeSet, error) {
			_, cs, err := s.Patch(PatchInput{Ref: reply.Ref(), Fields: map[string]any{"dismissedAt": WriteTime{}}}, owner)
			return cs, err
		}, "0"},
		{"mark root unread", func() (*ChangeSet, error) {
			_, cs, err := s.Patch(PatchInput{Ref: root.Ref(), Fields: map[string]any{"readAt": ""}}, owner)
			return cs, err
		}, "1"},
		{"unlink root", func() (*ChangeSet, error) {
			return s.Unrelate(root.Ref(), "thread", thread.Ref(), owner)
		}, "0"},
		{"link root", func() (*ChangeSet, error) {
			_, cs, err := s.Relate(RelateInput{From: root.Ref(), Kind: "thread", To: thread.Ref()}, owner)
			return cs, err
		}, "1"},
	} {
		cs, err := step.run()
		if err != nil || cs == nil || len(cs.Conflicts) != 0 {
			t.Fatalf("%s: change set %+v, error %v", step.name, cs, err)
		}
		assertRollup(t, s, thread.Ref(), "unreadCount", "hasUnread", step.want, step.want != "0")
	}
}

func TestSlackRollupUsesCustomNounRelation(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	s.Registry().Register(Schema{Kind: "collection.test", Relations: []RelationSpec{{
		Kind: "member", Direction: DirectionBoth, TargetKinds: []string{"note"},
		Rollup: &RollupSpec{CountField: "available", AnyField: "hasAvailable", EmptyFields: []string{"finished"}},
	}}})
	group := create(t, s, "collection.test", nil)
	note := create(t, s, "note", map[string]any{"title": "One"})
	task := create(t, s, "task", map[string]any{"title": "Excluded kind"})
	for _, edge := range []RelateInput{
		{From: group.Ref(), To: note.Ref(), Kind: "member"},
		{From: note.Ref(), To: group.Ref(), Kind: "member"},
		{From: group.Ref(), To: task.Ref(), Kind: "member"},
	} {
		if _, _, err := s.Relate(edge, owner); err != nil {
			t.Fatal(err)
		}
	}
	assertRollup(t, s, group.Ref(), "available", "hasAvailable", "1", true)
	if _, _, err := s.Patch(PatchInput{Ref: group.Ref(), Fields: map[string]any{"available": 12}}, owner); err != nil {
		t.Fatal(err)
	}
	assertRollup(t, s, group.Ref(), "available", "hasAvailable", "12", true)
	if _, _, err := s.Patch(PatchInput{Ref: note.Ref(), Fields: map[string]any{"finished": "done"}}, owner); err != nil {
		t.Fatal(err)
	}
	assertRollup(t, s, group.Ref(), "available", "hasAvailable", "0", false)
}

func TestSlackRollupBackfillsLegacyThreadWithoutHistory(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "legacy.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := DefaultSchemas()
	schema, _ := legacy.Get("slack.thread")
	for i := range schema.Relations {
		schema.Relations[i].Rollup = nil
	}
	legacy.Register(schema)
	s.SetRegistry(legacy)
	msg := create(t, s, "slack.message", map[string]any{"threadKey": "C1:10.1"})
	thread := slackLinkedRecord(t, s, msg.Ref(), "thread")
	assertRollup(t, s, thread.Ref(), "unreadCount", "hasUnread", "0", false)
	before, err := s.History(nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DELETE FROM tally_versions WHERE name = 'relationRollups'"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		assertRollup(t, s, thread.Ref(), "unreadCount", "hasUnread", "1", true)
		after, err := s.History(nil, 100)
		if err != nil || len(after) != len(before) {
			t.Fatalf("backfill changed history from %d to %d: %v", len(before), len(after), err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func assertRollup(t *testing.T, s *Store, ref core.Ref, count, any string, want string, wantAny bool) *Record {
	t.Helper()
	rec, err := s.Get(ref)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Text(count) != want || rec.Bool(any) != wantAny {
		t.Fatalf("rollup for %s = %s, %v; want %s, %v", RefText(ref), rec.Text(count), rec.Bool(any), want, wantAny)
	}
	return rec
}
