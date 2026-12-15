package subsystems

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/aitools"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestFilesKeyboardActions(t *testing.T) {
	root := t.TempDir()
	files := filesystem.New(root)
	root = files.Root()
	sub := filepath.Join(root, "sub")
	empty := filepath.Join(root, "empty")
	home := filepath.Join(t.TempDir(), "home")
	for _, dir := range []string{sub, empty, home} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	bin := filepath.Join(root, ".bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	mtm := filepath.Join(bin, "mtm")
	doc := filepath.Join(sub, "report.html")
	for _, path := range []string{mtm, doc, filepath.Join(sub, ".secret"), filepath.Join(home, "notes.txt")} {
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	registerFilesForTest(t, files)

	var launched [][]string
	runner := integrationHandler(func(argv []string) error {
		launched = append(launched, argv)
		return nil
	})
	p, screen := filesTestPrototype(t, aitools.New(aitools.Options{
		Home: root, BinDir: bin, GOOS: "darwin", Editor: "demo-editor", ExecRunner: runner,
	}))
	press := func(keys ...string) {
		t.Helper()
		for _, key := range keys {
			screen = filesTestKey(t, p, screen, key)
		}
	}
	assertRows := func(dir string, want ...string) {
		t.Helper()
		page := screen.Top().Page()
		var got []string
		for _, record := range page.Regions()[0].Nav().VisibleItems().Items() {
			got = append(got, record.Title())
		}
		if screen.ActiveRoute().View != "files" || files.CurrentDir() != dir || !slices.Equal(got, want) {
			t.Fatalf("route %s, directory %s and entries %v, want files, %s and %v", screen.ActiveRoute().View, files.CurrentDir(), got, dir, want)
		}
	}

	screen = filesTestCommand(t, p, screen, "route.open", values.Args{"view": "files"})
	assertRows(root, "empty", "sub")
	press("j", "enter")
	assertRows(sub, "report.html")
	press("o", "e")
	press("O")
	if got := screen.ActiveRoute().View; got != "artifact_handlers" || screen.Top().Z() != 1 {
		t.Fatalf("handler picker = %s, Z=%d", got, screen.Top().Z())
	}
	press("j", "enter")
	assertRows(sub, "report.html")
	want := [][]string{{"open", doc}, {"demo-editor", doc}, {"mtm-md", doc}}
	if !slices.EqualFunc(launched, want, slices.Equal[[]string]) {
		t.Fatalf("handler argv = %q, want %q", launched, want)
	}
	press(".")
	assertRows(sub, ".secret", "report.html")
	press(".")
	assertRows(sub, "report.html")

	press("enter")
	if route := screen.ActiveRoute(); route.View != "files" || len(launched) != 4 || !slices.Equal(launched[3], []string{"open", doc}) {
		t.Fatalf("file default handler route = %+v", route)
	}
	// Clear unmatched numeric input before the next file binding.
	press("6", "ctrl+u", "-")
	assertRows(root, "empty", "sub")
	press("j", "l")
	assertRows(sub, "report.html")
	press("backspace")
	assertRows(root, "empty", "sub")
	press("~")
	assertRows(filesTestRealPath(t, home), "notes.txt")
	press("g", "r")
	assertRows(root, "empty", "sub")
}

func registerFilesForTest(t *testing.T, files *filesystem.Filesystem) {
	t.Helper()
	previous, hadPrevious := filesystem.Get(filesystem.DefaultKey)
	filesystem.Register(filesystem.DefaultKey, files)
	t.Cleanup(func() {
		if hadPrevious {
			filesystem.Register(filesystem.DefaultKey, previous)
		} else {
			filesystem.Remove(filesystem.DefaultKey)
		}
	})
}

func filesTestPrototype(t *testing.T, tools *aitools.AITools) (*Prototype, values.Screen) {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	p := newConfiguredPrototype(store, nil, cfg, tools)
	base, err := p.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	return p, p.UI().Mount(base)
}

func filesTestKey(t *testing.T, p *Prototype, screen values.Screen, key string) values.Screen {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 140, Height: 35}}
	next, _, _, err := p.Step(screen, values.KeyEvent{Key: key}, target)
	if err != nil || len(next.Notifications()) != 0 {
		t.Fatalf("key %q: error %v, notifications %v", key, err, next.Notifications())
	}
	return next
}

