package subsystems_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestOutlineEnterContinues(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	screen := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "o")
	assertOutlineInput(t, screen, "")
	screen = prototypeKey(t, proto, screen, "paste", "First")
	screen = listKeys(t, proto, screen, "enter")
	assertOutlineInput(t, screen, "")
	first, _ := collectionRegion(t, screen).Selected()
	assertSelection(t, collectionRegion(t, screen).Nav(), "First")
	if rows := assertInlineOutlineTree(t, proto, screen, 1); len(rows) != 2 || rows[1].Label != "▌" {
		t.Fatalf("Enter did not open a sibling draft: %+v", rows)
	}

	screen = prototypeKey(t, proto, screen, "paste", "Second")
	screen = listKeys(t, proto, screen, "tab")
	if rows := assertInlineOutlineTree(t, proto, screen, 1); len(rows) != 1 ||
		len(rows[0].Children) != 1 || rows[0].Children[0].Label != "Second▌" {
		t.Fatalf("Tab did not preview the child draft: %+v", rows)
	}
	assertTitles(t, collectionRegion(t, screen).Nav(), "First")
	screen = listKeys(t, proto, screen, "enter")
	assertOutlineInput(t, screen, "")
	second, _ := collectionRegion(t, screen).Selected()
	assertSelection(t, collectionRegion(t, screen).Nav(), "Second")
	assertOutlinePlacement(t, proto, second.Ref(), first.Ref(), "1")
	if rows := assertInlineOutlineTree(t, proto, screen, 2); len(rows) != 1 ||
		len(rows[0].Children) != 2 || rows[0].Children[1].Label != "▌" {
		t.Fatalf("Enter did not continue at the child's depth: %+v", rows)
	}

	back := listKeys(t, proto, screen, "backspace", "!")
	assertOutlineInput(t, back, "Second!")
	assertSelection(t, collectionRegion(t, back).Nav(), "Second")

	screen = prototypeKey(t, proto, screen, "paste", "  ")
	before, err := store.LatestChangeSetNumber()
	if err != nil {
		t.Fatal(err)
	}
	screen = listKeys(t, proto, screen, "enter")
	assertOutlineBrowse(t, screen)
	if after, err := store.LatestChangeSetNumber(); err != nil || after != before {
		t.Fatalf("blank draft changed revision from %d to %d: %v", before, after, err)
	}
	rows, err := proto.Records().Query(values.QuerySpec{Kind: "task"})
	if err != nil || rows.Len() != 2 || slices.ContainsFunc(screen.Notifications(), func(toast values.Toast) bool {
		return toast.Tone == "error"
	}) {
		t.Fatalf("blank draft did not close cleanly: %d records, %v, notices %v", rows.Len(), err, screen.Notifications())
	}
}

func TestOutlineInlineRename(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	setOutlineEditPosition(t, proto, "in-place")
	rec := mustCreate(t, proto.Records(), "task", values.Map{"title": "Seed"})
	screen := openInlineOutline(t, proto, proto.TasksRoute())
	for _, edit := range []struct{ key, title string }{
		{"r", "First edit"},
		{"i", "$subject"},
		{"a", "Final title"},
	} {
		old := rec.Title()
		screen = listKeys(t, proto, screen, edit.key)
		assertOutlineInput(t, screen, old)
		if screen.ActiveRoute().View != "outline" || loadPrototypeRecord(t, proto, rec.Ref()).Title() != old {
			t.Fatal("opening rename changed the route or persisted a title")
		}
		screen = listKeys(t, proto, screen, "ctrl+u")
		screen = submitOutlineInput(t, proto, screen, edit.title)
		rec = loadPrototypeRecord(t, proto, rec.Ref())
		if rec.Title() != edit.title {
			t.Fatalf("%s persisted title %q, want %q", edit.key, rec.Title(), edit.title)
		}
		assertSelection(t, collectionRegion(t, screen).Nav(), edit.title)
	}
	screen = listKeys(t, proto, screen, "i", "ctrl+u", "x", "ctrl+c")
	assertOutlineBrowse(t, screen)
	if saved := loadPrototypeRecord(t, proto, rec.Ref()).Title(); saved != rec.Title() {
		t.Fatalf("Ctrl+C changed title to %q", saved)
	}
}

