package config

import (
	"ofam.dev/mtm-next/subsystems/values"
	"slices"
	"testing"
)

func TestShowFocusConfigUsesUniversalCRUD(t *testing.T) {
	cfg, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Owns("show.focus") {
		t.Fatal("focus is not inspectable config noun")
	}
	schema := values.Schema{Kind: "example", Fields: []values.Field{{Name: "owner", Kind: values.FieldRef, RefKind: "task"}}}
	rec := values.NewRecord(values.Ref{Kind: "example", ID: "one"}, schema, nil, cfg.Over(nil), nil)
	if got := rec.AvailableShowFocuses(); len(got) != 2 {
		t.Fatalf("default focuses: %+v", got)
	}
	custom, err := cfg.Create("show.focus", values.Map{"id": "owner", "title": "Owner focus", "targetKinds": []string{"task"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = custom.Set("label", "Ownership"); err != nil {
		t.Fatal(err)
	}
	if err = cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	focus, ok := rec.ShowFocus("owner")
	if !ok || focus.Label != "Ownership" {
		t.Fatalf("live custom focus: %+v %t", focus, ok)
	}
	rows, err := cfg.Query(values.QuerySpec{Kind: "noun"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rows.Items(), func(r values.Record) bool { return r.Ref().ID == "show.focus" }) {
		t.Fatal("show.focus absent from nouns")
	}
}
