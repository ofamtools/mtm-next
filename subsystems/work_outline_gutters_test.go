package subsystems_test

import (
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestWorkOutlineAgentGutters(t *testing.T) {
	host := &paneHost{panes: map[string]bool{}}
	proto := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil, subsystems.WithPaneHost(host))
	records := proto.Records()
	profile := mustCreate(t, records, "agent.profile", values.Map{"name": "Inherited profile"})
	activeProfile := mustCreate(t, records, "agent.profile", values.Map{"name": "Sol"})
	root := mustCreate(t, records, "task", values.Map{"title": "Root", "defaultAgentProfile": profile.Ref()})
	child := mustCreate(t, records, "task", values.Map{"title": "A much longer title for a task at a different depth", "parent": root.Ref()})
	other := mustCreate(t, records, "task", values.Map{"title": "Other"})
	pane := mustCreate(t, records, "pane", values.Map{
		"title": "Live agent", "task": child.Ref(), "runStatus": "running", "harness": "codex",
		"agentProfile": activeProfile.Ref(),
	})
	host.panes[pane.Ref().ID] = true
	dead := mustCreate(t, records, "pane", values.Map{"title": "Exited agent", "task": root.Ref(), "runStatus": "running", "harness": "dead-agent"})
	host.panes[dead.Ref().ID] = false
	reply := mustCreate(t, records, "note", values.Map{"title": "Agent reply", "task": child.Ref(), "authorKind": "agent"})
	linkedReply := mustCreate(t, records, "note", values.Map{"title": "Linked agent reply", "authorKind": "agent"})
	if _, err := linkedReply.Relate("about", child.Ref()); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, records, "note", values.Map{"title": "Owner reply", "task": child.Ref(), "authorKind": "owner"})
	mustCreate(t, records, "note", values.Map{"title": "Read agent reply", "task": child.Ref(), "authorKind": "agent", "readAt": "2026-12-14T07:00:00Z"})
	direct := mustCreate(t, records, "decision", values.Map{"prompt": "Direct question", "task": child.Ref(), "pane": pane.Ref(), "status": "open"})
	linkedQuestion := mustCreate(t, records, "decision", values.Map{"prompt": "Pane question", "pane": pane.Ref(), "status": "open"})
	if _, err := linkedQuestion.Relate("about", child.Ref()); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, records, "decision", values.Map{"prompt": "Other task's question", "task": other.Ref(), "pane": pane.Ref(), "status": "open"})
	mustCreate(t, records, "decision", values.Map{"prompt": "Answered question", "task": child.Ref(), "status": "answered"})
	// The owner's own open question never adds to the needs-me gutter.
	mustCreate(t, records, "question", values.Map{"prompt": "Owner question", "task": child.Ref(), "pane": pane.Ref(), "status": "open"})

	screen := openWork(t, proto, nil)
	check := func(record values.Record, expected ...string) {
		t.Helper()
		rows := workOutlineGutters(t, proto, screen)
		gutters, found := rows[record.Title()]
		if !found {
			t.Fatalf("outline row %q missing from %v", record.Title(), rows)
		}
		if len(gutters) != 20 {
			t.Fatalf("%s has %d gutter cells, want 20", record.Title(), len(gutters))
		}
		for i, col := range [][2]int{{0, 1}, {2, 5}, {6, 9}, {10, 20}} {
			var label strings.Builder
			for _, cell := range gutters[col[0]:col[1]] {
				label.WriteString(cell.Glyph)
			}
			if got := label.String(); got != expected[i] {
				t.Errorf("%s column %d = %q, want %q", record.Title(), i, got, expected[i])
			}
		}
	}
	check(root, "", "", "", "Inherited…")
	check(child, "▶", "↩2", "?2", "Sol")
	check(other, "", "", "?1", "")
	if got := workOutlineGutters(t, proto, screen)[child.Title()][0].Tone; got != "state.working" {
		t.Errorf("live tone = %q, want state.working", got)
	}

	mustSet(t, reply, "readAt", "2026-12-14T07:00:00Z")
	mustSet(t, direct, "status", "answered")
	var err error
	screen, _, _, err = proto.Step(screen, values.PaneLivenessEvent{
		At: time.Now(), Running: map[string]bool{pane.Ref().ID: false},
	}, values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 100, Height: 30}})
	if err != nil {
		t.Fatal(err)
	}
	check(child, "", "↩1", "?1", "Inherited…")

	setWorkSetting(t, proto, "work.outlineAgentStatus", false)
	screen = openWork(t, proto, nil)
	for title, cells := range workOutlineGutters(t, proto, screen) {
		if len(cells) != 0 {
			t.Errorf("opt-out row %q still has cells %v", title, cells)
		}
	}
}

