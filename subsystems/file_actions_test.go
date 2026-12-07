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

	press("7")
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
	press("7", "-")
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
	press("7", "o")
	if len(launched) != 1 || !slices.Equal(launched[0], []string{"mtm-md", filepath.Join(files.Root(), "guide.md")}) {
		t.Fatalf("default command = %v", launched)
	}
	press("O")
	rows := screen.Top().Page().Regions()[0].Nav().VisibleItems().Items()
	if len(rows) < 4 || rows[0].Field("kind").DisplayText() != "command" || rows[1].Field("kind").DisplayText() != "view" || rows[1].Field("mimeMatch").DisplayText() != "text/markdown" {
		t.Fatalf("picker records = %v", rows)
	}
	press("j", "enter")
	if screen.ActiveRoute().View != "markdown" || screen.Top().Z() != 0 || len(launched) != 1 {
		t.Fatalf("view dispatch: route=%v z=%d commands=%v", screen.ActiveRoute(), screen.Top().Z(), launched)
	}
	if got := screen.Top().Page().Regions()[0].Markdown(); got != "# MIME viewer\n\nFile body.\n" {
		t.Fatalf("view content = %q", got)
	}
	// Editing an ordinary handler Property immediately changes default open.
	handler, err := p.Config().Load(values.Ref{Kind: "handler", ID: "tui-markdown"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = handler.Set("priority", 200); err != nil {
		t.Fatal(err)
	}
	press("7", "enter")
	if screen.ActiveRoute().View != "markdown" || len(launched) != 1 {
		t.Fatalf("configured default view = %v, commands %v", screen.ActiveRoute(), launched)
	}
	// Open With can still choose the command after changing the default.
	press("7", "O", "j", "enter")
	if screen.ActiveRoute().View != "files" || len(launched) != 2 || launched[1][0] != "mtm-md" {
		t.Fatalf("picker command = %v, %v", screen.ActiveRoute(), launched)
	}
	// User instances use the same matching and dispatch path.
	_, err = p.Config().Create("handler", values.Map{"id": "custom", "label": "Custom", "kind": "command", "mimeTypes": []string{"text/markdown"}, "priority": 300, "command": []string{"custom-viewer", "{{path}}"}})
	if err != nil {
		t.Fatal(err)
	}
	press("o")
	if len(launched) != 3 || launched[2][0] != "custom-viewer" {
		t.Fatalf("custom handler = %v", launched)
	}
}

func TestMIMETextDefaultUsesConfiguredPage(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("plain <text>\n"), 0600); err != nil {
		t.Fatal(err)
	}
	registerFilesForTest(t, filesystem.New(root))
	p, screen := filesTestPrototype(t, aitools.New(aitools.Options{Home: root, BinDir: root}))
	screen = filesTestKey(t, p, screen, "7")
	screen = filesTestKey(t, p, screen, "enter")
	if screen.ActiveRoute().View != "code" || screen.Top().Page().Regions()[0].Markdown() != "~~~~\nplain <text>\n\n~~~~" {
		t.Fatalf("plain text view = %+v, %q", screen.ActiveRoute(), screen.Top().Page().Regions()[0].Markdown())
	}
}
