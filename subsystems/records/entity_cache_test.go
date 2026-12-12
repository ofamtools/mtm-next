package records

import (
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestRevAndCachedLoadExecuteZeroSQLiteQueries(t *testing.T) {
	t.Parallel()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	recs := New(store)
	task, err := recs.Create("task", values.Map{"title": "Cached Task"})
	if err != nil {
		t.Fatal(err)
	}
	wantRev := recs.Reader().Rev()
	if wantRev <= 0 {
		t.Fatalf("expected positive rev after Create, got %d", wantRev)
	}

	// Close SQLite completely; any SQLite query will fail.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	if got := recs.Reader().Rev(); got != wantRev {
		t.Fatalf("Rev() after store.Close() = %d, want %d", got, wantRev)
	}
	loaded, err := recs.Load(task.Ref())
	if err != nil || loaded.Title() != "Cached Task" {
		t.Fatalf("cached Load after store.Close() = (%q, %v), want %q", loaded.Title(), err, "Cached Task")
	}
}

func TestLocalWritesUpdateEntityCacheAndDependencyIndex(t *testing.T) {
	t.Parallel()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	recs := New(store)
	cache := recs.EntityCache()
	deps := recs.DependencyIndex()

	deps.Subscribe("view/tasks", []values.DepKey{values.KindDep("task")})
	deps.Subscribe("view/notes", []values.DepKey{values.KindDep("note")})

	task, err := recs.Create("task", values.Map{"title": "Initial"})
	if err != nil {
		t.Fatal(err)
	}
	if deps.SubscriberVersion("view/tasks") != 1 || deps.SubscriberVersion("view/notes") != 0 {
		t.Fatalf("Create invalidation mismatch: tasks=%d notes=%d",
			deps.SubscriberVersion("view/tasks"), deps.SubscriberVersion("view/notes"))
	}
	v1 := cache.Version(task.Ref())
	if v1 == 0 {
		t.Fatal("Create did not populate EntityCache")
	}

	deps.Subscribe("view/show-task", []values.DepKey{values.RefDep(task.Ref())})
	deps.Subscribe("view/task-lanes", []values.DepKey{values.RelationDep(task.Ref(), "track")})

	if _, err := task.Set("title", "Updated"); err != nil {
		t.Fatal(err)
	}
	if cache.Version(task.Ref()) <= v1 {
		t.Fatal("Patch did not bump EntityCache version")
	}
	if deps.SubscriberVersion("view/show-task") != 1 || deps.SubscriberVersion("view/task-lanes") != 0 {
		t.Fatalf("Patch invalidation mismatch: show=%d lanes=%d",
			deps.SubscriberVersion("view/show-task"), deps.SubscriberVersion("view/task-lanes"))
	}

	lane, err := recs.Create("lane", values.Map{"title": "Lane 1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lane.Relate("track", task.Ref()); err != nil {
		t.Fatal(err)
	}
	if deps.SubscriberVersion("view/task-lanes") != 1 {
		t.Fatalf("Relate did not invalidate RelationDep(task, track): got %d", deps.SubscriberVersion("view/task-lanes"))
	}

	// Renaming ID evicts the old ref and caches the new ref.
	renamed, err := task.Set("id", "renamed-task")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := cache.Get(task.Ref()); ok {
		t.Fatal("old ref remained in EntityCache after ID rename")
	}
	if got, _, ok := cache.Get(renamed.Record().Ref()); !ok || got.Title() != "Updated" {
		t.Fatalf("renamed ref missing from EntityCache: ok=%v title=%q", ok, got.Title())
	}
}

func TestSyncExternalRevDetectsOtherWriterAndInvalidates(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "shared.db")
	store1, err := data.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store1.Close()

	store2, err := data.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()

	recs1 := New(store1)
	recs2 := New(store2)

	task, err := recs1.Create("task", values.Map{"title": "Before External"})
	if err != nil {
		t.Fatal(err)
	}
	// Warm cache on recs1.
	if _, err := recs1.Load(task.Ref()); err != nil {
		t.Fatal(err)
	}
	revBefore := recs1.Reader().Rev()

	deps := recs1.DependencyIndex()
	deps.Subscribe("view/show", []values.DepKey{values.RefDep(task.Ref())})
	deps.Subscribe("view/notes", []values.DepKey{values.KindDep("note")})

	// External process writes through store2.
	loaded2, err := recs2.Load(task.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loaded2.Set("title", "After External"); err != nil {
		t.Fatal(err)
	}

	// Without SyncExternalRev, recs1.Rev() does zero SQLite queries.
	if recs1.Reader().Rev() != revBefore {
		t.Fatalf("Rev() queried SQLite before SyncExternalRev: got %d want %d", recs1.Reader().Rev(), revBefore)
	}

	changed, refs, kinds := recs1.SyncExternalRev()
	if !changed || !slices.Contains(refs, task.Ref()) || !slices.Contains(kinds, "task") {
		t.Fatalf("SyncExternalRev = (changed=%v, refs=%v, kinds=%v)", changed, refs, kinds)
	}
	if recs1.Reader().Rev() <= revBefore {
		t.Fatalf("Rev() did not advance after SyncExternalRev: %d <= %d", recs1.Reader().Rev(), revBefore)
	}
	if got, _, ok := recs1.EntityCache().Get(task.Ref()); !ok || got.Title() != "After External" {
		t.Fatalf("EntityCache not refreshed by SyncExternalRev: ok=%v title=%q", ok, got.Title())
	}
	if deps.SubscriberVersion("view/show") != 1 || deps.SubscriberVersion("view/notes") != 0 {
		t.Fatalf("DependencyIndex after SyncExternalRev: show=%d notes=%d",
			deps.SubscriberVersion("view/show"), deps.SubscriberVersion("view/notes"))
	}

	// Second call with no new external writes reports unchanged.
	if changed, _, _ := recs1.SyncExternalRev(); changed {
		t.Fatal("SyncExternalRev reported changed with no new writes")
	}
}

func TestInProcessDirectStoreWriteStaysCoherent(t *testing.T) {
	t.Parallel()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	recs := New(store)
	task, err := recs.Create("task", values.Map{"title": "Direct Before"})
	if err != nil {
		t.Fatal(err)
	}

	// Direct bypass write to data.Store behind Records' back.
	if _, _, err := store.Patch(data.PatchInput{
		Ref:    coreRef(task.Ref()),
		Fields: map[string]any{"title": "Direct After"},
	}, DefaultActor); err != nil {
		t.Fatal(err)
	}

	got, err := recs.Load(task.Ref())
	if err != nil || got.Title() != "Direct After" {
		t.Fatalf("Load after direct store.Patch = (%q, %v), want %q", got.Title(), err, "Direct After")
	}
}
