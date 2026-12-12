package subsystems_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/values"
)

// heldClipboard stands in for the system clipboard.
type heldClipboard struct {
	text string
	err  error
}

func (h *heldClipboard) Copy(text string) error {
	if h.err == nil {
		h.text = text
	}
	return h.err
}
func (h *heldClipboard) Read() (string, error) { return h.text, h.err }

func clipboardPrototype(t *testing.T) (*subsystems.Prototype, *heldClipboard) {
	t.Helper()
	held := &heldClipboard{}
	return subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil, subsystems.WithClipboardHost(held)), held
}

func clipCreate(t *testing.T, p *subsystems.Prototype, kind string, fields values.Map) values.Record {
	t.Helper()
	rec, err := p.Records().Create(kind, fields)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func clipSet(t *testing.T, p *subsystems.Prototype, key string, value any) {
	t.Helper()
	setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: key})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setting.Set("value", value); err != nil {
		t.Fatal(err)
	}
}

func clipAll(t *testing.T, p *subsystems.Prototype, kind string) []values.Record {
	t.Helper()
	set, err := p.Records().Query(values.QuerySpec{Kind: kind, SortBy: "createdAt"})
	if err != nil {
		t.Fatal(err)
	}
	return set.Items()
}

func clipRelated(t *testing.T, p *subsystems.Prototype, from values.Ref, relation string) []values.Ref {
	t.Helper()
	rec, err := p.Records().Load(from)
	if err != nil {
		t.Fatal(err)
	}
	edges, err := rec.Relations()
	if err != nil {
		t.Fatal(err)
	}
	var refs []values.Ref
	for _, edge := range edges {
		if edge.Kind == relation {
			refs = append(refs, edge.Target)
		}
	}
	return refs
}

