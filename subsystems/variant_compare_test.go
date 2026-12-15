package subsystems_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func assertVariantDiff(t *testing.T, screen values.Screen, fragments ...string) {
	t.Helper()
	for _, row := range collectionRegion(t, screen).Nav().Items().Items() {
		if row.Field("Name").DisplayText() == "contentDiff" {
			detail := row.Field("Details").DisplayText()
			for _, part := range fragments {
				if !strings.Contains(detail, part) {
					t.Fatalf("content diff omitted %q: %s", part, detail)
				}
			}
			return
		}
	}
	t.Fatal("comparison omitted the content diff row")
}

func TestVariantsShowCompareAndInspect(t *testing.T) {
	p, _ := clipboardPrototype(t)
	pathA, pathB := filepath.Join(t.TempDir(), "a.md"), filepath.Join(t.TempDir(), "b.md")
	for path, contents := range map[string]string{pathA: "old text\n", pathB: "new text\n"} {
		if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	s := libraryEvent(t, p, mountPickerOrigin(t, p), "route.open", values.Args{
		"view": "library_harnesses", "items": []values.Map{
			{"id": "a", "title": "A", "name": "shared", "source": "first", "path": pathA, "extra": "custom A"},
			{"id": "b", "title": "B", "name": "shared", "source": "second", "path": pathB, "extra": "custom B"},
		},
	})
	region := collectionRegion(t, s)
	if region.BindingFacts()["hasVariants"] != true {
		t.Fatalf("missing fact for selected record: %v", region.BindingFacts())
	}
	s = listKeys(t, p, s, "alt+d")
	assertViewLayer(t, s, "crossref", 1)
	assertVariantDiff(t, s, "-old text", "+new text")
	s = listKeys(t, p, s, "esc", "tab", "alt+i")
	assertViewLayer(t, s, "modal.picker", 1)
	s = listKeys(t, p, s, "j", "enter")
	assertViewLayer(t, s, "record_variant", 1)
	rec, ok := collectionRegion(t, s).Selected()
	if !ok || rec.Field("extra").DisplayText() != "custom B" || rec.Field("content").DisplayText() != "new text\n" {
		t.Fatalf("inspection lost variant properties: %v", rec.Raw())
	}
}
