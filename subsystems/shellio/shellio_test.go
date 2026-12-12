package shellio

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestExpandQuotesKnownVariablesOnly(t *testing.T) {
	vars := map[string]string{"TITLE": "it's; rm -rf /", "FILE": "/tmp/a b.md"}
	cases := map[string]string{
		"echo $TITLE":         `echo 'it'\''s; rm -rf /'`,
		"wc -l ${FILE}":       `wc -l '/tmp/a b.md'`,
		"echo $HOME $1 $":     "echo $HOME $1 $",
		"echo $$TITLE ${FILE": "echo $TITLE ${FILE",
	}
	for line, want := range cases {
		if got := Expand(line, vars); got != want {
			t.Errorf("Expand(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestHistoryIsPerPrefixAndBounded(t *testing.T) {
	s := New(Options{})
	for _, line := range []string{"a", "a", "", "b", "c"} {
		s.Remember("!", line, 2)
	}
	s.Remember("|", "jq .", 2)
	if got := s.History("!"); !slices.Equal(got, []string{"b", "c"}) {
		t.Fatalf("! history = %v", got)
	}
	if got := s.History("|"); !slices.Equal(got, []string{"jq ."}) {
		t.Fatalf("| history = %v", got)
	}
}

// TestLocalShellPipesAndCaptures runs the real /bin/sh: stdin reaches the
// command, stdout and stderr are captured apart, and the exit code, working
// directory, byte limit and timeout are honoured.
func TestLocalShellPipesAndCaptures(t *testing.T) {
	s, dir := New(Options{}), t.TempDir()
	res := s.Run(context.Background(), Request{Command: "tr a-z A-Z; pwd -P >&2; exit 3", Dir: dir, Stdin: "piped\n"})
	if res.Stdout != "PIPED\n" || !strings.HasSuffix(strings.TrimSpace(res.Stderr), dir) || res.ExitCode != 3 || res.Error != "" || res.OK() {
		t.Fatalf("result = %+v", res)
	}
	if res := s.Run(context.Background(), Request{Command: "printf 123456", Limit: 4}); res.Stdout != "1234" || !res.Truncated || !res.OK() {
		t.Fatalf("limited result = %+v", res)
	}
	if res := s.Run(context.Background(), Request{Command: "sleep 5", Timeout: 50 * time.Millisecond}); res.Error == "" || res.OK() {
		t.Fatalf("timed-out result = %+v", res)
	}
}
