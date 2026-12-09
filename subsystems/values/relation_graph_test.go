package values

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

type testRelationGraphReader struct {
	schemas map[string]Schema
	records map[Ref]Record
	rels    map[Ref][]RelativeRelation
	related map[Ref]map[string][]Ref
}

func newTestRelationGraphReader() *testRelationGraphReader {
	return &testRelationGraphReader{
		schemas: map[string]Schema{
			"project": {Kind: "project", Title: "Project", Plural: "Projects", Icon: "◈"},
			"task": {
				Kind: "task", Title: "Task", Plural: "Tasks", Icon: "☐",
				Parent: "project",
				Fields: []Field{
					{Name: "title", Label: "Title", Kind: FieldText},
					{Name: "project", Label: "Project", Kind: FieldRef, RefKind: "project"},
					{Name: "workStatus", Label: "Status", Kind: FieldChoice, Choices: []ChoiceOption{
						{Value: "in_progress", Label: "In Progress", Tone: "info"},
						{Value: "done", Label: "Done", Tone: "success"},
					}},
				},
			},
			"lane": {
				Kind: "lane", Title: "Lane", Plural: "Lanes", Icon: "⎇",
				Parent: "task",
				Fields: []Field{
					{Name: "title", Label: "Title", Kind: FieldText},
					{Name: "task", Label: "Task", Kind: FieldRef, RefKind: "task"},
					{Name: "pane", Label: "Pane", Kind: FieldRef, RefKind: "pane"},
					{Name: "laneStatus", Label: "Status", Kind: FieldChoice, Choices: []ChoiceOption{
						{Value: "running", Label: "Running", Tone: "success"},
					}},
				},
			},
			"pane": {
				Kind: "pane", Title: "Pane", Plural: "Panes", Icon: "▣",
				Fields: []Field{
					{Name: "title", Label: "Title", Kind: FieldText},
					{Name: "lane", Label: "Lane", Kind: FieldRef, RefKind: "lane"},
				},
			},
			"turn": {
				Kind: "turn", Title: "Turn", Plural: "Turns", Icon: "▸",
				Parent: "pane",
				Fields: []Field{
					{Name: "title", Label: "Title", Kind: FieldText},
					{Name: "pane", Label: "Pane", Kind: FieldRef, RefKind: "pane"},
				},
			},
			"document": {Kind: "document", Title: "Document", Plural: "Documents", Icon: "▤"},
			"note":     {Kind: "note", Title: "Note", Plural: "Notes", Icon: "✎"},
			"pr":       {Kind: "pr", Title: "Pull Request", Plural: "Pull Requests", Icon: "⑂"},
		},
		records: map[Ref]Record{},
		rels:    map[Ref][]RelativeRelation{},
		related: map[Ref]map[string][]Ref{},
	}
}

func (r *testRelationGraphReader) add(kind, id string, raw Map) Record {
	ref := Ref{Kind: kind, ID: id}
	rec := NewRecord(ref, r.schemas[kind], raw, r, nil)
	r.records[ref] = rec
	return rec
}

func (r *testRelationGraphReader) link(from Ref, hop string, to ...Ref) {
	if r.related[from] == nil {
		r.related[from] = map[string][]Ref{}
	}
	r.related[from][hop] = append(r.related[from][hop], to...)
}

func (r *testRelationGraphReader) addRel(from Ref, rel RelativeRelation) {
	r.rels[from] = append(r.rels[from], rel)
}

func (r *testRelationGraphReader) Load(ref Ref) (Record, error) {
	rec, ok := r.records[ref]
	if !ok {
		return Record{}, fmt.Errorf("not found: %s", ref)
	}
	return rec, nil
}

func (r *testRelationGraphReader) Query(spec QuerySpec) (RecordSet, error) {
	if spec.Kind == "noun" {
		var nouns []Record
		for kind := range r.schemas {
			nouns = append(nouns, NewRecord(Ref{Kind: "noun", ID: kind}, Schema{}, Map{"kind": kind, "name": kind}, r, nil))
		}
		return NewRecordSet(nouns, r), nil
	}
	return NewRecordSet(nil, r), nil
}

func (r *testRelationGraphReader) Related(from Ref, targetKind string) ([]Record, error) {
	refs := r.related[from][targetKind]
	out := make([]Record, 0, len(refs))
	for _, ref := range refs {
		if rec, ok := r.records[ref]; ok {
			out = append(out, rec)
		}
	}
	return out, nil
}

func (r *testRelationGraphReader) Relations(from Ref) ([]RelativeRelation, error) {
	return slices.Clone(r.rels[from]), nil
}

func (r *testRelationGraphReader) Schema(kind string) (Schema, bool) {
	s, ok := r.schemas[kind]
	return s, ok
}