func TestOutlineEnterContinuesOptOut(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "outline.enterContinues"})
	mustSet(t, setting, "value", false)
	screen := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "o", "x", "enter")
	assertOutlineBrowse(t, screen)
	assertTitles(t, collectionRegion(t, screen).Nav(), "x")
}

func TestOutlineRenameMovesLiveAndContinues(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	parent := mustCreate(t, proto.Records(), "task", values.Map{"title": "Parent", "order": 1})
	record := mustCreate(t, proto.Records(), "task", values.Map{"title": "Move me", "order": 2})
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Child", "parent": record.Ref(), "order": 1})
	screen := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "j", "i", "ctrl+u", "x", "tab")
	if rows := assertInlineOutlineTree(t, proto, screen, 1); len(rows) != 1 || len(rows[0].Children) != 1 ||
		rows[0].Children[0].Label != "x▌" || len(rows[0].Children[0].Children) != 1 {
		t.Fatalf("Tab did not move the edited branch in the preview: %+v", rows)
	}
	assertOutlinePlacement(t, proto, record.Ref(), values.Ref{}, "2")
	screen = listKeys(t, proto, screen, "shift+tab")
	if rows := assertInlineOutlineTree(t, proto, screen, 1); len(rows) != 2 || rows[1].Label != "x▌" {
		t.Fatalf("Shift+Tab did not preview the outdent: %+v", rows)
	}
	screen = listKeys(t, proto, screen, "tab", "enter")
	assertOutlineInput(t, screen, "")
	assertSelection(t, collectionRegion(t, screen).Nav(), "x")
	assertOutlinePlacement(t, proto, record.Ref(), parent.Ref(), "1")
	if rows := assertInlineOutlineTree(t, proto, screen, 3); len(rows) != 1 || len(rows[0].Children) != 2 ||
		rows[0].Children[1].Label != "▌" {
		t.Fatalf("Enter did not open a draft below the moved branch: %+v", rows)
	}
}

func TestOutlineInlineRenameStaysInScrolledRow(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	setOutlineEditPosition(t, proto, "in-place")
	for i := 1; i < 16; i++ {
		mustCreate(t, proto.Records(), "task", values.Map{"title": fmt.Sprintf("Task %02d", i), "order": i})
	}
	title := "Résumé 百"
	mustCreate(t, proto.Records(), "task", values.Map{"title": title, "order": 16})
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 72, Height: 9}}
	step := func(screen values.Screen, key, text string) (values.Screen, values.Frame) {
		t.Helper()
		screen, frame, _, err := proto.Step(screen, values.KeyEvent{Key: key, Text: text}, target)
		if err != nil {
			t.Fatal(err)
		}
		return screen, frame
	}
	screen, _ := step(openInlineOutline(t, proto, proto.TasksRoute()), "G", "")
	if nav := collectionRegion(t, screen).Nav(); nav.Window().Offset == 0 {
		t.Fatal("fixture did not scroll to the bottom")
	}
	for _, edit := range []struct{ key, text, label string }{
		{"i", "", title + "▌"},
		{"x", "x", title + "x▌"},
		{"left", "", title + "x"},
		{"backspace", "", "Résumé x"},
	} {
		var frame values.Frame
		screen, frame = step(screen, edit.key, edit.text)
		nodes := assertInlineOutlineTree(t, proto, screen, 15)
		if len(nodes) != 16 || nodes[0].Label != "Task 01" || nodes[15].Label != edit.label {
			t.Fatalf("%s projected the wrong rows: %+v", edit.key, nodes)
		}
		if !strings.Contains(frame.String(), edit.label) || strings.Contains(frame.String(), "Task 01") {
			t.Fatalf("%s did not show %q in the scrolled viewport:\n%s", edit.key, edit.label, frame.String())
		}
	}
}

