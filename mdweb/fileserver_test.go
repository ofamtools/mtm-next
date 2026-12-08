package mdweb

import (
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func get(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestFileServerRootedMode(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	outside, _ := filepath.EvalSymlinks(t.TempDir())
	writeTree(t, root, map[string]string{
		"site/index.html":        "<link href=\"assets/design.css\"><a href=\"01-c4.html\">c4</a>",
		"site/assets/design.css": "body{}",
		"site/README.md":         "# Site\n",
		"site/data.yaml":         "a: 1\n",
		"site/main.go":           "package main\n",
		"site/big.bin":           strings.Repeat("x", 2048),
		"site/zdir/note.mmd":     "graph LR\n",
	})
	writeTree(t, outside, map[string]string{"secret.txt": "secret"})
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "site", "leak.txt")); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(Config{RootDir: root})
	defer h.Close()

	for target, wantCT := range map[string]string{
		"/files/site/index.html":        "text/html; charset=utf-8",
		"/files/site/assets/design.css": "text/css; charset=utf-8",
		"/files/site/data.yaml":         "text/plain; charset=utf-8",
		"/files/site/main.go":           "text/plain; charset=utf-8",
		"/files/site/README.md":         "text/plain; charset=utf-8",
	} {
		rec := get(h, target)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != wantCT {
			t.Errorf("GET %s: status=%d ct=%q, want 200 %q", target, rec.Code, rec.Header().Get("Content-Type"), wantCT)
		}
	}

	// A directory without the trailing slash redirects to the one with it.
	rec := get(h, "/files/site")
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/files/site/" {
		t.Fatalf("GET /files/site: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get(h, "/files"); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/files/" {
		t.Fatalf("GET /files: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	rec = get(h, "/files/site/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /files/site/: status=%d body=%s", rec.Code, rec.Body.String())
	}
	page := rec.Body.String()
	for _, want := range []string{
		`href="/files/"`,               // breadcrumb to the root and the ".." row
		`<span class="name">..</span>`, // parent link
		`<a class="btn" href="/files/site/index.html">Open index.html</a>`,
		`<a class="btn" href="/view?file=site%2FREADME.md">View README.md</a>`,
		`href="/files/site/assets/"`,
		`href="/view?file=site%2FREADME.md"`,
		`href="/files/site/main.go"`,
		`2.0 KB`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("directory page missing %q", want)
		}
	}
	// Folders come first, each group in name order.
	if a, z, f := strings.Index(page, ">assets/<"), strings.Index(page, ">zdir/<"), strings.Index(page, ">big.bin<"); a < 0 || z < a || f < z {
		t.Errorf("folders are not sorted first: assets=%d zdir=%d big.bin=%d", a, z, f)
	}

	// Nothing escapes the root: not by "..", not through a symlink.
	for _, target := range []string{"/files/../" + filepath.Base(outside) + "/secret.txt", "/files/site/leak.txt", "/files/site/..%2f..%2f..%2fetc/passwd"} {
		if rec := get(h, target); rec.Code == http.StatusOK {
			t.Errorf("GET %s escaped the root: status=%d body=%q", target, rec.Code, rec.Body.String())
		}
	}
	if rec := get(h, "/files/site/missing.html"); rec.Code != http.StatusNotFound {
		t.Errorf("missing file: status=%d", rec.Code)
	}
	post := httptest.NewRecorder()
	h.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/files/site/index.html", nil))
	if post.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: status=%d", post.Code)
	}
}