func (r *testRelationGraphReader) Rev() int64 { return 1 }

func TestBuildRelationGraphSpineDepthAndBounceBack(t *testing.T) {
	g := newTestRelationGraphReader()
	proj := g.add("project", "proj-1", Map{"title": "Matomeru Core"})
	task := g.add("task", "task-1", Map{"title": "Mermaid Graph", "project": proj.Ref(), "workStatus": "in_progress"})
	lane := g.add("lane", "lane-1", Map{"title": "UI Renderer", "task": task.Ref(), "laneStatus": "running"})
	pane := g.add("pane", "pane-1", Map{"title": "Worker Pane", "lane": lane.Ref()})
	turn := g.add("turn", "turn-1", Map{"title": "Fix layout lag", "pane": pane.Ref()})

	// Add reverse single-target link from pane back to turn to verify bounce-back skipping.
	g.link(pane.Ref(), "turn", turn.Ref())
	g.link(lane.Ref(), "pane", pane.Ref())

	// Default depth (0 -> 2): Turn -> Pane -> Lane (with HasHidden=true on Lane because Task is at hop 3).
	graph := turn.BuildRelationGraph(0, nil, nil)
	if graph.MaxDepth != 2 {
		t.Fatalf("MaxDepth = %d, want 2", graph.MaxDepth)
	}
	if graph.Origin != turn.Ref() || graph.OriginTitle != "Fix layout lag" {
		t.Fatalf("Origin = %v (%q), want turn:turn-1 (Fix layout lag)", graph.Origin, graph.OriginTitle)
	}
	paneNode, ok := graph.FindNode("root/pane")
	if !ok || paneNode.Kind != RelationEdgeHasOne || paneNode.Title != "Worker Pane" || paneNode.Hop != 1 {
		t.Fatalf("pane node = %+v, ok=%v", paneNode, ok)
	}
	// Immediate bounce-back to turn must be skipped.
	if _, bounced := graph.FindNode("root/pane/turn"); bounced {
		t.Fatalf("expected immediate single-target parent bounce-back root/pane/turn to be skipped")
	}
	laneNode, ok := graph.FindNode("root/pane/lane")
	if !ok || laneNode.Kind != RelationEdgeHasOne || laneNode.Title != "UI Renderer" || laneNode.Hop != 2 {
		t.Fatalf("lane node = %+v, ok=%v", laneNode, ok)
	}
	if !laneNode.HasHidden {
		t.Fatalf("expected laneNode.HasHidden = true at maxDepth=2")
	}
	if len(laneNode.Children) != 0 {
		t.Fatalf("expected no children past maxDepth=2, got %d", len(laneNode.Children))
	}

	// Depth clamped to max 4 expands full spine Turn -> Pane -> Lane -> Task -> Project.
	deep := turn.BuildRelationGraph(99, nil, nil)
	if deep.MaxDepth != 4 {
		t.Fatalf("clamped MaxDepth = %d, want 4", deep.MaxDepth)
	}
	projNode, ok := deep.FindNode("root/pane/lane/task/project")
	if !ok || projNode.Title != "Matomeru Core" || projNode.Hop != 4 {
		t.Fatalf("deep project node = %+v, ok=%v", projNode, ok)
	}

	// Traversal helpers: FlatOrder and ActivePath.
	order := deep.FlatOrder()
	wantOrder := []string{
		"root",
		"root/pane",
		"root/pane/lane",
		"root/pane/lane/task",
		"root/pane/lane/task/project",
	}
	if !slices.Equal(order, wantOrder) {
		t.Fatalf("FlatOrder = %v, want %v", order, wantOrder)
	}
	active := deep.ActivePath("root/pane/lane/task")
	for _, want := range []string{"root", "root/pane", "root/pane/lane", "root/pane/lane/task"} {
		if !active[want] {
			t.Errorf("ActivePath missing %q", want)
		}
	}
	if active["root/pane/lane/task/project"] {
		t.Errorf("ActivePath unexpectedly included descendant project")
	}
}