func TestOutlineInlineCreatePreviewsPlacement(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	setOutlineEditPosition(t, proto, "in-place")
	root := mustCreate(t, proto.Records(), "task", values.Map{"title": "Root", "order": 1})
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Child", "order": 1, "parent": root.Ref()})
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Next root", "order": 2})
	start := openInlineOutline(t, proto, proto.TasksRoute())
	for _, tc := range []struct {
		key         string
		row         int
		root, child int
	}{
		{key: "o", row: 2, root: 1, child: -1},
		{key: "O", row: 0, root: 0, child: -1},
		{key: "A", row: 2, root: 0, child: 1},
	} {
		t.Run(tc.key, func(t *testing.T) {
			screen := listKeys(t, proto, start, tc.key, "x")
			nodes := assertInlineOutlineTree(t, proto, screen, tc.row)
			draft := nodes[tc.root]
			if tc.child >= 0 {
				draft = draft.Children[tc.child]
			}
			if draft.Label != "x▌" {
				t.Fatalf("draft at root %d child %d = %q", tc.root, tc.child, draft.Label)
			}
			assertSelection(t, collectionRegion(t, screen).Nav(), "Root")
		})
	}
}

func TestOutlineInlineCreate(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	setOutlineEditPosition(t, proto, "in-place")
	create := func(title string, parent values.Ref, order int) values.Record {
		return mustCreate(t, proto.Records(), "task", values.Map{"title": title, "parent": parent, "order": order})
	}
	root := create("Root", values.Ref{}, 1)
	other := create("Other root", values.Ref{}, 2)
	existingChild := create("Existing child", root.Ref(), 1)
	otherChild := create("Other child", other.Ref(), 1)
	screen := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "z", "M")

	before, err := store.LatestChangeSetNumber()
	if err != nil {
		t.Fatal(err)
	}
	screen, below := insertOutlineRow(t, proto, screen, "o", "Below")
	assertOutlinePlacement(t, proto, below, values.Ref{}, "2")
	assertOutlinePlacement(t, proto, other.Ref(), values.Ref{}, "3")
	after, err := store.LatestChangeSetNumber()
	if err != nil || after != before+1 {
		t.Fatalf("create and sibling shifts used revisions %d to %d: %v", before, after, err)
	}

	screen, above := insertOutlineRow(t, proto, screen, "O", "Above")
	assertOutlinePlacement(t, proto, above, values.Ref{}, "2")
	assertOutlinePlacement(t, proto, below, values.Ref{}, "3")
	assertOutlinePlacement(t, proto, other.Ref(), values.Ref{}, "4")

	screen = listKeys(t, proto, screen, "g", "g")
	screen, child := insertOutlineRow(t, proto, screen, "A", "Child")
	assertOutlinePlacement(t, proto, child, root.Ref(), "2")
	assertOutlinePlacement(t, proto, existingChild.Ref(), root.Ref(), "1")
	assertOutlinePlacement(t, proto, otherChild.Ref(), other.Ref(), "1")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Root", "Existing child", "Child", "Above", "Below", "Other root")

	// A sibling of a focused subtree root remains selectable after creation.
	screen = listKeys(t, proto, screen, "z", "f")
	screen, sibling := insertOutlineRow(t, proto, screen, "o", "New sibling")
	assertOutlinePlacement(t, proto, sibling, root.Ref(), "3")
	screen = listKeys(t, proto, screen, "A", "o", "a", "D", "x", "ctrl+c")
	noun, err := proto.Records().Query(values.QuerySpec{Kind: "task"})
	if err != nil || noun.Len() != 8 {
		t.Fatalf("cancel or input keystrokes changed the collection: %d rows, %v", noun.Len(), err)
	}
	assertSelection(t, collectionRegion(t, screen).Nav(), "New sibling")
}

func TestOutlineInlineCreateEmpty(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"o", "O", "A"} {
		t.Run(key, func(t *testing.T) {
			_, proto := openPrototypeStore(t)
			setOutlineEditPosition(t, proto, "in-place")
			screen := openInlineOutline(t, proto, proto.TasksRoute())
			assertTitles(t, collectionRegion(t, screen).Nav())
			draft := assertInlineOutlineTree(t, proto, listKeys(t, proto, screen, key), 0)
			if len(draft) != 1 || draft[0].Label != "▌" {
				t.Fatalf("expected a single empty input row, got %+v", draft)
			}
			_, ref := insertOutlineRow(t, proto, screen, key, "First item")
			assertOutlinePlacement(t, proto, ref, values.Ref{}, "1")
		})
	}
}

