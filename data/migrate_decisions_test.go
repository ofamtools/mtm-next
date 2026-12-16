package data

import (
	"path/filepath"
	"testing"

	"ofam.dev/ochazuke/core"
)

// TestMigrateDecisionRecords opens a store holding legacy questions: the one
// marked questionKind "decision" moves to the decision kind with its
// relations, local overrides and history; the Q&A one stays a question; both
// lose questionKind, and opening again changes nothing.
func TestMigrateDecisionRecords(t *testing.T) {
	t.Parallel()
	dsn := filepath.Join(t.TempDir(), "store.db")
	actor := core.Actor{Kind: "user", ID: "owner"}
	s, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	task := core.Ref{Kind: KindTask, ID: "t1"}
	legacyDecision := core.Ref{Kind: KindQuestion, ID: "d1"}
	legacyQA := core.Ref{Kind: KindQuestion, ID: "q1"}
	for _, in := range []CreateInput{
		{Kind: KindQuestion, ID: "d1", Fields: map[string]any{"prompt": "Ship it?", "questionKind": "decision", "status": "open", "task": task}},
		{Kind: KindQuestion, ID: "q1", Fields: map[string]any{"prompt": "Why?", "questionKind": "qa", "status": "answered", "answer": "Because"}},
	} {
		if _, _, err := s.Create(in, actor); err != nil {
			t.Fatal(err)
		}
	}
	note := core.Ref{Kind: KindNote, ID: "n1"}
	if _, _, err := s.Relate(RelateInput{From: note, Kind: RelAbout, To: legacyDecision}, actor); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Relate(RelateInput{From: legacyDecision, Kind: RelTag, To: core.Ref{Kind: KindTag, ID: "x"}}, actor); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SetLocalOverride(legacyDecision, "details", "local", actor); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	for round := range 2 {
		s, err = Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		decision := core.Ref{Kind: KindDecision, ID: "d1"}
		rec, err := s.Get(decision)
		if err != nil {
			t.Fatalf("round %d: decision not migrated: %v", round, err)
		}
		if _, held := rec.Fields["questionKind"]; held || rec.Text("prompt") != "Ship it?" || rec.Text("details") != "local" {
			t.Fatalf("round %d: decision = %+v", round, rec)
		}
		if _, err := s.Get(legacyDecision); err == nil {
			t.Fatalf("round %d: legacy question row remains", round)
		}
		qa, err := s.Get(legacyQA)
		if err != nil {
			t.Fatalf("round %d: Q&A row moved: %v", round, err)
		}
		if _, held := qa.Fields["questionKind"]; held || qa.Text("answer") != "Because" {
			t.Fatalf("round %d: question = %+v", round, qa)
		}
		if rels, err := s.Related(decision, "", Both); err != nil || len(rels) != 2 {
			t.Fatalf("round %d: decision relations = %+v, %v", round, rels, err)
		}
		if rels, err := s.Related(legacyDecision, "", Both); err != nil || len(rels) != 0 {
			t.Fatalf("round %d: legacy relations = %+v, %v", round, rels, err)
		}
		if hist, err := s.History(&decision, 0); err != nil || len(hist) == 0 {
			t.Fatalf("round %d: decision history = %d, %v", round, len(hist), err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