func filesTestCommand(t *testing.T, p *Prototype, screen values.Screen, verb string, args values.Args) values.Screen {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 140, Height: 35}}
	next, _, _, err := p.Step(screen, values.CommandEvent{Command: values.Command{Verb: verb, Args: args}}, target)
	if err != nil || len(next.Notifications()) != 0 {
		t.Fatalf("command %q: error %v, notifications %v", verb, err, next.Notifications())
	}
	return next
}

func filesTestRealPath(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func TestMIMEFileOpenAndOpenWith(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "guide.md")
	if err := os.WriteFile(path, []byte("# MIME viewer\n\nFile body.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	files := filesystem.New(root)
	registerFilesForTest(t, files)
	var launched [][]string
	p, screen := filesTestPrototype(t, aitools.New(aitools.Options{Home: root, BinDir: root, GOOS: "darwin", ExecRunner: integrationHandler(func(argv []string) error { launched = append(launched, argv); return nil })}))
	press := func(keys ...string) {
		t.Helper()
		for _, key := range keys {
			screen = filesTestKey(t, p, screen, key)
		}
	}
	screen = filesTestCommand(t, p, screen, "route.open", values.Args{"view": "files"})
	press("o")
	assertMarkdown := func() {
		t.Helper()
		page := screen.Top().Page()
		nav, viewer := page.Regions()[0], page.Regions()[1]
		child, ok := viewer.InnerTabs().ActivePage()
		if page.Route().View != "files" || !ok || child.Route().View != "markdown" || screen.Top().Z() != 0 {
			t.Fatalf("Markdown open = page %s, child %s, layer %d", page.Route().View, child.Route().View, screen.Top().Z())
		}
		if got := child.Regions()[0].Markdown(); got != "# MIME viewer\n\nFile body.\n" {
			t.Fatalf("view content = %q", got)
		}
		left, _ := screen.Layout().RectOf(values.RegionNodeID(0, nav.ID()))
		right, _ := screen.Layout().RectOf(values.RegionNodeID(0, viewer.ID()))
		width := left.W + right.W
		if width == 0 || absDifference(left.W, width/5) > 1 || right.X <= left.X {
			t.Fatalf("Files geometry = nav %+v, viewer %+v", left, right)
		}
	}
	assertMarkdown()
	if len(launched) != 0 {
		t.Fatalf("Markdown default ran external commands: %v", launched)
	}

	press("h", "O")
	rows := screen.Top().Page().Regions()[0].Nav().VisibleItems().Items()
	for i, want := range []struct{ id, kind string }{
		{"tui-markdown", "view"}, {"mtm-web", "command"}, {"vim-pane", "pane"}, {"system-document", "command"},
	} {
		if i >= len(rows) || rows[i].Field("handlerId").DisplayText() != want.id || rows[i].Field("kind").DisplayText() != want.kind {
			t.Fatalf("picker records = %v, missing %+v at %d", rows, want, i)
		}
	}
	press("enter")
	assertMarkdown()
	press("h", "O", "j", "enter")
	if screen.ActiveRoute().View != "files" || len(launched) != 1 || !slices.Equal(launched[0], []string{"mtm-md", filepath.Join(files.Root(), "guide.md")}) {
		t.Fatalf("picker command = %v, %v", screen.ActiveRoute(), launched)
	}

	// User instances use the same matching and dispatch path.
	_, err := p.Config().Create("handler", values.Map{"id": "custom", "label": "Custom", "kind": "command", "mimeTypes": []string{"text/markdown"}, "priority": 300, "command": []string{"custom-viewer", "{{path}}"}})
	if err != nil {
		t.Fatal(err)
	}
	press("o")
	if len(launched) != 2 || launched[1][0] != "custom-viewer" {
		t.Fatalf("custom handler = %v", launched)
	}
}

func absDifference(a, b int) int { return max(a-b, b-a) }

func TestMIMEViewOutsideTabHostOpensPageTab(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("plain <text>\n"), 0600); err != nil {
		t.Fatal(err)
	}
	registerFilesForTest(t, filesystem.New(root))
	p, screen := filesTestPrototype(t, aitools.New(aitools.Options{Home: root, BinDir: root}))
	next, _, _, err := p.Step(screen, values.CommandEvent{Command: values.Command{
		Verb: "filesystem.handleFile", Args: values.Args{"ref": values.Ref{Kind: "file", ID: "notes.txt"}, "handler": "tui-text"},
	}}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 24}})
	if err != nil || len(next.Notifications()) != 0 || next.ActiveRoute().View != "file_code" ||
		next.Tabs().Len() != 2 || next.Top().Page().Regions()[0].Markdown() != "~~~~\nplain <text>\n\n~~~~" {
		t.Fatalf("plain text view = %v, err %v, notifications %v", next.ActiveRoute(), err, next.Notifications())
	}
}

