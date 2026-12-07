package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestVersionFlagsAndSubcommand(t *testing.T) {
	orig := Version
	Version = "0.1.0-test"
	t.Cleanup(func() { Version = orig })

	t.Run("long flag compact", func(t *testing.T) {
		var buf bytes.Buffer
		if err := run(context.Background(), []string{"--version"}, &buf); err != nil {
			t.Fatalf("--version failed: %v", err)
		}
		if got := strings.TrimSpace(buf.String()); got != "mtm-next 0.1.0-test" {
			t.Fatalf("got %q, want %q", got, "mtm-next 0.1.0-test")
		}
	})

	t.Run("short flag compact", func(t *testing.T) {
		var buf bytes.Buffer
		if err := run(context.Background(), []string{"-v"}, &buf); err != nil {
			t.Fatalf("-v failed: %v", err)
		}
		if got := strings.TrimSpace(buf.String()); got != "mtm-next 0.1.0-test" {
			t.Fatalf("got %q, want %q", got, "mtm-next 0.1.0-test")
		}
	})

	t.Run("subcommand text", func(t *testing.T) {
		var buf bytes.Buffer
		if err := run(context.Background(), []string{"version"}, &buf); err != nil {
			t.Fatalf("version failed: %v", err)
		}
		out := buf.String()
		if !strings.Contains(out, "mtm-next 0.1.0-test") || !strings.Contains(out, "go:") {
			t.Fatalf("unexpected version output:\n%s", out)
		}
	})

	t.Run("subcommand json", func(t *testing.T) {
		var buf bytes.Buffer
		if err := run(context.Background(), []string{"version", "--json"}, &buf); err != nil {
			t.Fatalf("version --json failed: %v", err)
		}
		var got buildInfo
		if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal json: %v\n%s", err, buf.String())
		}
		if got.Name != "mtm-next" || got.Version != "0.1.0-test" || got.GoVersion == "" {
			t.Fatalf("unexpected json buildInfo: %+v", got)
		}
	})
}
