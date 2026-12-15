package config

import "testing"

func TestRouteIndexInvalidationFollowsRouteRevision(t *testing.T) {
	cfg, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first := cfg.engine.routeIndex()
	initial := first.subjects["noun:*"]
	if initial == nil {
		t.Fatal("universal routes are missing")
	}
	if _, err := cfg.Create("setting", map[string]any{"key": "test.route-index", "value": true}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	if next := cfg.engine.routeIndex(); next.revision != first.revision || next.subjects["noun:*"] != initial {
		t.Fatal("an unrelated setting invalidated the route index")
	}
	entry, err := cfg.Create("route", map[string]any{"subjectRef": "noun:*", "name": "extra"})
	if err != nil {
		t.Fatal(err)
	}
	changed := cfg.engine.routeIndex()
	if changed.revision <= first.revision || changed.subjects["noun:*"] == initial {
		t.Fatal("adding a route did not invalidate the index")
	}
	if _, err := entry.Set("enabled", false); err != nil {
		t.Fatal(err)
	}
	final := cfg.engine.routeIndex()
	if final.revision <= changed.revision || len(final.subjects["noun:*"].lifecycle["extra"]) != 0 {
		t.Fatal("disabled route remains in the executable index")
	}
}
