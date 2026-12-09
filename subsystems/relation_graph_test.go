package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func graphPageText(t *testing.T, p *subsystems.Prototype, screen values.Screen) string {
	t.Helper()
	tree := p.UI().Project(screen)
	if warnings := tree.Warnings(); len(warnings) != 0 {
		t.Fatalf("projection warnings: %v", warnings)
	}
	frame, err := p.Rendering().Paint(tree, values.RenderTarget{
		Surface: values.SurfaceTerminal,
		Size:    values.Size{Width: 140, Height: 45},
	})
	if err != nil {
		t.Fatal(err)
	}
	return rendering.StripEscapes(frame.String())
}

func graphRegion(t *testing.T, screen values.Screen) values.Region {
	t.Helper()
	r, ok := screen.Top().Page().FocusedRegion()
	if !ok {
		t.Fatal("no focused region")
	}
	return r
}

func seedRelationGraphFixture(t *testing.T) (*subsystems.Prototype, values.Record, values.Record, values.Record, []values.Record) {
	t.Helper()
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Ship Graph Walker"})
	lane := mustCreate(t, p.Records(), "lane", values.Map{"title": "Mermaid Lane", "task": task.Ref(), "laneStatus": "running"})
	pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Worker Pane"})
	if _, err := lane.Relate("claim", pane.Ref()); err != nil {
		t.Fatal(err)
	}
	var notes []values.Record
	for _, title := range []string{"Design Sketch Note", "Benchmark Findings Note", "Edge Cases Note"} {
		note := mustCreate(t, p.Records(), "note", values.Map{"title": title})
		if _, err := note.Relate("about", task.Ref()); err != nil {
			t.Fatal(err)
		}
		notes = append(notes, note)
	}
	return p, task, lane, pane, notes
}

func TestRelationGraphShortcutAndOptOut(t *testing.T) {
	p, task, _, _, _ := seedRelationGraphFixture(t)
	page, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)

	// Press g G to open the Relation Graph for the selected task.
	opened := listKeys(t, p, screen, "g", "G")
	if opened.ActiveRoute().View != "relation_graph" {
		t.Fatalf("g G route = %+v, want relation_graph", opened.ActiveRoute())
	}
	if opened.ActiveRoute().Ref == nil || *opened.ActiveRoute().Ref != task.Ref() {
		t.Fatalf("g G ref = %v, want %s", opened.ActiveRoute().Ref, task.Ref())
	}

	// Opt-out via setting:show.relationGraph = false disables the g G shortcut.
	setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: "show.relationGraph"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setting.Set("value", false); err != nil {
		t.Fatal(err)
	}
	blocked := listKeys(t, p, screen, "g", "G")
	if blocked.ActiveRoute().View == "relation_graph" {
		t.Fatalf("show.relationGraph=false still opened relation_graph")
	}
}