func TestOutlineInlineEditPositionTop(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	mustCreate(t, proto.Records(), "task", values.Map{"title": "One", "order": 1})
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Two", "order": 2})
	setOutlineEditPosition(t, proto, "top")
	base := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "G")
	for _, tc := range []struct {
		key, value string
		parent     int
	}{{"i", "Two", 0}, {"o", "", 1}} {
		screen := listKeys(t, proto, base, tc.key, "tab")
		tree := proto.UI().Project(screen)
		inputs := 0
		for _, node := range tree.Nodes() {
			switch node.Kind {
			case "input":
				inputs++
				if tree.FocusID() != node.ID || node.Props["value"] != tc.value {
					t.Fatalf("%s did not focus the top input: %+v", tc.key, node.Props)
				}
			case "tree":
				rows := decodeOutlineRows(t, node.Props["nodes"])
				if len(rows) != tc.parent+1 || len(rows[tc.parent].Children) != 1 {
					t.Fatalf("%s did not preview the indent: %+v", tc.key, rows)
				}
			}
		}
		if inputs != 1 {
			t.Fatalf("%s projected %d input bars, want 1", tc.key, inputs)
		}
		screen = listKeys(t, proto, screen, "shift+tab")
		for _, node := range proto.UI().Project(screen).Nodes() {
			if node.Kind == "tree" {
				rows := decodeOutlineRows(t, node.Props["nodes"])
				if len(rows) != tc.parent+2 || len(rows[tc.parent].Children) != 0 {
					t.Fatalf("%s did not preview the outdent: %+v", tc.key, rows)
				}
			}
		}
	}
	saved := submitOutlineInput(t, proto, listKeys(t, proto, base, "i", "ctrl+u"), "Renamed at top")
	assertSelection(t, collectionRegion(t, saved).Nav(), "Renamed at top")
}

func TestOutlineArchiveSelectsPreviousVisibleRow(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	for i, title := range []string{"One", "Two", "Three", "Four", "Five"} {
		mustCreate(t, proto.Records(), "task", values.Map{"title": title, "order": i + 1})
	}
	screen := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "G", "k")
	assertSelection(t, collectionRegion(t, screen).Nav(), "Four")
	screen = listKeys(t, proto, screen, "D")
	nav := collectionRegion(t, screen).Nav()
	assertTitles(t, nav, "One", "Two", "Three", "Five")
	assertSelection(t, nav, "Three")
	screen = listKeys(t, proto, screen, "g", "g", "D")
	assertSelection(t, collectionRegion(t, screen).Nav(), "Two")
}

func TestOutlineInsertRollsBackOnSiblingPatchFailure(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	sibling := mustCreate(t, proto.Records(), "task", values.Map{"title": "Sibling", "order": 1})
	screen := openInlineOutline(t, proto, proto.TasksRoute())
	before, err := store.LatestChangeSetNumber()
	if err != nil {
		t.Fatal(err)
	}
	cmd := values.Command{Verb: "records.create", Args: values.Args{
		"kind": "task", "fields": values.Map{"title": "Rolled back", "order": 1},
		"patches": []values.PropertyPatch{
			values.NewPropertyPatch(sibling.Ref(), values.Map{"order": 2}),
			values.NewPropertyPatch(values.Ref{Kind: "task", ID: "missing"}, values.Map{"order": 3}),
		},
	}}
	run := proto.Actions().Execute(proto.Actions().Evaluate(values.CommandEvent{Command: cmd}, screen))
	if !run.Failed() {
		t.Fatal("expected the missing sibling patch to fail")
	}
	after, err := store.LatestChangeSetNumber()
	if err != nil || after != before {
		t.Fatalf("failed insertion changed revision from %d to %d: %v", before, after, err)
	}
	rows, err := proto.Records().Query(values.QuerySpec{Kind: "task"})
	if err != nil || rows.Len() != 1 {
		t.Fatalf("failed insertion left %d rows: %v", rows.Len(), err)
	}
	assertOutlinePlacement(t, proto, sibling.Ref(), values.Ref{}, "1")
}