func TestFileServerAnyLocalFileMode(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	writeTree(t, dir, map[string]string{
		"my site/index.html": "<h1>hi</h1>",
		"my site/pic.png":    "\x89PNG\r\n",
		"my site/notes.md":   "# N\n",
	})
	h := NewHandler(Config{BasePath: "/md", AllowAnyLocalFile: true})
	defer h.Close()

	base := FilesURL("/md", filepath.Join(dir, "my site"), false)
	if !strings.HasSuffix(base, "/my%20site") {
		t.Fatalf("FilesURL = %q", base)
	}
	if rec := get(h, base+"/index.html"); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" || rec.Body.String() != "<h1>hi</h1>" {
		t.Fatalf("GET html: status=%d ct=%q body=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	if rec := get(h, base+"/pic.png"); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("GET png: status=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec := get(h, base); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != base+"/" {
		t.Fatalf("GET dir: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	rec := get(h, base+"/")
	page := html.UnescapeString(rec.Body.String())
	for _, want := range []string{
		`href="/md/files/"`,
		`href="` + base + `/index.html"`,
		`href="/md/view?file=` + queryEscapePath(filepath.Join(dir, "my site", "notes.md")) + `"`,
		`Open index.html`,
	} {
		if rec.Code != http.StatusOK || !strings.Contains(page, want) {
			t.Errorf("directory page (status %d) missing %q", rec.Code, want)
		}
	}
	// A file URL never ends with a slash.
	if rec := get(h, base+"/index.html/"); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != base+"/index.html" {
		t.Errorf("file with slash: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get(h, "/md/files/a%00b"); rec.Code != http.StatusBadRequest {
		t.Errorf("NUL byte: status=%d", rec.Code)
	}
}

// The start page of `mtm web serve` hands over to the file server when the
// viewer has nothing to render.
func TestStartPageRedirectsToFileServer(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	writeTree(t, root, map[string]string{"index.html": "<h1>hi</h1>", "assets/a.css": "body{}"})

	// `mtm web serve dir/index.html`: the default file is not Markdown.
	h := NewHandler(Config{RootDir: root, DefaultFile: "index.html"})
	defer h.Close()
	rec := get(h, "/")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/files/index.html" {
		t.Fatalf("non-Markdown default file: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get(h, rec.Header().Get("Location")); rec.Code != http.StatusOK || rec.Body.String() != "<h1>hi</h1>" {
		t.Fatalf("redirect target: status=%d body=%q", rec.Code, rec.Body.String())
	}

	// `mtm web serve dir` with no Markdown in it: the directory browser.
	dirOnly := NewHandler(Config{RootDir: root})
	defer dirOnly.Close()
	rec = get(dirOnly, "/")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/files/" {
		t.Fatalf("directory without Markdown: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get(dirOnly, "/files/"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Open index.html") {
		t.Fatalf("directory browser: status=%d", rec.Code)
	}

	// A Markdown document still opens in the viewer.
	writeTree(t, root, map[string]string{"notes.md": "# Notes\n"})
	if rec := get(dirOnly, "/"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Notes") {
		t.Fatalf("directory with Markdown: status=%d", rec.Code)
	}
}

func queryEscapePath(p string) string {
	return strings.TrimPrefix(ViewURL("", p), "/view?file=")
}

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1536: "1.5 KB", 5 << 20: "5.0 MB", 3 << 30: "3.0 GB"} {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestFileServerDirListingContrastTokens(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	writeTree(t, root, map[string]string{"sub/note.txt": "hi"})
	h := NewHandler(Config{RootDir: root})
	defer h.Close()

	rec := get(h, "/files/sub/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /files/sub/: status=%d", rec.Code)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"--bg:#f8fafc",
		"--bg:#0c1017",
		"--accent:#1d4ed8",
		"--focus:#a24a08",
		"--focus:#f59e0b",
		"--muted:#475569",
		"--error:#b91c1c",
		"--error:#f87171",
		`.error{color:var(--error)}`,
		`:root[data-theme="dark"]`,
		`@media (prefers-color-scheme:dark){:root:not([data-theme="light"])`,
		`a:focus-visible,button:focus-visible{outline:2px solid var(--focus);outline-offset:2px}`,
		`id="theme-toggle"`,
		`localStorage`,
		`<meta name="color-scheme" content="light dark">`,
		`localStorage.getItem("mtm-theme")`,
		`k="mtm-theme"`,
		`nav.crumbs .sep{color:var(--muted)}`,
		`<span class="sep" aria-hidden="true">›</span>`,
		`<span aria-hidden="true">↩</span>`,
		`<span aria-hidden="true">📄</span>`,
		`@media (prefers-reduced-motion:reduce)`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("directory listing HTML missing %q", want)
		}
	}
	if headEnd := strings.Index(page, "</head>"); headEnd < 0 || !strings.Contains(page[:headEnd], `localStorage.getItem("mtm-theme")`) {
		t.Errorf("directory listing HTML missing synchronous <head> FOUC theme script")
	}
	for _, banned := range []string{"#6b7280", "#dc2626", "opacity:.6"} {
		if strings.Contains(page, banned) {
			t.Errorf("directory listing HTML still contains banned style %q", banned)
		}
	}
}

func TestHumanizeDirErrorDoesNotLeakPaths(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"permission", &os.PathError{Op: "open", Path: "/private/secret/dir", Err: os.ErrPermission}, "Permission denied"},
		{"not_exist", &os.PathError{Op: "open", Path: "/private/secret/missing", Err: os.ErrNotExist}, "Directory not found"},
		{"generic", &os.PathError{Op: "readdirent", Path: "/private/secret/broken", Err: errors.New("input/output error")}, "Could not read directory"},
	}
	for _, tc := range cases {
		got := humanizeDirError(tc.err)
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: humanizeDirError = %q, want substring %q", tc.name, got, tc.want)
		}
		if strings.Contains(got, "/private/secret") || strings.Contains(got, "readdirent") {
			t.Errorf("%s: humanizeDirError leaked raw OS path/syscall: %q", tc.name, got)
		}
	}
}
