package values

import (
	"slices"
	"testing"
)

func TestListFieldEditRoundTrip(t *testing.T) {
	field := Field{Kind: FieldList, Value: []any{"alpha", "beta"}}
	value, err := field.ParseText(field.DisplayText())
	if err != nil {
		t.Fatal(err)
	}
	got, ok := value.([]string)
	if want := []string{"alpha", "beta"}; !ok || !slices.Equal(got, want) {
		t.Errorf("edited list = %#v, want %v", value, want)
	}
}

func TestReferenceFieldEditRoundTrip(t *testing.T) {
	field := Field{Kind: FieldRef, RefKind: "template"}
	for raw, want := range map[string]string{"record.title": "record.title", "template:record.title": "record.title", "view:record.summary": "view:record.summary"} {
		value, err := field.ParseText(raw)
		ref, ok := value.(Ref)
		if err != nil || !ok || field.RefText(ref) != want {
			t.Fatalf("input %q produced %v, %v", raw, value, err)
		}
	}
}
