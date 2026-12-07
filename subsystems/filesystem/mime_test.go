package filesystem_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestMIMEContentDetectionAndRecords(t *testing.T) {
	if _, err := exec.LookPath("file"); err != nil {
		t.Skip("file CLI unavailable")
	}
	root := t.TempDir()
	tests := []struct{ name, body, want string }{
		{"script", "#!/bin/sh\necho hello\n", "text/x-shellscript"},
		{"binary", "\x00\x01\x02\xff\x00", "application/octet-stream"},
		{"guide.md", "# Heading\n\nSome **Markdown**.\n", "text/markdown"},
		{"json", `{"hello": "world", "number": 42}`, "application/json"},
		{"config.json", `{"hello": "world", "number": 42}`, "application/json"},
		{"source.go", "package main\n", "text/x-go"},
		{"config.yaml", "key: value\n", "application/yaml"},
		{"config.toml", "key = 'value'\n", "application/toml"},
		{"table.csv", "name,value\na,1\n", "text/csv"},
	}
	fsys := filesystem.New(root)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			write(t, root, tc.name, tc.body)
			path := filepath.Join(root, tc.name)
			raw, err := exec.Command("file", "--mime-type", "-b", path).Output()
			if err != nil {
				t.Fatal(err)
			}
			if got := filesystem.MIMEType(path); got != tc.want {
				t.Fatalf("MIME = %q, want %q; file CLI = %q", got, tc.want, raw)
			}
			rec, err := fsys.Reader().Load(values.Ref{Kind: "file", ID: tc.name})
			if err != nil || rec.Field("mimeType").DisplayText() != tc.want {
				t.Fatalf("record MIME = %v, %v", rec.Raw(), err)
			}
		})
	}
	// A specific content type wins over a misleading extension.
	write(t, root, "picture.md", "%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	if got := filesystem.MIMEType(filepath.Join(root, "picture.md")); got != "application/pdf" {
		t.Fatalf("content did not win: %s", got)
	}
}

func TestMIMEFallbackAndExtensionRefinement(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root)
	for ext, want := range map[string]string{".markdown": "text/markdown", ".json": "application/json", ".go": "text/x-go", ".yaml": "application/yaml", ".yml": "application/yaml", ".toml": "application/toml", ".csv": "text/csv", ".html": "text/html", ".svg": "image/svg+xml", ".sh": "text/x-shellscript"} {
		write(t, root, "file"+ext, "ordinary text\n")
		if got := filesystem.MIMEType(filepath.Join(root, "file"+ext)); got != want {
			t.Errorf("%s = %s, want %s", ext, got, want)
		}
	}
	write(t, root, "unknown", "hello\n")
	if got := filesystem.MIMEType(filepath.Join(root, "unknown")); got != "text/plain" {
		t.Errorf("text fallback = %s", got)
	}
	write(t, root, "opaque", "\x00\xff\x00")
	if got := filesystem.MIMEType(filepath.Join(root, "opaque")); got != "application/octet-stream" {
		t.Errorf("binary fallback = %s", got)
	}
	if got := filesystem.MIMEType(root); got != "inode/directory" {
		t.Errorf("directory = %s", got)
	}
}

func TestMIMEInvokesFileWithLiteralPath(t *testing.T) {
	root := t.TempDir()
	log := filepath.Join(root, "args")
	// The fake executable records exact argv, without interpreting the target.
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$MIME_TEST_LOG\"\nprintf 'text/plain\\n'\n"
	if err := os.WriteFile(filepath.Join(root, "file"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	t.Setenv("MIME_TEST_LOG", log)
	target := filepath.Join(root, "-space ; $(nothing).md")
	if err := os.WriteFile(target, []byte("markdown"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := filesystem.MIMEType(target); got != "text/markdown" {
		t.Fatal(got)
	}
	args, err := os.ReadFile(log)
	if err != nil || string(args) != strings.Join([]string{"--mime-type", "-b", "--", target, ""}, "\n") {
		t.Fatalf("file argv = %q, %v", args, err)
	}
}
