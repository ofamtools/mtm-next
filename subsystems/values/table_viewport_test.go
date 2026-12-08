package values

import "testing"

func TestRevealTableColumn(t *testing.T) {
	widths := []int{16, 10, 25, 42, 8}
	nav := NewNav("", RecordSet{}).WithColOffset(-2)
	if nav.ColOffset() != 0 {
		t.Fatal("negative offset was retained")
	}
	for _, tc := range []struct{ move, width, offset int }{
		{1, 30, 0},  // two columns fit
		{1, 30, 2},  // focused column needs the whole window
		{-1, 30, 1}, // left moves the window just enough
		{2, 30, 3},  // an oversized column is still revealed
		{1, 30, 4},  // the last column is reachable
		{0, 130, 0}, // all columns fit after resize
	} {
		nav = nav.MoveColumn(tc.move, len(widths)).RevealColumn(widths, tc.width)
		if nav.ColOffset() != tc.offset {
			t.Errorf("focus %d at width %d: offset = %d, want %d", nav.FocusedColumn(), tc.width, nav.ColOffset(), tc.offset)
		}
	}
	row := nav.WithTableFocusMode(TableFocusRow).MoveColumn(-4, len(widths)).WithColOffset(3).RevealColumn(widths, 60)
	if row.FocusedColumn() != 0 || row.ColOffset() != 3 {
		t.Fatalf("row pan moved focus or snapped the window: focus=%d offset=%d", row.FocusedColumn(), row.ColOffset())
	}
}
