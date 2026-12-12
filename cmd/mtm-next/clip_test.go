package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
)

type fakeClipboard struct{ text string }

func (f *fakeClipboard) Copy(text string) error { f.text = text; return nil }
func (f *fakeClipboard) Read() (string, error)  { return f.text, nil }

func TestClipCommands(t *testing.T) {
	t.Setenv("MTM_PANE_ID", "")
	t.Setenv("MTM_TASK_ID", "")
	db := filepath.Join(t.TempDir(), "clip.db")
	store, err := data.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	system := &fakeClipboard{}
	run := func(stdin string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := runClip(append(args, "--db", db), strings.NewReader(stdin), &out, system); err != nil {
			t.Fatalf("clip %v: %v", args, err)
		}
		return out.String()
	}

	run("", "put", "https://example.com", "--author", "agent")
	run("line one\nline two\n", "put", "-", "--title", "From stdin", "--copy")
	if system.text != "line one\nline two" {
		t.Fatalf("--copy put %q on the system clipboard", system.text)
	}
	list := strings.Split(strings.TrimSpace(run("", "list")), "\n")
	if len(list) != 2 || !strings.Contains(list[0], "From stdin") || !strings.Contains(list[0], "owner") || !strings.Contains(list[1], "url") {
		t.Fatalf("list = %q", list)
	}
	if only := run("", "list", "--author", "agent"); strings.Contains(only, "From stdin") || !strings.Contains(only, "example.com") {
		t.Fatalf("list --author agent = %q", only)
	}
	if got := run("", "get"); got != "line one\nline two\n" {
		t.Fatalf("get without an id = %q", got)
	}
	id, _, _ := strings.Cut(list[1], " ")
	run("", "copy", "clip:"+id)
	if system.text != "https://example.com" {
		t.Fatalf("copy put %q on the system clipboard", system.text)
	}
	if got := run("", "get", id, "--json"); !strings.Contains(got, "copiedAt") {
		t.Fatalf("copy did not stamp copiedAt: %s", got)
	}
}
