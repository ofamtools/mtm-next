package transcripts

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestShapes(t *testing.T) {
	want := []string{"prompt Fix it", "reasoning Look first", "tool Bash: ls", "message Done"}
	for name, log := range map[string]string{
		"claude": `{"type":"user","timestamp":"2026-12-15T10:00:00Z","message":{"role":"user","content":"Fix it"}}
{"type":"user","timestamp":"2026-12-15T10:00:00Z","isMeta":true,"message":{"role":"user","content":"not typed"}}
{"type":"assistant","timestamp":"2026-12-15T10:00:01Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"Look first"},{"type":"tool_use","name":"Bash","input":{"command":"ls"}},{"type":"text","text":"Done"}]}}
`,
		"codex": `{"type":"response_item","timestamp":"2026-12-15T10:00:00Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>x</environment_context>"}]}}
{"type":"response_item","timestamp":"2026-12-15T10:00:00Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Fix it"}]}}
{"type":"response_item","timestamp":"2026-12-15T10:00:01Z","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"Look first"}]}}
{"type":"response_item","timestamp":"2026-12-15T10:00:02Z","payload":{"type":"function_call","name":"Bash","arguments":"{\"cmd\":\"ls\"}"}}
{"type":"response_item","timestamp":"2026-12-15T10:00:03Z","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Done"}]}}
`,
		"antigravity": `{"type":"USER_INPUT","created_at":"2026-12-15T10:00:00Z","content":"<USER_REQUEST>Fix it</USER_REQUEST>"}
{"type":"PLANNER_RESPONSE","created_at":"2026-12-15T10:00:01Z","thinking":"Look first","tool_calls":[{"name":"Bash","args":{"CommandLine":"ls"}}]}
{"type":"PLANNER_RESPONSE","created_at":"2026-12-15T10:00:02Z","content":"Done"}
`,
		"omp": `{"type":"message","timestamp":"2026-12-15T10:00:00Z","message":{"role":"user","content":[{"type":"text","text":"Fix it"}]}}
{"type":"message","timestamp":"2026-12-15T10:00:01Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"Look first"},{"type":"toolCall","name":"Bash","arguments":{"command":"ls"}},{"type":"text","text":"Done"}]}}
`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "log.jsonl")
			if err := os.WriteFile(path, []byte(log), 0o600); err != nil {
				t.Fatal(err)
			}
			entries, err := NewReader().Between(path, time.Time{}, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, e := range entries {
				text := e.Kind + " " + e.Text
				if e.Tool != "" {
					text = e.Kind + " " + e.Tool + ": " + e.Text
				}
				got = append(got, text)
			}
			if !slices.Equal(got, want) {
				t.Errorf("entries = %q, want %q", got, want)
			}
		})
	}
}

// TestGrowingLog reads a log, then the lines written since, leaving a line
// that is still being written for later.
func TestGrowingLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	line := `{"type":"user","timestamp":"2026-12-15T10:00:00Z","message":{"role":"user","content":"one"}}` + "\n"
	reader := NewReader()
	for i, step := range []struct {
		log  string
		want int
	}{{line, 1}, {line + line[:20], 1}, {line + line, 2}, {line, 1}} {
		if err := os.WriteFile(path, []byte(step.log), 0o600); err != nil {
			t.Fatal(err)
		}
		entries, err := reader.Between(path, time.Time{}, time.Time{})
		if err != nil || len(entries) != step.want {
			t.Fatalf("step %d read %d entries, want %d: %v", i, len(entries), step.want, err)
		}
	}
}
