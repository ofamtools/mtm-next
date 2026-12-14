package filesystem_test

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/filesystem"
)

type handlerRunner struct {
	argv        []string
	interactive bool
	err         error
	calls       int
}

func (r *handlerRunner) Run(argv []string) error {
	r.argv = argv
	r.calls++
	r.interactive = false
	return r.err
}

func (r *handlerRunner) RunInteractive(argv []string) error {
	err := r.Run(argv)
	r.interactive = true
	return err
}

func executable(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, nil, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func handlerIDs(handlers []filesystem.FileHandler) []string {
	var ids []string
	for _, handler := range handlers {
		ids = append(ids, handler.ID())
	}
	return ids
}

func TestFileHandleMediaAndURI(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "folder.html")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	pathWithSpaces := filepath.Join(dir, "a file.svg")
	fileURI := (&url.URL{Scheme: "file", Host: "localhost", Path: pathWithSpaces}).String()
	for _, tc := range []struct {
		uri, canonical, mediaKind, local string
	}{
		{"report.MD", filepath.Join(dir, "report.MD"), "markdown", filepath.Join(dir, "report.MD")},
		{"~/report.txt", filepath.Join(dir, "report.txt"), "text", filepath.Join(dir, "report.txt")},
		{fileURI, pathWithSpaces, "html", pathWithSpaces},
		{folder, folder, "dir", folder},
		{"http", filepath.Join(dir, "http"), "file", filepath.Join(dir, "http")},
		{"https://example.invalid/file.md?show=1", "https://example.invalid/file.md?show=1", "url", ""},
	} {
		h := filesystem.HandleAt(tc.uri, dir, dir)
		if h.URI() != tc.canonical || h.MediaKind() != tc.mediaKind || h.LocalPath() != tc.local || h.Err() != nil {
			t.Errorf("HandleAt(%q) = (%q, %q, %q, %v), want (%q, %q, %q, nil)",
				tc.uri, h.URI(), h.MediaKind(), h.LocalPath(), h.Err(), tc.canonical, tc.mediaKind, tc.local)
		}
	}
	for _, uri := range []string{"", "https://", "file://remote/some/path", "file:///a%ZZ"} {
		h := filesystem.Handle(uri)
		if h.Err() == nil || len(h.Handlers()) != 0 {
			t.Errorf("invalid target %q: err = %v, handlers = %v", uri, h.Err(), handlerIDs(h.Handlers()))
		}
	}
}

func TestHandlerRulesAndDiscovery(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	executable(t, dir, "mtm", 0o700)
	executable(t, dir, "o-view", 0o700)
	executable(t, dir, "o-json", 0o600)
	executable(t, dir, "o-other", 0o700)
	options := []filesystem.HandlerOption{
		filesystem.WithBinDir(dir), filesystem.WithGOOS("darwin"), filesystem.WithEditor("vi"),
	}
	for _, tc := range []struct {
		target string
		ids    []string
	}{
		{filepath.Join(dir, "draft.html"), []string{"system-html", "mtm-web", "vim-pane", "tui-text", "system", "editor", "browser", "ofam", "ofam/mtm", "reveal"}},
		{filepath.Join(dir, "draw.SVG"), []string{"system-document", "mtm-web", "vim-pane", "system", "browser", "ofam", "ofam/mtm", "reveal"}},
		{filepath.Join(dir, "settings.json"), []string{"o-json", "vim-pane", "tui-json", "system-document", "mtm-web", "system", "editor", "ofam", "reveal"}},
		{filepath.Join(dir, "transfer.bin"), []string{"system", "mtm-web", "vim-pane", "ofam", "reveal"}},
		{"https://example.invalid/folder/a.md", []string{"browser"}},
	} {
		handle := filesystem.Handle(tc.target)
		if got := handlerIDs(handle.Handlers(options...)); !slices.Equal(got, tc.ids) {
			t.Errorf("Handlers(%q) = %v, want %v", tc.target, got, tc.ids)
		}
		if got := handlerIDs(filesystem.HandlersFor(tc.target, options...)); !slices.Equal(got, tc.ids) {
			t.Errorf("HandlersFor(%q) = %v, want %v", tc.target, got, tc.ids)
		}
	}
	opened, err := filesystem.Launch(filepath.Join(dir, "draft.html"), "reveal", append(options,
		filesystem.WithExecRunner(&handlerRunner{}))...)
	if want := []string{"open", "-R", filepath.Join(dir, "draft.html")}; err != nil || !slices.Equal(opened.Argv(), want) {
		t.Errorf("darwin reveal = %v, %v, want %v", opened.Argv(), err, want)
	}
	opened, err = filesystem.Launch(filepath.Join(dir, "draft.html"), "reveal", append(options,
		filesystem.WithGOOS("linux"), filesystem.WithExecRunner(&handlerRunner{}))...)
	if want := []string{"xdg-open", dir}; err != nil || !slices.Equal(opened.Argv(), want) {
		t.Errorf("linux reveal = %v, %v, want %v", opened.Argv(), err, want)
	}
}

