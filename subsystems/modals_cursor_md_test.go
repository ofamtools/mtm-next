package subsystems_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestModalsCursorChecklist(t *testing.T) {
	_, proto := openPrototypeStore(t)
	first := mustCreate(t, proto.Records(), "checklist", values.Map{"title": "First checklist"})
	second := mustCreate(t, proto.Records(), "checklist", values.Map{"title": "Second checklist"})
	firstItem := mustCreate(t, proto.Records(), "checklist_item", values.Map{"parent": first.Ref(), "title": "First item"})
	secondItem := mustCreate(t, proto.Records(), "checklist_item", values.Map{"parent": second.Ref(), "title": "Second item"})
	origin := mountPickerOrigin(t, proto)
	screen := listKeys(t, proto, origin, "g", "N")
	assertViewLayer(t, screen, "modal_checklist", 1)
	selected, _ := collectionRegion(t, screen).Selected()
	items := map[values.Ref]values.Record{first.Ref(): firstItem, second.Ref(): secondItem}
	for range 2 {
		assertFeatureModalIsolation(t, proto, screen)
		screen = listKeys(t, proto, screen, "enter")
		page, region := screen.Top().Page().FocusedLeaf()
		assertViewLayer(t, screen, "modal_checklist", 1)
		if page.Route().View != "checklist_items" || region.LocalMode() != "checklist-items" {
			t.Fatalf("expected checklist items focus: %s (%s)", page.Route().Key(), region.LocalMode())
		}
		item, ok := region.Selected()
		if !ok || item.Ref() != items[selected.Ref()].Ref() {
			t.Fatalf("focused %s, want item for %s", item.Ref(), selected.Ref())
		}
		screen = listKeys(t, proto, screen, "space")
		checked, _ := loadPrototypeRecord(t, proto, item.Ref()).Field("checked").AsBool()
		if !checked {
			t.Fatalf("checklist item %s did not toggle", item.Ref())
		}
		screen = listKeys(t, proto, screen, "space")
		checked, _ = loadPrototypeRecord(t, proto, item.Ref()).Field("checked").AsBool()
		if checked {
			t.Fatalf("checklist item %s did not toggle back", item.Ref())
		}
		screen = listKeys(t, proto, screen, "a")
		_, region = screen.Top().Page().FocusedLeaf()
		if _, ok := region.Input(); !ok {
			t.Fatal("add did not open the checklist item input")
		}
		screen = prototypeKey(t, proto, screen, "paste", "Added item")
		screen = listKeys(t, proto, screen, "enter")
		_, region = screen.Top().Page().FocusedLeaf()
		assertTitles(t, region.Nav(), item.Title(), "Added item")
		screen = listKeys(t, proto, screen, "G", "r", "ctrl+u")
		screen = prototypeKey(t, proto, screen, "paste", "Renamed item")
		screen = listKeys(t, proto, screen, "esc")
		_, region = screen.Top().Page().FocusedLeaf()
		assertTitles(t, region.Nav(), item.Title(), "Renamed item")
		if region, ok := screen.Top().Page().FocusedRegion(); !ok || region.Follows() == "" {
			t.Fatal("editing moved focus out of the checklist")
		}
		screen = listKeys(t, proto, screen, "alt+tab")
		if current, _ := collectionRegion(t, screen).Selected(); current.Ref() != selected.Ref() {
			t.Fatalf("focus did not return to the checklist rail: %s", current.Ref())
		}
		if items[selected.Ref()].Ref() == firstItem.Ref() {
			screen = listKeys(t, proto, screen, "j")
		} else {
			screen = listKeys(t, proto, screen, "k")
		}
		next, _ := collectionRegion(t, screen).Selected()
		if next.Ref().IsZero() || next.Ref() == selected.Ref() {
			t.Fatal("switching checklists did not change the selected record")
		}
		selected = next
	}
	target := mustCreate(t, proto.Records(), "task", values.Map{"title": "Check the linked task"})
	mustSet(t, items[selected.Ref()], "notes", "[Review task]("+target.Ref().String()+")")
	screen = listKeys(t, proto, screen, "enter", "g", "g", "g", "z")
	_, linked := screen.Top().Page().FocusedLeaf()
	if scope := linked.ScopeID(); scope != "links" {
		t.Fatalf("link scope = %q", scope)
	}
	screen = listKeys(t, proto, screen, "enter")
	if screen.Top().Z() != 2 || screen.ActiveRoute().Ref == nil || *screen.ActiveRoute().Ref != target.Ref() {
		t.Fatalf("link did not open over the checklist: %s", screen.FormatSummary())
	}
	screen = listKeys(t, proto, screen, "esc")
	assertViewLayer(t, screen, "modal_checklist", 1)
	assertRouteLayer(t, listKeys(t, proto, screen, "esc"), origin.ActiveRoute().Key(), 0)
}