func TestOutlineInlineStatusArchiveAndOptOut(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	rec := mustCreate(t, proto.Records(), "task", values.Map{"title": "Task", "workStatus": "todo"})
	sibling := mustCreate(t, proto.Records(), "task", values.Map{"title": "Sibling", "order": 2})
	mustSet(t, rec, "order", 1)
	screen := openInlineOutline(t, proto, proto.TasksRoute())
	for _, step := range []struct{ key, status string }{
		{"space", "active"}, {"x", "blocked"}, {"space", "done"}, {"x", "todo"},
	} {
		screen = listKeys(t, proto, screen, step.key)
		if got := loadPrototypeRecord(t, proto, rec.Ref()).Field("workStatus").DisplayText(); got != step.status {
			t.Fatalf("%s saved status %q, want %q", step.key, got, step.status)
		}
	}
	screen = listKeys(t, proto, screen, "D")
	if got := loadPrototypeRecord(t, proto, rec.Ref()).Field("archiveStatus").DisplayText(); got != "archived" {
		t.Fatalf("D saved archive status %q", got)
	}
	assertTitles(t, collectionRegion(t, screen).Nav(), "Sibling")

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "outline.inlineEdit"})
	mustSet(t, setting, "value", false)
	fallbacks := map[string]string{"a": "record.confirmArchive", "r": "record.rename"}
	for _, key := range []string{"r", "i", "a", "o", "O", "A", "space", "x", "D"} {
		eval := proto.Actions().Evaluate(values.KeyEvent{Key: key}, screen)
		cmd, _ := eval.Command()
		if strings.HasPrefix(cmd.Verb, "outline.") {
			t.Fatalf("inline-edit opt-out still resolved %q to %q", key, cmd.Verb)
		}
		if cmd.Verb != fallbacks[key] {
			t.Fatalf("opt-out bound %q to %q, want %q", key, cmd.Verb, fallbacks[key])
		}
	}
	screen = listKeys(t, proto, screen, "a")
	if screen.Top().Z() != 1 || loadPrototypeRecord(t, proto, sibling.Ref()).Field("archiveStatus").DisplayText() != "active" {
		t.Fatal("inline-edit opt-out must retain the default archive confirmation")
	}
	screen = listKeys(t, proto, screen, "j", "enter")
	if got := loadPrototypeRecord(t, proto, sibling.Ref()).Field("archiveStatus").DisplayText(); got != "archived" {
		t.Fatalf("confirmed archive after inline-edit opt-out saved %q", got)
	}
}