func TestHandlerSelectionAndDispatch(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	path := filepath.Join(dir, "a file ; thing.go")
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	runner := &handlerRunner{}
	options := []filesystem.HandlerOption{
		filesystem.WithBinDir(dir), filesystem.WithGOOS("darwin"), filesystem.WithExecRunner(runner),
		filesystem.WithEditor(`"some editor" --flag 'two words' --empty "" escaped\ space '$unchanged'`),
	}
	handle := filesystem.Handle(uri)
	for _, selectHandler := range []func() (filesystem.FileHandler, bool){
		func() (filesystem.FileHandler, bool) { return handle.OptimalHandler(options...) },
		func() (filesystem.FileHandler, bool) { return filesystem.OptimalHandler(uri, options...) },
	} {
		spec, ok := selectHandler()
		if !ok || spec.ID() != "vim-pane" || spec.Kind() != "pane" || spec.Label() == "" {
			t.Fatalf("optimal = %q, %v, want vim-pane", spec.ID(), ok)
		}
	}
	want := []string{"some editor", "--flag", "two words", "--empty", "", "escaped space", "$unchanged", path}
	spec, err := handle.Launch("editor", options...)
	if err != nil || spec.ID() != "editor" || !runner.interactive || !slices.Equal(runner.argv, want) {
		t.Fatalf("Open default = %q, %v, argv %q, want %q", spec.ID(), err, runner.argv, want)
	}
	runner.argv[0] = "modified"
	if !slices.Equal(spec.Argv(), want) {
		t.Errorf("runner changed returned spec: %q", spec.Argv())
	}
	spec, err = filesystem.Launch(uri, "editor", options...)
	if err != nil || spec.ID() != "editor" || !slices.Equal(runner.argv, want) {
		t.Errorf("Open explicit = %q, %v, argv %q, want %q", spec.ID(), err, runner.argv, want)
	}

	runner.err = errors.New("launch failed")
	spec, err = handle.Launch("reveal", options...)
	if spec.ID() != "reveal" || runner.interactive || !errors.Is(err, runner.err) {
		t.Errorf("failed launch = %q, %v, want reveal, %v", spec.ID(), err, runner.err)
	}
	before := runner.calls
	if spec, err := handle.Launch("missing", options...); err == nil || spec.ID() != "" || runner.calls != before {
		t.Errorf("missing handler launched or returned spec: %q, %v; calls = %d", spec.ID(), err, runner.calls)
	}

	empty := filesystem.Handle(filepath.Join(dir, "opaque.bin"))
	options = append(options, filesystem.WithGOOS("unknown"))
	disabled, err := filesystem.WithHandlerConfig([]byte(`[]`))
	if err != nil {
		t.Fatal(err)
	}
	options = append(options, disabled)
	if spec, ok := empty.OptimalHandler(options...); ok || spec.ID() != "" {
		t.Errorf("optimal for no matching handler = %q, %v", spec.ID(), ok)
	}
	if _, err := empty.Launch("", options...); err == nil || runner.calls != before {
		t.Errorf("opening without a match: %v; calls = %d", err, runner.calls)
	}
}

func TestEditorEnvironmentAcceptsLiteralExecutablePath(t *testing.T) {
	dir := t.TempDir()
	editor := executable(t, dir, "my editor", 0o700)
	t.Setenv("EDITOR", editor)
	target := filepath.Join(dir, "notes.txt")
	handler, err := filesystem.Launch(target, "editor", filesystem.WithBinDir(dir), filesystem.WithExecRunner(&handlerRunner{}))
	if want := []string{editor, target}; err != nil || !slices.Equal(handler.Argv(), want) {
		t.Fatalf("EDITOR path = %q, %v, want %q", handler.Argv(), err, want)
	}
}