func TestModalsCursorOutlineKeys(t *testing.T) {
	_, proto := openPrototypeStore(t)
	mustCreate(t, proto.Records(), "task", values.Map{"title": "First task", "order": 1})
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Second task", "order": 2})
	pane := mustCreate(t, proto.Records(), "pane", values.Map{"title": "Terminal pane"})
	terminal := openInlineOutline(t, proto, values.Route{
		View: "terminal", Ref: new(pane.Ref()),
	})
	terminal = listKeys(t, proto, terminal, "i")
	for _, origin := range []values.Screen{mountPickerOrigin(t, proto), terminal} {
		input := origin
		if origin.ActiveRoute().View == "terminal" {
			input = listKeys(t, proto, origin, "ctrl+a")
			_, term := input.Top().Page().FocusedLeaf()
			if term.LocalMode() != values.TerminalLeaderMode {
				t.Fatalf("expected terminal leader, got %s", term.LocalMode())
			}
		}
		if cmd, ok := proto.Actions().Evaluate(values.KeyEvent{Key: "T", Text: "T"}, input).Command(); !ok || cmd.Verb != "outline.openModal" {
			t.Fatalf("T from %s resolves to %s", origin.ActiveRoute().View, cmd.Verb)
		}
		screen := listKeys(t, proto, input, "T")
		assertViewLayer(t, screen, "modal_outline", 1)
		region := collectionRegion(t, screen)
		if region.ViewKey() != "tree" || region.LocalMode() != "outline" {
			t.Fatalf("outline overlay has %s view in %s mode", region.ViewKey(), region.LocalMode())
		}
		assertTitles(t, region.Nav(), "First task", "Second task")
		screen = listKeys(t, proto, screen, "j", "alt+tab")
		assertSelection(t, collectionRegion(t, screen).Nav(), "Second task")
		assertFeatureModalIsolation(t, proto, screen)
		assertRouteLayer(t, listKeys(t, proto, screen, "esc"), origin.ActiveRoute().Key(), 0)
	}
}

func TestModalsCursorOutlineScope(t *testing.T) {
	_, proto := openPrototypeStore(t)
	project := mustCreate(t, proto.Records(), "project", values.Map{"title": "Active project"})
	root := mustCreate(t, proto.Records(), "task", values.Map{"title": "Root", "project": project.Ref(), "order": 1})
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Child", "project": project.Ref(), "parent": root.Ref(), "order": 2})
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Unrelated", "order": 3})
	setSetting(t, proto, "app.activeProject", project.Ref().String())
	screen := listKeys(t, proto, mountPickerOrigin(t, proto), "T")
	assertViewLayer(t, screen, "modal_outline", 1)
	assertTitles(t, collectionRegion(t, screen).Nav(), "Root", "Child")
	screen = listKeys(t, proto, openInlineOutline(t, proto, root.Route("show")), "T")
	if ref := screen.ActiveRoute().Ref; ref == nil || *ref != root.Ref() {
		t.Fatalf("outline did not scope to the active task: %s", screen.FormatSummary())
	}
	assertTitles(t, collectionRegion(t, screen).Nav(), "Root", "Child")
}

func assertFeatureModalIsolation(t *testing.T, proto *subsystems.Prototype, modal values.Screen) {
	t.Helper()
	base := modal.Layers()[0].Page()
	baseRegion, _ := base.FocusedRegion()
	for _, keys := range [][]string{{"]"}, {"["}, {"g", "p"}, {"g", "N"}, {"g", "B"}, {"T"}, {"ctrl+q"}} {
		next := listKeys(t, proto, modal, keys...)
		assertRouteLayer(t, next, modal.ActiveRoute().Key(), 1)
		under := next.Layers()[0].Page()
		underRegion, _ := under.FocusedRegion()
		if under.Route().Key() != base.Route().Key() || under.FocusID() != base.FocusID() ||
			underRegion.Nav().Window() != baseRegion.Nav().Window() || !slices.Equal(topViews(modal), topViews(next)) {
			t.Fatalf("%q changed base route/focus/window/tabs from %s %s %+v %v to %s %s %+v %v", keys, base.Route().Key(), base.FocusID(), baseRegion.Nav().Window(), topViews(modal), under.Route().Key(), under.FocusID(), underRegion.Nav().Window(), topViews(next))
		}
	}
}

