package subsystems_test

import (
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/rendering"
	appui "ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
)

func glyphPrototype(t *testing.T) *subsystems.Prototype {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "records.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return subsystems.NewConfiguredPrototype(store, nil, cfg)
}
func glyphSetting(t *testing.T, p *subsystems.Prototype, key string, value any) {
	t.Helper()
	record, err := p.Config().Load(values.Ref{Kind: "setting", ID: key})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = record.Set("value", value); err != nil {
		t.Fatal(err)
	}
}
func glyphPaint(t *testing.T, p *subsystems.Prototype, tree viewtree.ViewTree) string {
	t.Helper()
	frame, err := p.Rendering().Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 150, Height: 80}})
	if err != nil {
		t.Fatal(err)
	}
	return rendering.StripEscapes(frame.String())
}
func glyphPage(t *testing.T, p *subsystems.Prototype, route values.Route) string {
	t.Helper()
	page, err := p.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	return glyphPaint(t, p, p.UI().Project(p.UI().Mount(page)))
}
func TestStatusGlyphsAcrossRecordSurfaces(t *testing.T) {
	p := glyphPrototype(t)
	record, err := p.Records().Create("lane", values.Map{"title": "Glyph lane", "laneStatus": "running", "starStatus": "starred", "archiveStatus": "archived"})
	if err != nil {
		t.Fatal(err)
	}
	set := values.NewRecordSet([]values.Record{record}, nil)
	cfg, err := p.Config().Load(values.Ref{Kind: "setting", ID: "status.glyphs"})
	if err != nil {
		t.Fatal(err)
	}
	glyphs := cfg.Field("value").Value.(map[string]any)
	glyphs["running"] = "R"
	glyphs["starred"] = "S"
	glyphs["archived"] = "A"
	glyphSetting(t, p, "status.glyphs", glyphs)
	for _, enabled := range []bool{true, false} {
		glyphSetting(t, p, "ui.statusIcons", enabled)
		for _, view := range []string{"table", "tree", "cards", "show"} {
			registry := appui.NewViewRegistry(appui.NewDecoratorRegistry())
			node, err := registry.Build(view, values.ViewInput{Set: &set, Record: &record, Decorators: []string{"flag_gutter", "lane_strip"}, Params: values.Map{"columns": []string{"title", "laneStatus"}, "expandAll": true}})
			if err != nil {
				t.Fatal(err)
			}
			tree := viewtree.New(node, "", nil, nil, values.NewScreen(values.NewPage(values.PageSpec{ID: "glyphs"}), "", values.Size{Width: 150, Height: 80}))
			text := glyphPaint(t, p, tree)
			if !strings.Contains(text, "running") {
				t.Fatalf("%s lost status text", view)
			}
			if got := strings.Contains(text, "R running"); got != enabled {
				t.Fatalf("%s enabled=%t prefix=%t\n%s", view, enabled, got, text)
			}
			if enabled && view == "table" && !strings.Contains(text, "S A R running") {
				t.Fatalf("independent table flags lost\n%s", text)
			}
			if view == "show" && (!strings.Contains(text, "Starred") || !strings.Contains(text, "Archived")) {
				t.Fatalf("Show labels clipped\n%s", text)
			}
			if !enabled && (strings.Contains(text, "★") || strings.Contains(text, "▣") || strings.Contains(text, "A Archived")) {
				t.Fatalf("%s retained icons\n%s", view, text)
			}
		}
	}
}

func TestStatusGlyphsLivePanesAndSamples(t *testing.T) {
	p := glyphPrototype(t)
	if _, err := p.Records().Create("pane", values.Map{"title": "Glyph live pane", "runStatus": "running"}); err != nil {
		t.Fatal(err)
	}
	for _, colors := range []bool{true, false} {
		glyphSetting(t, p, "status.colors.enabled", colors)
		for _, icons := range []bool{true, false} {
			glyphSetting(t, p, "ui.statusIcons", icons)
			text := glyphPage(t, p, values.Route{View: "panes"})
			if !strings.Contains(text, "Glyph live pane") || !strings.Contains(text, "running") {
				t.Fatalf("missing pane/status colors=%t icons=%t\n%s", colors, icons, text)
			}
			if got := strings.Contains(text, "▶ running"); got != icons {
				t.Fatalf("pane glyph colors=%t icons=%t got=%t", colors, icons, got)
			}
			sample := glyphPage(t, p, values.Route{View: "theme_picker"})
			if got := strings.Contains(sample, "▶ running"); got != icons {
				t.Fatalf("swatch glyph colors=%t icons=%t got=%t\n%s", colors, icons, got, sample)
			}
		}
	}
	glyphSetting(t, p, "panes.showStatus", false)
	text := glyphPage(t, p, values.Route{View: "panes"})
	foundNavRow := false
	for _, line := range strings.Split(text, "\n") {
		parts := strings.Split(line, "┃")
		if len(parts) > 1 && strings.Contains(parts[1], "Glyph live pane") {
			foundNavRow = true
			if strings.Contains(parts[1], "running") {
				t.Fatalf("status summary optout\n%s", text)
			}
		}
	}
	if !foundNavRow {
		t.Fatalf("did not inspect the Live Panes navigation row\n%s", text)
	}
}

func TestStatusGlyphSnoozedSignal(t *testing.T) {
	p := glyphPrototype(t)
	record, err := p.Records().Create("lane", values.Map{"title": "Snoozed signal", "snoozedUntil": "2030-01-01T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	configRecord, err := p.Config().Load(values.Ref{Kind: "setting", ID: "status.glyphs"})
	if err != nil {
		t.Fatal(err)
	}
	glyphs := configRecord.Field("value").Value.(map[string]any)
	glyphs["snoozed"] = "§"
	glyphSetting(t, p, "status.glyphs", glyphs)
	set := values.NewRecordSet([]values.Record{record}, nil)
	for _, enabled := range []bool{true, false} {
		glyphSetting(t, p, "ui.statusIcons", enabled)
		for _, view := range []string{"table", "tree", "cards"} {
			registry := appui.NewViewRegistry(appui.NewDecoratorRegistry())
			node, err := registry.Build(view, values.ViewInput{Set: &set, Decorators: []string{"flag_gutter"}, Params: values.Map{"columns": []string{"title"}}})
			if err != nil {
				t.Fatal(err)
			}
			tree := viewtree.New(node, "", nil, nil, values.NewScreen(values.NewPage(values.PageSpec{ID: "snoozed-glyph"}), "", values.Size{Width: 150, Height: 80}))
			text := glyphPaint(t, p, tree)
			want := 0
			if enabled {
				want = 1
			}
			if count := strings.Count(text, "§"); count != want || !strings.Contains(text, "Snoozed signal") {
				t.Fatalf("%s snoozed icon enabled=%t count=%d want=%d; record label must remain\n%s", view, enabled, count, want, text)
			}
		}
	}
}
