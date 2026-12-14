package data

import (
	"errors"
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestDeriveRecordIntentAnchorAndLineage(t *testing.T) {
	s := openLineageStore(t)
	proj := mustCreate(t, s, KindTask, map[string]any{"title": "P"})
	task := mustCreate(t, s, KindTask, map[string]any{"title": "Fix login", "description": "twenty lines", "parent": proj.Ref()})
	note := mustCreate(t, s, KindNote, map[string]any{"title": "Repro", "body": "steps", "task": task.Ref()})

	rec, cs, err := s.DeriveRecord(DeriveInput{
		SourceRefs: []core.Ref{note.Ref(), task.Ref(), note.Ref()},
		TargetKind: testPromptSchema.Kind,
	}, lineageOwner)
	if err != nil {
		t.Fatal(err)
	}
	if cs == nil || cs.Action != "record.derive" {
		t.Fatalf("change set = %+v, want one record.derive", cs)
	}
	if got := rec.Text("title"); got != "Repro (+1 more)" {
		t.Fatalf("title = %q", got)
	}
	wantBody := "Work on note:" + note.ID + " — Repro.\nWork on task:" + task.ID + " — Fix login.\n"
	if got := rec.Text("body"); got != wantBody {
		t.Fatalf("body = %q, want %q", got, wantBody)
	}
	if got, ok := rec.RefField("task"); !ok || got != task.Ref() {
		t.Fatalf("anchor field = %v %v, want %v", got, ok, task.Ref())
	}
	rels, err := s.Related(rec.Ref(), RelDerivedFrom, Outgoing)
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 2 || rels[0].To != note.Ref() || rels[1].To != task.Ref() {
		t.Fatalf("derived_from = %+v, want [note task] in order", rels)
	}
	// The new record's own anchor resolves from its stored field.
	if got, ok := s.ResolvePromptAnchor(*rec); !ok || got != task.Ref() {
		t.Fatalf("anchor = %v %v", got, ok)
	}
}

func TestDeriveRecordInlineFieldsAndErrors(t *testing.T) {
	s := openLineageStore(t)
	task := mustCreate(t, s, KindTask, map[string]any{"title": "T", "description": "the full description"})
	other := mustCreate(t, s, KindTask, map[string]any{"title": "Other"})

	rec, _, err := s.DeriveRecord(DeriveInput{
		SourceRefs: []core.Ref{task.Ref()},
		TargetKind: testPromptSchema.Kind,
		Inline:     true,
		Fields:     map[string]any{"title": "mine", "task": "task:" + other.ID},
	}, lineageOwner)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Text("title") != "mine" || strings.TrimSpace(rec.Text("body")) != "the full description" {
		t.Fatalf("inline derive = title %q body %q", rec.Text("title"), rec.Text("body"))
	}
	if got, _ := rec.RefField("task"); got != other.Ref() {
		t.Fatalf("caller task field overwritten: %v", got)
	}

	// A source with no body text inlines its DefaultColumns summary.
	empty := mustCreate(t, s, KindTask, map[string]any{"title": "Bare"})
	rec, _, err = s.DeriveRecord(DeriveInput{SourceRefs: []core.Ref{empty.Ref()}, TargetKind: KindNote, Inline: true}, lineageOwner)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.Text("body"), "title: Bare") {
		t.Fatalf("summary body = %q", rec.Text("body"))
	}

	for name, in := range map[string]DeriveInput{
		"no sources":     {TargetKind: KindNote},
		"unknown kind":   {SourceRefs: []core.Ref{task.Ref()}, TargetKind: "nope"},
		"missing source": {SourceRefs: []core.Ref{{Kind: KindTask, ID: "gone"}}, TargetKind: KindNote},
	} {
		if _, _, err := s.DeriveRecord(in, lineageOwner); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestDeriveRecordAtomicUndoAndMissingSource(t *testing.T) {
	s := openLineageStore(t)
	source := mustCreate(t, s, KindNote, map[string]any{"title": "One"})
	other := mustCreate(t, s, KindNote, map[string]any{"title": "Two"})
	rec, cs, err := s.DeriveRecord(DeriveInput{SourceRefs: []core.Ref{source.Ref(), other.Ref()}, TargetKind: "prompt"}, lineageOwner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Undo(cs.Number, lineageOwner); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(rec.Ref()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("record survived undo: %v", err)
	}
	rels, err := s.Related(rec.Ref(), RelDerivedFrom, Outgoing)
	if err != nil || len(rels) != 0 {
		t.Fatalf("lineage survived undo: %+v %v", rels, err)
	}
	before, _ := s.Query(Query{Kind: "prompt"})
	_, _, err = s.DeriveRecord(DeriveInput{SourceRefs: []core.Ref{source.Ref(), {Kind: KindNote, ID: "missing"}}, TargetKind: "prompt"}, lineageOwner)
	if err == nil {
		t.Fatal("missing later source accepted")
	}
	after, _ := s.Query(Query{Kind: "prompt"})
	if after.Total != before.Total {
		t.Fatalf("partial target remains: %d -> %d", before.Total, after.Total)
	}
}