func TestRelationGraphInteractiveWalkDepthJumpBackAndHasManyPick(t *testing.T) {
	p, task, lane, pane, notes := seedRelationGraphFixture(t)
	page, err := p.UI().Open(values.Route{View: "relation_graph", Ref: &[]values.Ref{task.Ref()}[0]})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)

	// 1. Verify initial render has Mermaid box drawing, human labels, zero raw IDs in graph view, and Hop 2/4 header.
	text := graphPageText(t, p, screen)
	for _, want := range []string{"Ship Graph Walker", "Mermaid Lane", "Worker Pane", "Hop 2/4", "╭", "▶"} {
		if !strings.Contains(text, want) {
			t.Fatalf("initial relation_graph frame missing %q:\n%s", want, text)
		}
	}
	var graphViewText strings.Builder
	for _, n := range p.UI().Project(screen).Nodes() {
		if strings.Contains(n.ID, "/graph/view") {
			if s, ok := n.Props["text"].(string); ok {
				graphViewText.WriteString(s)
				graphViewText.WriteByte('\n')
			}
		}
	}
	for _, rawID := range []string{task.Ref().ID, lane.Ref().ID, pane.Ref().ID} {
		if strings.Contains(graphViewText.String(), rawID) {
			t.Fatalf("relation_graph view leaked raw ID %q:\n%s", rawID, graphViewText.String())
		}
	}

	// 2. Step right (l) into first child (lane), verify focused path and right-hand details follower.
	screen = listKeys(t, p, screen, "l")
	r := graphRegion(t, screen)
	if r.GraphFocusedPath() == "root" {
		t.Fatalf("expected l to step into child node, still at %q", r.GraphFocusedPath())
	}
	followed, ok := screen.Top().Page().FollowedRecord(screen.Top().Page().Regions()[1])
	if !ok || followed.Ref() != lane.Ref() {
		t.Fatalf("details follower = %v (ok=%v), want %s", followed.Ref(), ok, lane.Ref())
	}

	// 3. Adjust hop depth with + / - (clamped 1..4).
	screen = listKeys(t, p, screen, "+")
	if got := graphRegion(t, screen).GraphMaxDepth(); got != 3 {
		t.Fatalf("depth after + = %d, want 3", got)
	}
	screen = listKeys(t, p, screen, "+", "+")
	if got := graphRegion(t, screen).GraphMaxDepth(); got != 4 {
		t.Fatalf("depth clamped max = %d, want 4", got)
	}
	screen = listKeys(t, p, screen, "-", "-", "-", "-")
	if got := graphRegion(t, screen).GraphMaxDepth(); got != 1 {
		t.Fatalf("depth clamped min = %d, want 1", got)
	}
	screen = listKeys(t, p, screen, "+")
	if got := graphRegion(t, screen).GraphMaxDepth(); got != 2 {
		t.Fatalf("depth restored = %d, want 2", got)
	}

	// 4. Step down (j) to has-many notes branch and press Enter to open searchable picker, then pick one to pin!
	screen = listKeys(t, p, screen, "j")
	g, ok := graphRegion(t, screen).BuildRegionRelationGraph()
	if !ok {
		t.Fatal("failed to build region relation graph")
	}
	focusedNode, ok := g.FindNode(graphRegion(t, screen).GraphFocusedPath())
	if !ok || focusedNode.Kind != values.RelationEdgeHasMany {
		t.Fatalf("expected has-many node after j, got %+v", focusedNode)
	}
	hasManyPath := focusedNode.PathKey

	pickerScreen := listKeys(t, p, screen, "enter")
	if pickerScreen.Top().Z() != 1 {
		t.Fatalf("expected searchable has-many picker overlay at Z=1, got Z=%d", pickerScreen.Top().Z())
	}
	// Filter inside the picker to pick "Benchmark Findings Note".
	pickerScreen = listKeys(t, p, pickerScreen, "/")
	pickerScreen = prototypeKey(t, p, pickerScreen, "paste", "Benchmark")
	pinnedScreen := listKeys(t, p, pickerScreen, "enter", "enter")
	if pinnedScreen.Top().Z() != 0 {
		t.Fatalf("expected picker to close after picking, still at Z=%d", pinnedScreen.Top().Z())
	}
	pinned := graphRegion(t, pinnedScreen).GraphPinned()
	if pinned[hasManyPath] != notes[1].Ref() {
		t.Fatalf("pinned[%s] = %v, want %s", hasManyPath, pinned[hasManyPath], notes[1].Ref())
	}

	// Unpin with u returns branch to has-many.
	unpinnedScreen := listKeys(t, p, pinnedScreen, "u")
	if len(graphRegion(t, unpinnedScreen).GraphPinned()) != 0 {
		t.Fatalf("expected u to unpin branch, got %+v", graphRegion(t, unpinnedScreen).GraphPinned())
	}

	// 5. Step up (k) back to has-one lane, press Enter to jump to lane as new origin, then Backspace to return!
	screen = listKeys(t, p, unpinnedScreen, "k")
	jumped := listKeys(t, p, screen, "enter")
	rJumped := graphRegion(t, jumped)
	if rJumped.GraphHistoryCount() != 1 {
		t.Fatalf("history count after jump = %d, want 1", rJumped.GraphHistoryCount())
	}
	originRec, _ := rJumped.Nav().Selected()
	if originRec.Ref() != lane.Ref() {
		t.Fatalf("new origin after Enter = %s, want %s", originRec.Ref(), lane.Ref())
	}
	jumpedText := graphPageText(t, p, jumped)
	if !strings.Contains(jumpedText, "↩ 1") {
		t.Fatalf("jumped header missing history badge ↩ 1:\n%s", jumpedText)
	}

	// Backspace pops history stack back to task.
	returned := listKeys(t, p, jumped, "backspace")
	rRet := graphRegion(t, returned)
	if rRet.GraphHistoryCount() != 0 {
		t.Fatalf("history count after backspace = %d, want 0", rRet.GraphHistoryCount())
	}
	retOrigin, _ := rRet.Nav().Selected()
	if retOrigin.Ref() != task.Ref() {
		t.Fatalf("origin after backspace = %s, want %s", retOrigin.Ref(), task.Ref())
	}

	// Step left (h) returns focus to origin ("root").
	atRoot := listKeys(t, p, returned, "h")
	if got := graphRegion(t, atRoot).GraphFocusedPath(); got != "root" {
		t.Fatalf("focusedPath after h = %q, want root", got)
	}
}

type relatedSpyReader struct {
	values.GraphReader
	relatedTargets []string
}

func (s *relatedSpyReader) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	s.relatedTargets = append(s.relatedTargets, targetKind)
	rows, err := s.GraphReader.Related(from, targetKind)
	for i := range rows {
		rows[i] = rows[i].WithReader(s)
	}
	return rows, err
}

func (s *relatedSpyReader) Load(ref values.Ref) (values.Record, error) {
	rec, err := s.GraphReader.Load(ref)
	return rec.WithReader(s), err
}

func (s *relatedSpyReader) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	if rl, ok := s.GraphReader.(interface {
		Relations(values.Ref) ([]values.RelativeRelation, error)
	}); ok {
		return rl.Relations(ref)
	}
	return nil, nil
}

func (s *relatedSpyReader) SchemaKinds() []string {
	if sk, ok := s.GraphReader.(interface{ SchemaKinds() []string }); ok {
		return sk.SchemaKinds()
	}
	return nil
}

func TestRelationGraphSchemaIndexedPerformance(t *testing.T) {
	p, task, _, _, _ := seedRelationGraphFixture(t)
	spy := &relatedSpyReader{GraphReader: p.Records().Reader()}
	loaded, err := spy.Load(task.Ref())
	if err != nil {
		t.Fatal(err)
	}
	graph := loaded.BuildRelationGraph(2, nil, nil)
	if len(graph.Nodes) == 0 || len(graph.Nodes[0].Children) == 0 {
		t.Fatalf("expected populated relation graph, got %+v", graph)
	}
	// Verify BuildRelationGraph did NOT blindly scan unrelated kinds that have no schema reference to task.
	for _, unrelated := range []string{"tag", "remote", "harness", "model", "branch", "repo"} {
		if slices.Contains(spy.relatedTargets, unrelated) {
			t.Errorf("BuildRelationGraph scanned unrelated kind %q (all scanned: %v)", unrelated, spy.relatedTargets)
		}
	}
}
