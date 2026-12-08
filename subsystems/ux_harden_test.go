package subsystems_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestGChordShowsMultiLevelCompletionsOnTask(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	if _, err := proto.Records().Create("task", values.Map{"title": "Alpha task"}); err != nil {
		t.Fatal(err)
	}
	if _, err := proto.Records().Create("task", values.Map{"title": "Beta task"}); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	// Open a second tab so screen.nextTab / screen.prevTab (g t / g T) are also live, then return to Tasks.
	screen = vimStep(t, proto, screen, "2", "1")

	pending := vimStep(t, proto, screen, "g")
	if pending.Chord().Idle() {
		t.Fatal("pressing g on a task did not enter chord state")
	}
	nextKeys := pending.Chord().NextKeys()
	wantVerbs := map[string]string{
		"i": "ui.openDetails",
		"g": "list.top",
		"f": "query.filter",
		"s": "query.sort",
		"b": "query.group",
		"v": "query.visibility",
		"t": "screen.nextTab",
		"T": "screen.prevTab",
		"p": "app.openPagePicker",
		"n": "terminal.spawn",
		"C": "app.openThemePicker",
	}
	for k, want := range wantVerbs {
		lb, ok := nextKeys[k]
		if !ok {
			t.Errorf("g chord NextKeys missing %q (want %s); got keys: %v", k, want, nextKeys)
			continue
		}
		if lb.Rule.Verb != want {
			t.Errorf("g chord NextKeys[%q] = %s, want %s", k, lb.Rule.Verb, want)
		}
	}
	// Deeper completion g p actually opens the page picker.
	picked := vimStep(t, proto, pending, "p")
	if picked.ActiveRoute().View != "page_picker" || picked.Top().Z() != 1 {
		t.Fatalf("g p did not open page_picker: %s", picked.FormatSummary())
	}
}

func TestToastBoundsExpiryAndHumanizedErrors(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	store, err := data.Open(t.TempDir() + "/mtm.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := subsystems.NewPrototype(store, nil, subsystems.WithClock(func() time.Time { return now }))

	page, err := proto.UI().Open(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 80, Height: 24}}

	// Push 7 info toasts; cap at 5 dropping oldest.
	for i := 1; i <= 7; i++ {
		screen = screen.NotifyAt(values.Toast{Message: "note-" + string(rune('0'+i)), Tone: "info"}, now)
	}
	if len(screen.Notifications()) != values.DefaultMaxToasts {
		t.Fatalf("notifications = %d, want %d", len(screen.Notifications()), values.DefaultMaxToasts)
	}
	if screen.Notifications()[0].Message != "note-3" {
		t.Fatalf("oldest kept toast = %q, want note-3", screen.Notifications()[0].Message)
	}

	// Trigger an error toast (8s TTL) while info toasts have 5s TTL.
	screen, _, _, err = proto.Step(screen, values.CommandEvent{
		Command: values.Command{Verb: "nonexistent.verb"},
	}, target)
	if err != nil {
		t.Fatal(err)
	}
	toasts := screen.Notifications()
	last := toasts[len(toasts)-1]
	if last.Tone != "error" || strings.HasPrefix(last.Message, "actions: ") || !strings.Contains(last.Message, "nonexistent.verb") {
		t.Fatalf("unexpected humanized error toast: %+v", last)
	}

	// Advance +6s: info toasts expire, error toast remains.
	now = now.Add(6 * time.Second)
	screen, _, _, err = proto.Step(screen, values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := screen.Notifications(); len(got) != 1 || got[0].Tone != "error" {
		t.Fatalf("at +6s expected only error toast, got %+v", got)
	}

	// Advance +3s more (+9s total): error toast expires too.
	now = now.Add(3 * time.Second)
	screen, _, _, err = proto.Step(screen, values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := screen.Notifications(); len(got) != 0 {
		t.Fatalf("at +9s expected 0 toasts, got %+v", got)
	}

	// Internal verb prefixes like record.set: and route.open: are stripped cleanly.
	screen, _, _, err = proto.Step(screen, values.CommandEvent{
		Command: values.Command{Verb: "route.open"},
	}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := screen.Notifications(); len(got) != 1 || strings.HasPrefix(got[0].Message, "route.open:") {
		t.Fatalf("route.open error was not humanized: %+v", got)
	}
}

func TestArchiveFeedbackUndoAndStarPinToasts(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	task, err := proto.Records().Create("task", values.Map{"title": "Ship undo support"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)

	// Star and pin show concise confirmation feedback.
	screen = vimStep(t, proto, screen, "s")
	if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool {
		return strings.Contains(n.Message, `Starred "Ship undo support"`)
	}) {
		t.Fatalf("star toast missing: %+v", screen.Notifications())
	}
	screen = vimStep(t, proto, screen, "p")
	if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool {
		return strings.Contains(n.Message, `Pinned "Ship undo support"`)
	}) {
		t.Fatalf("pin toast missing: %+v", screen.Notifications())
	}

	// Archive in outline via D (emptying the list) -> feedback toast with undo hint.
	screen = vimStep(t, proto, screen.ClearToasts(), "D")
	archived, err := proto.Records().Load(task.Ref())
	if err != nil || archived.Field("archiveStatus").DisplayText() != "archived" {
		t.Fatalf("task not archived: %v status=%q", err, archived.Field("archiveStatus").DisplayText())
	}
	if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool {
		return strings.Contains(n.Message, `Archived "Ship undo support"`) && strings.Contains(n.Message, "u to undo")
	}) {
		t.Fatalf("archive toast missing undo hint: %+v", screen.Notifications())
	}

	// Press u even on an empty list -> restores the archived task with confirmation toast.
	screen = vimStep(t, proto, screen.ClearToasts(), "u")
	restored, err := proto.Records().Load(task.Ref())
	if err != nil || restored.Field("archiveStatus").DisplayText() != "active" {
		t.Fatalf("u did not restore archived task: %v status=%q", err, restored.Field("archiveStatus").DisplayText())
	}
	if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool {
		return strings.Contains(n.Message, `Restored "Ship undo support"`)
	}) {
		t.Fatalf("restore toast missing: %+v", screen.Notifications())
	}
	if region, ok := screen.Top().Page().FocusedRegion(); !ok || region.Nav().VisibleItems().Len() != 1 {
		t.Fatalf("restored task did not reappear in outline: ok=%v len=%d", ok, region.Nav().VisibleItems().Len())
	}

	// Text normal-mode u still runs text.undo (not record.undo).
	input := values.NewTextInput("edit", "Edit", "abc", "insert", nil, nil)
	textScreen := screen.UpdateFocusedRegion(func(r values.Region) values.Region { return r.WithInput(input) })
	textScreen = vimStep(t, proto, textScreen, "d", "esc", "u")
	region, _ := textScreen.Top().Page().FocusedRegion()
	gotInput, ok := region.Input()
	if !ok || gotInput.Value() != "abc" {
		t.Fatalf("normal-mode u broke text.undo: present=%v value=%q", ok, gotInput.Value())
	}
}

