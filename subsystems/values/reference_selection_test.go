package values

import (
	"slices"
	"testing"
)

func TestSchemaMultiReferencesUseLiveRecordsAndCanonicalIDs(t *testing.T) {
	store := newContainerTestStore()
	store.putSchema(Schema{Kind: "workspace", Fields: []Field{{Name: "members", Kind: FieldMulti, RefKind: "person"}}})
	store.putSchema(Schema{Kind: "person", SummaryField: "title"})
	store.put(Ref{Kind: "person", ID: "a"}, Map{"title": "Alpha"})
	store.put(Ref{Kind: "person", ID: "b"}, Map{"title": "Beta"})
	rec := store.put(Ref{Kind: "workspace", ID: "w"}, Map{"members": []string{"person:a", "custom"}})
	screen := mountDetailsScreen(store, rec)
	screen = focusDetailField(t, screen, "members")
	screen = invokeCap(t, screen, "form.editField", Args{"multiPicker": "multi_picker"})
	picker := focusedRegion(t, screen)
	rows := picker.Nav().Items().Items()
	if len(rows) != 3 {
		t.Fatalf("choices=%d want two live refs plus custom", len(rows))
	}
	for _, row := range rows {
		if row.Field("value").DisplayText() == "person:a" {
			t.Fatal("duplicate qualified reference")
		}
	}
	screen = invokeCap(t, screen, "list.setSelection", Args{"action": "clear"})
	screen = invokeCap(t, screen, "list.setSelection", Args{"action": "toggle"})
	screen = invokeCap(t, screen, "list.commitSelection", nil)
	saved, err := store.Load(rec.Ref())
	if err != nil {
		t.Fatal(err)
	}
	selected := fieldSelection(saved.Field("members"))
	if len(selected) != 3 || !slices.Contains(selected, "a") || !slices.Contains(selected, "b") || !slices.Contains(selected, "custom") {
		t.Fatalf("selected=%v", selected)
	}
	store.put(Ref{Kind: "person", ID: "c"}, Map{"title": "Gamma"})
	screen = invokeCap(t, screen, "form.editField", Args{"multiPicker": "multi_picker"})
	if rows := focusedRegion(t, screen).Nav().Items().Items(); len(rows) != 4 {
		t.Fatalf("new live person missing: %d choices", len(rows))
	}
}
