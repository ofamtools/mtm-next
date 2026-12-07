package values

import (
	"slices"
	"testing"
)

func outlineRef(id string) Ref { return Ref{Kind: "example", ID: id} }

func outlineRecord(id, parent string, order any) Record {
	fields := Map{"rank": order}
	if parent != "" {
		fields["above"] = outlineRef(parent)
	}
	return NewRecord(outlineRef(id), Schema{}, fields, nil, nil)
}

func outlineIDs(o Outline) []string {
	var ids []string
	for _, rec := range o.Visible().Items() {
		ids = append(ids, rec.Ref().ID)
	}
	return ids
}

func TestOutlinePreservesRecordsWithMissingOrCyclicParents(t *testing.T) {
	set := NewRecordSet([]Record{
		outlineRecord("b", "c", nil),
		outlineRecord("c", "b", nil),
		outlineRecord("orphan", "absent", nil),
		outlineRecord("first", "", int64(2)),
		outlineRecord("second", "", float64(10)),
	}, nil)
	outline := NewOutline(set, "above", "rank")
	want := []string{"first", "second", "b", "c", "orphan"}
	if got := outlineIDs(outline); !slices.Equal(got, want) {
		t.Fatalf("visible order = %v, want %v", got, want)
	}
	if got := outline.Parent(outlineRef("c")); got != outlineRef("b") {
		t.Errorf("projected parent of c = %v, want b", got)
	}
	if changes := outline.Plan(outlineRef("c"), "promote"); len(changes) != 0 {
		t.Errorf("promotion into an existing cycle generated patches: %v", changes)
	}
}

func TestOutlineSnapshotsKeepFoldAndFocusStateAcrossReloads(t *testing.T) {
	set := NewRecordSet([]Record{
		outlineRecord("root", "", 1),
		outlineRecord("child", "root", 1),
		outlineRecord("leaf", "child", 1),
		outlineRecord("other", "", 2),
	}, nil)
	open := NewOutline(set, "above", "rank")
	closed := open.Fold(Ref{}, "closeAll")
	focused := closed.Focus(outlineRef("child"))
	if got := outlineIDs(open); !slices.Equal(got, []string{"root", "child", "leaf", "other"}) {
		t.Errorf("original snapshot changed: %v", got)
	}
	if got := outlineIDs(closed); !slices.Equal(got, []string{"root", "other"}) {
		t.Errorf("closed snapshot changed: %v", got)
	}
	focused = focused.WithRecords(set)
	if got := outlineIDs(focused); !slices.Equal(got, []string{"child", "leaf"}) {
		t.Fatalf("focused reload = %v, want [child leaf]", got)
	}
	if depth := focused.Depth(outlineRef("leaf")); depth != 1 {
		t.Errorf("focused leaf depth = %d, want 1", depth)
	}
	if parent := focused.Parent(outlineRef("child")); !parent.IsZero() {
		t.Errorf("focused root parent = %v, want zero", parent)
	}
	restored := focused.Focus(Ref{}).Fold(outlineRef("root"), "open")
	if got := outlineIDs(restored); !slices.Equal(got, []string{"root", "child", "other"}) {
		t.Errorf("unfocused snapshot lost the earlier child fold: %v", got)
	}
	focused = focused.WithRecords(NewRecordSet(nil, nil))
	if got := focused.Visible().Len(); got != 0 {
		t.Errorf("empty reload has %d rows, want zero", got)
	}
}

func TestOutlineEditsUseVisualHierarchyForOrphanedParents(t *testing.T) {
	set := NewRecordSet([]Record{
		outlineRecord("a", "archived-1", 1),
		outlineRecord("b", "archived-2", 2),
		outlineRecord("c", "archived-3", 3),
		outlineRecord("d", "", 4),
	}, nil)
	outline := NewOutline(set, "above", "rank")
	if got := outlineIDs(outline); !slices.Equal(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("visible order = %v, want [a b c d]", got)
	}
	parent, order, shifts := outline.PlanInsert(outlineRef("c"), "below")
	if !parent.IsZero() {
		t.Fatalf("PlanInsert below visually-root orphan copied archived parent %v, want zero root", parent)
	}
	if order != 4 {
		t.Fatalf("PlanInsert order = %d, want 4 (right below c in visual order)", order)
	}
	if len(shifts) == 0 || shifts[0].Ref() != outlineRef("d") {
		t.Fatalf("PlanInsert shifts = %v, want d shifted to 5", shifts)
	}
	demote := outline.Plan(outlineRef("c"), "demote")
	if len(demote) != 1 || demote[0].Ref() != outlineRef("c") {
		t.Fatalf("demote orphan c patches = %v, want c reparented under visual prev sibling b", demote)
	}
	if got, _ := demote[0].Fields()["above"].(Ref); got != outlineRef("b") {
		t.Fatalf("demote orphan c parent = %v, want b", got)
	}
}
