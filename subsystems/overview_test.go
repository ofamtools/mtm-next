package subsystems

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// overviewWorld is the conversation world plus a document and an older turn
// related to the newest turn, a second task, and a pipeline run with three
// of its seven stages stepped on the first task.
type overviewWorld struct {
	conversationWorld
	doc, plain, run values.Record
}

func newOverviewWorld(t *testing.T) overviewWorld {
	t.Helper()
	w := overviewWorld{conversationWorld: newConversationWorld(t)}
	w.doc = makeThreadRecord(t, w.proto, "document", values.Map{"title": "Retry spec", "body": "Back off on every retry.\nCap at a minute."})
	relate(t, w.doc, "related", w.turns[1].Ref())
	relate(t, w.turns[0], "related", w.turns[1].Ref())
	w.plain = makeThreadRecord(t, w.proto, data.KindTask, values.Map{"title": "Plain task"})
	w.run = makeThreadRecord(t, w.proto, "pipeline.run", values.Map{
		"title": "Retry run", "runStatus": "running",
		"stageSlugs": []any{"plan", "build", "test", "review", "merge"},
	})
	relate(t, w.run, "task", w.task.Ref())
	for _, step := range []values.Map{
		{"title": "plan", "stageSlug": "plan", "stepStatus": "passed", "attempt": 1},
		{"title": "build", "stageSlug": "build", "stepStatus": "running", "attempt": 1},
	} {
		step["run"] = w.run.Ref()
		makeThreadRecord(t, w.proto, "pipeline.step", step)
	}
	return w
}

func relate(t *testing.T, from values.Record, relation string, to values.Ref) {
	t.Helper()
	if _, err := from.Relate(relation, to); err != nil {
		t.Fatal(err)
	}
}

