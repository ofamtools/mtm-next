package mtmnext_test

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var cleanRoomDirs = []string{"subsystems", "cmd"}

func walkCleanRoomGoFiles(t *testing.T, includeTests bool, check func(string)) {
	t.Helper()
	for _, dir := range cleanRoomDirs {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			if includeTests || !strings.HasSuffix(path, "_test.go") {
				check(path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

var forbiddenFilenameRe = regexp.MustCompile(`(?i)(^|_)(wave|sprint|phase|milestone)[a-z0-9]*(_|\.go$)`)

func TestDomainFilenames(t *testing.T) {
	walkCleanRoomGoFiles(t, true, func(path string) {
		if forbiddenFilenameRe.MatchString(filepath.Base(path)) {
			t.Errorf("%s: name the file after its domain responsibility", path)
		}
	})
}

func TestNoGodFiles(t *testing.T) {
	const limit = 1000
	walkCleanRoomGoFiles(t, false, func(path string) {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		lines := bytes.Count(source, []byte{'\n'})
		if len(source) > 0 && source[len(source)-1] != '\n' {
			lines++
		}
		if lines >= limit {
			t.Errorf("%s: %d lines; keep Go source files under %d", path, lines, limit)
		}
	})
}

var hidingPropRe = regexp.MustCompile(`^(FormHidden|Hidden|InternalOnly|OmitFrom\w*|HideIn\w*|SkipIn\w*)$`)

func TestNoHidingOrExclusionProps(t *testing.T) {
	fset := token.NewFileSet()
	walkCleanRoomGoFiles(t, false, func(path string) {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			strct, ok := node.(*ast.StructType)
			if !ok {
				return true
			}
			for _, field := range strct.Fields.List {
				for _, name := range field.Names {
					if hidingPropRe.MatchString(name.Name) {
						t.Errorf("%s: %s is a hiding or omission property", fset.Position(name.Pos()), name.Name)
					}
				}
			}
			return true
		})
	})
}
