package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func glyphFrame(t *testing.T, p *subsystems.Prototype, s values.Screen, width, height int, key string) (values.Screen, values.Frame) {
	t.Helper()
	var event values.InputEvent = values.CommandEvent{}
	if key != "" {
		event = values.KeyEvent{Key: key, Text: key}
	}
	next, frame, _, err := p.Step(s, event, values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: width, Height: height}})
	if err != nil {
		t.Fatal(err)
	}
	return next, frame
}

func TestGlyphGridModesNavigationAndScroll(t *testing.T) {
	for _, mode := range []string{"panel", "modal"} {
		t.Run(mode, func(t *testing.T) {
			p, _ := clipboardPrototype(t)
			clipSet(t, p, "library.glyphsDetailMode", mode)
			page, err := p.UI().Open(values.Route{View: "library_glyphs"})
			if err != nil {
				t.Fatal(err)
			}
			s := p.UI().Mount(page)
			s, frame := glyphFrame(t, p, s, 100, 22, "")
			region := collectionRegion(t, s)
			wantRegions := 2
			if mode == "modal" {
				wantRegions = 1
			}
			if len(s.Top().Page().Regions()) != wantRegions {
				t.Fatalf("regions=%d", len(s.Top().Page().Regions()))
			}
			if region.ViewKey() != "swatch-grid" {
				t.Fatal(region.ViewKey())
			}
			rect, ok := frame.Layout().InnerRectOf(region.ID())
			if !ok {
				t.Fatal("grid rect missing")
			}
			if mode == "panel" && rect.W > 80 || mode == "modal" && rect.W < 90 {
				t.Fatalf("%s width=%d", mode, rect.W)
			}
			columns := region.Facts()["gridColumns"].(int)
			if columns != (rect.W+1)/4 {
				t.Fatalf("columns=%d width=%d", columns, rect.W)
			}
			s, _ = glyphFrame(t, p, s, 100, 22, "l")
			if collectionRegion(t, s).Nav().Window().Cursor != 1 {
				t.Fatal("l not one tile")
			}
			s, _ = glyphFrame(t, p, s, 100, 22, "j")
			if collectionRegion(t, s).Nav().Window().Cursor != 1+columns {
				t.Fatal("j not one row")
			}
			s, _ = glyphFrame(t, p, s, 100, 22, "k")
			if collectionRegion(t, s).Nav().Window().Cursor != 1 {
				t.Fatal("k not one row")
			}
			s, frame = glyphFrame(t, p, s, 64, 14, "")
			region = collectionRegion(t, s)
			rect, _ = frame.Layout().InnerRectOf(region.ID())
			if region.Facts()["gridColumns"] != (rect.W+1)/4 {
				t.Fatalf("resize width=%d facts=%v", rect.W, region.Facts())
			}
			s, frame = glyphFrame(t, p, s, 64, 14, "G")
			region = collectionRegion(t, s)
			if region.Nav().Window().Cursor != region.Nav().VisibleItems().Len()-1 {
				t.Fatal("last tile")
			}
			geometry, ok := frame.Layout().ScrollOf(region.ID())
			if !ok || geometry.Offset == 0 {
				t.Fatalf("focus did not scroll: %+v", geometry)
			}
			row := region.Facts()["focusedRow"].(int)
			if row < geometry.Offset || row >= geometry.Offset+geometry.ViewportHeight {
				t.Fatalf("focused row %d outside %+v", row, geometry)
			}
			s = libraryFilter(t, p, s, "U+2192")
			if collectionRegion(t, s).Facts()["tileCount"] != 1 {
				t.Fatal("filter did not reflow")
			}
			s = listKeys(t, p, s, "space")
			assertViewLayer(t, s, "details_modal", 1)
		})
	}
}

func TestGlyphAndColorGridTableOptOut(t *testing.T) {
	p, _ := clipboardPrototype(t)
	for _, tc := range []struct{ page, setting string }{{"library_glyphs", "library.glyphsView"}, {"library_colors", "library.colorsView"}} {
		clipSet(t, p, tc.setting, "table")
		page, err := p.UI().Open(values.Route{View: tc.page})
		if err != nil {
			t.Fatal(err)
		}
		s := p.UI().Mount(page)
		s = listKeys(t, p, s, "j")
		region := collectionRegion(t, s)
		if region.ViewKey() != "table" || region.Nav().Window().Cursor != 1 {
			t.Fatalf("%s: view=%s cursor=%d", tc.page, region.ViewKey(), region.Nav().Window().Cursor)
		}
	}
}

func TestSwatchGridPaintedTileContrast(t *testing.T) {
	p, _ := clipboardPrototype(t)
	var records []values.Record
	for _, letter := range []string{"A", "B", "C"} {
		records = append(records, values.NewRecord(values.Ref{Kind: "sample", ID: letter}, values.Schema{}, values.Map{"title": letter}, nil, nil))
	}
	region := values.NewRegion(values.RegionSpec{ID: "tiles", Kind: values.RegionList, ViewKey: "swatch-grid", ViewParams: values.Map{"columns": 3}, Nav: values.NewNav("tiles", values.NewRecordSet(records, nil))})
	s := p.UI().Mount(values.NewPage(values.PageSpec{ID: "tiles", Regions: []values.Region{region}}))
	s, _ = glyphFrame(t, p, s, 100, 22, "")
	frame := paintDetailsFocus(t, p, s)
	rowID := ""
	for _, node := range p.UI().Project(s).Nodes() {
		if node.Facts["viewMode"] == "swatch-grid" {
			rowID = node.Children[0].ID
		}
	}
	if rowID == "" {
		t.Fatal("grid row missing")
	}
	theme := p.Rendering().Resolve("")
	focus := theme.Tone("accent").Fg
	tile := theme.Tone("swatch.tile").Fg
	if focus == tile || tile == theme.Color("surface") {
		t.Fatalf("indistinct focus/tile/surface: %s / %s / %s", focus, tile, theme.Color("surface"))
	}
	if got := frame.colored(rowID, sgrRGB(t, "48", focus)); got != 3 {
		t.Fatalf("focused background cells=%d want 3; %s", got, frame.styles(rowID))
	}
	if got := frame.colored(rowID, sgrRGB(t, "48", tile)); got != 6 {
		t.Fatalf("unselected background cells=%d want 6", got)
	}
}
