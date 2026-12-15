package pipeline

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func makeConflictTestRun(id string, touched, globs []string) Run {
	rec := values.NewRecord(
		values.Ref{Kind: KindRun, ID: id},
		values.Schema{Kind: KindRun},
		values.Map{
			"title":        "Run " + id,
			"runStatus":    RunStatusRunning,
			"touchedFiles": touched,
			"ownedGlobs":   globs,
		},
		nil,
		nil,
	)
	return RunFromRecord(rec, nil, nil)
}

func TestCheckConflictsExactFilesAndGlobOverlaps(t *testing.T) {
	runA := makeConflictTestRun("a",
		[]string{"./subsystems/pipeline/engine.go", "deps_test.go"},
		[]string{"subsystems/pipeline/**"},
	)
	runB := makeConflictTestRun("b",
		[]string{"deps_test.go", "subsystems/ui/page.go"},
		[]string{"subsystems/ui/**"},
	)
	runC := makeConflictTestRun("c",
		[]string{"subsystems/pipeline/qa.go"},
		[]string{"subsystems/pipeline/**"},
	)
	runD := makeConflictTestRun("d",
		[]string{"docs/designs/pipeline-design.html"},
		[]string{"docs/**"},
	)

	report := CheckConflicts([]Run{runA, runB, runC, runD})

	if !report.HasConflicts() || !report.HasFileConflicts() {
		t.Fatal("expected exact file conflicts to be detected")
	}

	// Exact overlap between A and B on deps_test.go (order-independent).
	if got := report.OverlappingFiles(runA.Ref(), runB.Ref()); !slices.Equal(got, []string{"deps_test.go"}) {
		t.Fatalf("unexpected A/B overlap: %v", got)
	}
	if got := report.OverlappingFiles(runB.Ref(), runA.Ref()); !slices.Equal(got, []string{"deps_test.go"}) {
		t.Fatalf("expected symmetric overlap for B/A, got %v", got)
	}

	// A and C share ownedGlobs (glob warning) but NOT touchedFiles -> C is safe to merge!
	if got := report.OverlappingFiles(runA.Ref(), runC.Ref()); len(got) != 0 {
		t.Fatalf("expected zero exact file overlaps between A and C, got %v", got)
	}
	cConflicts := report.ConflictsFor(runC.Ref())
	if len(cConflicts) != 1 || cConflicts[0].Kind != "glob" {
		t.Fatalf("expected single glob warning for C, got %+v", cConflicts)
	}

	// SafeToMerge should include C and D (no exact file collisions), and exclude A and B.
	safe := report.SafeToMerge()
	if !slices.Equal(safe, []values.Ref{runC.Ref(), runD.Ref()}) {
		t.Fatalf("unexpected SafeToMerge: got %v, want [%s %s]", safe, runC.Ref(), runD.Ref())
	}

	// D has zero conflicts of any kind.
	if got := report.ConflictsFor(runD.Ref()); len(got) != 0 {
		t.Fatalf("expected zero conflicts for D, got %+v", got)
	}
	if len(report.AllConflicts()) != 2 {
		t.Fatalf("expected 2 total conflicts (A-B file, A-C glob), got %d", len(report.AllConflicts()))
	}
}

func TestCheckConflictsEmptyAndCleanRuns(t *testing.T) {
	runA := makeConflictTestRun("a", []string{"subsystems/pipeline/a.go"}, []string{"subsystems/pipeline/*"})
	runB := makeConflictTestRun("b", []string{"subsystems/queue/b.go"}, []string{"subsystems/queue/*"})

	report := CheckConflicts([]Run{runA, runB})
	if report.HasConflicts() || report.HasFileConflicts() {
		t.Fatalf("expected clean report, got %+v", report.AllConflicts())
	}
	if !slices.Equal(report.SafeToMerge(), []values.Ref{runA.Ref(), runB.Ref()}) {
		t.Fatalf("expected all runs safe to merge, got %v", report.SafeToMerge())
	}
}