func TestChecklistRemoveItemFeedbackAndUndo(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	screen := pickPrototypePage(t, proto, mountPickerOrigin(t, proto), "checklists")
	screen = fillCanvasInput(t, proto, screen, "a", "Launch checks")
	screen = listKeys(t, proto, screen, "enter")
	screen = fillCanvasInput(t, proto, screen, "a", "Run smoke suite")
	screen = listKeys(t, proto, screen.ClearToasts(), "d")
	if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool {
		return strings.Contains(n.Message, `Archived "Run smoke suite"`) && strings.Contains(n.Message, "u to undo")
	}) {
		t.Fatalf("checklist removeItem toast missing: %+v", screen.Notifications())
	}
	screen = listKeys(t, proto, screen.ClearToasts(), "u")
	if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool {
		return strings.Contains(n.Message, `Restored "Run smoke suite"`)
	}) {
		t.Fatalf("checklist undo toast missing: %+v", screen.Notifications())
	}
	assertTitles(t, collectionRegion(t, screen).Nav(), "Run smoke suite")
}

func TestCtrlNPFilterVsTextHistoryNoCollision(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	// Multi-row list where both filter ctrl+n/ctrl+p and regular text history ctrl+n/ctrl+p are tested.
	base := vimScreen(values.NewNav("rows", vimRows("alpha", "beta", "gamma")))

	// 1. In filter mode (/), ctrl+n/ctrl+p move the list cursor with zero self-shadowing on text.history*.
	filtering := vimStep(t, proto, base, "/")
	eval := proto.Actions().Evaluate(values.KeyEvent{Key: "ctrl+n"}, filtering)
	cmd, ok := eval.Command()
	if !ok || cmd.Verb != "list.down" {
		t.Fatalf("filter ctrl+n = %+v (%v), want list.down", cmd, ok)
	}
	for _, sh := range eval.Shadowed() {
		if sh.Rule.Verb == "text.historyNext" || sh.Rule.Verb == "text.historyPrev" {
			t.Errorf("filter insert still shadows %s on %v", sh.Rule.Verb, sh.Keys)
		}
	}
	filtering = vimStep(t, proto, filtering, "ctrl+n")
	if got := vimWindow(t, filtering).Cursor; got != 1 {
		t.Fatalf("filter ctrl+n cursor = %d, want 1", got)
	}
	filtering = vimStep(t, proto, filtering, "ctrl+p")
	if got := vimWindow(t, filtering).Cursor; got != 0 {
		t.Fatalf("filter ctrl+p cursor = %d, want 0", got)
	}

	// 2. In a regular (non-filter) TextInput on the same multi-row list, ctrl+p/ctrl+n navigate text history.
	input := values.NewTextInput("line", "Line", "draft", "insert", nil, nil).WithHistory([]string{"older", "newer"})
	editing := base.UpdateFocusedRegion(func(r values.Region) values.Region { return r.WithInput(input) })
	editing = vimStep(t, proto, editing, "ctrl+p")
	got, _ := collectionRegion(t, editing).Input()
	if got.Value() != "newer" {
		t.Fatalf("regular text ctrl+p = %q, want newer", got.Value())
	}
	editing = vimStep(t, proto, editing, "ctrl+n")
	got, _ = collectionRegion(t, editing).Input()
	if got.Value() != "draft" {
		t.Fatalf("regular text ctrl+n = %q, want draft", got.Value())
	}
}

