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
		if len(gutters) != 21 {
			t.Fatalf("%s has %d gutter cells, want 21", record.Title(), len(gutters))
		}
		for i, col := range [][2]int{{0, 1}, {2, 6}, {7, 10}, {11, 21}} {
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
	check(child, "▶", "●↩4", "?2", "Sol")
	check(other, "", "", "?1", "")
	childGutters := workOutlineGutters(t, proto, screen)[child.Title()]
	if got := childGutters[0].Tone; got != "state.working" {
		t.Errorf("live tone = %q, want state.working", got)
	}
	if got := childGutters[2].Tone; got != "warning" {
		t.Errorf("unread dot tone = %q, want warning", got)
	}
	if got := childGutters[3].Tone; got != "accent" {
		t.Errorf("comment symbol tone = %q, want accent", got)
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
	check(child, "", "●↩4", "?1", "Inherited…")

	// Marking the remaining unread agent note read clears the ● dot while keeping total active count.
	mustSet(t, linkedReply, "readAt", "2026-12-14T07:05:00Z")
	check(child, "", "↩4", "?1", "Inherited…")

	// Opting out of the comment bubble alone drops column 1 while keeping other gutters.
	setWorkSetting(t, proto, "outline.commentBubble", false)
	screen = openWork(t, proto, nil)
	if got := len(workOutlineGutters(t, proto, screen)[child.Title()]); got != 16 {
		t.Fatalf("commentBubble=false gutter len = %d, want 16", got)
	}
	setWorkSetting(t, proto, "outline.commentBubble", true)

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
		if len(gutters) != 21 {
			t.Fatalf("%s %q has %d gutter cells, want 21", view, title, len(gutters))
		}
		for i, col := range [][2]int{{0, 1}, {2, 6}, {7, 10}, {11, 21}} {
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
		assertCols(view, screen, "Child", "▶", "●↩1", "?1", "Sol")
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

func TestWorkOutlineArtifactDotsAndOptOut(t *testing.T) {
	proto := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil)
	records := proto.Records()
	task := mustCreate(t, records, "task", values.Map{"title": "Build explorer"})
	mustCreate(t, records, "lane", values.Map{"title": "Done lane", "task": task.Ref(), "laneStatus": "done"})
	doc := mustCreate(t, records, "document", values.Map{"title": "Design spec"})
	if _, err := doc.Relate("context", task.Ref()); err != nil {
		t.Fatal(err)
	}
	link := mustCreate(t, records, "link", values.Map{"title": "Reference", "url": "https://example.com"})
	if _, err := link.Relate("context", task.Ref()); err != nil {
		t.Fatal(err)
	}

	screen := openWork(t, proto, nil)
	gutters := workOutlineGutters(t, proto, screen)[task.Title()]
	// 21 base cells + 1 spacer + 6 compact dots cells = 28 cells.
	if len(gutters) != 28 {
		t.Fatalf("gutter len with artifacts = %d, want 28", len(gutters))
	}
	var dots strings.Builder
	for _, cell := range gutters[22:28] {
		dots.WriteString(cell.Glyph)
	}
	if got := dots.String(); got != "✓◆•" {
		t.Fatalf("artifact dots = %q, want %q", got, "✓◆•")
	}

	// Opt-out work.outlineArtifactDots=false drops the compact dots column.
	setWorkSetting(t, proto, "work.outlineArtifactDots", false)
	screen = openWork(t, proto, nil)
	if got := len(workOutlineGutters(t, proto, screen)[task.Title()]); got != 0 {
		t.Fatalf("work.outlineArtifactDots=false with no other matches gutter len = %d, want 0", got)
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