func TestModalsCursorMarkdownAndOptOuts(t *testing.T) {
	_, proto := openPrototypeStore(t)
	setOutlineEditPosition(t, proto, "in-place")
	raw := "**Bold** *em* `code` [label](https://example.com) ~~old~~ 百"
	rec := mustCreate(t, proto.Records(), "task", values.Map{"title": raw})
	mount := func() values.Screen { return openInlineOutline(t, proto, proto.TasksRoute()) }
	screen := mount()
	row := featureTreeRow(t, proto, screen)
	assertFeatureMarkdown(t, row.LabelRuns)
	show := openInlineOutline(t, proto, rec.Route("show"))
	foundShow := false
	for _, node := range proto.UI().Project(show).Nodes() {
		if !strings.HasSuffix(node.ID, "/title/value") {
			continue
		}
		assertFeatureMarkdown(t, decodeFeatureProjection[[]featureRun](t, node.Props["runs"]))
		foundShow = true
	}
	if !foundShow {
		t.Fatal("Show title cell was not projected")
	}
	screen = listKeys(t, proto, screen, "i")
	assertOutlineInput(t, screen, raw)
	if row := featureTreeRow(t, proto, screen); row.Label != raw+"▌" || len(row.LabelRuns) != 0 {
		t.Fatalf("end-of-line draft = %+v", row)
	}
	var lineAtCursor string
	for i := len([]rune(raw)) - 1; i >= 0; i-- {
		next, frame, _, err := proto.Step(screen, values.KeyEvent{Key: "left"}, values.RenderTarget{
			Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 20},
		})
		if err != nil {
			t.Fatal(err)
		}
		screen = next
		line := ""
		for _, painted := range strings.Split(frame.String(), "\n") {
			if strings.Contains(painted, raw) {
				line = painted
				break
			}
		}
		if i == len([]rune(raw))-1 {
			lineAtCursor = line
		}
		if line == "" || line != lineAtCursor {
			t.Fatalf("cursor %d moved the rendered line: %q, want %q", i, line, lineAtCursor)
		}
		row := featureTreeRow(t, proto, screen)
		if row.Label != raw || len(row.LabelRuns) != 0 ||
			!slices.Equal(row.LabelSpans, []featureSpan{{From: i, To: i + 1, Tone: "input.cursor"}}) {
			t.Fatalf("cursor %d changed the source or its display width: %+v", i, row)
		}
	}
	setSetting(t, proto, "input.inPlaceCursor", false)
	screen = listKeys(t, proto, mount(), "i", "left")
	if row := featureTreeRow(t, proto, screen); row.Label != strings.TrimSuffix(raw, "百")+"▌百" {
		t.Fatalf("cursor opt-out did not restore the inserted glyph: %+v", row)
	}
	setSetting(t, proto, "outline.renderMarkdown", false)
	if row := featureTreeRow(t, proto, mount()); row.Label != raw || len(row.LabelRuns) != 0 {
		t.Fatalf("Markdown opt-out did not restore the raw title: %+v", row)
	}
	show = openInlineOutline(t, proto, rec.Route("show"))
	for _, node := range proto.UI().Project(show).Nodes() {
		if strings.HasSuffix(node.ID, "/title/value") && node.Props["text"] != raw {
			t.Fatalf("Markdown opt-out did not restore the raw Show title: %+v", node.Props)
		}
	}
}

type featureRow struct {
	Label      string
	LabelRuns  []featureRun
	LabelSpans []featureSpan
}

type featureRun struct{ Text, Tone, Href string }

type featureSpan struct {
	From, To int
	Tone     string
}

func featureTreeRow(t *testing.T, proto *subsystems.Prototype, screen values.Screen) featureRow {
	t.Helper()
	tree := proto.UI().Project(screen)
	for _, node := range tree.Nodes() {
		if node.Kind == "tree" && node.ID == tree.FocusID() {
			rows := decodeFeatureProjection[[]featureRow](t, node.Props["nodes"])
			if len(rows) == 1 {
				return rows[0]
			}
		}
	}
	t.Fatalf("expected one focused tree row: %s", screen.FormatSummary())
	return featureRow{}
}

func decodeFeatureProjection[T any](t *testing.T, raw any) T {
	t.Helper()
	var out T
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func assertFeatureMarkdown(t *testing.T, runs []featureRun) {
	t.Helper()
	var plain strings.Builder
	for _, run := range runs {
		plain.WriteString(run.Text)
	}
	if plain.String() != "Bold em code label old 百" {
		t.Fatalf("rendered Markdown = %q", plain.String())
	}
	for text, tone := range map[string]string{"Bold": "md.bold", "em": "md.em", "code": "md.code", "label": "link", "old": "md.strike"} {
		if !slices.ContainsFunc(runs, func(run featureRun) bool {
			return run.Text == text && run.Tone == tone && (tone != "link" || run.Href == "https://example.com")
		}) {
			t.Fatalf("missing %s tone on %q: %+v", tone, text, runs)
		}
	}
}
