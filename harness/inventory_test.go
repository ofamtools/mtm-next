package harness

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestHarnessDiscoveryPreservesDefinitionsAndPATHCopies(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, path := range []string{filepath.Join(a, "codex"), filepath.Join(b, "codex"), filepath.Join(b, "custom"), filepath.Join(b, "kilocode")} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(a, "harnesses.json")
	if err := os.WriteFile(config, []byte(`{"harnesses":{
      "codex":{"name":"codex","command":["codex","-m","beta"],"aliasOf":"","defaultModel":"alpha"},
      "custom":{"command":["custom"],"aliasOf":"codex"}
    }}`), 0600); err != nil {
		t.Fatal(err)
	}
	path := a + string(os.PathListSeparator) + b
	rows := DiscoverDefinitions(config, path, []InstalledHarness{{ID: "codex", Configured: true}})
	for _, expected := range []struct{ id, name, source, def, cmd string }{
		{"codex", "codex", "builtin", "", ""},
		{"codex", "codex", "user", "alpha", "beta"},
		{"codex", "codex", "o-ai", "", ""},
		{"custom", "codex", "user", "", ""},
		{"custom", "codex", "PATH", "", ""},
		{"kilocode", "kilo", "PATH", "", ""},
	} {
		if !slices.ContainsFunc(rows, func(row Definition) bool {
			return row.ID == expected.id && row.Name == expected.name && row.Source == expected.source &&
				(expected.def == "" || row.DefaultModel == expected.def) && row.CommandModel == expected.cmd
		}) {
			t.Errorf("missing occurrence %+v", expected)
		}
	}
	var paths []string
	for _, row := range rows {
		if row.ID == "codex" && row.Source == "PATH" {
			paths = append(paths, row.Executable)
		}
	}
	if !slices.Equal(paths, []string{filepath.Join(a, "codex"), filepath.Join(b, "codex")}) {
		t.Fatalf("discovered executable paths: %v", paths)
	}
}
