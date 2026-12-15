package values

import (
	"reflect"
	"testing"
)

func TestCollapseDuplicates(t *testing.T) {
	record := func(id, key, source string) Record {
		return NewRecord(Ref{Kind: "example", ID: id}, Schema{}, Map{
			"code": key, "origin": source, "title": "Title " + id, "extra": id,
		}, nil, nil)
	}
	set := NewRecordSet([]Record{
		record("a", " X ", "first"), record("b", "", "blank"),
		record("c", "x", "second"), record("d", " ", "blank"),
		record("e", "Y", "last"), record("f", "x", "second"),
	}, nil).WithMeta(Map{"source": "fixture"})
	src := SourceConfig{DedupeBy: "code"}
	out := src.CollapseDuplicates(set, nil)
	if out.Len() != 4 || out.Meta("source") != "fixture" {
		t.Fatalf("projection has %d records and metadata %q", out.Len(), out.Meta("source"))
	}
	for i, id := range []string{"a", "b", "d", "e"} {
		got, _ := out.At(i)
		if got.Ref().ID != id {
			t.Fatalf("row %d = %s, want %s", i, got.Ref(), id)
		}
	}
	primary, _ := out.First()
	variants := primary.Variants()
	if primary.VariantCount() != 3 || primary.Field("variantSources").DisplayText() != "first, second" ||
		!reflect.DeepEqual(variants[1], Map{"id": "c", "kind": "example", "ref": Ref{Kind: "example", ID: "c"}, "code": "x", "origin": "second", "title": "Title c", "extra": "c"}) {
		t.Fatalf("variant projection: %#v", primary.Raw())
	}
	original, _ := set.First()
	if original.VariantCount() != 0 || primary.Field("extra").DisplayText() != "a" {
		t.Fatalf("original or representative properties changed: %v, %v", original.Raw(), primary.Raw())
	}
	single, _ := out.At(3)
	if single.VariantCount() != 1 || len(single.Variants()) != 1 {
		t.Fatalf("singleton is incomplete: %v", single.Raw())
	}
	for _, opts := range []struct {
		source   SourceConfig
		settings SettingsReader
	}{
		{SourceConfig{}, nil},
		{src, panesTestSettings{"collection.collapseDuplicates": false}},
		{SourceConfig{DedupeBy: "code", DedupeSetting: "custom"}, panesTestSettings{"custom": false}},
	} {
		if got := opts.source.CollapseDuplicates(set, opts.settings); got.Len() != set.Len() {
			t.Fatalf("disabled projection collapsed to %d", got.Len())
		}
	}
}
