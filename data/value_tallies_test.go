package data

import (
	"maps"
	"testing"
)

// Value tallies follow every write (create, change, archive, restore,
// delete), cache per store revision with defensive cloning, and recount on rebuild.
func TestValueTalliesFollowWrites(t *testing.T) {
	t.Parallel()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	create := func(kind string) *Record {
		t.Helper()
		rec, _, err := s.Create(CreateInput{Kind: KindContext, Fields: map[string]any{"title": kind, "value": "v-" + kind, "contextKind": kind}}, tallyActor)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	want := func(step string, w map[string]int) {
		t.Helper()
		got, err := s.ValueTallies(KindContext, "contextKind")
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(got, w) {
			t.Fatalf("%s: contextKind tallies = %v, want %v", step, got, w)
		}
	}
	pr1, pr2, url := create("pr"), create("pr"), create("url")
	create("ticket") // a kind no enum lists is counted as given
	want("create", map[string]int{"pr": 2, "url": 1, "ticket": 1})
	if _, _, err := s.Patch(PatchInput{Ref: url.Ref(), Fields: map[string]any{"contextKind": "file"}}, tallyActor); err != nil {
		t.Fatal(err)
	}
	want("change", map[string]int{"pr": 2, "file": 1, "ticket": 1})
	if _, _, err := s.Archive(pr1.Ref(), tallyActor); err != nil {
		t.Fatal(err)
	}
	want("archive", map[string]int{"pr": 1, "file": 1, "ticket": 1})
	if _, err := s.Delete(pr2.Ref(), tallyActor); err != nil {
		t.Fatal(err)
	}
	want("delete", map[string]int{"file": 1, "ticket": 1})

	// Mutating the returned map must not pollute the cache.
	got, err := s.ValueTallies(KindContext, "contextKind")
	if err != nil {
		t.Fatal(err)
	}
	got["file"] = 999
	want("defensive clone", map[string]int{"file": 1, "ticket": 1})

	// Non-enum properties return empty maps.
	if nonEnum, err := s.ValueTallies(KindContext, "title"); err != nil || len(nonEnum) != 0 {
		t.Fatalf("non-enum ValueTallies = %v, %v; want empty", nonEnum, err)
	}

	// Out-of-band raw SQL update is masked by revision cache until RebuildValueTallies.
	if _, err := s.db.Exec(`UPDATE records SET fields = '{"title":"url","value":"v-url","contextKind":"doc"}' WHERE kind = ? AND id = ?`, url.Kind, url.ID); err != nil {
		t.Fatal(err)
	}
	want("cached before rebuild", map[string]int{"file": 1, "ticket": 1})
	if err := s.RebuildValueTallies(); err != nil {
		t.Fatal(err)
	}
	want("rebuild value tallies", map[string]int{"doc": 1, "ticket": 1})
	if _, err := s.RebuildTallies(); err != nil {
		t.Fatal(err)
	}
	want("rebuild tallies", map[string]int{"doc": 1, "ticket": 1})
}
