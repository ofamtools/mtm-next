package webproto_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebprotoImportFirewall(t *testing.T) {
	const allowedValues = "ofam.dev/mtm-next/subsystems/values"
	const selfPkg = "ofam.dev/mtm-next/subsystems/webproto"

	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		src, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		file, parseErr := parser.ParseFile(fset, path, src, parser.ImportsOnly)
		if parseErr != nil {
			return parseErr
		}
		for _, imp := range file.Imports {
			importPath := strings.Trim(imp.Path.Value, `"`)
			if isStdlibImport(importPath) || importPath == allowedValues || importPath == selfPkg {
				continue
			}
			t.Errorf("%s imports forbidden package %q (only stdlib and %s are allowed)", path, importPath, allowedValues)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk webproto files: %v", err)
	}
}

func isStdlibImport(importPath string) bool {
	firstSegment, _, _ := strings.Cut(importPath, "/")
	return !strings.Contains(firstSegment, ".")
}