func TestBuildRelationGraphBFSOnceAndHasManyPinning(t *testing.T) {
	g := newTestRelationGraphReader()
	proj := g.add("project", "p1", Map{"title": "O-Family"})
	task := g.add("task", "t1", Map{"title": "Rich UI Overhaul", "project": proj.Ref()})
	lane1 := g.add("lane", "l1", Map{"title": "W1 Structured Forms", "task": task.Ref()})
	lane2 := g.add("lane", "l2", Map{"title": "W2 Mermaid Graph", "task": task.Ref()})
	lane3 := g.add("lane", "l3", Map{"title": "W3 Noun Cards", "task": task.Ref()})
	pr := g.add("pr", "pr2", Map{"title": "PR #42 Mermaid Renderer"})
	doc := g.add("document", "d1", Map{"title": "Architecture Dossier"})
	note := g.add("note", "n1", Map{"title": "Design Notes"})

	// Task has 1 project (spine), 1 doc, 1 note, and 3 lanes (has-many).
	g.link(task.Ref(), "lane", lane1.Ref(), lane2.Ref(), lane3.Ref())
	g.link(task.Ref(), "document", doc.Ref())
	g.link(task.Ref(), "note", note.Ref())
	// Document (hop 1) links to note (hop 2), while note is also directly at hop 1.
	// Neither is on the spine (task -> project), so BFS expands note ONCE at its
	// shallowest hop (hop 1 under root/note -> pr) and does NOT re-expand it at
	// hop 2 under root/document/note.
	g.link(doc.Ref(), "note", note.Ref())
	g.link(note.Ref(), "pr", pr.Ref())
	// Lane2 links to PR.
	g.link(lane2.Ref(), "pr", pr.Ref())

	// Unpinned: lanes collapses into has-many (3).
	graph := task.BuildRelationGraph(3, nil, nil)
	lanesNode, ok := graph.FindNode("root/lane")
	if !ok {
		t.Fatalf("missing root/lane node")
	}
	if lanesNode.Kind != RelationEdgeHasMany {
		t.Fatalf("lanes kind = %q, want %q", lanesNode.Kind, RelationEdgeHasMany)
	}
	if len(lanesNode.Targets) != 3 {
		t.Fatalf("lanes targets = %d, want 3", len(lanesNode.Targets))
	}
	if len(lanesNode.Children) != 0 {
		t.Fatalf("unresolved has-many should not have children, got %d", len(lanesNode.Children))
	}

	// Note is at hop 1 (under root) and also reachable at hop 2 (under document).
	// BFS expands note once at hop 1 (root/note -> pr), and does NOT re-expand under root/document/note.
	noteAtHop1, ok := graph.FindNode("root/note")
	if !ok || len(noteAtHop1.Children) != 1 || noteAtHop1.Children[0].Ref != pr.Ref() {
		t.Fatalf("expected root/note to expand pr once at hop 1, got %+v", noteAtHop1)
	}
	if noteAtHop2, ok := graph.FindNode("root/document/note"); ok && len(noteAtHop2.Children) != 0 {
		t.Fatalf("expected diamond node root/document/note not to re-expand children, got %+v", noteAtHop2.Children)
	}

	// Pinning lane2 at "root/lane" turns it into RelationEdgePinned and expands its PR child.
	pinned := map[string]Ref{"root/lane": lane2.Ref()}
	pinnedGraph := task.BuildRelationGraph(3, pinned, nil)
	pinnedLane, ok := pinnedGraph.FindNode("root/lane")
	if !ok {
		t.Fatalf("missing pinned root/lane")
	}
	if pinnedLane.Kind != RelationEdgePinned {
		t.Fatalf("pinnedLane.Kind = %q, want %q", pinnedLane.Kind, RelationEdgePinned)
	}
	if pinnedLane.Ref != lane2.Ref() || pinnedLane.Title != "W2 Mermaid Graph" {
		t.Fatalf("pinnedLane = %+v", pinnedLane)
	}
	if len(pinnedLane.Children) != 1 || pinnedLane.Children[0].Ref != pr.Ref() {
		t.Fatalf("expected pinned lane to expand PR child, got %+v", pinnedLane.Children)
	}
}

func TestBuildRelationGraphAncestorCycleDetection(t *testing.T) {
	g := newTestRelationGraphReader()
	a := g.add("task", "a", Map{"title": "Alpha Task"})
	b := g.add("task", "b", Map{"title": "Beta Task"})
	c := g.add("task", "c", Map{"title": "Gamma Task"})

	// 3-node cycle: A -> B -> C -> A.
	g.addRel(a.Ref(), RelativeRelation{Direction: "outgoing", Kind: "blocks", Target: b.Ref()})
	g.addRel(b.Ref(), RelativeRelation{Direction: "outgoing", Kind: "blocks", Target: c.Ref()})
	g.addRel(c.Ref(), RelativeRelation{Direction: "outgoing", Kind: "blocks", Target: a.Ref()})

	graph := a.BuildRelationGraph(4, nil, nil)
	cycleNode, ok := graph.FindNode("root/blocks/blocks/blocks")
	if !ok {
		t.Fatalf("expected cycle node at root/blocks/blocks/blocks, flat=%v", graph.FlatOrder())
	}
	if cycleNode.Kind != RelationEdgeCycle {
		t.Fatalf("cycleNode.Kind = %q, want %q", cycleNode.Kind, RelationEdgeCycle)
	}
	if cycleNode.Ref != a.Ref() || cycleNode.Title != "Alpha Task" {
		t.Fatalf("cycleNode = %+v, want Alpha Task", cycleNode)
	}
	if len(cycleNode.Children) != 0 {
		t.Fatalf("cycle node must not expand further, got %d children", len(cycleNode.Children))
	}
}

