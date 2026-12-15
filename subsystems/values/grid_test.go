package values

import (
	"fmt"
	"testing"
)

func gridRecords(counts ...int) RecordSet {
	var records []Record
	for group, count := range counts {
		for i := 0; i < count; i++ {
			records = append(records, NewRecord(Ref{Kind: "sample", ID: fmt.Sprint(len(records))}, Schema{}, Map{"title": fmt.Sprint(len(records)), "category": fmt.Sprint(group)}, nil, nil))
		}
	}
	return NewRecordSet(records, nil)
}

func TestGridSpatialNavigationAndFilter(t *testing.T) {
	params := Map{"groupBy": "category", "tileWidth": 3, "tileGap": 1}
	r := NewRegion(RegionSpec{ID: "grid", Kind: RegionList, ViewKey: "swatch-grid", ViewParams: params, Nav: NewNav("tiles", gridRecords(5, 8))})
	r, changed := r.Reflow(NewLayout(map[string]Rect{"grid": {W: 11, H: 5}}))
	if !changed || r.GridGeometry().Columns() != 3 {
		t.Fatalf("geometry=%v", r.Facts())
	}
	r = r.moveGrid(DirRight, 2)
	for _, want := range []int{4, 7, 10, 12} {
		r = r.moveGrid(DirDown, 1)
		if got := r.Nav().Window().Cursor; got != want {
			t.Fatalf("down=%d want %d", got, want)
		}
	}
	for _, want := range []int{10, 7, 4, 2} {
		r = r.moveGrid(DirUp, 1)
		if got := r.Nav().Window().Cursor; got != want {
			t.Fatalf("up=%d want %d", got, want)
		}
	}
	r = r.moveGrid(DirLeft, 1)
	if r.Nav().Window().Cursor != 1 {
		t.Fatal("left did not move one tile")
	}
	r = r.AcceptFilter("12")
	if r.Nav().VisibleItems().Len() != 1 || r.Facts()["tileCount"] != 1 || r.Facts()["focusedCol"] != 0 {
		t.Fatalf("filtered=%v", r.Facts())
	}
	r = r.moveGrid(DirDown, 1)
	if r.Nav().Window().Cursor != 0 {
		t.Fatal("filtered cursor escaped")
	}
}

func TestGridTableFallbackAndEmpty(t *testing.T) {
	r := NewRegion(RegionSpec{Kind: RegionList, ViewKey: "table", Mode: "swatch-grid", Nav: NewNav("tiles", gridRecords(5))})
	if got := r.moveGrid(DirDown, 1).Nav().Window().Cursor; got != 1 {
		t.Fatalf("table down=%d", got)
	}
	g := NewGrid(NewRecordSet(nil, nil), nil, 80)
	if g.Columns() != 20 || g.Facts(0)["focusedRow"] != -1 || len(g.Rows()) != 0 {
		t.Fatalf("empty=%v", g.Facts(0))
	}
}

func TestGridResizeResetsPreferredColumn(t *testing.T) {
	r := NewRegion(RegionSpec{ID: "grid", Kind: RegionList, ViewKey: "swatch-grid", Nav: NewNav("tiles", gridRecords(9))})
	r, _ = r.Reflow(NewLayout(map[string]Rect{"grid": {W: 11, H: 5}}))
	r = r.moveGrid(DirRight, 2)
	r, _ = r.Reflow(NewLayout(map[string]Rect{"grid": {W: 7, H: 5}}))
	r = r.moveGrid(DirDown, 1)
	if got := r.Nav().Window().Cursor; got != 4 {
		t.Fatalf("resized down=%d want 4", got)
	}
}

func TestGridGroupsNoncontiguousRecordsInVisualOrder(t *testing.T) {
	records := gridRecords(2, 1).Items()
	records[1], records[2] = records[2], records[1]
	g := NewGrid(NewRecordSet(records, nil), Map{"groupBy": "category"}, 11)
	rows := g.Rows()
	if rows[0].Count != 2 || rows[1].Indices[0] != 0 || rows[1].Indices[1] != 2 || rows[3].Count != 1 {
		t.Fatalf("rows=%+v", rows)
	}
	index, _ := g.Move(0, DirRight, 1, -1)
	if index != 2 {
		t.Fatalf("right=%d", index)
	}
	index, _ = g.Move(index, DirRight, 1, -1)
	if index != 1 {
		t.Fatalf("right across category=%d", index)
	}
	index, _ = g.Move(0, DirBottom, 1, -1)
	if index != 1 {
		t.Fatalf("bottom=%d", index)
	}
}