func (w overviewWorld) set(t *testing.T, key string, value any) {
	t.Helper()
	rec, err := w.proto.config.Load(values.Ref{Kind: "setting", ID: key})
	if err == nil {
		_, err = rec.Set("value", value)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func (w overviewWorld) openOverview(t *testing.T) *taskThreadUI {
	t.Helper()
	ui := w.open(t, values.Route{View: "overview"})
	ui.frame(t)
	return ui
}

// rowLine is the frame line that draws title, and the line above it.
func rowLine(t *testing.T, frame, title string) (string, string) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	for i, line := range lines {
		if (strings.Contains(line, "┃ ▌ "+title) || strings.Contains(line, "┃   "+title)) && i > 0 {
			return line, lines[i-1]
		}
	}
	t.Fatalf("no row %q in\n%s", title, frame)
	return "", ""
}

// strip is a frame line without its border and edge padding.
func strip(line string) string { return strings.TrimSpace(strings.Trim(line, "┃│ ")) }

func TestOverviewOpensNewestTurnsWithSchemaGlyphsAndNoTurnDots(t *testing.T) {
	w := newOverviewWorld(t)
	ui := w.openOverview(t)
	frame := ui.frame(t)

	main := ui.region(t, "main")
	if kind := ui.screen.Top().Page().Route().Params["kind"]; kind != "turn" {
		t.Fatalf("overview opened on %v rows, want turn", kind)
	}
	if first, _ := main.Nav().VisibleItems().At(0); first.Ref() != w.turns[1].Ref() {
		t.Fatalf("first row is %s, want the newest turn %s", first.Ref(), w.turns[1].Ref())
	}
	dots, _ := main.RowDots()
	if len(dots.Related) != 1 || dots.Related[0].Ref != w.doc.Ref() {
		t.Fatalf("the newest turn draws %+v, want only its document (never the related turn)", dots.Related)
	}
	glyph := dots.Related[0].Glyph
	if utf8.RuneCountInString(glyph) != 1 || dots.Related[0].Tone == "" {
		t.Fatalf("document dot %+v is not one toned cell", dots.Related[0])
	}
	line, _ := rowLine(t, frame, "Turn 2")
	if !strings.HasSuffix(strip(line), "  "+glyph) {
		t.Fatalf("the turn row does not end in its one document glyph %q:\n%s", glyph, line)
	}
	if !strings.Contains(frame, "[ ● Turns │ Tasks │ Lanes │ Projects │ Panes │ Runs ]  More ▾") {
		t.Fatalf("no segmented control with Turns active:\n%s", frame)
	}
}

func TestOverviewTaskSegmentDrawsPhaseLineOnlyForTasksWithAPipeline(t *testing.T) {
	w := newOverviewWorld(t)
	ui := w.openOverview(t)
	ui.keys(t, "2")
	frame := ui.frame(t)
	if !strings.Contains(frame, "[ Turns │ ● Tasks │") {
		t.Fatalf("2 did not switch the segment to Tasks in place:\n%s", frame)
	}

	_, above := rowLine(t, frame, "Retry task")
	phases := strip(above)
	if utf8.RuneCountInString(phases) != 5 || !strings.HasSuffix(phases, "○○○") {
		t.Fatalf("the piped task's phase line is %q, want five one-cell stages ending in three pending", phases)
	}
	_, above = rowLine(t, frame, "Plain task")
	if strings.ContainsAny(above, "○✓▶") || strip(above) == "" {
		t.Fatalf("the task without a pipeline has a phase line above it: %q", above)
	}
}

func TestOverviewDotFocusUpdatesThePinnedInspector(t *testing.T) {
	w := newOverviewWorld(t)
	for i := range 30 {
		makeThreadRecord(t, w.proto, data.KindTurn, values.Map{"title": fmt.Sprintf("Old turn %02d", i), "pane": w.pane.Ref()})
	}
	relate(t, w.doc, "related", w.turns[0].Ref())
	ui := w.openOverview(t)
	ui.keys(t, "G")
	if row, _ := ui.region(t, "main").Selected(); row.Ref() != w.turns[0].Ref() {
		t.Fatalf("G selected %s, want the oldest turn", row.Ref())
	}
	frame := ui.frame(t)
	height, _, _ := ui.region(t, "inspector").FitGeometry(42)
	if !strings.Contains(frame, "Turn  Turn 1") || height != 7 {
		t.Fatalf("after scrolling to the bottom the inspector (height %d) is not pinned on Turn 1:\n%s", height, frame)
	}

	ui.keys(t, "l")
	main := ui.region(t, "main")
	if focused, _ := main.Selected(); focused.Ref() != w.doc.Ref() {
		t.Fatalf("l focused %s, want the document dot", focused.Ref())
	}
	if _, index := main.DotFocus(); index != 1 {
		t.Fatalf("dot index %d after l, want 1", index)
	}
	frame = ui.frame(t)
	inspected, _ := ui.region(t, "inspector").Nav().Selected()
	if inspected.Ref() != w.doc.Ref() || !strings.Contains(frame, "Retry spec") || !strings.Contains(frame, "Back off on every retry.") {
		t.Fatalf("the inspector shows %s, want the focused document with its body:\n%s", inspected.Ref(), frame)
	}

	ui.keys(t, "h")
	if focused, _ := ui.region(t, "main").Selected(); focused.Ref() != w.turns[0].Ref() {
		t.Fatalf("h from the first dot focused %s, want the row", focused.Ref())
	}
	ui.keys(t, "l", "esc")
	if _, index := ui.region(t, "main").DotFocus(); index != 0 {
		t.Fatalf("esc left dot %d focused, want the row", index)
	}
}

func TestOverviewPromptFromTheRowOrADotReachesTheRowsPane(t *testing.T) {
	w := newOverviewWorld(t)
	w.ctrl.status[w.pane.Ref().ID] = PaneLiveInfo{Live: true, HookState: "idle"}
	ui := w.openOverview(t)

	rowDraft := ui.prompt(t)
	ui.keys(t, "l")
	if focused, _ := ui.region(t, "main").Selected(); focused.Ref() != w.doc.Ref() {
		t.Fatalf("l focused %s, want the document dot", focused.Ref())
	}
	ui.frame(t)
	dotDraft := ui.prompt(t)
	if rowDraft.Recipient() != w.turns[1].Ref() || dotDraft.Recipient() != rowDraft.Recipient() || dotDraft.RecipientLabel() != rowDraft.RecipientLabel() {
		t.Fatalf("row draft to %s (%q), dot draft to %s (%q); want both on the turn",
			rowDraft.Recipient(), rowDraft.RecipientLabel(), dotDraft.Recipient(), dotDraft.RecipientLabel())
	}
	if !strings.Contains(ui.frame(t), "To Retry pane on Turn 2") {
		t.Fatal("the prompt does not name the row's pane")
	}

	ui.keys(t, "i")
	ui.keys(t, strings.Split("from the dot", "")...)
	ui.keys(t, "enter", "ctrl+k", "h", "i")
	ui.keys(t, strings.Split("from the row", "")...)
	ui.keys(t, "enter")
	if len(w.ctrl.sends) != 2 {
		t.Fatalf("sent %+v, want two prompts", w.ctrl.sends)
	}
	for _, send := range w.ctrl.sends {
		if send.pane != w.pane.Ref().ID {
			t.Fatalf("a prompt went to pane %s, want the row's pane %s", send.pane, w.pane.Ref().ID)
		}
	}
}

// prompt is the overview prompt's input.
func (ui *taskThreadUI) prompt(t *testing.T) values.TextInput {
	t.Helper()
	input, ok := ui.region(t, "prompt").Input()
	if !ok {
		t.Fatal("the overview prompt has no input")
	}
	return input
}

func TestOverviewSettingsOptOut(t *testing.T) {
	t.Run("defaultKind", func(t *testing.T) {
		w := newOverviewWorld(t)
		w.set(t, "overview.defaultKind", "task")
		ui := w.openOverview(t)
		if first, _ := ui.region(t, "main").Nav().VisibleItems().At(0); first.Kind() != data.KindTask {
			t.Fatalf("overview.defaultKind=task opened on %s rows", first.Kind())
		}
	})
	t.Run("inspectorPosition", func(t *testing.T) {
		for _, position := range []string{"bottom", "top", "off"} {
			w := newOverviewWorld(t)
			w.set(t, "overview.inspectorPosition", position)
			ui := w.openOverview(t)
			top, bottom := ui.region(t, "inspector-top").Collapsed(), ui.region(t, "inspector").Collapsed()
			if top != (position != "top") || bottom != (position != "bottom") {
				t.Fatalf("inspectorPosition=%s: top collapsed %v, bottom collapsed %v", position, top, bottom)
			}
		}
	})
	t.Run("showPipelinePhases", func(t *testing.T) {
		w := newOverviewWorld(t)
		w.set(t, "overview.showPipelinePhases", false)
		ui := w.openOverview(t)
		ui.keys(t, "2")
		if _, above := rowLine(t, ui.frame(t), "Retry task"); strings.Contains(above, "○") {
			t.Fatalf("phases are off but the piped task still has %q above it", above)
		}
	})
	t.Run("promptBar", func(t *testing.T) {
		w := newOverviewWorld(t)
		w.set(t, "overview.promptBar", false)
		ui := w.openOverview(t)
		if !ui.region(t, "prompt").Collapsed() {
			t.Fatal("promptBar=false still shows the prompt")
		}
		ui.keys(t, "z", "i")
		ui.frame(t)
		if ui.region(t, "prompt").Collapsed() {
			t.Fatal("z i did not open the hidden prompt")
		}
	})
}

func TestOverviewOpensFromGOAndTheViewFlag(t *testing.T) {
	w := newOverviewWorld(t)
	ui := w.open(t, values.Route{View: "outline", Params: values.Map{"kind": "task"}})
	ui.frame(t)
	ui.keys(t, "g", "o")
	ui.frame(t)
	if route := ui.screen.ActiveRoute(); route.View != "overview" || route.Params["kind"] != "turn" {
		t.Fatalf("g o opened %+v, want overview on turns", route)
	}
	if route := w.proto.RouteForSpec("overview:task"); route.View != "overview" || route.Params["kind"] != "task" {
		t.Fatalf("--view overview:task resolved %+v", route)
	}
}

func TestOverviewKeepsLaneDotsVisibleBesideLongTitlesOnTurnsTasksAndPanes(t *testing.T) {
	w := newOverviewWorld(t)
	long := strings.Repeat("a long pane prompt title ", 5)[:120]
	lane := makeThreadRecord(t, w.proto, data.KindLane, values.Map{"title": "Retry lane", "laneStatus": "running", "task": w.task.Ref()})
	pane := makeThreadRecord(t, w.proto, data.KindPane, values.Map{"title": "Pane " + long, "task": w.task.Ref()})
	relate(t, lane, "claim", pane.Ref())
	turn := makeThreadRecord(t, w.proto, data.KindTurn, values.Map{"title": "Turn " + long, "pane": pane.Ref(), "lane": lane.Ref()})
	ui := w.openOverview(t)

	for _, segment := range []struct {
		key, title string
		row        values.Ref
	}{{"1", "Turn a long", turn.Ref()}, {"2", "Retry task", w.task.Ref()}, {"5", "Pane a long", pane.Ref()}} {
		ui.keys(t, segment.key)
		ui.frame(t)
		for range ui.region(t, "main").Nav().VisibleItems().Len() {
			if selected, _ := ui.region(t, "main").Selected(); selected.Ref() == segment.row {
				break
			}
			ui.keys(t, "j")
		}
		if selected, _ := ui.region(t, "main").Selected(); selected.Ref() != segment.row {
			t.Fatalf("segment %s: selected %s, want %s", segment.key, selected.Ref(), segment.row)
		}
		dots, _ := ui.region(t, "main").RowDots()
		index := slices.IndexFunc(dots.Related, func(d values.Dot) bool { return d.Ref == lane.Ref() })
		if index < 0 {
			t.Fatalf("segment %s: row %s draws %+v, want its lane", segment.key, segment.row, dots.Related)
		}
		line, _ := rowLine(t, ui.frame(t), segment.title)
		var glyphs string
		for _, dot := range dots.Related {
			glyphs += dot.Glyph
		}
		if !strings.HasSuffix(strip(line), "  "+glyphs) {
			t.Fatalf("segment %s: the row does not end in its dots %q:\n%s", segment.key, glyphs, line)
		}
	}
}
