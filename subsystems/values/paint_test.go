package values

import (
	"strings"
	"testing"
)

func TestPaintCanvasImmutabilityAndCellOperations(t *testing.T) {
	t.Parallel()
	base := NewPaintCanvas(20, 10)
	if base.Width() != 20 || base.Height() != 10 || base.CellCount() != 0 {
		t.Fatalf("unexpected dimensions/count: %dx%d (%d)", base.Width(), base.Height(), base.CellCount())
	}

	c1 := base.SetCell(3, 4, PaintCell{Ch: "█", Fg: "#ff6b6b", Bg: "#1e1e2e", Bold: true})
	if base.CellCount() != 0 {
		t.Fatal("SetCell mutated original canvas")
	}
	cell, ok := c1.Cell(3, 4)
	if !ok || cell.Ch != "█" || cell.Fg != "#ff6b6b" || cell.Bg != "#1e1e2e" || !cell.Bold {
		t.Fatalf("Cell(3,4) = %+v, %v", cell, ok)
	}

	// Out-of-bounds writes are ignored safely.
	oob := c1.SetCell(-1, 0, PaintCell{Ch: "#"}).SetCell(20, 0, PaintCell{Ch: "#"})
	if oob.CellCount() != 1 {
		t.Fatalf("out of bounds write changed cell count to %d", oob.CellCount())
	}

	// Batch SetCells + Eyedrop + Erase + Clear.
	c2 := c1.SetCells([]PaintCellUpdate{
		{X: 0, Y: 0, Cell: PaintCell{Ch: "A", Fg: "#7dcfff"}},
		{X: 1, Y: 0, Cell: PaintCell{Ch: "B", Fg: "#a6e3a1"}},
	})
	if c2.CellCount() != 3 || c1.CellCount() != 1 {
		t.Fatalf("SetCells counts: c2=%d c1=%d", c2.CellCount(), c1.CellCount())
	}
	picked, ok := c2.Eyedrop(1, 0)
	if !ok || picked.Ch != "B" || picked.Fg != "#a6e3a1" {
		t.Fatalf("Eyedrop(1,0) = %+v, %v", picked, ok)
	}
	erased := c2.EraseCell(3, 4)
	if _, exists := erased.Cell(3, 4); exists || erased.CellCount() != 2 {
		t.Fatalf("EraseCell did not remove (3,4): count=%d", erased.CellCount())
	}
	cleared := erased.Clear()
	if cleared.CellCount() != 0 || cleared.Width() != 20 || cleared.Height() != 10 {
		t.Fatalf("Clear = %dx%d (%d)", cleared.Width(), cleared.Height(), cleared.CellCount())
	}
}

func TestPaintCanvasDrawShapesFloodFillAndASCII(t *testing.T) {
	t.Parallel()
	canvas := NewPaintCanvas(30, 12)

	// DrawBox with title (and reversed coordinates): width 11 (x=2..12), height 6 (y=1..6).
	canvas = canvas.DrawBox(12, 6, 2, 1, "rounded", "#7dcfff", "", "Box")
	if c, _ := canvas.Cell(2, 1); c.Ch != "╭" {
		t.Fatalf("top-left = %q, want ╭", c.Ch)
	}
	if c, _ := canvas.Cell(12, 6); c.Ch != "╯" {
		t.Fatalf("bottom-right = %q, want ╯", c.Ch)
	}
	if c, _ := canvas.Cell(4, 1); c.Ch != "B" || !c.Bold {
		t.Fatalf("box title cell = %+v, want bold B", c)
	}

	// FloodFill interior only — stops at box walls.
	filled := canvas.FloodFill(5, 3, "░", "#a6e3a1", "")
	if c, ok := filled.Cell(5, 3); !ok || c.Ch != "░" || c.Fg != "#a6e3a1" {
		t.Fatalf("interior fill cell = %+v, %v", c, ok)
	}
	if _, outside := filled.Cell(0, 0); outside {
		t.Fatal("FloodFill leaked outside enclosed box")
	}
	// Interior is 9x4 = 36 cells.
	if got := filled.CellCount() - canvas.CellCount(); got != 36 {
		t.Fatalf("FloodFill painted %d cells, want 36", got)
	}

	// DrawLine (Bresenham diagonal) + DrawText (multi-line).
	canvas = filled.DrawLine(15, 1, 20, 6, "*", "#ff6b6b", "").
		DrawText(15, 8, "Hi\nThere", "#f9e2af", "#1e1e2e", true)
	for i := 0; i <= 5; i++ {
		if c, ok := canvas.Cell(15+i, 1+i); !ok || c.Ch != "*" {
			t.Fatalf("line missing point (%d,%d): %+v, %v", 15+i, 1+i, c, ok)
		}
	}
	if c, ok := canvas.Cell(15, 8); !ok || c.Ch != "H" || !c.Bold {
		t.Fatalf("DrawText line 1 cell = %+v, %v", c, ok)
	}
	if c, ok := canvas.Cell(15, 9); !ok || c.Ch != "T" {
		t.Fatalf("DrawText line 2 cell = %+v, %v", c, ok)
	}

	// SnapshotASCII aligns 0-based rows and columns.
	ascii := canvas.SnapshotASCII()
	lines := strings.Split(ascii, "\n")
	if len(lines) != 10 {
		t.Fatalf("SnapshotASCII rows = %d, want 10:\n%s", len(lines), ascii)
	}
	if !strings.Contains(lines[1], "╭ Box ────╮") {
		t.Fatalf("row 1 = %q, want box header", lines[1])
	}
	if !strings.Contains(lines[8], "Hi") || !strings.Contains(lines[9], "There") {
		t.Fatalf("rows 8-9 = %q / %q", lines[8], lines[9])
	}

	// All four border styles produce distinct corner glyphs.
	for style, wantTL := range map[string]string{
		"single":  "┌",
		"rounded": "╭",
		"heavy":   "┏",
		"double":  "╔",
	} {
		b := NewPaintCanvas(10, 5).DrawBox(0, 0, 4, 3, style, "", "", "")
		if c, _ := b.Cell(0, 0); c.Ch != wantTL {
			t.Errorf("style %q top-left = %q, want %q", style, c.Ch, wantTL)
		}
	}
}