func TestBuildRelationGraphFocusRelationsPriorityPreservesAllEdges(t *testing.T) {
	g := newTestRelationGraphReader()
	proj := g.add("project", "p1", Map{"title": "Hub"})
	task := g.add("task", "t1", Map{"title": "Build Graph", "project": proj.Ref()})
	doc := g.add("document", "d1", Map{"title": "Spec Doc"})
	note := g.add("note", "n1", Map{"title": "Scratch Note"})
	pr := g.add("pr", "pr1", Map{"title": "PR #101"})

	g.link(task.Ref(), "document", doc.Ref())
	g.link(task.Ref(), "note", note.Ref())
	g.link(task.Ref(), "pr", pr.Ref())

	focus := []string{"note", "document"}
	graph := task.BuildRelationGraph(2, nil, focus)
	if len(graph.Nodes) != 1 {
		t.Fatalf("expected 1 root node, got %d", len(graph.Nodes))
	}
	children := graph.Nodes[0].Children
	gotEdges := make([]string, len(children))
	for i, c := range children {
		gotEdges[i] = c.EdgeName
	}
	// focusRelations ("note", "document") must come first in declared order,
	// AND remaining relations ("project", "pr") must NOT be dropped (Law 1).
	if len(gotEdges) != 4 {
		t.Fatalf("expected all 4 relations preserved, got %v", gotEdges)
	}
	if gotEdges[0] != "note" || gotEdges[1] != "document" {
		t.Fatalf("expected focusRelations first [note, document], got %v", gotEdges)
	}
	if !slices.Contains(gotEdges, "project") || !slices.Contains(gotEdges, "pr") {
		t.Fatalf("remaining relations dropped: %v", gotEdges)
	}
}

func TestRelationGraphToMermaidDeterministicAndValid(t *testing.T) {
	g := newTestRelationGraphReader()
	proj := g.add("project", "p-1", Map{"title": `Core "Engine"`})
	task := g.add("task", "t-1", Map{"title": "Build Relation Graph", "project": proj.Ref()})
	l1 := g.add("lane", "l-1", Map{"title": "Lane One"})
	l2 := g.add("lane", "l-2", Map{"title": "Lane Two"})
	g.link(task.Ref(), "lane", l1.Ref(), l2.Ref())

	graph := task.BuildRelationGraph(2, nil, []string{"project", "lane"})
	first := graph.ToMermaid()
	second := graph.ToMermaid()
	if first != second {
		t.Fatalf("ToMermaid is non-deterministic:\n%s\nvs\n%s", first, second)
	}
	if !strings.HasPrefix(first, "flowchart LR\n") {
		t.Fatalf("expected flowchart LR header, got:\n%s", first)
	}
	for _, want := range []string{
		`task_t_1["Task: Build Relation Graph"]`,
		`project_p_1["Project: Core 'Engine'"]`,
		`many_root_lane(["lane (2)"])`,
		`task_t_1 -->|"project"| project_p_1`,
		`task_t_1 -->|"lane (2)"| many_root_lane`,
	} {
		if !strings.Contains(first, want) {
			t.Errorf("ToMermaid missing %q in:\n%s", want, first)
		}
	}
	// Must never expose raw IDs as display labels or hex colors.
	if strings.Contains(first, "#") {
		t.Errorf("ToMermaid must not contain hex color literals:\n%s", first)
	}
}

func TestBuildRelationGraphNilReaderUsesFieldRefsWithoutRawIDs(t *testing.T) {
	schema := Schema{
		Kind: "lane", Title: "Lane",
		Fields: []Field{
			{Name: "title", Kind: FieldText},
			{Name: "task", Kind: FieldRef, RefKind: "task"},
		},
	}
	rec := NewRecord(Ref{Kind: "lane", ID: "l9"}, schema, Map{
		"title": "Offline Lane",
		"task":  Ref{Kind: "task", ID: "t99"},
	}, nil, nil)

	graph := rec.BuildRelationGraph(2, nil, nil)
	child, ok := graph.FindNode("root/task")
	if !ok {
		t.Fatalf("expected FieldRef child root/task with nil reader")
	}
	if child.Title == "task:t99" || child.Title == "t99" || child.Title == "" {
		t.Fatalf("expected human fallback title instead of raw ID, got %q", child.Title)
	}
}