func TestOutlineAndModalOutlineRowGuttersParity(t *testing.T) {
	host := &paneHost{panes: map[string]bool{}}
	proto := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil, subsystems.WithPaneHost(host))
	records := proto.Records()
	profile := mustCreate(t, records, "agent.profile", values.Map{"name": "Inherited"})
	activeProfile := mustCreate(t, records, "agent.profile", values.Map{"name": "Sol"})
	root := mustCreate(t, records, "task", values.Map{"title": "Root", "defaultAgentProfile": profile.Ref()})
	child := mustCreate(t, records, "task", values.Map{"title": "Child", "parent": root.Ref()})
	pane := mustCreate(t, records, "pane", values.Map{
		"title": "Live agent", "task": child.Ref(), "runStatus": "running", "agentProfile": activeProfile.Ref(),
	})
	host.panes[pane.Ref().ID] = true
	mustCreate(t, records, "note", values.Map{"title": "Agent reply", "task": child.Ref(), "authorKind": "agent"})
	mustCreate(t, records, "decision", values.Map{"prompt": "Open question", "task": child.Ref(), "status": "open"})

	openView := func(view string) values.Screen {
		t.Helper()
		page, err := proto.UI().Open(values.Route{View: view})
		if err != nil {
			t.Fatal(err)
		}
		target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 100, Height: 30}}
		screen, _, _, err := proto.Step(proto.UI().Mount(page), values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		return screen
	}
	assertCols := func(view string, screen values.Screen, title string, expected ...string) {
		t.Helper()
		gutters := workOutlineGutters(t, proto, screen)[title]
		if len(gutters) != 20 {
			t.Fatalf("%s %q has %d gutter cells, want 20", view, title, len(gutters))
		}
		for i, col := range [][2]int{{0, 1}, {2, 5}, {6, 9}, {10, 20}} {
			var label strings.Builder
			for _, cell := range gutters[col[0]:col[1]] {
				label.WriteString(cell.Glyph)
			}
			if got := label.String(); got != expected[i] {
				t.Errorf("%s %q column %d = %q, want %q", view, title, i, got, expected[i])
			}
		}
	}

	for _, view := range []string{"outline", "modal_outline"} {
		screen := openView(view)
		assertCols(view, screen, "Root", "", "", "", "Inherited")
		assertCols(view, screen, "Child", "▶", "↩1", "?1", "Sol")
	}

	setWorkSetting(t, proto, "work.outlineAgentStatus", false)
	for _, view := range []string{"outline", "modal_outline"} {
		screen := openView(view)
		for title, cells := range workOutlineGutters(t, proto, screen) {
			if len(cells) != 0 {
				t.Errorf("%s opt-out row %q still has cells %v", view, title, cells)
			}
		}
	}
}

type workGutterCell struct {
	Glyph string
	Tone  string
}

func workOutlineGutters(t *testing.T, proto *subsystems.Prototype, screen values.Screen) map[string][]workGutterCell {
	t.Helper()
	type row struct {
		Label    string
		Gutters  []workGutterCell
		Children []row
	}
	id := values.LayerNodePrefix(screen.Top().Z()) + workRegion(t, screen, "tasks").ID() + "/view"
	projection := proto.UI().Project(screen)
	for _, node := range projection.Nodes() {
		if node.Kind != "tree" || node.ID != id {
			continue
		}
		rows := decodeFeatureProjection[[]row](t, node.Props["nodes"])
		result := make(map[string][]workGutterCell)
		var collect func([]row)
		collect = func(rows []row) {
			for _, row := range rows {
				result[row.Label] = row.Gutters
				collect(row.Children)
			}
		}
		collect(rows)
		return result
	}
	t.Fatalf("work task tree %q was not projected, warnings: %v", id, projection.Warnings())
	return nil
}
