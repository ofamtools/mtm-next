package values

import (
	"fmt"
	"slices"
	"testing"
)

func lineageRef(kind, id string) Ref { return Ref{Kind: kind, ID: id} }

// lineageNoun is a value object that lives only in memory and tracks refs
// as its own outgoing references.
func lineageNoun(self Ref, tracks ...Ref) Record {
	return NewRecord(self, Schema{Kind: self.Kind}, nil, nil, nil).WithLineage(tracks...)
}

// provenance renders items as "kind:id@depth<via,via>", in their order.
func provenance(items []LineageItem) []string {
	out := make([]string, len(items))
	for i, item := range items {
		via := make([]string, len(item.Via()))
		for j, source := range item.Via() {
			via[j] = source.String()
		}
		out[i] = fmt.Sprintf("%s@%d<%v>", item.Ref(), item.Depth(), via)
	}
	return out
}

func wantProvenance(t *testing.T, name string, got []LineageItem, want ...string) {
	t.Helper()
	if texts := provenance(got); !slices.Equal(texts, want) {
		t.Errorf("%s:\n got  %v\n want %v", name, texts, want)
	}
}

func TestLineageItemProvenance(t *testing.T) {
	t.Parallel()
	task, project, lane := lineageRef("task", "t"), lineageRef("project", "p"), lineageRef("lane", "l")

	own := NewLineageItem(project, 0)
	if own.Inherited() || len(own.Via()) != 0 {
		t.Errorf("a depth 0 item is inherited=%v via=%v, want a direct one", own.Inherited(), own.Via())
	}
	if from, ok := own.InheritedFrom(); ok {
		t.Errorf("a depth 0 item is inherited from %s, want nobody", from)
	}

	handed := own.From(task)
	if handed.Depth() != 0 || handed.Ref() != project {
		t.Errorf("From changed the item: %s@%d", handed.Ref(), handed.Depth())
	}
	down := handed.Deeper()
	if from, ok := down.InheritedFrom(); !ok || from != task || !down.Inherited() || down.Depth() != 1 {
		t.Errorf("handed down = %v, from %s %v", provenance([]LineageItem{down}), from, ok)
	}
	if len(own.Via()) != 0 {
		t.Error("From changed the item it was called on")
	}
	// Via hands out a copy: editing it changes nothing.
	down.Via()[0] = lane
	if from, _ := down.InheritedFrom(); from != task {
		t.Errorf("editing Via()'s result changed the item: now from %s", from)
	}
	// A zero source names nobody, and From replaces who came before.
	if got := down.From(Ref{}); len(got.Via()) != 0 {
		t.Errorf("From(zero) via = %v", got.Via())
	}
	if got := down.From(lane).Via(); !slices.Equal(got, []Ref{lane}) {
		t.Errorf("From(lane) via = %v, want only the lane", got)
	}
}

func TestInheritableLineageNamesTheRecord(t *testing.T) {
	t.Parallel()
	task := lineageNoun(lineageRef("task", "t"), lineageRef("project", "A")).
		WithTrackedLineage(NewLineageItem(lineageRef("owner", "o"), 2).From(lineageRef("project", "A")))

	// Whoever handed a reference to the task, the task hands it on itself.
	wantProvenance(t, "inheritable", task.InheritableLineage(),
		"project:A@0<[task:t]>", "owner:o@2<[task:t]>")
	// What the task itself tracks is untouched.
	wantProvenance(t, "tracked", task.TrackedLineage(),
		"project:A@0<[]>", "owner:o@2<[project:A]>")
}

func TestTrackedLineageKeepsClosestDepth(t *testing.T) {
	t.Parallel()
	project := lineageRef("project", "A")
	rec := lineageNoun(lineageRef("lane", "l")).WithTrackedLineage(
		NewLineageItem(project, 3).From(lineageRef("task", "far")),
		NewLineageItem(project, 1).From(lineageRef("task", "near")),
		NewLineageItem(project, 2).From(lineageRef("task", "mid")),
	)
	wantProvenance(t, "tracked", rec.TrackedLineage(), "project:A@1<[task:near]>")
}

func TestMergeLineageKeepsEveryTiedTarget(t *testing.T) {
	t.Parallel()
	task1 := lineageNoun(lineageRef("task", "1"), lineageRef("project", "A"), lineageRef("owner", "o"))
	task2 := lineageNoun(lineageRef("task", "2"), lineageRef("project", "B"), lineageRef("owner", "o"))
	task3 := lineageNoun(lineageRef("task", "3"), lineageRef("project", "C"))

	// Two tasks in two projects: both tasks are direct, both projects are
	// inherited, each from its own task. The owner they share is kept once
	// and names both.
	got := MergeLineage("report", []Ref{task1.Ref(), task2.Ref()}, task1.InheritableLineage(), task2.InheritableLineage())
	wantProvenance(t, "two projects", got,
		"owner:o@1<[task:1 task:2]>",
		"project:A@1<[task:1]>", "project:B@1<[task:2]>",
		"task:1@0<[]>", "task:2@0<[]>")
	for _, item := range got {
		if want := item.Kind() != "task"; item.Inherited() != want {
			t.Errorf("%s inherited = %v, want %v", item.Ref(), item.Inherited(), want)
		}
	}

	// Three ways is no different from two.
	got = MergeLineage("report", nil, task1.InheritableLineage(), task2.InheritableLineage(), task3.InheritableLineage())
	wantProvenance(t, "three projects", got,
		"owner:o@1<[task:1 task:2]>",
		"project:A@1<[task:1]>", "project:B@1<[task:2]>", "project:C@1<[task:3]>")

	// Two tasks reached through two channels without a direct one tie too.
	turn := lineageNoun(lineageRef("turn", "t"), lineageRef("task", "1"), lineageRef("task", "2"))
	wantProvenance(t, "two tasks", MergeLineage("tool_call", []Ref{turn.Ref()}, turn.InheritableLineage()),
		"task:1@1<[turn:t]>", "task:2@1<[turn:t]>", "turn:t@0<[]>")
}