func TestMIMEHandlersPriorityAndViewDispatch(t *testing.T) {
	root := t.TempDir()
	write(t, root, "guide.md", "# Guide\n")
	target := filesystem.Handle(filepath.Join(root, "guide.md"))
	handlers := target.Handlers(filesystem.WithBinDir(root))
	ids := handlerIDs(handlers)
	last := -1
	for _, id := range []string{"tui-markdown", "mtm-web", "vim-pane", "system-document"} {
		next := slices.Index(ids, id)
		if next <= last {
			t.Fatalf("missing or out-of-order %s: %v", id, ids)
		}
		last = next
	}
	for i := 1; i < len(handlers); i++ {
		if handlers[i].Priority() > handlers[i-1].Priority() {
			t.Fatalf("unsorted handlers: %v", ids)
		}
	}
	runner := &handlerRunner{}
	chosen, err := target.Launch("tui-markdown", filesystem.WithExecRunner(runner))
	if err != nil || chosen.Kind() != "view" || chosen.View() != "markdown" || runner.calls != 0 {
		t.Fatalf("view launch = %+v, %v; calls %d", chosen, err, runner.calls)
	}
	chosen, err = target.Launch("", filesystem.WithExecRunner(runner))
	if err != nil || chosen.Kind() != "view" || chosen.View() != "markdown" || runner.calls != 0 {
		t.Fatalf("default view = %v, %v", chosen, err)
	}
}

func TestConfiguredHandlerMatching(t *testing.T) {
	root := t.TempDir()
	write(t, root, "notes.md", "# Notes\n")
	config, err := filesystem.WithHandlerConfig([]byte(`[
 {"id":"all","kind":"command","label":"All","mimeTypes":["*/*"],"priority":1,"command":["open","{{path}}"]},
 {"id":"text","kind":"view","label":"Text","mimeTypes":["text/*"],"priority":2,"view":"text"},
 {"id":"exact","kind":"view","label":"Exact","mimeTypes":["text/markdown"],"priority":3,"view":"markdown"},
 {"id":"glob","kind":"command","label":"Glob","extensions":["*.md"],"priority":3,"command":["custom","{{path}}"]},
 {"id":"image","kind":"view","mimeTypes":["image/*"],"view":"image"}
 ]`))
	if err != nil {
		t.Fatal(err)
	}
	handlers := filesystem.HandlersFor(filepath.Join(root, "notes.md"), config)
	if got := handlerIDs(handlers); !slices.Equal(got, []string{"exact", "glob", "text", "all"}) {
		t.Fatalf("matches = %v", got)
	}
	for i, want := range []string{"text/markdown", "*.md", "text/*", "*/*"} {
		if handlers[i].MIMEMatch() != want {
			t.Fatalf("match %d = %q", i, handlers[i].MIMEMatch())
		}
	}
	if _, err := filesystem.WithHandlerConfig([]byte(`broken`)); err == nil {
		t.Fatal("invalid config accepted")
	}
}

func TestDefaultMIMEHandlerKindsAndEditorFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	executable(t, dir, "vim", 0o700)
	runner := &handlerRunner{}
	opts := []filesystem.HandlerOption{filesystem.WithGOOS("darwin"), filesystem.WithBinDir(dir), filesystem.WithExecRunner(runner)}
	for _, tc := range []struct {
		name, kind, destination string
		priority                int
	}{
		{"guide.md", "view", "markdown", 130},
		{"data.json", "pane", "o-json", 130},
		{"data.jsonl", "pane", "o-json", 130},
		{"data.csv", "pane", "o-csv", 130},
		{"data.tsv", "pane", "o-csv", 130},
		{"notes.txt", "pane", "vim", 120},
		{"source.go", "pane", "vim", 120},
		{"image.png", "command", "open", 110},
		{"report.html", "command", "open", 110},
		{"report.pdf", "command", "open", 110},
		{"blob.bin", "command", "open", 110},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := executable(t, dir, tc.name, 0o600)
			h, ok := filesystem.OptimalHandler(path, opts...)
			got := h.View()
			if argv := h.Argv(); len(argv) != 0 {
				got = argv[0]
			}
			if !ok || h.Kind() != tc.kind || got != tc.destination || h.Priority() != tc.priority {
				t.Fatalf("default = %+v, want %s %s (%d)", h, tc.kind, tc.destination, tc.priority)
			}
		})
	}
	executable(t, dir, "nvim", 0o700)
	path := filepath.Join(dir, "notes.txt")
	chosen, err := filesystem.Launch(path, "", opts...)
	if err != nil || !slices.Equal(chosen.Argv(), []string{"nvim", path}) || runner.calls != 0 {
		t.Fatalf("pane choice = %v (%v), external launches = %d", chosen.Argv(), err, runner.calls)
	}
}