func TestOutlineModalUsesConfiguredNounAndProperties(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	setOutlineEditPosition(t, proto, "modal")
	_, err := proto.Config().Create("page", values.Map{
		"id": "lane-outline", "title": "Lane outline", "live": true,
		"regions": []values.Map{{
			"id": "lanes", "kind": "list", "mode": "outline", "baseMode": "browse", "viewKey": "tree",
			"source":  values.Map{"from": "query"},
			"outline": values.Map{"parent": "parentLane", "order": "rank", "status": "laneStatus"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	screen := openInlineOutline(t, proto, values.Route{View: "lane-outline", Params: values.Map{"kind": "lane"}})
	screen = listKeys(t, proto, screen, "O")
	assertOutlineModal(t, proto, screen, "Create outline item", "Root", "", "insert")
	screen = prototypeKey(t, proto, screen, "paste", "Lane root")
	screen = listKeys(t, proto, screen, "enter")
	assertOutlineModal(t, proto, screen, "Create outline item", "Root", "", "insert")
	root, _ := collectionRegion(t, screen.Pop()).Selected()
	screen = listKeys(t, proto, screen, "tab")
	assertOutlineModal(t, proto, screen, "Create outline item", root.Title(), "", "insert")
	screen = submitOutlineInput(t, proto, screen, "Lane child")
	child, _ := collectionRegion(t, screen).Selected()
	if child.Kind() != "lane" {
		t.Fatalf("created %s in a lane outline", child.Ref())
	}
	rec := loadPrototypeRecord(t, proto, child.Ref())
	parent, _ := rec.Field("parentLane").AsRef()
	if parent != root.Ref() || rec.Field("rank").DisplayText() != "1" {
		t.Fatalf("lane placement = parent %s, rank %s", parent, rec.Field("rank").DisplayText())
	}
	screen = listKeys(t, proto, screen, "x")
	if got := loadPrototypeRecord(t, proto, child.Ref()).Field("laneStatus").DisplayText(); got != "running" {
		t.Fatalf("lane cycle stored %q, want running", got)
	}
	cmd := values.Command{Verb: "record.prop.cycle", Args: values.Args{
		"record": root.Ref(), "field": "title", "values": []string{"Next lane title", "Lane root"},
	}}
	run := proto.Actions().Execute(proto.Actions().Evaluate(values.CommandEvent{Command: cmd}, screen))
	if run.Failed() {
		t.Fatalf("cycle with explicit values and target: %v", run.State().Err())
	}
	if got := loadPrototypeRecord(t, proto, root.Ref()).Title(); got != "Next lane title" {
		t.Fatalf("explicit cycle stored %q, want Next lane title", got)
	}
}

func setOutlineEditPosition(t *testing.T, proto *subsystems.Prototype, position string) {
	t.Helper()
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "outline.inlineEditPosition"})
	mustSet(t, setting, "value", position)
}

func openInlineOutline(t *testing.T, proto *subsystems.Prototype, route values.Route) values.Screen {
	t.Helper()
	page, err := proto.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	return proto.UI().Mount(page)
}

func assertOutlineInput(t *testing.T, screen values.Screen, initial string) {
	t.Helper()
	input, ok := collectionRegion(t, screen).Input()
	if !ok || input.Mode() != "insert" || screen.Top().Z() != 0 {
		t.Fatalf("expected inline input, got %s (%v)", screen.FormatSummary(), screen.Notifications())
	}
	if input.Value() != initial {
		t.Fatalf("initial input %q, want %q", input.Value(), initial)
	}
}

func assertOutlineBrowse(t *testing.T, screen values.Screen) {
	t.Helper()
	region := collectionRegion(t, screen)
	if _, ok := region.Input(); ok || screen.Top().Z() != 0 || region.LocalMode() != "outline" {
		t.Fatalf("expected outline browse mode, got %s (%v)", screen.FormatSummary(), screen.Notifications())
	}
}

func assertInlineOutlineTree(t *testing.T, proto *subsystems.Prototype, screen values.Screen, row int) []outlineRow {
	t.Helper()
	tree := proto.UI().Project(screen)
	var props map[string]any
	for _, node := range tree.Nodes() {
		if node.Kind == "input" {
			t.Fatalf("unexpected top input bar %q", node.ID)
		}
		if node.Kind == "tree" && node.ID == tree.FocusID() {
			props = node.Props
		}
	}
	if props["active"] != row || props["selected"] != row {
		t.Fatalf("focus %q active %v selected %v, want tree row %d",
			tree.FocusID(), props["active"], props["selected"], row)
	}
	return decodeOutlineRows(t, props["nodes"])
}

type outlineRow struct {
	Label    string       `json:"label"`
	Children []outlineRow `json:"children"`
}

func decodeOutlineRows(t *testing.T, nodes any) []outlineRow {
	t.Helper()
	encoded, err := json.Marshal(nodes)
	if err != nil {
		t.Fatal(err)
	}
	var rows []outlineRow
	if err := json.Unmarshal(encoded, &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func submitOutlineInput(t *testing.T, proto *subsystems.Prototype, screen values.Screen, title string) values.Screen {
	t.Helper()
	route := screen.Pop().ActiveRoute().Key()
	screen = prototypeKey(t, proto, screen, "paste", title)
	screen = listKeys(t, proto, screen, "esc")
	if _, ok := collectionRegion(t, screen).Input(); ok || screen.Top().Z() != 0 || screen.ActiveRoute().Key() != route {
		t.Fatalf("submit did not return to outline: %s", screen.FormatSummary())
	}
	return screen
}

func insertOutlineRow(t *testing.T, proto *subsystems.Prototype, screen values.Screen, key, title string) (values.Screen, values.Ref) {
	t.Helper()
	screen = listKeys(t, proto, screen, key)
	assertOutlineInput(t, screen, "")
	screen = submitOutlineInput(t, proto, screen, title)
	selected, ok := collectionRegion(t, screen).Nav().Selected()
	if !ok || selected.Title() != title {
		t.Fatalf("%s did not select %q: selected %q, notices %v", key, title, selected.Title(), screen.Notifications())
	}
	if saved := loadPrototypeRecord(t, proto, selected.Ref()); saved.Title() != title {
		t.Fatalf("new row saved %q, want %q", saved.Title(), title)
	}
	return screen, selected.Ref()
}

func TestOutlineEmptyBackspaceEditsPreviousVisibleRow(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	root := mustCreate(t, proto.Records(), "task", values.Map{"title": "Root", "order": 1})
	child := mustCreate(t, proto.Records(), "task", values.Map{"title": "Résumé", "parent": root.Ref(), "order": 1})
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Last", "order": 2})
	start := openInlineOutline(t, proto, proto.TasksRoute())
	for _, tc := range []struct {
		keys []string
		want string
	}{
		{[]string{"o"}, "Résumé"},
		{[]string{"A"}, "Résumé"},
		{[]string{"G", "O"}, "Résumé"},
		{[]string{"G", "i", "ctrl+u"}, "Résumé"},
		{[]string{"z", "c", "o"}, "Root"},
		{[]string{"O"}, ""},
	} {
		before, err := store.LatestChangeSetNumber()
		if err != nil {
			t.Fatal(err)
		}
		draft := listKeys(t, proto, start, tc.keys...)
		draft = listKeys(t, proto, draft, "backspace")
		assertOutlineInput(t, draft, tc.want)
		typed := listKeys(t, proto, draft, "!")
		assertOutlineInput(t, typed, tc.want+"!")
		assertOutlineInput(t, listKeys(t, proto, typed, "backspace"), tc.want)
		if after, err := store.LatestChangeSetNumber(); err != nil || after != before {
			t.Fatalf("%v changed revision %d to %d: %v", tc.keys, before, after, err)
		}
	}
	setOutlineEditPosition(t, proto, "top")
	top := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "G", "O", "backspace", "!")
	assertOutlineInput(t, top, "Résumé!")
	// Reopening a draft through the overlay must preserve its position and write to the previous row only.
	setOutlineEditPosition(t, proto, "modal")
	modal := listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "G", "O", "backspace", "!")
	assertOutlineModal(t, proto, modal, "Rename outline item", "Root", "Résumé!", "insert")
	saved := listKeys(t, proto, modal, "esc")
	assertSelection(t, collectionRegion(t, saved).Nav(), "Résumé!")
	if got := loadPrototypeRecord(t, proto, child.Ref()).Title(); got != "Résumé!" {
		t.Fatalf("previous row saved as %q", got)
	}
}

func TestOutlineBlankRowsAndSkipBlankOptOut(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	setOutlineEditPosition(t, proto, "in-place")
	seed := mustCreate(t, proto.Records(), "task", values.Map{"title": "Seed", "order": 1})
	screen := openInlineOutline(t, proto, proto.TasksRoute())

	// Default (outline.skipBlankRows = false): blank row saved on Escape and not deleted.
	screen = listKeys(t, proto, screen, "o", "esc")
	assertOutlineBrowse(t, screen)
	rows, err := proto.Records().Query(values.QuerySpec{Kind: "task"})
	if err != nil || rows.Len() != 2 {
		t.Fatalf("blank insert on Escape left %d tasks (want 2): %v", rows.Len(), err)
	}
	blank, _ := collectionRegion(t, screen).Selected()
	if got := loadPrototypeRecord(t, proto, blank.Ref()).Field("title").DisplayText(); got != "" {
		t.Fatalf("saved blank row title = %q, want empty", got)
	}

	// Renaming an existing row to whitespace preserves it on Escape.
	screen = listKeys(t, proto, screen, "g", "g", "r", "ctrl+u")
	screen = prototypeKey(t, proto, screen, "paste", "   ")
	screen = listKeys(t, proto, screen, "esc")
	assertOutlineBrowse(t, screen)
	if got := loadPrototypeRecord(t, proto, seed.Ref()).Field("title").DisplayText(); got != "   " {
		t.Fatalf("renamed blank row title = %q, want spaces", got)
	}

	// Opt-out setting outline.skipBlankRows = true restores skipping blank rows.
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "outline.skipBlankRows"})
	mustSet(t, setting, "value", true)
	screen = listKeys(t, proto, screen, "o", "esc")
	assertOutlineBrowse(t, screen)
	rows, err = proto.Records().Query(values.QuerySpec{Kind: "task"})
	if err != nil || rows.Len() != 2 {
		t.Fatalf("with outline.skipBlankRows=true, blank Escape created a row (%d tasks): %v", rows.Len(), err)
	}
}
