package values

import (
	"testing"
	"time"
)

func TestFilterLiveTrees(t *testing.T) {
	now := time.Date(2026, 12, 14, 17, 0, 0, 0, time.UTC)
	config := TreeLivenessSpec{
		ParentFields: []string{"parentLane", "parent"}, StatusField: "laneStatus",
		ActiveStatuses: []string{"running", "review", "blocked", "parked"},
		RecentStatuses: []string{"done", "merged"}, RecentWindow: "invalid",
	}.Config(nil)
	makeTree := func(id, status string, age time.Duration) Record {
		return NewRecord(Ref{Kind: "lane", ID: id}, Schema{}, Map{
			"title": id, "laneStatus": status, "updatedAt": now.Add(-age).Format(time.RFC3339Nano),
		}, nil, nil)
	}
	for _, test := range []struct {
		name       string
		rootStatus string
		child      string
		age        time.Duration
		want       bool
	}{
		{"running child", "done", " Running ", 2 * time.Hour, true},
		{"recent child", "done", "done", 10 * time.Minute, true},
		{"stale subtree", "done", "done", 31 * time.Minute, false},
		{"planned root", "planned", "", 0, false},
		{"review root", "review", "", 0, true},
		{"parked root", "parked", "", 0, true},
		{"blocked root", "blocked", "", 0, true},
		{"inside", "done", "done", 29*time.Minute + 59*time.Second, true},
		{"boundary", "done", "done", 30 * time.Minute, true},
		{"outside", "done", "done", 30*time.Minute + time.Second, false},
		{"future", "done", "merged", -time.Second, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := makeTree("root", test.rootStatus, 2*time.Hour)
			records := []Record{root}
			if test.child != "" {
				child := makeTree("child", test.child, test.age)
				child.raw["parentLane"] = root.Ref()
				records = append(records, child)
			}
			got := FilterLiveTrees(records, config, now)
			if (len(got) == 1) != test.want {
				t.Fatalf("found %d trees, want live %t", len(got), test.want)
			}
			if test.want {
				wantIDs(t, "whole tree", recordIDs(got[0].All()), recordIDs(records)...)
			}
		})
	}

	activeOld := makeTree("active-old", "parked", 2*time.Hour)
	recent := makeTree("recent", "merged", 10*time.Minute)
	activeNew := makeTree("active-new", "done", time.Hour)
	running := makeTree("running-child", "running", 45*time.Minute)
	running.raw["parent"] = "lane:active-new"
	fallback := makeTree("fallback", "done", 2*time.Hour)
	fallback.raw["updatedAt"] = "bad timestamp"
	fallback.raw["createdAt"] = now.Add(-20 * time.Minute)
	dead := makeTree("dead", "done", 3*time.Hour)
	records := []Record{recent, fallback, running, activeOld, dead, activeNew}

	got := FilterLiveTrees(records, config, now)
	wantIDs(t, "active first, then newest", recordIDs(FlattenRecordTrees(got)), "active-new", "running-child", "active-old", "recent", "fallback")
	if !got[0].HasActive || !got[0].Latest.Equal(now.Add(-45*time.Minute)) || got[2].HasActive {
		t.Fatalf("unexpected tree facts: active=%t latest=%s, recent active=%t", got[0].HasActive, got[0].Latest, got[2].HasActive)
	}
	config.Enabled = false
	wantIDs(t, "opt-out includes stale", recordIDs(FlattenRecordTrees(FilterLiveTrees(records, config, now))),
		"active-new", "running-child", "active-old", "recent", "fallback", "dead")
}

func TestGroupRecordTreesKeepsOrphansAndCycles(t *testing.T) {
	reader := newPanesTestReader()
	grandchild := reader.add("lane", "grandchild", Map{"parent": "child"})
	root := reader.add("lane", "root", nil)
	child := reader.add("lane", "child", Map{"parentLane": root.Ref()})
	sibling := reader.add("lane", "sibling", Map{"parent": "lane:root"})
	orphan := reader.add("lane", "orphan", Map{"parentLane": "missing"})
	branch := reader.add("lane", "branch", Map{"parent": "lane:a"})
	a := reader.add("lane", "a", Map{"parentLane": "b"})
	b := reader.add("lane", "b", Map{"parent": a.Ref()})
	fields := []string{"parentLane", "parent"}
	trees := GroupRecordTrees([]Record{grandchild, root, child, sibling, orphan, branch, a, b, child}, fields)
	if len(trees) != 3 {
		t.Fatalf("groups = %d, want root, orphan, and cycle", len(trees))
	}
	wantIDs(t, "depth-first", recordIDs(trees[0].All()), "root", "child", "grandchild", "sibling")
	wantIDs(t, "orphan", recordIDs(trees[1].All()), "orphan")
	wantIDs(t, "cycle with branch", recordIDs(trees[2].All()), "a", "branch", "b")

	expanded := ExpandRecordTrees([]Record{grandchild, sibling}, fields, reader)
	got := GroupRecordTrees(expanded, fields)
	if len(got) != 1 {
		t.Fatalf("claimed siblings yielded %d trees", len(got))
	}
	// A seed retains its source order. Missing nodes follow in query order.
	wantIDs(t, "complete claimed tree", recordIDs(got[0].All()), "root", "sibling", "child", "grandchild")
}
