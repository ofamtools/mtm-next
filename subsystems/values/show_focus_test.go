package values

import (
	"fmt"
	"reflect"
	"testing"
)

type focusReader struct {
	rows  map[Ref]Record
	edges []RelativeRelation
}

func (r *focusReader) Load(ref Ref) (Record, error) {
	if row, ok := r.rows[ref]; ok {
		return row.WithReader(r), nil
	}
	return Record{}, fmt.Errorf("missing %s", ref)
}
func (r *focusReader) Query(q QuerySpec) (RecordSet, error) {
	var rows []Record
	for ref, row := range r.rows {
		if ref.Kind == q.Kind {
			rows = append(rows, row.WithReader(r))
		}
	}
	return NewRecordSet(rows, r), nil
}
func (r *focusReader) Related(Ref, string) ([]Record, error)     { return nil, nil }
func (r *focusReader) Schema(string) (Schema, bool)              { return Schema{}, false }
func (r *focusReader) Rev() int64                                { return 1 }
func (r *focusReader) Relations(Ref) ([]RelativeRelation, error) { return r.edges, nil }

func TestShowFocusDiscoveryRelationsAndViewOptOut(t *testing.T) {
	reader := &focusReader{rows: map[Ref]Record{}}
	add := func(kind, id string, fields Map) Record {
		ref := Ref{kind, id}
		rec := NewRecord(ref, Schema{}, fields, reader, nil)
		reader.rows[ref] = rec
		return rec
	}
	add("show.focus", "custom", Map{"title": "Custom View", "label": "Custom", "targetKinds": []string{"related.kind"}, "propertyHints": []string{"priority"}})
	target := add("related.kind", "one", Map{"title": "Live target"})
	owner := NewRecord(Ref{"example", "one"}, Schema{Fields: []Field{{Name: "owner", Kind: FieldRef, RefKind: "related.kind"}, {Name: "many", Kind: FieldMulti, RefKind: "related.kind"}, {Name: "priority", Kind: FieldText}}, Relations: []RelationSpec{{Kind: "links", Title: "Links", TargetKinds: []string{"related.kind"}, Direction: "incoming"}, {Kind: "selected", FirstMatch: true, TargetKinds: []string{"related.kind"}}}}, Map{"owner": target.Ref(), "many": []any{target.Ref()}}, reader, nil)
	rels := owner.ShowRelations()
	if len(rels) != 4 || !rels[0].Single || rels[1].Single || rels[2].Single || !rels[3].Single {
		t.Fatalf("classification: %+v", rels)
	}
	reader.edges = []RelativeRelation{{Kind: "links", Direction: "outgoing", Target: Ref{"related.kind", "wrong"}}, {Kind: "links", Direction: "incoming", Target: target.Ref()}}
	for _, rel := range rels[:3] {
		rows, err := owner.ShowRelationRecords(rel)
		if err != nil || len(rows) != 1 || rows[0].HumanTitle() != "Live target" {
			t.Fatalf("%+v: %v %v", rel, rows, err)
		}
	}
	focuses := owner.AvailableShowFocuses()
	if len(focuses) != 1 || focuses[0].ViewKey() != "show.custom" {
		t.Fatalf("focuses: %+v", focuses)
	}
	for _, enabled := range []bool{true, false} {
		region := NewRegion(RegionSpec{Kind: RegionDetail, ViewKey: "show", ViewParams: Map{"showFocusViews": enabled}, Nav: NewNav("", NewRecordSet([]Record{owner}, reader))})
		want := []string{"show", "cards"}
		if enabled {
			want = []string{"show", "show.custom", "cards"}
		}
		if got := region.AvailableViews(); !reflect.DeepEqual(got, want) {
			t.Fatalf("enabled %v: %v", enabled, got)
		}
		if enabled {
			if got := region.ViewDescription("show.custom"); got.Title != "Custom View" || got.Label != "Custom" {
				t.Fatalf("labels: %+v", got)
			}
		}
	}
	// Matching property hints alone also discover a focus without graph relations.
	hinted := NewRecord(Ref{"unrelated", "one"}, Schema{Fields: []Field{{Name: "priority", Kind: FieldText}}}, nil, reader, nil)
	if len(hinted.AvailableShowFocuses()) != 1 {
		t.Fatal("property hint not discovered")
	}
}
