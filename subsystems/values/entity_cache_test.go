package values

import (
	"fmt"
	"slices"
	"sync"
	"testing"
)

func TestEntityCacheImmutableSnapshotsAndVersioning(t *testing.T) {
	t.Parallel()
	cache := NewEntityCache()
	ref := Ref{Kind: "task", ID: "t1"}
	schema := Schema{Kind: "task", Fields: []Field{{Name: "title", Kind: FieldText}}}

	if _, ver, ok := cache.Get(ref); ok || ver != 0 || cache.Version(ref) != 0 || cache.GlobalVersion() != 0 {
		t.Fatalf("empty cache returned ok=%v ver=%d global=%d", ok, ver, cache.GlobalVersion())
	}

	v1Rec := NewRecord(ref, schema, Map{"title": "Alpha"}, nil, nil)
	v1 := cache.Put(v1Rec)
	if v1 != 1 || cache.Version(ref) != 1 || cache.GlobalVersion() != 1 {
		t.Fatalf("initial Put: v1=%d version=%d global=%d", v1, cache.Version(ref), cache.GlobalVersion())
	}

	// Identical content must NOT bump version or global version.
	sameRec := NewRecord(ref, schema, Map{"title": "Alpha"}, nil, nil)
	if got := cache.Put(sameRec); got != v1 || cache.GlobalVersion() != 1 {
		t.Fatalf("identical Put bumped version: got=%d global=%d", got, cache.GlobalVersion())
	}

	snap1, ver1, ok := cache.Get(ref)
	if !ok || ver1 != v1 || snap1.Title() != "Alpha" {
		t.Fatalf("Get snap1: ok=%v ver=%d title=%q", ok, ver1, snap1.Title())
	}

	// Replacing with new content swaps the entry without mutating snap1.
	v2Rec := NewRecord(ref, schema, Map{"title": "Beta"}, nil, nil)
	v2 := cache.Put(v2Rec)
	if v2 != 2 || cache.Version(ref) != 2 || cache.GlobalVersion() != 2 {
		t.Fatalf("updated Put: v2=%d version=%d global=%d", v2, cache.Version(ref), cache.GlobalVersion())
	}
	if snap1.Title() != "Alpha" {
		t.Fatalf("earlier snapshot mutated in place: %q", snap1.Title())
	}
	snap2, ver2, ok := cache.Get(ref)
	if !ok || ver2 != v2 || snap2.Title() != "Beta" {
		t.Fatalf("Get snap2: ok=%v ver=%d title=%q", ok, ver2, snap2.Title())
	}

	// PutBatch stores new records and skips unchanged ones.
	t2 := NewRecord(Ref{Kind: "task", ID: "t2"}, schema, Map{"title": "Gamma"}, nil, nil)
	p1 := NewRecord(Ref{Kind: "pane", ID: "p1"}, Schema{Kind: "pane"}, Map{"title": "Shell"}, nil, nil)
	cache.PutBatch([]Record{v2Rec, t2, p1})
	if cache.Version(ref) != v2 || cache.Version(t2.Ref()) != 3 || cache.Version(p1.Ref()) != 4 || cache.GlobalVersion() != 4 {
		t.Fatalf("PutBatch versions mismatch: t1=%d t2=%d p1=%d global=%d",
			cache.Version(ref), cache.Version(t2.Ref()), cache.Version(p1.Ref()), cache.GlobalVersion())
	}

	// Delete bumps global version only when present.
	cache.Delete(Ref{Kind: "task", ID: "missing"})
	if cache.GlobalVersion() != 4 {
		t.Fatalf("Delete of missing ref bumped global to %d", cache.GlobalVersion())
	}
	cache.Delete(ref)
	if _, _, ok := cache.Get(ref); ok || cache.Version(ref) != 0 || cache.GlobalVersion() != 5 {
		t.Fatalf("Delete failed: ok=%v ver=%d global=%d", ok, cache.Version(ref), cache.GlobalVersion())
	}

	// DeleteKind removes only the matching kind.
	cache.DeleteKind("task")
	if _, _, ok := cache.Get(t2.Ref()); ok {
		t.Fatal("DeleteKind did not evict task:t2")
	}
	if _, _, ok := cache.Get(p1.Ref()); !ok {
		t.Fatal("DeleteKind evicted unrelated pane:p1")
	}
}

