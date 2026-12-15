package journey

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readFixture(t *testing.T, name, shape string) Session {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s, err := Read(f, shape, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDocumentIDIsStablePerSession(t *testing.T) {
	a, b := DocumentID("claude", "s1"), DocumentID("claude", "s1")
	if a != b || !strings.HasPrefix(a, "journey-") || len(a) != len("journey-")+16 {
		t.Fatalf("DocumentID = %q, %q", a, b)
	}
	if DocumentID("codex", "s1") == a || DocumentID("claude", "s2") == a {
		t.Fatal("different sessions share an id")
	}
}

func TestMarkdownArcEvidenceAndScrub(t *testing.T) {
	session := readFixture(t, "claude.jsonl", ShapeClaude)
	a := Analyze(session, nil)
	if !a.Qualifies(LiveMinTurns, LiveMinSignalTurns) || a.Qualifies(LiveMinTurns, a.SignalTurns()+1) {
		t.Fatalf("Qualifies with %d signal turns", a.SignalTurns())
	}
	turns := session.Turns()
	made := NewArtifact("Document: Plan", "/tmp/plan.md", turns[2].At().Add(time.Second))
	loose := NewArtifact("Note: Undated", "", time.Time{})
	artifacts := append([]Artifact{made, loose}, Evidence(session, nil)...)
	md := Markdown(a, "sess-1", artifacts, nil)
	if md != Markdown(a, "sess-1", artifacts, nil) {
		t.Fatal("Markdown is not deterministic")
	}
	if strings.Contains(md, "sk-ant-") || strings.Contains(md, "Zz9Yy8") {
		t.Fatalf("secret left in Markdown:\n%s", md)
	}
	// Every cleaned user turn appears, in order.
	last := -1
	for _, turn := range turns {
		line := "> " + strings.SplitN(Scrub(turn.Text()), "\n", 2)[0]
		i := strings.Index(md, line)
		if i <= last {
			t.Fatalf("turn %d (%q) missing or out of order", turn.Order(), line)
		}
		last = i
	}
	for _, want := range []string{
		"[Pull request: https://github.com/acme/demo/pull/42](<https://github.com/acme/demo/pull/42>)",
		"- Commit: 0a1b2c3d4e\n",
		"[File: ~/proj/demo/main.go](<~/proj/demo/main.go>)",
		"[Document: Plan](</tmp/plan.md>)",
		"## Linked records\n\n- Note: Undated\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown lacks %q:\n%s", want, md)
		}
	}
	// The dated artifact sits under the turn said just before it.
	third := strings.Index(md, "\n### 3.")
	fourth := strings.Index(md, "\n### 4.")
	if at := strings.Index(md, "[Document: Plan]"); at < third || at > fourth {
		t.Errorf("artifact not under turn 3")
	}
}

// Scrub is the default signals' Scrub, for tests.
func Scrub(s string) string { return DefaultSignals().Scrub(s) }

func TestReadEdges(t *testing.T) {
	long := `{"type":"user","message":{"role":"user","content":"actually ` + strings.Repeat("x", 200_000) + `"}}` + "\n" + `{"type":"user","message"`
	s, err := Read(strings.NewReader(long), ShapeClaude, nil)
	if err != nil || len(s.Turns()) != 1 {
		t.Fatalf("long line: %d turns, %v", len(s.Turns()), err)
	}
	if _, err := Read(strings.NewReader(""), "gemini", nil); err == nil {
		t.Fatal("unknown shape reads")
	}
	for harness, want := range map[string]string{"claude": ShapeClaude, "claude-fable": ShapeClaude, "codex-sol": ShapeCodex, "agy": ShapeAntigravity, "opencode": ShapeOMP, "gemini": ""} {
		if got := ShapeOf(harness); got != want {
			t.Errorf("ShapeOf(%q) = %q, want %q", harness, got, want)
		}
	}
}