func TestMergeLineageTiesSurviveGrandchildren(t *testing.T) {
	t.Parallel()
	turn := lineageNoun(lineageRef("turn", "t"), lineageRef("task", "1"), lineageRef("task", "2"))
	// Each generation carries what MergeLineage gave the one above.
	toolCall := lineageNoun(lineageRef("tool_call", "tc")).
		WithTrackedLineage(MergeLineage("tool_call", []Ref{turn.Ref()}, turn.InheritableLineage())...)
	result := lineageNoun(lineageRef("tool_result", "tr")).
		WithTrackedLineage(MergeLineage("tool_result", []Ref{toolCall.Ref()}, toolCall.InheritableLineage())...)
	wantProvenance(t, "grandchild", result.TrackedLineage(),
		"task:1@2<[tool_call:tc]>", "task:2@2<[tool_call:tc]>",
		"tool_call:tc@0<[]>", "turn:t@1<[tool_call:tc]>")

	chunk := MergeLineage("chunk", []Ref{result.Ref()}, result.InheritableLineage())
	wantProvenance(t, "great-grandchild", chunk,
		"task:1@3<[tool_result:tr]>", "task:2@3<[tool_result:tr]>",
		"tool_call:tc@1<[tool_result:tr]>", "tool_result:tr@0<[]>", "turn:t@2<[tool_result:tr]>")
}

func TestMergeLineageClosestDepthStillWins(t *testing.T) {
	t.Parallel()
	opus, sonnet, haiku := lineageRef("model", "opus"), lineageRef("model", "sonnet"), lineageRef("model", "haiku")
	session := lineageNoun(lineageRef("session", "s"), opus)
	turn := lineageNoun(lineageRef("turn", "t"), session.Ref(), sonnet).
		WithTrackedLineage(NewLineageItem(opus, 1).From(session.Ref()))

	// The parent's model (depth 1) beats the grandparent's (depth 2).
	wantProvenance(t, "parent beats grandparent", MergeLineage("tool_call", []Ref{turn.Ref()}, turn.InheritableLineage()),
		"model:sonnet@1<[turn:t]>", "session:s@1<[turn:t]>", "turn:t@0<[]>")
	// A direct model beats both, and is not inherited from anybody.
	wantProvenance(t, "direct beats inherited", MergeLineage("tool_call", []Ref{turn.Ref(), haiku}, turn.InheritableLineage()),
		"model:haiku@0<[]>", "session:s@1<[turn:t]>", "turn:t@0<[]>")
	// Two direct models tie: both stay.
	wantProvenance(t, "direct tie", MergeLineage("tool_call", []Ref{haiku, sonnet}),
		"model:haiku@0<[]>", "model:sonnet@0<[]>")
	// The child's own kind and a zero ref are never inherited.
	wantProvenance(t, "self kind", MergeLineage("model", []Ref{{}, turn.Ref()}, turn.InheritableLineage()),
		"session:s@1<[turn:t]>", "turn:t@0<[]>")
}

func TestMergeLineageDeduplicatesIdenticalRefs(t *testing.T) {
	t.Parallel()
	project := lineageRef("project", "A")
	near := lineageNoun(lineageRef("task", "near"), project)
	far := lineageNoun(lineageRef("lane", "far")).WithTrackedLineage(NewLineageItem(project, 1))
	other := lineageNoun(lineageRef("task", "other"), project)

	// One project reached three ways is one item at its closest depth; via
	// names every source, the closest first whatever order they came in.
	got := MergeLineage("report", nil, far.InheritableLineage(), near.InheritableLineage(), other.InheritableLineage())
	wantProvenance(t, "one project", got, "project:A@1<[task:near task:other lane:far]>")
	if from, ok := got[0].InheritedFrom(); !ok || from != near.Ref() {
		t.Errorf("inherited from %s %v, want the closest source %s", from, ok, near.Ref())
	}

	// The same source twice is named once.
	got = MergeLineage("report", nil, near.InheritableLineage(), near.InheritableLineage())
	wantProvenance(t, "same source twice", got, "project:A@1<[task:near]>")

	// A reference the child also set itself stays direct: nobody handed it down.
	got = MergeLineage("report", []Ref{project}, near.InheritableLineage())
	wantProvenance(t, "direct and inherited", got, "project:A@0<[]>")

	// A farther reference of a kind is dropped with its sources: only the
	// closest depth of a kind counts.
	deep := lineageNoun(lineageRef("lane", "deep")).WithTrackedLineage(NewLineageItem(lineageRef("project", "B"), 1))
	got = MergeLineage("report", nil, near.InheritableLineage(), deep.InheritableLineage())
	wantProvenance(t, "farther kind", got, "project:A@1<[task:near]>")
}
