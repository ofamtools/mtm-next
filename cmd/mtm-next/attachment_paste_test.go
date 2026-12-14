package main

import (
	"os"
	"path/filepath"
	"testing"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestBubbleTeaPasteCapturesAttachment(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MTM_ATTACHMENTS_DIR", dir)
	m := startupModel(t, map[string]any{"startup.page": "index:task"})
	const content = "First line\nSecond line: λ"
	next, _ := m.Update(tea.PasteMsg{Content: content})
	m = next.(model)
	set, err := m.proto.Records().Query(values.QuerySpec{Kind: "attachment"})
	if err != nil {
		t.Fatal(err)
	}
	rows := set.Items()
	if len(rows) != 1 {
		t.Fatalf("host paste made %d attachments: %v", len(rows), m.screen.Notifications())
	}
	abs := rows[0].Field("absPath").DisplayText()
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(abs) || filepath.Dir(abs) != canonical || rows[0].Field("attachmentType").DisplayText() != "text" {
		t.Fatalf("attachment path=%q type=%q", abs, rows[0].Field("attachmentType").DisplayText())
	}
	if got, err := os.ReadFile(abs); err != nil || string(got) != content {
		t.Fatalf("saved content=%q (%v), want %q", got, err, content)
	}
}
