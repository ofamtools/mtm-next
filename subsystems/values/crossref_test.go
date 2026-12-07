package values

import "testing"

func TestCompareNounSchemas(t *testing.T) {
	a := nounWithCatalog("alpha", "open")
	b := nounWithCatalog("beta", "preview")
	a.Schema.DefaultColumns = []string{"title"}
	b.Schema.DefaultColumns = []string{"priority", "title"}
	a.Schema.Fields = append(a.Schema.Fields, Field{Name: "left"})
	b.Schema.Fields = append(b.Schema.Fields, Field{Name: "right"})
	a.Declaration = Map{"extra": true, "fields": []Map{{"name": "title", "required": true}}}
	b.Declaration = Map{"fields": []Map{{"name": "title", "required": false}}}

	diff, err := CompareNouns(a, b)
	if err != nil {
		t.Fatal(err)
	}
	checkCrossRefRows(t, diff,
		CrossRefRow{Dimension: "Property", Name: "id", Status: CrossRefSame},
		CrossRefRow{Dimension: "Property", Name: "title", Status: CrossRefDifferent},
		CrossRefRow{Dimension: "Property", Name: "left", Status: CrossRefAOnly},
		CrossRefRow{Dimension: "Property", Name: "right", Status: CrossRefBOnly},
		CrossRefRow{Dimension: "Schema", Name: "defaultColumns", Status: CrossRefDifferent, A: `["title"]`, B: `["priority","title"]`},
		CrossRefRow{Dimension: "Schema", Name: "extra", Status: CrossRefAOnly, A: "true"},
		CrossRefRow{Dimension: "Verb", Name: "check", Status: CrossRefSame},
		CrossRefRow{Dimension: "Verb", Name: "open", Status: CrossRefAOnly},
		CrossRefRow{Dimension: "Verb", Name: "preview", Status: CrossRefBOnly},
		CrossRefRow{Dimension: "Binding", Name: "browse C", Status: CrossRefSame},
		CrossRefRow{Dimension: "Binding", Name: "edit enter capture", Status: CrossRefDifferent},
	)
}

func nounWithCatalog(kind, method string) NounSnapshot {
	verbs := []VerbSpec{
		{ID: kind + ".check", NounKind: kind, Method: "check"},
		{ID: kind + "." + method, NounKind: kind, Method: method},
	}
	bindings := []BindingRule{
		{NounKind: kind, Mode: "browse", Keys: []string{"C"}, Verb: kind + ".check"},
		{NounKind: kind, Mode: "edit", Keys: []string{"enter"}, Verb: kind + "." + method, Capture: true},
	}
	return NounSnapshot{
		Schema:  Schema{Kind: kind, Fields: []Field{{Name: "id"}, {Name: "title"}}},
		Profile: NewNounProfile(kind, verbs, bindings, nil, nil),
	}
}

func TestCompareRecordPropertiesAndEdges(t *testing.T) {
	schema := Schema{Kind: "alpha", Fields: []Field{{Name: "id"}, {Name: "title"}, {Name: "project", Kind: FieldRef}}}
	project := Ref{Kind: "project", ID: "shared"}
	a := NewRecord(Ref{Kind: "alpha", ID: "a"}, schema,
		Map{"id": "a", "title": "Alpha", "project": project, "left": nil}, nil, nil)
	b := NewRecord(Ref{Kind: "beta", ID: "b"}, schema,
		Map{"id": "b", "title": "Beta", "project": project, "right": false}, nil, nil)
	leftOnly := Ref{Kind: "note", ID: "1"}
	rightOnly := Ref{Kind: "note", ID: "2"}
	left := RecordSnapshot{Record: a, Profile: nounWithCatalog("alpha", "open").Profile,
		Relations: []RelativeRelation{
			{Direction: "outgoing", Kind: "about", Target: project},
			{Direction: "incoming", Kind: "mentions", Target: project, Position: 1},
			{Direction: "outgoing", Kind: "note", Target: leftOnly},
		}}
	right := RecordSnapshot{Record: b, Profile: nounWithCatalog("beta", "preview").Profile,
		Relations: []RelativeRelation{
			{Direction: "outgoing", Kind: "about", Target: project},
			{Direction: "incoming", Kind: "mentions", Target: project, Position: 2},
			{Direction: "outgoing", Kind: "note", Target: rightOnly},
		}}
	diff, err := CompareRecords(left, right)
	if err != nil {
		t.Fatal(err)
	}
	checkCrossRefRows(t, diff,
		CrossRefRow{Dimension: "Property", Name: "id", Status: CrossRefDifferent, A: `"a"`, B: `"b"`},
		CrossRefRow{Dimension: "Property", Name: "title", Status: CrossRefDifferent},
		CrossRefRow{Dimension: "Property", Name: "project", Status: CrossRefSame},
		CrossRefRow{Dimension: "Property", Name: "left", Status: CrossRefAOnly, A: "null"},
		CrossRefRow{Dimension: "Property", Name: "right", Status: CrossRefBOnly, B: "false"},
		CrossRefRow{Dimension: "Relation", Name: "outgoing about project:shared", Status: CrossRefSame},
		CrossRefRow{Dimension: "Relation", Name: "incoming mentions project:shared", Status: CrossRefDifferent},
		CrossRefRow{Dimension: "Relation", Name: "outgoing note note:1", Status: CrossRefAOnly},
		CrossRefRow{Dimension: "Relation", Name: "outgoing note note:2", Status: CrossRefBOnly},
		CrossRefRow{Dimension: "Verb", Name: "open", Status: CrossRefAOnly},
		CrossRefRow{Dimension: "Binding", Name: "browse C", Status: CrossRefSame},
	)
	if got := diff.Count(CrossRefDifferent); got != 4 {
		t.Fatalf("different count = %d, want 4", got)
	}
	rows := diff.Rows()
	rows[0].Name = "modified"
	if diff.Rows()[0].Name == "modified" {
		t.Fatal("Rows allowed mutation of the comparison")
	}
}

func checkCrossRefRows(t *testing.T, diff CrossRefDiff, expected ...CrossRefRow) {
	t.Helper()
	rows := diff.Rows()
	for _, want := range expected {
		found := false
		for _, row := range rows {
			if row.Dimension != want.Dimension || row.Name != want.Name {
				continue
			}
			found = true
			if row.Status != want.Status || (want.A != "" && row.A != want.A) || (want.B != "" && row.B != want.B) {
				t.Errorf("%s %s = %+v, want %+v", want.Dimension, want.Name, row, want)
			}
		}
		if !found {
			t.Errorf("missing %s %s", want.Dimension, want.Name)
		}
	}
}
