package subsystems_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func hintLines() []string {
	lines := make([]string, 24)
	for i := range lines {
		lines[i] = fmt.Sprintf("source-line-%02d", i+1)
	}
	lines[2] += " https://EXAMPLE.com/new"
	lines[3] += " ~/old/file.go:7"
	lines[15] += " ./new/file.go:9"
	lines[17] += " https://example.com/new"
	return lines
}

func assertHintAction(t *testing.T, p *subsystems.Prototype) {
	t.Helper()
	frame, _ := p.Frames().Latest()
	if err := frame.Err(); err != nil {
		t.Fatalf("hint action failed: %v (%+v)", err, frame.Steps())
	}
}

func assertHints(t *testing.T, screen values.Screen, want ...string) {
	t.Helper()
	assertViewLayer(t, screen, "hints_picker", 1)
	items := collectionRegion(t, screen).Nav().VisibleItems().Items()
	var got []string
	for _, item := range items {
		got = append(got, item.Field("value").DisplayText())
	}
	if !slices.Equal(got, want) {
		t.Fatalf("hints %q, want %q", got, want)
	}
}

func assertHintPreview(t *testing.T, p *subsystems.Prototype, screen values.Screen, lines []string, match, first, last int) {
	t.Helper()
	var body string
	for _, node := range p.UI().Project(screen).Nodes() {
		if strings.HasPrefix(node.ID, "z1/") {
			if text, ok := node.Props["markdown"].(string); ok {
				body = text
			}
		}
	}
	_, source, found := strings.Cut(body, "~~~text\n")
	if !found || !strings.Contains(body, fmt.Sprintf("line %d**", match)) {
		t.Fatalf("expected preview of source line %d, got %q", match, body)
	}
	var want []string
	width := len(fmt.Sprint(last))
	for n := first; n <= last; n++ {
		marker := " "
		if n == match {
			marker = "▶"
		}
		want = append(want, fmt.Sprintf("%s %*d  %s", marker, width, n, lines[n-1]))
	}
	if got := strings.TrimSuffix(source, "\n~~~"); got != strings.Join(want, "\n") {
		t.Fatalf("preview:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

func assertRefHint(t *testing.T, row values.Record, ref, source, title, preview string) {
	t.Helper()
	for key, want := range map[string]string{
		"value": ref, "hintKind": "ref", "source": source, "recordTitle": title,
	} {
		if got := row.Field(key).DisplayText(); got != want {
			t.Errorf("%s = %q, want %q for %s", key, got, want, ref)
		}
	}
	for _, field := range []string{"body", "description"} {
		if got := row.Field(field).DisplayText(); !strings.Contains(got, preview) {
			t.Errorf("%s = %q, want %q for %s", field, got, preview, ref)
		}
	}
}

func TestHintsPickerTerminal(t *testing.T) {
	p, clipboard := clipboardPrototype(t)
	tasks, lanes, pane := seedPrototypeGraph(t, p)
	if _, err := pane.Set("task", tasks[0].Ref()); err != nil {
		t.Fatal(err)
	}
	ref := pane.Ref()
	page, err := p.UI().Open(values.Route{View: "terminal", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	lines := hintLines()
	lines[5] += " " + ref.String()
	screen := p.UI().Mount(page).WithTerminalBuffer(values.NewTerminalBuffer(
		ref.ID, lines[4:], nil, lines[:4], values.Size{Width: 100, Height: 20},
	).WithStatus("Live", true, "", ""))

	modal := listKeys(t, p, screen, "enter", "ctrl+a", "f")
	assertHints(t, modal, ref.String(), tasks[0].Ref().String(), lanes[0].Ref().String(),
		"https://example.com/new", "./new/file.go:9", "~/old/file.go:7")
	rows := collectionRegion(t, modal).Nav().VisibleItems().Items()
	assertRefHint(t, rows[0], ref.String(), "focused", pane.Title(), "pane · "+pane.Title())
	assertRefHint(t, rows[1], tasks[0].Ref().String(), "focused", tasks[0].Title(), tasks[0].Title())
	assertRefHint(t, rows[2], lanes[0].Ref().String(), "focused", lanes[0].Title(), lanes[0].Title())
	clipSet(t, p, "hints.refDefaultAction", "paste")
	for _, action := range []string{"alt+i", "enter"} {
		_, effects := collectionEvent(t, p, modal, values.KeyEvent{Key: action})
		assertHintAction(t, p)
		if !slices.ContainsFunc(effects, func(effect values.Effect) bool {
			return effect.Kind == "pty.send" && effect.PaneID == ref.ID &&
				effect.Key.Key == "paste" && effect.Key.Text == ref.String()
		}) {
			t.Fatalf("%s did not paste the focused ID to %s: %+v", action, ref, effects)
		}
	}

	clipSet(t, p, "hints.includeFocusedRefs", false)
	modal = listKeys(t, p, screen, "f")
	assertHints(t, modal, "https://example.com/new", "./new/file.go:9", ref.String(), "~/old/file.go:7")
	assertHintPreview(t, p, modal, lines, 18, 13, 23)
	modal = listKeys(t, p, modal, "j")
	assertHintPreview(t, p, modal, lines, 16, 11, 21)
	modal = listKeys(t, p, modal, "k")
	assertHintPreview(t, p, modal, lines, 18, 13, 23)
	done := listKeys(t, p, modal, "enter")
	assertHintAction(t, p)
	assertViewLayer(t, done, "terminal", 0)
	if clipboard.text != "https://example.com/new" || registerText(t, p, "unnamed") != clipboard.text {
		t.Fatalf("copied %q, want selected URL in clipboard and unnamed register", clipboard.text)
	}

	clipSet(t, p, "hints.previewContextLines", 2)
	clipSet(t, p, "hints.defaultAction", "paste")
	modal = listKeys(t, p, done, "enter", "ctrl+a", "f")
	assertHintPreview(t, p, modal, lines, 18, 16, 20)
	done, effects := collectionEvent(t, p, modal, values.KeyEvent{Key: "enter"})
	assertHintAction(t, p)
	assertViewLayer(t, done, "terminal", 0)
	if !slices.ContainsFunc(effects, func(effect values.Effect) bool {
		return effect.Kind == "pty.send" && effect.PaneID == ref.ID &&
			effect.Key.Key == "paste" && effect.Key.Text == "https://example.com/new"
	}) {
		t.Fatalf("missing paste to %s: %+v", ref, effects)
	}
}

func TestHintsPickerDocument(t *testing.T) {
	p, clipboard := clipboardPrototype(t)
	lines := hintLines()
	lines[19] += " see org/repo#109 and #110"
	lines[20] += " see task:abc"
	lines[21] += " run `make test`"
	lines[22] += " foo:bar json:unknown unknown_error:123 07:18 `json:snippet` https://example.org/#lane:fragment"
	lines[23] += " `ui.page:elsewhere` review_deck:elsewhere agent.profile:elsewhere prompt.segment:elsewhere"
	doc := clipCreate(t, p, "document", values.Map{"title": "Source", "body": strings.Join(lines, "\n")})
	ref := doc.Ref()
	page, err := p.UI().Open(values.Route{View: "document", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)
	modal := listKeys(t, p, screen, "g", "h")
	assertHints(t, modal, ref.String(), "prompt.segment:elsewhere", "agent.profile:elsewhere", "review_deck:elsewhere",
		"ui.page:elsewhere", "https://example.org/#lane:fragment", "json:snippet", "make test", "task:abc", "#110", "org/repo#109",
		"https://example.com/new", "./new/file.go:9", "~/old/file.go:7")
	rows := collectionRegion(t, modal).Nav().VisibleItems().Items()
	assertRefHint(t, rows[0], ref.String(), "focused", "Source", "document · Source")
	assertRefHint(t, rows[4], "ui.page:elsewhere", "", "", "(not in current DB)")
	if got := rows[6].Field("hintKind").DisplayText(); got != "code" {
		t.Fatalf("unknown backtick prefix classified as %q, want code", got)
	}
	source := append([]string{"# Source", "", "", ""}, lines...)
	modal = listKeys(t, p, modal, "j", "j", "j", "j", "j", "j", "j")
	assertHintPreview(t, p, modal, source, 26, 21, 28)

	// Buffered printable input becomes a filter explicitly; modified actions retain it.
	modal = listKeys(t, p, modal, "t", "a", "s", "k", "/")
	modal = listKeys(t, p, modal, "enter")
	assertHints(t, modal, "task:abc")
	assertHintPreview(t, p, modal, source, 25, 20, 28)
	done := listKeys(t, p, modal, "alt+i")
	assertHintAction(t, p)
	assertViewLayer(t, done, "document", 0)
	if clipboard.text != "task:abc" {
		t.Fatalf("paste fallback copied %q, want selected ref", clipboard.text)
	}
}

func TestHintsPickerList(t *testing.T) {
	_, p := openPrototypeStore(t)
	clipCreate(t, p, "task", values.Map{"title": "First https://example.com/first"})
	clipCreate(t, p, "task", values.Map{"title": "Second https://example.com/second"})
	screen := taskIndexScreen(t, p)
	modal := clipRun(t, p, screen, "hints.content", nil)
	assertViewLayer(t, modal, "hints_picker", 1)
	items := collectionRegion(t, modal).Nav().VisibleItems().Items()
	if len(items) != 3 || values.Args(items[1].Raw()).Int("line", 0) <= values.Args(items[2].Raw()).Int("line", 0) {
		t.Fatalf("expected focused ref followed by two hints in descending source line order, got %v", items)
	}
	focused, _ := collectionRegion(t, screen).Selected()
	assertRefHint(t, items[0], focused.Ref().String(), "focused", focused.Title(), focused.Title())
}

func TestHintsPickerOpenAndReveal(t *testing.T) {
	p, clipboard := clipboardPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Open from hint"})
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "file.go")
	if err := os.WriteFile(path, []byte("package file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	source := clipCreate(t, p, "document", values.Map{
		"title": "Links",
		"body":  task.Ref().String() + "\n" + path + ":7",
	})
	ref := source.Ref()
	page, err := p.UI().Open(values.Route{View: "document", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)
	clipSet(t, p, "keys.hints", false)
	disabled := listKeys(t, p, screen, "g", "h")
	assertViewLayer(t, disabled, "document", 0)

	modal := clipRun(t, p, screen, "hints.content", nil)
	previousDir := p.Filesystem().CurrentDir()
	t.Cleanup(func() {
		if err := p.Filesystem().CD(previousDir); err != nil {
			t.Error(err)
		}
	})
	revealed := listKeys(t, p, modal, "j", "alt+r")
	assertHintAction(t, p)
	assertViewLayer(t, revealed, "files", 0)
	if got := p.Filesystem().CurrentDir(); got != dir {
		t.Fatalf("revealed %q, want %q", got, dir)
	}

	selectTaskRef := func(action string) values.Screen {
		t.Helper()
		modal := clipRun(t, p, screen, "hints.content", nil)
		opened := listKeys(t, p, modal, "j", "j", action)
		assertHintAction(t, p)
		if opened.Top().Z() != 0 {
			t.Fatal("acting on a selected record left the picker open")
		}
		return opened
	}
	assertTaskOpened := func(opened values.Screen) {
		t.Helper()
		if got := opened.Top().Page().Route().Ref; got == nil || *got != task.Ref() {
			t.Fatalf("opened %v, want %v", got, task.Ref())
		}
	}
	clipSet(t, p, "hints.defaultAction", "paste")
	assertTaskOpened(selectTaskRef("enter"))
	clipSet(t, p, "hints.refDefaultAction", "copy")
	assertTaskOpened(selectTaskRef("alt+o"))
	for _, action := range []string{"enter", "alt+y"} {
		clipboard.text = ""
		selectTaskRef(action)
		if clipboard.text != task.Ref().String() || registerText(t, p, "unnamed") != clipboard.text {
			t.Fatalf("%s copied %q, want %s in clipboard and register", action, clipboard.text, task.Ref())
		}
	}
}
