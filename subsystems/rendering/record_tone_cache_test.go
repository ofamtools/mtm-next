package rendering

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/ui"
)

func TestPaintReusesTableCacheAcrossFrames(t *testing.T) {
	e := newEngine()
	glyphs := values.Map{"running": "+"}
	e.settings = statusThemeSettings{"status.glyphs": glyphs}
	size := values.Size{Width: 32, Height: 8}
	screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "test"}), "", size)
	table := ui.ViewNode{ID: "table", Kind: ui.KindTable, CacheKey: 1, Focusable: true}
	draw := func(key uint64, text, focus, theme string, size values.Size) string {
		t.Helper()
		table.CacheKey = key
		table.Props = map[string]any{
			"columns": []string{"Context"},
			"rows":    []ui.TableRowSpec{{Cells: []any{text}, CellTones: []string{"status.running"}}},
		}
		tree := viewtree.New(table, focus, nil, nil, screen)
		frame, err := e.Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Theme: theme, Size: size})
		if err != nil {
			t.Fatal(err)
		}
		return frame.String()
	}
	before := draw(1, "Reading", "", "", size)
	if got := draw(1, "Reading", "", "", size); got != before || e.renderer.Stats.CacheHits != 1 {
		t.Fatalf("repeated draw: same=%t stats=%+v", got == before, e.renderer.Stats)
	}
	glyphs["running"] = ">"
	if got := draw(1, "Reading", "", "", size); !strings.Contains(got, "> Reading") || e.renderer.Stats.CacheHits != 0 {
		t.Fatalf("changed glyph reused stale output: %q stats=%+v", got, e.renderer.Stats)
	}
	for _, tc := range []struct {
		name, text, focus, theme string
		key                      uint64
		size                     values.Size
	}{
		{"data", "Updated", "", "", 2, size},
		{"focus", "Updated", "table", "", 2, size},
		{"geometry", "Updated", "table", "", 2, values.Size{Width: 30, Height: 8}},
		{"theme", "Updated", "table", "ochazuke-light", 2, values.Size{Width: 30, Height: 8}},
	} {
		got := draw(tc.key, tc.text, tc.focus, tc.theme, tc.size)
		if !strings.Contains(got, tc.text) || e.renderer.Stats.CacheHits != 0 {
			t.Errorf("%s: stale output %q stats=%+v", tc.name, got, e.renderer.Stats)
		}
	}
}