func TestPaintSerializationAndStateTools(t *testing.T) {
	t.Parallel()
	canvas := NewPaintCanvas(16, 8).
		SetCell(2, 3, PaintCell{Ch: "◆", Fg: "#bb9af7", Bg: "#1e1e2e", Bold: true})

	// Round-trip via sparse map storage.
	encoded := canvas.ToRecordMap()
	decoded := DecodePaintCells(encoded)
	if len(decoded) != 1 || decoded[PaintPoint{X: 2, Y: 3}].Ch != "◆" {
		t.Fatalf("sparse round-trip = %+v", decoded)
	}

	// List decoding (agent batch format).
	fromList := DecodePaintCells([]any{
		map[string]any{"x": 4, "y": 5, "ch": "@", "fg": "#7dcfff"},
	})
	if cell := fromList[PaintPoint{X: 4, Y: 5}]; cell.Ch != "@" || cell.Fg != "#7dcfff" {
		t.Fatalf("list decode = %+v", fromList)
	}

	// PaintState palette/brush/border/eyedrop/undo.
	if len(PaintPalette()) < 25 {
		t.Fatalf("palette size = %d, want >= 25 (none + 24+ colors)", len(PaintPalette()))
	}
	if len(PaintBrushes()) < 20 {
		t.Fatalf("brush count = %d, want >= 20", len(PaintBrushes()))
	}
	st := DefaultPaintState()
	origFg := st.Fg()
	st = st.CycleFg(1)
	if st.Fg() == origFg {
		t.Fatal("CycleFg did not advance")
	}
	st = st.CycleBg(2)
	if st.Bg() == "" {
		t.Fatal("CycleBg did not select a background color")
	}
	st = st.ClearColors()
	if st.Fg() != "" || st.Bg() != "" {
		t.Fatalf("ClearColors left fg=%q bg=%q", st.Fg(), st.Bg())
	}
	st = st.CycleBrush(1).CycleBorder(1)
	if st.Brush() == PaintBrushes()[0] {
		t.Fatal("CycleBrush did not advance")
	}
	st = st.ApplyEyedrop(PaintCell{Ch: "★", Fg: "#123456", Bg: "#654321"})
	if st.Brush() != "★" || st.Fg() != "#123456" || st.Bg() != "#654321" {
		t.Fatalf("ApplyEyedrop custom values = brush:%q fg:%q bg:%q", st.Brush(), st.Fg(), st.Bg())
	}

	// Bounded undo stack.
	for i := 0; i < PaintMaxUndo+10; i++ {
		st = st.PushUndo(NewPaintCanvas(10, 10).SetCell(i%10, 0, PaintCell{Ch: "#"}))
	}
	if len(st.UndoStack) != PaintMaxUndo {
		t.Fatalf("UndoStack len = %d, want capped %d", len(st.UndoStack), PaintMaxUndo)
	}
	popped, st2, ok := st.PopUndo()
	if !ok || popped.CellCount() != 1 || len(st2.UndoStack) != PaintMaxUndo-1 {
		t.Fatalf("PopUndo ok=%v cells=%d rem=%d", ok, popped.CellCount(), len(st2.UndoStack))
	}
}