func TestFilesAbspathTrailAndEmptyDirBookmarks(t *testing.T) {
	root := t.TempDir()
	files := filesystem.New(root)
	root = files.Root()
	sub := filepath.Join(root, "sub")
	empty := filepath.Join(root, "empty")
	for _, dir := range []string{sub, empty} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sub, "notes.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	registerFilesForTest(t, files)

	p, screen := filesTestPrototype(t, aitools.New(aitools.Options{Home: root, BinDir: root}))
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 140, Height: 35}}

	trailText := func(s values.Screen) string {
		t.Helper()
		for _, node := range p.UI().Project(s).Nodes() {
			if node.ID == "trail" {
				text, _ := node.Props["text"].(string)
				return text
			}
		}
		t.Fatal("missing trail node")
		return ""
	}
	step := func(key string) {
		t.Helper()
		next, _, _, err := p.Step(screen, values.KeyEvent{Key: key}, target)
		if err != nil {
			t.Fatalf("key %q: %v", key, err)
		}
		screen = next
	}

	screen = filesTestCommand(t, p, screen, "route.open", values.Args{"view": "files"})
	entries := screen.Top().Page().Regions()[0]
	if entries.LocalMode() != "files" || entries.BaseMode() != "browse" {
		t.Fatalf("entries mode/baseMode = %q/%q, want files/browse", entries.LocalMode(), entries.BaseMode())
	}
	if got := trailText(screen); got != root {
		t.Fatalf("root trail = %q, want %q", got, root)
	}

	// Navigating into a non-empty subdirectory updates the trail to its absolute path.
	step("j")
	step("enter")
	if got := trailText(screen); got != sub {
		t.Fatalf("sub trail = %q, want %q", got, sub)
	}

	// Navigating into an empty directory keeps the absolute path in the trail
	// and allows b/B bookmark bindings on the files-mode list region.
	step("-")
	step("enter")
	if files.CurrentDir() != empty {
		t.Fatalf("CurrentDir = %q, want %q", files.CurrentDir(), empty)
	}
	if got := trailText(screen); got != empty {
		t.Fatalf("empty dir trail = %q, want %q", got, empty)
	}

	step("b")
	if screen.Top().Z() != 0 || len(screen.Notifications()) == 0 ||
		screen.Notifications()[0].Message != "No bookmarked directories yet (press B to bookmark current dir)" {
		t.Fatalf("b in empty dir = Z:%d toasts:%+v", screen.Top().Z(), screen.Notifications())
	}
	screen = screen.ClearToasts()

	step("B")
	if len(screen.Notifications()) == 0 || screen.Notifications()[0].Message != "Bookmarked "+empty {
		t.Fatalf("B in empty dir = toasts:%+v, want Bookmarked %s", screen.Notifications(), empty)
	}
	screen = screen.ClearToasts()

	step("b")
	if screen.Top().Z() != 1 || screen.Top().Page().Route().View != "modal.picker" {
		t.Fatalf("b after bookmark in empty dir = Z:%d page:%s", screen.Top().Z(), screen.Top().Page().ID())
	}
}