func clipShow(t *testing.T, p *subsystems.Prototype, rec values.Record) values.Screen {
	t.Helper()
	ref := rec.Ref()
	page, err := p.UI().Open(values.Route{View: "show", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func clipOutline(t *testing.T, p *subsystems.Prototype, at values.Record) values.Screen {
	t.Helper()
	page, err := p.UI().Open(values.Route{View: "outline"})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)
	for range 20 {
		_, region := screen.Top().Page().FocusedLeaf()
		row, _ := region.Selected()
		if row.Ref() == at.Ref() {
			return screen
		}
		screen = vimStep(t, p, screen, "j")
	}
	t.Fatalf("%s is not in the outline", at.Ref())
	return screen
}

// selectRow moves the focused list to the row whose field reads want.
func selectRow(t *testing.T, p *subsystems.Prototype, screen values.Screen, field, want string) values.Screen {
	t.Helper()
	for range 60 {
		_, region := screen.Top().Page().FocusedLeaf()
		row, _ := region.Selected()
		if row.Field(field).DisplayText() == want {
			return screen
		}
		screen = vimStep(t, p, screen, "down")
	}
	_, region := screen.Top().Page().FocusedLeaf()
	var rows []string
	for _, row := range region.Nav().VisibleItems().Items() {
		rows = append(rows, row.Field(field).DisplayText())
	}
	t.Fatalf("no row with %s %q in %q", field, want, rows)
	return screen
}

func clipTitles(t *testing.T, p *subsystems.Prototype, parent values.Ref) []string {
	t.Helper()
	set, err := p.Records().Query(values.QuerySpec{Kind: "task", SortBy: "order"})
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, row := range set.Items() {
		at, _ := row.Field("parent").AsRef()
		if at == parent {
			titles = append(titles, row.Title())
		}
	}
	return titles
}

func TestYankCopiesTheDefaultFormat(t *testing.T) {
	t.Parallel()
	p, held := clipboardPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Ship it"})
	screen := clipOutline(t, p, task)

	vimStep(t, p, screen, "y")
	if held.text != task.Ref().String() {
		t.Fatalf("y copied %q, want the reference", held.text)
	}
	clipSet(t, p, "yank.defaultFormat", "title")
	vimStep(t, p, screen, "y")
	if held.text != "Ship it" {
		t.Fatalf("y copied %q, want the title", held.text)
	}
	last, err := p.Clipboard().Value(clipboard.Unnamed)
	if err != nil || last.Text() != "Ship it" || !slices.Equal(last.Refs(), []values.Ref{task.Ref()}) {
		t.Fatalf("last yank = %q %v, %v", last.Text(), last.Refs(), err)
	}
	unnamed := values.Ref{Kind: "register", ID: clipboard.Unnamed}
	page, err := p.UI().Open(values.Route{View: "show", Ref: &unnamed})
	if err != nil || page.Record().Field("value").DisplayText() != "Ship it" {
		t.Fatalf("the register does not show as a record: %v", err)
	}

	held.err = errors.New("no display")
	clipSet(t, p, "yank.defaultFormat", "id")
	screen = vimStep(t, p, screen, "y")
	last, _ = p.Clipboard().Value(clipboard.Unnamed)
	if last.Text() != task.Ref().ID {
		t.Fatalf("a failed system copy lost the yank: %q", last.Text())
	}
	if toasts := screen.Notifications(); !strings.Contains(toasts[len(toasts)-1].Message, "no display") {
		t.Fatalf("a failed system copy was not reported: %v", toasts)
	}
	held.err = nil
	clipSet(t, p, "yank.systemClipboard", false)
	held.text = "mine"
	vimStep(t, p, screen, "y")
	if held.text != "mine" {
		t.Fatal("yank.systemClipboard off still wrote the system clipboard")
	}
}

func TestYankPickerOffersEveryFormat(t *testing.T) {
	t.Parallel()
	p, held := clipboardPrototype(t)
	link := clipCreate(t, p, "context", values.Map{"title": "Docs", "value": "https://example.com/a", "contextKind": "url"})
	base := clipShow(t, p, link)
	screen := vimStep(t, p, base, "Y")
	if screen.ActiveRoute().View != "yank_picker" {
		t.Fatalf("Y opened %q", screen.ActiveRoute().View)
	}
	_, region := screen.Top().Page().FocusedLeaf()
	var formats []string
	for _, row := range region.Nav().VisibleItems().Items() {
		formats = append(formats, row.Ref().ID)
	}
	if formats[0] != "ref" {
		t.Fatalf("the default format does not lead: %v", formats)
	}
	for _, want := range []string{"title", "value", "id", "json", "link", "markdown", "createdAt"} {
		if !slices.Contains(formats, want) {
			t.Errorf("no %s format in %v", want, formats)
		}
	}
	picked := vimStep(t, p, selectRow(t, p, screen, "format", "value"), "enter")
	if held.text != "https://example.com/a" || picked.Top().Z() != 0 {
		t.Fatalf("Enter copied %q at z%d", held.text, picked.Top().Z())
	}
	shared := vimStep(t, p, selectRow(t, p, screen, "format", "link"), "ctrl+s")
	clips := clipAll(t, p, "clip")
	if len(clips) != 1 || clips[0].Field("authorKind").DisplayText() != "owner" || !strings.HasPrefix(held.text, "[Docs](") || clips[0].Field("content").DisplayText() != held.text {
		t.Fatalf("ctrl+s shared %v, copied %q", clips, held.text)
	}
	if shared.Top().Z() != 0 {
		t.Fatal("ctrl+s left the picker open")
	}
}

func TestPasteIntoAnOutline(t *testing.T) {
	t.Parallel()
	p, held := clipboardPrototype(t)
	a := clipCreate(t, p, "task", values.Map{"title": "A", "order": 1, "priority": "P1"})
	b := clipCreate(t, p, "task", values.Map{"title": "B", "order": 2})
	child := clipCreate(t, p, "task", values.Map{"title": "Child", "parent": b.Ref()})

	vimStep(t, p, clipOutline(t, p, a), "y")
	screen := vimStep(t, p, clipOutline(t, p, b), "p")
	if got := clipTitles(t, p, values.Ref{}); !slices.Equal(got, []string{"A", "B", "A"}) {
		t.Fatalf("copy after B: %v", got)
	}
	_, region := screen.Top().Page().FocusedLeaf()
	pasted, _ := region.Selected()
	if pasted.Ref() == a.Ref() || pasted.Field("priority").DisplayText() != "P1" {
		t.Fatalf("the copy %s is not selected or lost its priority", pasted.Ref())
	}

	if cut := vimStep(t, p, clipOutline(t, p, b), "g", "X", "g", "I"); len(clipTitles(t, p, b.Ref())) != 1 {
		t.Fatalf("a row moved inside itself: %v", cut.Notifications())
	}
	vimStep(t, p, clipOutline(t, p, a), "g", "X")
	vimStep(t, p, clipOutline(t, p, child), "P")
	if got := clipTitles(t, p, b.Ref()); !slices.Equal(got, []string{"A", "Child"}) {
		t.Fatalf("move before the child: %v", got)
	}
	vimStep(t, p, clipOutline(t, p, child), "p")
	if got := clipTitles(t, p, b.Ref()); !slices.Equal(got, []string{"A", "Child", "A"}) {
		t.Fatalf("a second paste of a cut must copy: %v", got)
	}

	held.text = "one\n\n  two\n"
	clipRun(t, p, clipOutline(t, p, b), "paste.into", values.Args{"reg": "+"})
	if got := clipTitles(t, p, b.Ref()); !slices.Equal(got, []string{"A", "Child", "A", "one", "two"}) && !slices.Equal(got, []string{"one", "two", "A", "Child", "A"}) {
		t.Fatalf("one row per line: %v", got)
	}
}

func clipRun(t *testing.T, p *subsystems.Prototype, screen values.Screen, verb string, args values.Args) values.Screen {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
	next, _, _, err := p.Step(screen, values.CommandEvent{Command: values.Command{Verb: verb, Args: args}}, target)
	if err != nil {
		t.Fatalf("%s: %v", verb, err)
	}
	return next
}

func TestPasteFollowsTheTarget(t *testing.T) {
	t.Parallel()
	p, _ := clipboardPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Target"})
	other := clipCreate(t, p, "lane", values.Map{"title": "Other"})
	note := clipCreate(t, p, "note", values.Map{"title": "Note", "body": "First."})
	list := clipCreate(t, p, "list", values.Map{"name": "Favourites"})
	queue := clipCreate(t, p, "queue", values.Map{"title": "Queue"})
	paste := func(on values.Record, text string) {
		t.Helper()
		clipRun(t, p, clipShow(t, p, on), "paste.after", values.Args{"text": text})
	}

	paste(task, other.Ref().String())
	if got := clipRelated(t, p, task.Ref(), "related"); !slices.Equal(got, []values.Ref{other.Ref()}) {
		t.Fatalf("a reference on a task relates: %v", got)
	}
	paste(list, other.Ref().String())
	if got := clipRelated(t, p, list.Ref(), "member"); !slices.Equal(got, []values.Ref{other.Ref()}) {
		t.Fatalf("a reference on a list joins it: %v", got)
	}
	paste(queue, task.Ref().String())
	items, err := p.Records().Query(values.QuerySpec{Kind: "queue", Where: values.Map{"parent": queue.Ref()}})
	if err != nil || items.Len()+len(clipAll(t, p, "checklist_item")) == 0 {
		t.Fatalf("a reference on a queue adds no item: %v", err)
	}
	paste(note, "Second.\nThird.")
	if saved, _ := p.Records().Load(note.Ref()); saved.Field("body").DisplayText() != "First.\n\nSecond.\nThird." {
		t.Fatalf("text on a note: %q", saved.Field("body").DisplayText())
	}
	paste(task, "https://example.com/x")
	if got := clipRelated(t, p, task.Ref(), "context"); len(got) != 1 {
		t.Fatalf("a URL on a task adds context: %v", got)
	} else if item, _ := p.Records().Load(got[0]); item.Field("contextKind").DisplayText() != "url" {
		t.Fatalf("context kind = %q", item.Field("contextKind").DisplayText())
	}
	paste(task, "Remember this\nand that")
	if got := clipRelated(t, p, task.Ref(), "about"); len(got) != 1 {
		t.Fatalf("text on a task adds a note: %v", got)
	}

	clipSet(t, p, "paste.contextual", false)
	paste(task, queue.Ref().String())
	if got := clipRelated(t, p, task.Ref(), "related"); len(got) != 1 {
		t.Fatalf("paste.contextual off still related: %v", got)
	}
}

func TestPasteIntoATextInput(t *testing.T) {
	t.Parallel()
	p, held := clipboardPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Target"})
	held.text = "typed"
	screen := vimStep(t, p, clipOutline(t, p, task), "o", "alt+y")
	_, region := screen.Top().Page().FocusedLeaf()
	input, ok := region.Input()
	if !ok || input.Value() != "typed" {
		t.Fatalf("input holds %q (%v): %v", input.Value(), ok, screen.Notifications())
	}
}

func TestPastePickerAppliesTheChosenActionToTheChosenSource(t *testing.T) {
	t.Parallel()
	p, held := clipboardPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Target"})
	other := clipCreate(t, p, "lane", values.Map{"title": "Other"})
	clipCreate(t, p, "clip", values.Map{"title": "From an agent", "content": "agent text", "clipKind": "text", "authorKind": "agent"})
	vimStep(t, p, clipShow(t, p, other), "y")
	held.text = "https://example.com/y"

	picker := vimStep(t, p, clipShow(t, p, task), "alt+p")
	if picker.ActiveRoute().View != "paste_picker" {
		t.Fatalf("alt+p opened %q: %v", picker.ActiveRoute().View, picker.Notifications())
	}
	choose := func(source, action string) values.Screen {
		t.Helper()
		screen := vimStep(t, p, selectRow(t, p, picker, "title", source), "enter")
		return vimStep(t, p, selectRow(t, p, screen, "title", action), "enter")
	}
	done := choose("System clipboard", "Attach as context")
	if got := clipRelated(t, p, task.Ref(), "context"); len(got) != 1 || done.Top().Z() != 0 {
		t.Fatalf("system clipboard as context: %v at z%d, %v", got, done.Top().Z(), done.Notifications())
	}
	choose("From an agent", "Create a task")
	if got := clipTitles(t, p, values.Ref{}); !slices.Contains(got, "agent text") {
		t.Fatalf("shared clip as a task: %v", got)
	}
	choose("Last yank", "Relate to this record")
	if got := clipRelated(t, p, task.Ref(), "related"); !slices.Contains(got, other.Ref()) {
		t.Fatalf("last yank related: %v", got)
	}
	choose("From an agent", "Copy to the clipboard")
	if held.text != "agent text" {
		t.Fatalf("copied %q", held.text)
	}
}

func TestSharedClipboardPickerAndPush(t *testing.T) {
	t.Parallel()
	p, held := clipboardPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Target"})
	base := clipShow(t, p, task)
	held.text = "from outside"
	pushed := vimStep(t, p, base, "g", "Y", "g", "Y")
	if clips := clipAll(t, p, "clip"); len(clips) != 1 || clips[0].Field("content").DisplayText() != "from outside" {
		t.Fatalf("g Y twice shared %d clips: %v", len(clips), pushed.Notifications())
	}
	clip := clipCreate(t, p, "clip", values.Map{"title": "Agent clip", "content": "agent text", "clipKind": "text", "authorKind": "agent"})
	picker := vimStep(t, p, base, "g", "y")
	if picker.ActiveRoute().View != "shared_clipboard" {
		t.Fatalf("g y opened %q: %v", picker.ActiveRoute().View, picker.Notifications())
	}
	picker = selectRow(t, p, picker, "title", "Agent clip")
	copied := vimStep(t, p, picker, "enter")
	saved, _ := p.Records().Load(clip.Ref())
	if held.text != "agent text" || saved.Field("copiedAt").IsZero() || copied.Top().Z() != 0 {
		t.Fatalf("copied %q, copiedAt %v", held.text, saved.Field("copiedAt").Value)
	}
	vimStep(t, p, picker, "alt+y")
	if got := clipRelated(t, p, task.Ref(), "about"); len(got) != 1 {
		t.Fatalf("alt+y pasted into the focused task: %v", got)
	}
}

func TestYankPasteKeysCanBeFreed(t *testing.T) {
	t.Parallel()
	p, held := clipboardPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Target"})
	pin := func() string {
		saved, _ := p.Records().Load(task.Ref())
		return saved.Field("pinStatus").DisplayText()
	}
	screen := clipOutline(t, p, task)
	vimStep(t, p, screen, "!")
	if pin() != "pinned" {
		t.Fatalf("! left the pin %q", pin())
	}
	clipSet(t, p, "keys.yankPaste", false)
	vimStep(t, p, screen, "y", "p")
	if pin() == "pinned" || held.text != "" {
		t.Fatalf("freed keys: pin %q, copied %q", pin(), held.text)
	}
}

func TestPasteIntoALiveTerminal(t *testing.T) {
	p, _ := clipboardPrototype(t)
	_, _, pane := seedPrototypeGraph(t, p)
	portal, err := p.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	probe := liveTerminalProbe{
		proto: p, screen: p.UI().Mount(portal), term: startLiveTerminal(t, pane.Ref().ID), paneID: pane.Ref().ID,
		target: values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}},
	}
	p.Clipboard().Yank(clipboard.NewValue(clipboard.ValueSpec{Text: "echo yanked"}), "")
	probe.step(t, values.LayoutEvent{})
	probe.key(t, "k")
	probe.key(t, "enter")
	probe.key(t, "ctrl+a")
	probe.key(t, "q")
	probe.requireMode(t, values.TerminalBrowseMode)
	sent := probe.requireEffect(t, probe.key(t, "p"), "pty.send")
	if sent.Key.Text != "echo yanked" {
		t.Fatalf("pasted %q", sent.Key.Text)
	}
}
