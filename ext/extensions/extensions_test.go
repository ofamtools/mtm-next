package extensions

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFindAndDiscoverTools(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := writeScript(t, dir, "o-alpha", "echo alpha")
	b := writeScript(t, dir, "o-beta", "echo beta")
	// Non-o-* executable and non-executable o-* file must be ignored.
	writeScript(t, dir, "other-tool", "echo other")
	if err := os.WriteFile(filepath.Join(dir, "o-readme"), []byte("not exec"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := FindBinary("o-alpha", []string{dir}, false); got != a {
		t.Fatalf("FindBinary = %q, want %q", got, a)
	}
	if got := FindBinary("o-missing", []string{dir}, false); got != "" {
		t.Fatalf("FindBinary missing = %q, want empty", got)
	}

	tools := DiscoverTools([]string{dir, filepath.Join(dir, "absent")})
	if len(tools) != 2 || tools[0] != a || tools[1] != b {
		t.Fatalf("DiscoverTools = %v, want [%s %s]", tools, a, b)
	}
}

func TestProbeTimeoutAndBoundedOutput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	loud := writeScript(t, dir, "o-loud", "printf '%0200d' 0")
	res := Probe(context.Background(), loud, 2*time.Second, 32)
	if !res.Exited || res.Err != nil {
		t.Fatalf("loud probe failed: exited=%v err=%v", res.Exited, res.Err)
	}
	if len(res.Stdout) != 32 {
		t.Fatalf("bounded stdout len = %d, want 32", len(res.Stdout))
	}

	slow := writeScript(t, dir, "o-slow", "sleep 30")
	start := time.Now()
	timed := Probe(context.Background(), slow, 250*time.Millisecond, 1024)
	if timed.Exited || timed.Err == nil || !strings.Contains(timed.Err.Error(), "no answer") {
		t.Fatalf("slow probe = %+v, want timeout", timed)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("timeout took %v, expected prompt process-group kill", elapsed)
	}
}
