package data

import (
	"path/filepath"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestHistoryMatching(t *testing.T) {
	store, err := OpenTestDB(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	actor := core.Actor{Kind: "user", ID: "test"}
	create := func(kind, title string) core.Ref {
		rec, _, err := store.Create(CreateInput{Kind: kind, Fields: map[string]any{"title": title}}, actor)
		if err != nil {
			t.Fatal(err)
		}
		return core.Ref{Kind: rec.Kind, ID: rec.ID}
	}
	lane, task, named := create(KindLane, "lane"), create(KindTask, "task"), create(KindTask, "cancelled")
	if _, _, err := store.Patch(PatchInput{Ref: lane, Fields: map[string]any{"laneStatus": "cancelled"}}, actor); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Archive(task, actor); err != nil {
		t.Fatal(err)
	}
	match := ChangeMatch{Actions: []string{"archive"}, Statuses: []string{"cancelled"}}
	for _, tt := range []struct {
		name  string
		ref   *core.Ref
		limit int
		want  []string // what matched, newest first
	}{
		{"all", nil, 10, []string{"archive", "cancelled"}},
		{"newest", nil, 1, []string{"archive"}},
		{"one record", &lane, 10, []string{"cancelled"}},
		{"a title is not a status", &named, 10, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sets, err := store.HistoryMatching(tt.ref, match, tt.limit)
			if err != nil || len(sets) != len(tt.want) {
				t.Fatalf("got %d change sets, want %v: %v", len(sets), tt.want, err)
			}
			for i, set := range sets {
				if _, why := match.Matched(store.Registry(), set); why != tt.want[i] {
					t.Errorf("change set %d matched on %q, want %q", i, why, tt.want[i])
				}
			}
		})
	}
}
