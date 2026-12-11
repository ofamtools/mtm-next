package records

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// storedEdges renders every relation that starts at ref as
// "edge kind:id inherited=.. from=.. depth=.. via=[..]", sorted: exactly
// what the store holds, meta included.
func storedEdges(t *testing.T, e *engine, ref values.Ref) []string {
	t.Helper()
	rels, err := e.store.Related(coreRef(ref), "", data.Outgoing)
	if err != nil {
		t.Fatalf("related %s: %v", ref, err)
	}
	out := make([]string, len(rels))
	for i, rel := range rels {
		meta := values.Args(rel.Meta)
		_, hasDepth := rel.Meta[depthMeta]
		out[i] = fmt.Sprintf("%s %s inherited=%v from=%s depth=%d/%v via=%v", rel.Kind, valueRef(rel.To),
			rel.Meta[inheritedMeta] == true, meta.String(inheritedFromMeta, "-"), meta.Int(depthMeta, 0), hasDepth, meta.Strings(viaMeta))
	}
	slices.Sort(out)
	return out
}

// direct and inherited are the lines storedEdges gives a link a record set
// itself and one it inherited at depth from sources (the closest first).
func direct(edge string, to values.Record) string {
	return fmt.Sprintf("%s %s inherited=false from=- depth=0/false via=[]", edge, to.Ref())
}

func inherited(to values.Record, depth int, sources ...values.Record) string {
	via := make([]string, len(sources))
	for i, source := range sources {
		via[i] = source.Ref().String()
	}
	return fmt.Sprintf("%s %s inherited=true from=%s depth=%d/true via=%v", values.EdgeBelongsTo, to.Ref(), via[0], depth, via)
}

func wantEdges(t *testing.T, e *engine, rec values.Record, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := storedEdges(t, e, rec.Ref()); !slices.Equal(got, want) {
		t.Errorf("%s edges:\n got  %v\n want %v", rec.Ref(), got, want)
	}
}

// wantDepths fails unless rec's stored outgoing lineage is exactly want,
// each "kind:id@depth".
func wantDepths(t *testing.T, e *engine, rec values.Record, want ...string) {
	t.Helper()
	items, err := e.Outgoing(rec.Ref())
	if err != nil {
		t.Fatalf("outgoing %s: %v", rec.Ref(), err)
	}
	got := make([]string, len(items))
	for i, item := range items {
		got[i] = fmt.Sprintf("%s@%d", item.Ref(), item.Depth())
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s outgoing = %v, want %v", rec.Ref(), got, want)
	}
}

func at(rec values.Record, depth int) string { return fmt.Sprintf("%s@%d", rec.Ref(), depth) }

func wantRefs(t *testing.T, name string, set values.RecordSet, want ...values.Record) {
	t.Helper()
	got, wanted := refs(set), make([]values.Ref, len(want))
	for i, rec := range want {
		wanted[i] = rec.Ref()
	}
	by := func(a, b values.Ref) int { return strings.Compare(a.String(), b.String()) }
	slices.SortFunc(got, by)
	slices.SortFunc(wanted, by)
	if !slices.Equal(got, wanted) {
		t.Errorf("%s = %v, want %v", name, got, wanted)
	}
}

func TestInheritedEdgesCarryProvenance(t *testing.T) {
	t.Parallel()
	e := testEngine(t)
	project := create(t, e, "project", values.Map{"title": "P"})
	task := create(t, e, "task", values.Map{"title": "T", "project": project.Ref()})
	lane := create(t, e, "lane", values.Map{"title": "L", "task": task.Ref()})

	// A link a record set itself is a plain direct edge: not inherited.
	wantEdges(t, e, task, direct(values.EdgeParent, project))
	// The lane inherits the project from its task, one generation up.
	wantEdges(t, e, lane, direct(values.EdgeParent, task), inherited(project, 1, task))
	wantDepths(t, e, lane, at(task, 0), at(project, 1))

	// A report made from the lane: the lane is a direct source, the task
	// and the project come from the lane, each one generation deeper.
	report, err := e.CreateFrom("merge_report", values.Map{"title": "R"}, lane)
	if err != nil {
		t.Fatalf("CreateFrom: %v", err)
	}
	wantEdges(t, e, report, direct(values.EdgeSource, lane), inherited(task, 1, lane), inherited(project, 2, lane))
	wantDepths(t, e, report, at(lane, 0), at(task, 1), at(project, 2))
}