func TestDependencyIndexInvalidationAndCleanup(t *testing.T) {
	t.Parallel()
	idx := NewDependencyIndex()
	t1 := Ref{Kind: "task", ID: "t1"}
	t2 := Ref{Kind: "task", ID: "t2"}
	p1 := Ref{Kind: "pane", ID: "p1"}

	idx.Subscribe("view/show-t1", []DepKey{RefDep(t1)})
	idx.Subscribe("view/tasks-list", []DepKey{KindDep("task")})
	idx.Subscribe("view/t1-lanes", []DepKey{RelationDep(t1, "track")})
	idx.Subscribe("view/t1-any-rel", []DepKey{RelationDep(t1, "")})
	idx.Subscribe("view/pane-p1", []DepKey{RefDep(p1)})

	// Ref invalidation hits only RefDep(t1).
	hit := idx.Invalidate([]Ref{t1}, nil, nil)
	if !slices.Equal(hit, []string{"view/show-t1"}) {
		t.Fatalf("RefDep invalidate = %v, want [view/show-t1]", hit)
	}
	if idx.SubscriberVersion("view/show-t1") != 1 || idx.SubscriberVersion("view/pane-p1") != 0 {
		t.Fatalf("SubscriberVersion mismatch: show=%d pane=%d", idx.SubscriberVersion("view/show-t1"), idx.SubscriberVersion("view/pane-p1"))
	}

	// Kind invalidation hits only KindDep("task").
	hit = idx.Invalidate(nil, []string{"task"}, nil)
	if !slices.Equal(hit, []string{"view/tasks-list"}) {
		t.Fatalf("KindDep invalidate = %v, want [view/tasks-list]", hit)
	}

	// Relation invalidation hits exact RelationDep(t1, "track") and wildcard RelationDep(t1, "").
	hit = idx.Invalidate(nil, nil, []DepKey{RelationDep(t1, "track")})
	if !slices.Equal(hit, []string{"view/t1-any-rel", "view/t1-lanes"}) {
		t.Fatalf("RelationDep invalidate = %v, want [view/t1-any-rel view/t1-lanes]", hit)
	}

	// Re-subscribing replaces prior deps cleanly (no stale entries left behind).
	idx.Subscribe("view/show-t1", []DepKey{RefDep(t2)})
	if hit := idx.Invalidate([]Ref{t1}, nil, nil); len(hit) != 0 {
		t.Fatalf("stale RefDep(t1) still fired after re-subscribe: %v", hit)
	}
	if hit := idx.Invalidate([]Ref{t2}, nil, nil); !slices.Equal(hit, []string{"view/show-t1"}) {
		t.Fatalf("new RefDep(t2) did not fire: %v", hit)
	}
	if idx.SubscriberVersion("view/show-t1") != 2 {
		t.Fatalf("expected SubscriberVersion 2, got %d", idx.SubscriberVersion("view/show-t1"))
	}

	// Unsubscribe removes all deps and resets SubscriberVersion.
	idx.Unsubscribe("view/show-t1")
	if hit := idx.Invalidate([]Ref{t2}, nil, nil); len(hit) != 0 {
		t.Fatalf("unsubscribed view still fired: %v", hit)
	}
	if idx.SubscriberVersion("view/show-t1") != 0 {
		t.Fatalf("unsubscribed view retained version %d", idx.SubscriberVersion("view/show-t1"))
	}

	// InvalidateAll bumps every remaining subscriber.
	all := idx.InvalidateAll()
	if !slices.Equal(all, []string{"view/pane-p1", "view/t1-any-rel", "view/t1-lanes", "view/tasks-list"}) {
		t.Fatalf("InvalidateAll = %v", all)
	}
}

func TestEntityCacheAndDependencyIndexConcurrent(t *testing.T) {
	t.Parallel()
	cache := NewEntityCache()
	idx := NewDependencyIndex()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			sub := fmt.Sprintf("sub/%d", id)
			for i := range 50 {
				ref := Ref{Kind: "task", ID: fmt.Sprintf("t-%d", i%10)}
				rec := NewRecord(ref, Schema{Kind: "task"}, Map{"title": fmt.Sprintf("v-%d-%d", id, i)}, nil, nil)
				cache.Put(rec)
				_, _, _ = cache.Get(ref)
				idx.Subscribe(sub, []DepKey{RefDep(ref), KindDep("task")})
				idx.Invalidate([]Ref{ref}, []string{"task"}, nil)
				_ = idx.SubscriberVersion(sub)
			}
			idx.Unsubscribe(sub)
		}(g)
	}
	wg.Wait()
}
