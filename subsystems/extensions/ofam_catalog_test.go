package extensions

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	extext "ofam.dev/mtm-next/ext/extensions"
)

func TestOFAMCatalogData(t *testing.T) {
	x := New(Options{}, nil, nil, nil)
	entries := x.Catalog()
	if len(entries) < 30 {
		t.Fatalf("catalog contains %d tools", len(entries))
	}
	names := map[string]bool{}
	for _, entry := range entries {
		if names[entry.Name] || entry.Name == "" || entry.Summary == "" {
			t.Fatalf("invalid catalog entry %+v", entry)
		}
		names[entry.Name] = true
		if !slices.Contains([]string{"core", "optional", "app"}, entry.Category) {
			t.Fatalf("category %q", entry.Category)
		}
		if err := extext.ValidateInstallPackage(entry.Package); err != nil {
			t.Fatal(err)
		}
	}
	entries[0].Name = "changed"
	if x.Catalog()[0].Name == "changed" {
		t.Fatal("catalog shares mutable slice")
	}
}

func TestOFAMToolSearchDirectories(t *testing.T) {
	home := t.TempDir()
	goA := t.TempDir()
	goB := t.TempDir()
	pathDir := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GOPATH", goA+string(os.PathListSeparator)+goB)
	t.Setenv("PATH", pathDir)
	want := []string{filepath.Join(home, "bin"), filepath.Join(goA, "bin"), filepath.Join(goB, "bin"), pathDir}
	names := []string{"o-home", "o-go-a", "o-go-b", "o-path"}
	for i, dir := range want {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, names[i]), nil, 0755); err != nil {
			t.Fatal(err)
		}
	}
	x := New(Options{}, nil, nil, nil)
	if got := x.engine.toolDirs(); !slices.Equal(got, want) {
		t.Fatalf("dirs %v want %v", got, want)
	}
	got := extext.DiscoverTools(x.engine.toolDirs())
	if len(got) != 4 {
		t.Fatalf("discovered %v", got)
	}
	for i, name := range names {
		if bin := extext.FindBinary(name, x.engine.toolDirs(), true); bin != filepath.Join(want[i], name) {
			t.Fatalf("%s path %s", name, bin)
		}
	}
	// The installation destination wins over older executables on PATH.
	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, "o-path"), nil, 0755); err != nil {
		t.Fatal(err)
	}
	x = New(Options{BinDir: binDir}, nil, nil, nil)
	if got := extext.FindBinary("o-path", x.engine.toolDirs(), true); got != filepath.Join(binDir, "o-path") {
		t.Fatalf("install destination lost: %s", got)
	}
}