func TestPaletteArgumentsAcceptsTypedKeyValueAndJSON(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mixedScreen(t, proto, values.RegionList)
	source, _ := origin.Top().Page().FocusedRegion()
	record, _ := source.Selected()

	openArgs := func(screen values.Screen, verb string) values.Screen {
		t.Helper()
		screen = prototypeKey(t, proto, screen, ":", "")
		screen = prototypeKey(t, proto, screen, "/", "")
		screen = prototypeKey(t, proto, screen, "paste", verb)
		screen = prototypeKey(t, proto, screen, "enter", "")
		screen = prototypeKey(t, proto, screen, "enter", "")
		if screen.ActiveRoute().View != "arguments" {
			t.Fatalf("%s did not open arguments overlay: %s", verb, screen.FormatSummary())
		}
		return screen
	}

	// 1. Typed key=value fields with quoted value (no JSON required).
	argsScreen := openArgs(origin, "record.set")
	body, _ := argsScreen.Top().Page().FocusedRegion()
	if strings.Contains(body.Markdown(), "Enter arguments as a JSON object.") {
		t.Fatalf("arguments prompt still demands raw JSON:\n%s", body.Markdown())
	}
	argsScreen = prototypeKey(t, proto, argsScreen, "paste", `field=title value="Updated via fields"`)
	argsScreen = prototypeKey(t, proto, argsScreen, "enter", "")
	loaded, err := proto.Records().Load(record.Ref())
	if err != nil || loaded.Title() != "Updated via fields" || argsScreen.Top().Z() != 0 {
		t.Fatalf("key=value submit failed: title=%q err=%v %s toasts=%+v", loaded.Title(), err, argsScreen.FormatSummary(), argsScreen.Notifications())
	}

	// 2. Single-required-param verb accepts plain direct value without key= or JSON.
	checklistArgs := openArgs(origin, "checklist.create")
	checklistArgs = prototypeKey(t, proto, checklistArgs, "paste", `title="Release gate" ownerKind=bogus`)
	checklistArgs = prototypeKey(t, proto, checklistArgs, "enter", "")
	if checklistArgs.Top().Z() == 0 || !slices.ContainsFunc(checklistArgs.Notifications(), func(n values.Toast) bool {
		return n.Tone == "error" && strings.Contains(n.Message, "shared, human, agent")
	}) {
		t.Fatalf("invalid enum did not report choices: %s toasts=%+v", checklistArgs.FormatSummary(), checklistArgs.Notifications())
	}
	checklistArgs = prototypeKey(t, proto, checklistArgs.ClearToasts(), "ctrl+u", "")
	checklistArgs = prototypeKey(t, proto, checklistArgs, "paste", "Direct checklist title")
	checklistArgs = prototypeKey(t, proto, checklistArgs, "enter", "")
	if checklistArgs.Top().Z() != 0 {
		t.Fatalf("single-param direct input failed: %s toasts=%+v", checklistArgs.FormatSummary(), checklistArgs.Notifications())
	}
	created, err := proto.Records().Query(values.QuerySpec{Kind: "checklist"})
	if err != nil || created.Len() != 1 || created.Items()[0].Title() != "Direct checklist title" {
		t.Fatalf("created checklists = %v (%v)", created.Items(), err)
	}

	// 3. Power-user JSON shortcut still works.
	jsonArgs := openArgs(origin, "record.set")
	jsonArgs = prototypeKey(t, proto, jsonArgs, "paste", `{"field":"title","value":"Updated via JSON"}`)
	jsonArgs = prototypeKey(t, proto, jsonArgs, "enter", "")
	loaded, err = proto.Records().Load(record.Ref())
	if err != nil || loaded.Title() != "Updated via JSON" || jsonArgs.Top().Z() != 0 {
		t.Fatalf("JSON shortcut failed: title=%q err=%v %s", loaded.Title(), err, jsonArgs.FormatSummary())
	}
}
