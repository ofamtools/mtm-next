package values

import (
	"reflect"
	"testing"
)

func TestRegionScopeDeclarationsRespectSettings(t *testing.T) {
	spec := RegionSpec{
		Kind: RegionList, ViewKey: "table",
		ViewKeys: []string{"table", "custom"}, TemplateViewKeys: []string{"custom", "tree"},
		Scopes:         []ScopeConfig{{ID: "items", Label: "Entries"}, {ID: "targets", Kind: "links", Fields: []string{"summary"}}},
		TemplateScopes: []ScopeConfig{{ID: "items", Label: "Template entries"}, {ID: "templateSections", Kind: "sections"}},
	}
	r := NewRegion(spec)
	if got, want := r.AvailableViews(), []string{"table", "custom", "tree", "cards", "rich"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("views = %v, want %v", got, want)
	}
	scopes := r.AvailableScopes()
	if len(scopes) != 4 || scopes[0].Label != "Entries" || scopes[1].ID != "targets" || scopes[2].ID != "templateSections" || scopes[3].ID != "links" {
		t.Fatalf("scopes = %+v", scopes)
	}
	scopes[1].Fields[0] = "changed"
	if got := r.AvailableScopes()[1].Fields[0]; got != "summary" {
		t.Fatalf("mutated scope config: %q", got)
	}

	spec.DisableUniversalViews, spec.DisableUniversalScopes = true, true
	r = NewRegion(spec)
	if got, want := r.AvailableViews(), []string{"table", "custom", "tree"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("opt-out views = %v, want %v", got, want)
	}
	if got := r.AvailableScopes(); len(got) != 3 || got[1].ID != "targets" || got[2].ID != "templateSections" {
		t.Fatalf("opt-out scopes = %+v", got)
	}
}

func TestRegionScopeMotionAndReload(t *testing.T) {
	makeRegion := func(notes string) Region {
		record := func(id, title, notes string) Record {
			return NewRecord(Ref{Kind: "note", ID: id}, Schema{}, Map{"title": title, "notes": notes}, nil, nil)
		}
		return NewRegion(RegionSpec{
			Kind: RegionList, ViewKey: "table",
			Nav:    NewNav("Notes", NewRecordSet([]Record{record("first", "[[task:a]] [B](task:b)", ""), record("middle", "Middle", ""), record("last", "Last", notes)}, nil)),
			Scopes: []ScopeConfig{{ID: "mentions", Kind: "links"}},
		}).WithViewport(1, 0)
	}
	step := Motion{Direction: DirDown, Unit: UnitItem}
	r := makeRegion("A line\n[[task:c]]").SetScope("mentions").Move(step)
	target, index, total := r.ScopeSelection()
	if index != 2 || total != 3 || target.Target != "task:b" || r.Nav().Window().Cursor != 0 {
		t.Fatalf("second target = %+v at %d/%d; cursor = %d", target, index, total, r.Nav().Window().Cursor)
	}
	r = r.Move(step)
	r = r.refresh(makeRegion("A line\n[[task:c]]"))
	target, index, total = r.ScopeSelection()
	if index != 3 || total != 3 || target.Target != "task:c" || target.Field != "notes" || target.Line != 1 || r.Nav().Window().Cursor != 2 || r.Nav().Window().Offset != 2 {
		t.Fatalf("reloaded target = %+v at %d/%d; window = %+v", target, index, total, r.Nav().Window())
	}
	if facts := r.Facts(); facts["scope"] != "mentions" || facts["scopeIndex"] != 3 || facts["scopeFollowable"] != true {
		t.Fatalf("scope facts = %v", facts)
	}
	r = r.SetScope(r.DefaultScopeID())
	if r.HasActiveScope() || r.Nav().Window().Cursor != 2 {
		t.Fatalf("default scope moved cursor: %v, %+v", r.ScopeID(), r.Nav().Window())
	}
	r = r.Move(Motion{Direction: DirUp, Unit: UnitItem}).SetScope("mentions")
	if target, _, _ := r.ScopeSelection(); target.RowIndex != 2 || target.Target != "task:c" {
		t.Fatalf("snap skips middle row = %+v", target)
	}
}

