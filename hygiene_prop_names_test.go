package mtmnext_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var categoryGuardRe = regexp.MustCompile(`!\s*facts\.(column|readOnly|immutable|system|builtin|internal)\b`)

func TestNoCategoryExclusionGuards(t *testing.T) {
	for _, dir := range []string{"subsystems", "defaults/verbs"} {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".json") {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var doc any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			var guards []string
			whenGuards(doc, &guards)
			for _, guard := range guards {
				if categoryGuardRe.MatchString(guard) {
					t.Errorf("%s: guard %q excludes a property category", path, guard)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func whenGuards(value any, guards *[]string) {
	switch value := value.(type) {
	case map[string]any:
		for key, item := range value {
			if guard, ok := item.(string); ok && key == "when" {
				*guards = append(*guards, guard)
			}
			whenGuards(item, guards)
		}
	case []any:
		for _, item := range value {
			whenGuards(item, guards)
		}
	}
}
