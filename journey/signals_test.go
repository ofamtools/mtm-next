package journey

import (
	"strings"
	"testing"
)

func TestDefaultSignalsParse(t *testing.T) {
	if _, err := ParseSignals(defaultSignalsJSON); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseSignals([]byte(`{"pythonSpace": "x"}`)); err == nil {
		t.Fatal("a bad signals file parses")
	}
}

// Python's \b and \s are Unicode-aware; RE2's are ASCII. These cases differ
// between the two engines and must follow Python.
func TestUnicodeWordBoundaries(t *testing.T) {
	s := DefaultSignals()
	for text, want := range map[string]int{
		"éactually":          0, // é is a word character
		"naïve-actually":     1,
		"pivotésimo":         0,
		"never mind":         1, // no-break space is \s
		"never\u0085mind":    1,
		"primitives":         0, // pivot set; see design below
		"actually, actually": 2,
	} {
		if got, _ := s.Count(text); got != want {
			t.Errorf("pivot hits in %q = %d, want %d", text, got, want)
		}
	}
	for text, want := range map[string]int{
		"primitives":    1, // backtracks past "primitive"
		"encapsulation": 0,
		"hard rule":     1,
		"UX_thing":      0,
	} {
		if _, got := s.Count(text); got != want {
			t.Errorf("design hits in %q = %d, want %d", text, got, want)
		}
	}
}

func TestCleanAndScrub(t *testing.T) {
	s := DefaultSignals()
	for raw, want := range map[string]string{
		"  plain words  ":                                        "plain words",
		"[mtm mail] note: actually":                              "",
		"You are a worker on lane x":                             "",
		"<system-reminder>x</system-reminder> kept":              "kept",
		"<pasted_content a=1>\nx\n</pasted_content>":             "",
		"<system-reminderx>not a block</system-reminderx> stays": "<system-reminderx>not a block</system-reminderx> stays",
		"hey, read with `mtm msg inbox` please":                  "",
	} {
		if got := s.Clean(raw); got != want {
			t.Errorf("Clean(%q) = %q, want %q", raw, got, want)
		}
	}
	scrubbed := s.Scrub("token ghp_" + strings.Repeat("a", 24) + " and password: hunter2hunter2")
	if strings.Contains(scrubbed, "ghp_") || strings.Contains(scrubbed, "hunter2") || !strings.Contains(scrubbed, "password: [REDACTED]") {
		t.Errorf("Scrub = %q", scrubbed)
	}
}