func TestSectionScopeUsesFirstVisibleRowInEachGroup(t *testing.T) {
	record := func(id string) Record {
		return NewRecord(Ref{Kind: "note", ID: id}, Schema{}, Map{"title": id}, nil, nil)
	}
	nav := NewGroupedNav("Notes",
		NewGroup("One", NewRecordSet([]Record{record("a"), record("b")}, nil)),
		NewGroup("Two", NewRecordSet([]Record{record("c")}, nil)),
	)
	r := NewRegion(RegionSpec{Kind: RegionList, Nav: nav})
	targets := r.ScopeTargets("sections")
	if len(targets) != 2 || targets[0].RowIndex != 0 || targets[1].RowIndex != 2 || targets[1].Label != "Two" {
		t.Fatalf("sections = %+v", targets)
	}
	r = r.SetScope("sections").Move(Motion{Direction: DirBottom, Unit: UnitEdge})
	if target, ok := r.ActiveScopeTarget(); !ok || target.RecordRef.ID != "c" || !target.Followable() {
		t.Fatalf("last section = %+v, %v", target, ok)
	}
}

func TestRegionTemplateNavigationTracksSelectedRecord(t *testing.T) {
	rows := []Record{
		NewRecord(Ref{Kind: "note", ID: "one"}, Schema{}, Map{}, nil, nil),
		NewRecord(Ref{Kind: "task", ID: "two"}, Schema{}, Map{}, nil, nil),
	}
	region := NewRegion(RegionSpec{
		Kind: RegionList, Nav: NewNav("Records", NewRecordSet(rows, nil)),
		ViewKey: "composition", ViewKeys: []string{"composition"},
		Scopes: []ScopeConfig{{ID: "items", Label: "All rows"}},
		TemplateNavigation: func(rec Record) TemplateNavigation {
			return TemplateNavigation{
				Scopes:   []ScopeConfig{{ID: "items", Label: rec.Kind()}, {ID: rec.Kind(), Kind: "links"}},
				ViewKeys: []string{rec.Kind() + "-view"},
			}
		},
		DisableUniversalViews: true, DisableUniversalScopes: true,
	})
	for i, row := range rows {
		if views, want := region.AvailableViews(), []string{"composition", row.Kind() + "-view"}; !reflect.DeepEqual(views, want) {
			t.Errorf("row %d views = %v, want %v", i, views, want)
		}
		if scopes := region.AvailableScopes(); len(scopes) != 2 || scopes[0].Label != "All rows" || scopes[1].ID != row.Kind() {
			t.Errorf("row %d scopes = %+v", i, scopes)
		}
		region = region.Move(Motion{Direction: DirDown, Unit: UnitItem})
	}
}

func TestEmptyScopeFallsBackToNormalMotion(t *testing.T) {
	rows := []Record{
		NewRecord(Ref{Kind: "task", ID: "t1"}, Schema{}, Map{"title": "Alpha"}, nil, nil),
		NewRecord(Ref{Kind: "task", ID: "t2"}, Schema{}, Map{"title": "Beta"}, nil, nil),
		NewRecord(Ref{Kind: "task", ID: "t3"}, Schema{}, Map{"title": "Gamma"}, nil, nil),
	}
	region := NewRegion(RegionSpec{
		Kind:   RegionList,
		Nav:    NewNav("Tasks", NewRecordSet(rows, nil)),
		Scopes: []ScopeConfig{{ID: "items", Label: "Items"}, {ID: "links", Label: "Links", Kind: "links"}},
	}).SetScope("links")
	if _, idx, total := region.ScopeSelection(); idx != 0 || total != 0 {
		t.Fatalf("empty links scope = %d/%d, want 0/0", idx, total)
	}
	region = region.Move(Motion{Direction: DirDown, Unit: UnitItem})
	if got := region.Nav().Window().Cursor; got != 1 {
		t.Fatalf("cursor after DirDown in empty scope = %d, want 1", got)
	}
	region = region.Move(Motion{Direction: DirBottom, Unit: UnitEdge})
	if got := region.Nav().Window().Cursor; got != 2 {
		t.Fatalf("cursor after DirBottom in empty scope = %d, want 2", got)
	}
	region = region.Move(Motion{Direction: DirUp, Unit: UnitItem})
	if got := region.Nav().Window().Cursor; got != 1 {
		t.Fatalf("cursor after DirUp in empty scope = %d, want 1", got)
	}
}
