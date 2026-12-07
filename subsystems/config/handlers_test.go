package config_test

import (
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
	"os"
	"path/filepath"
	"testing"
)

func TestHandlerConfigEditableAndPersistent(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	ref := values.Ref{Kind: "handler", ID: "mtm-web"}
	rec, err := cfg.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Field("kind").DisplayText() != "command" || rec.Field("label").DisplayText() != "MTM Web" {
		t.Fatalf("handler = %v", rec.Raw())
	}
	if _, err = rec.Set("command", []string{"mtm", "web", "open", "{{path}}"}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, "handlers.json")); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	rec, err = cfg.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	command := values.Args(rec.Raw()).Strings("command")
	if len(command) != 4 || command[1] != "web" {
		t.Fatalf("persisted handler = %v", rec.Raw())
	}
}