func TestTiedTasksAreBothInheritedThroughGrandchildren(t *testing.T) {
	t.Parallel()
	e := testEngine(t)
	pane := create(t, e, "pane", values.Map{"title": "worker"})
	session := create(t, e, "session", values.Map{"title": "s", "pane": pane.Ref()})
	turn := create(t, e, "turn", values.Map{"title": "t", "session": session.Ref()})
	taskA := create(t, e, "task", values.Map{"title": "A"})
	taskB := create(t, e, "task", values.Map{"title": "B"})
	for _, task := range []values.Record{taskA, taskB} {
		if _, err := turn.Relate("touches", task.Ref()); err != nil {
			t.Fatalf("relate turn to %s: %v", task.Ref(), err)
		}
	}

	// The tool call inherits BOTH tasks from its turn: a tie is kept.
	toolCall := create(t, e, "tool_call", values.Map{"title": "tc", "parent": turn.Ref()})
	wantEdges(t, e, toolCall,
		direct(values.EdgeParent, turn),
		inherited(session, 1, turn), inherited(taskA, 1, turn), inherited(taskB, 1, turn),
		inherited(pane, 2, turn))
	wantRefs(t, "tool_call tasks", toolCall.Related("task"), taskA, taskB)
	if got, ok := toolCall.Singular("task"); ok {
		t.Errorf("tool_call.Singular(task) = %s, want none: it belongs to 2", got.Ref())
	}

	// Its child inherits both again, one generation deeper, now from the
	// tool call; and so does that child's child.
	child := create(t, e, "thinking", values.Map{"title": "th", "parent": toolCall.Ref()})
	wantEdges(t, e, child,
		direct(values.EdgeParent, toolCall),
		inherited(turn, 1, toolCall),
		inherited(session, 2, toolCall), inherited(taskA, 2, toolCall), inherited(taskB, 2, toolCall),
		inherited(pane, 3, toolCall))
	wantDepths(t, e, child, at(toolCall, 0), at(turn, 1), at(session, 2), at(taskA, 2), at(taskB, 2), at(pane, 3))

	grandchild := create(t, e, "response", values.Map{"title": "r", "parent": child.Ref()})
	wantEdges(t, e, grandchild,
		direct(values.EdgeParent, child),
		inherited(toolCall, 1, child), inherited(turn, 2, child),
		inherited(session, 3, child), inherited(taskA, 3, child), inherited(taskB, 3, child),
		inherited(pane, 4, child))
	wantRefs(t, "grandchild tasks", grandchild.Related("task"), taskA, taskB)

	// Each task sees every generation back.
	for _, task := range []values.Record{taskA, taskB} {
		wantRefs(t, task.Title()+" tool calls", task.Related("tool_call"), toolCall)
		wantRefs(t, task.Title()+" responses", task.Related("response"), grandchild)
	}
}

func TestTiedProjectsAreBothInheritedFromTheirSources(t *testing.T) {
	t.Parallel()
	e := testEngine(t)
	projectA := create(t, e, "project", values.Map{"title": "A"})
	projectB := create(t, e, "project", values.Map{"title": "B"})
	taskA := create(t, e, "task", values.Map{"title": "TA", "project": projectA.Ref()})
	taskB := create(t, e, "task", values.Map{"title": "TB", "project": projectB.Ref()})
	laneA1 := create(t, e, "lane", values.Map{"title": "LA1", "task": taskA.Ref()})
	laneA2 := create(t, e, "lane", values.Map{"title": "LA2", "task": taskA.Ref()})
	laneB := create(t, e, "lane", values.Map{"title": "LB", "task": taskB.Ref()})

	// Lanes of two tasks in two projects: both tasks and both projects are
	// inherited, each naming the lane (or lanes) it came through.
	report, err := e.CreateFrom("merge_report", values.Map{"title": "merged"}, laneA1, laneA2, laneB)
	if err != nil {
		t.Fatalf("CreateFrom: %v", err)
	}
	wantEdges(t, e, report,
		direct(values.EdgeSource, laneA1), direct(values.EdgeSource, laneA2), direct(values.EdgeSource, laneB),
		inherited(taskA, 1, laneA1, laneA2), inherited(taskB, 1, laneB),
		inherited(projectA, 2, laneA1, laneA2), inherited(projectB, 2, laneB))
	wantRefs(t, "report projects", report.Related("project"), projectA, projectB)
	wantRefs(t, "report tasks", report.Related("task"), taskA, taskB)
	wantRefs(t, "project A reports", projectA.Related("merge_report"), report)
	wantRefs(t, "project B reports", projectB.Related("merge_report"), report)

	// A record under the report keeps both, one generation deeper.
	note := create(t, e, "note", values.Map{"title": "follow-up", "parent": report.Ref()})
	wantDepths(t, e, note, at(report, 0),
		at(laneA1, 1), at(laneA2, 1), at(laneB, 1),
		at(taskA, 2), at(taskB, 2), at(projectA, 3), at(projectB, 3))
	wantRefs(t, "note projects", note.Related("project"), projectA, projectB)
	wantEdges(t, e, note,
		direct(values.EdgeParent, report),
		inherited(laneA1, 1, report), inherited(laneA2, 1, report), inherited(laneB, 1, report),
		inherited(taskA, 2, report), inherited(taskB, 2, report),
		inherited(projectA, 3, report), inherited(projectB, 3, report))
}

func TestDirectLinkBeatsInheritedTie(t *testing.T) {
	t.Parallel()
	e := testEngine(t)
	projectA := create(t, e, "project", values.Map{"title": "A"})
	projectB := create(t, e, "project", values.Map{"title": "B"})
	own := create(t, e, "project", values.Map{"title": "own"})
	laneA := create(t, e, "lane", values.Map{"title": "LA", "task": create(t, e, "task", values.Map{"title": "TA", "project": projectA.Ref()}).Ref()})
	laneB := create(t, e, "lane", values.Map{"title": "LB", "task": create(t, e, "task", values.Map{"title": "TB", "project": projectB.Ref()}).Ref()})

	// A report that names its own project keeps that one, closest depth
	// wins, and it is a direct link, not an inherited one.
	e.SetHierarchy("merge_report", "", []string{"project"})
	report, err := e.CreateFrom("merge_report", values.Map{"title": "R", "project": own.Ref()}, laneA, laneB)
	if err != nil {
		t.Fatalf("CreateFrom: %v", err)
	}
	wantRefs(t, "report project", report.Related("project"), own)
	if !slices.Contains(storedEdges(t, e, report.Ref()), direct(values.EdgeRef, own)) {
		t.Errorf("report edges = %v, want a direct ref to %s", storedEdges(t, e, report.Ref()), own.Ref())
	}
}
