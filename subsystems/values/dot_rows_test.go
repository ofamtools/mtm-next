package values

import (
	"strings"
	"testing"
)

// dotRowsConfig lists a row's lanes and tasks, without planned lanes.
var dotRowsConfig = Map{"dotRows": Map{
	"kinds": []any{"lane", "task"},
	"where": []any{Map{"field": "laneStatus", "op": "neq", "value": "planned"}},
}}

func dotGlyphs(dots []Dot) string {
	var b strings.Builder
	for _, dot := range dots {
		b.WriteString(dot.Glyph)
	}
	return b.String()
}

func TestProjectDotRowsTakesSchemaGlyphsAndSkipsTheRowsOwnKind(t *testing.T) {
	task, g := workDotsGraph(t)
	g.link(task.Ref(), "task", g.add("task", "t2", Map{"title": "Sibling"}).Ref())
	cfg, _ := DecodeDotRowsConfig(dotRowsConfig)

	rows, err := ProjectDotRows([]Record{task}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	row := rows[task.Ref()]
	if got := dotGlyphs(row.Related); got != "▶✓◉✓" {
		t.Fatalf("task dots %q, want its unplanned lanes' schema icons ▶✓◉✓ and no task dot", got)
	}
	if row.Related[0].Tone != "state.working" || row.Related[0].Ref.Kind != "lane" || len(row.Phases) != 0 {
		t.Fatalf("first dot %+v (phases %v), want a lane toned by its schema and no phase line", row.Related[0], row.Phases)
	}
	cfg.Max = 2
	rows, _ = ProjectDotRows([]Record{task}, cfg)
	if got := dotGlyphs(rows[task.Ref()].Related); got != "▶✓" {
		t.Fatalf("max 2 drew %q", got)
	}
}

func TestOneCellGlyphKeepsOnlyNarrowRunes(t *testing.T) {
	for in, want := range map[string]string{"●": "●", "📄 doc": "d", "📄": "•", "": "•", "✓✓": "✓"} {
		if got := oneCellGlyph(in); got != want {
			t.Errorf("oneCellGlyph(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRegionDotFocusSelectsTheDotAndFollowersCanKeepTheRow(t *testing.T) {
	task, g := workDotsGraph(t)
	region := NewRegion(RegionSpec{ID: "main", Kind: RegionList, ViewKey: "dot-rows", ViewParams: dotRowsConfig,
		Nav: NewNav("Tasks", NewRecordSet([]Record{task}, g))})
	follower := NewRegion(RegionSpec{ID: "prompt", Follows: "main", FollowFocus: FollowFocusRow})
	inspector := NewRegion(RegionSpec{ID: "inspector", Follows: "main"})

	region = region.stepDot(2)
	if rec, _ := region.Selected(); rec.Ref() != (Ref{Kind: "lane", ID: "l2"}) {
		t.Fatalf("second dot selects %s, want lane l2", rec.Ref())
	}
	if facts := region.Facts(); facts["dotFocused"] != true || facts["dotIndex"] != 2 || facts["dotCount"] != 4 {
		t.Fatalf("facts %v, want dot 2 of 4 focused", facts)
	}
	if rec, _ := region.followedBy(follower); rec.Ref() != task.Ref() {
		t.Fatalf("a row follower sees %s, want the row", rec.Ref())
	}
	if rec, _ := region.followedBy(inspector); rec.Kind() != "lane" {
		t.Fatalf("a plain follower sees %s, want the focused dot", rec.Ref())
	}
	region = region.stepDot(10)
	if _, index := region.DotFocus(); index != 4 {
		t.Fatalf("stepping past the end focused dot %d, want the last (4)", index)
	}
	region = region.stepDot(-4)
	if rec, _ := region.Selected(); rec.Ref() != task.Ref() {
		t.Fatalf("stepping left of the first dot selects %s, want the row", rec.Ref())
	}
}
