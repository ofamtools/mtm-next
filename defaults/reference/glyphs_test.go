package reference

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

type glyphRecord struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Glyph      string   `json:"glyph"`
	Codepoint  string   `json:"codepoint"`
	Category   string   `json:"category"`
	Tags       []string `json:"tags"`
	Text       string   `json:"text"`
	GoEscape   string   `json:"goEscape"`
	HTMLEntity string   `json:"htmlEntity"`
	UTF8Hex    string   `json:"utf8Hex"`
	CellWidth  int      `json:"cellWidth"`
}

func TestGlyphCatalogCoverageAndMetadata(t *testing.T) {
	body, err := Files.ReadFile("glyphs.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []glyphRecord
	if err := json.Unmarshal(body, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) < 1500 {
		t.Fatalf("glyph count = %d, want at least 1500", len(rows))
	}
	seen := map[rune]glyphRecord{}
	nerdCount := 0
	for _, row := range rows {
		if !utf8.ValidString(row.Glyph) || utf8.RuneCountInString(row.Glyph) != 1 {
			t.Fatalf("%s: invalid glyph %q", row.ID, row.Glyph)
		}
		cp, _ := utf8.DecodeRuneInString(row.Glyph)
		if _, found := seen[cp]; found {
			t.Fatalf("duplicate glyph U+%04X", cp)
		}
		seen[cp] = row
		if row.ID != fmt.Sprintf("%04x", cp) || row.Codepoint != fmt.Sprintf("U+%04X", cp) {
			t.Errorf("%s: ID/codepoint does not describe glyph %q", row.ID, row.Glyph)
		}
		if row.Title == "" || row.Category == "" || len(row.Tags) == 0 || row.Text != row.Glyph {
			t.Errorf("%s: missing name/category/tags/copy text", row.ID)
		}
		escape := fmt.Sprintf(`\u%04x`, cp)
		if cp > 0xFFFF {
			escape = fmt.Sprintf(`\U%08x`, cp)
		}
		decoded, err := strconv.Unquote(`"` + row.GoEscape + `"`)
		if err != nil || decoded != row.Glyph || row.GoEscape != escape {
			t.Errorf("%s: invalid Go escape %q", row.ID, row.GoEscape)
		}
		if row.HTMLEntity != fmt.Sprintf("&#x%04X;", cp) {
			t.Errorf("%s: invalid HTML entity %q", row.ID, row.HTMLEntity)
		}
		if row.UTF8Hex != fmt.Sprintf("% x", []byte(row.Glyph)) {
			t.Errorf("%s: invalid UTF-8 bytes %q", row.ID, row.UTF8Hex)
		}
		if row.CellWidth != ansi.StringWidth(row.Glyph) || row.CellWidth < 1 || row.CellWidth > 2 {
			t.Errorf("%s: cellWidth %d differs from terminal renderer", row.ID, row.CellWidth)
		}
		if slices.Contains(row.Tags, "nerd-font") {
			nerdCount++
			if !(cp >= 0xE000 && cp <= 0xF8FF || cp >= 0xF0000 && cp <= 0xFFFFD) {
				t.Errorf("%s: Nerd Font icon outside private-use areas", row.ID)
			}
		}
	}
	if nerdCount < 180 {
		t.Errorf("Nerd Font glyph count = %d, want at least 180", nerdCount)
	}
	for _, block := range []struct {
		category   string
		first, end rune
	}{
		{"Box Drawing", 0x2500, 0x257F},
		{"Block Elements", 0x2580, 0x259F},
		{"Geometric Shapes", 0x25A0, 0x25FF},
		{"Arrows", 0x2190, 0x21FF},
		{"Supplemental Arrows", 0x27F0, 0x27FF},
		{"Supplemental Arrows", 0x2900, 0x297F},
		{"Dingbats & Checkmarks", 0x2700, 0x27BF},
		{"Miscellaneous Symbols", 0x2600, 0x26FF},
		{"Miscellaneous Technical", 0x2300, 0x23FF},
		{"Mathematical Operators", 0x2200, 0x22FF},
		{"Braille Patterns", 0x2800, 0x28FF},
	} {
		for cp := block.first; cp <= block.end; cp++ {
			if row, ok := seen[cp]; !ok || row.Category != block.category {
				t.Errorf("%s: missing or miscategorized U+%04X", block.category, cp)
			}
		}
	}
	for _, glyph := range "•‣◦·…—–§¶†‡©®™°±×÷€£¥¢₿№" {
		if _, found := seen[glyph]; !found {
			t.Errorf("missing curated glyph %c", glyph)
		}
	}
	for cp, name := range map[rune]string{
		0x2500: "BOX DRAWINGS LIGHT HORIZONTAL", 0x2713: "CHECK MARK",
		0x2800: "BRAILLE PATTERN BLANK", 0x2318: "PLACE OF INTEREST SIGN",
		0xE0A0: "pl-branch", 0xE0D4: "ple-trapezoid_top_bottom_mirrored",
		0xF07B: "fa-folder", 0xF0718: "md-source_commit",
	} {
		if got := seen[cp].Title; got != name {
			t.Errorf("U+%04X title = %q, want source name %q", cp, got, name)
		}
	}
	for _, row := range rows {
		if strings.HasPrefix(row.Category, "Nerd Font") && !slices.Contains(row.Tags, row.Title) {
			t.Errorf("%s: canonical icon name missing from search tags", row.ID)
		}
	}
	t.Logf("validated %d glyphs, %d Nerd Font icons, %d JSON bytes", len(rows), nerdCount, len(body))
}

// Config's decodeJSONRecords uses this same JSON-to-map decode workload.
// Measure it instead of putting a machine-dependent timing limit in a test.
func BenchmarkGlyphCatalogParse(b *testing.B) {
	body, err := Files.ReadFile("glyphs.json")
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		var rows []map[string]any
		if err := json.Unmarshal(body, &rows); err != nil {
			b.Fatal(err)
		}
	}
}
