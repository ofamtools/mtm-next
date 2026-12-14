package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	"testing"
)

func TestRuntimeQueryAvoidsUnrelatedKindsAndKeepsCustomRows(t *testing.T) {
	row := values.NewRecord(values.Ref{Kind: "custom.kind", ID: "one"}, values.Schema{}, values.Map{"title": "Custom"}, nil, nil)
	region := values.NewRegion(values.RegionSpec{ID: "rows", Kind: values.RegionList, Nav: values.NewNav("", row.AsSet())})
	page := values.NewPage(values.PageSpec{ID: "custom", Regions: []values.Region{region}})
	runtime := NewRuntime(newFakeGraph())
	runtime.Sync(values.NewScreen(page, "", values.Size{}))
	set, err := runtime.Query(values.QuerySpec{Kind: "show.focus"})
	if err != nil || set.Len() != 0 || runtime.SyncCount() != 0 {
		t.Fatalf("unrelated query materialized runtime: %d, %v", runtime.SyncCount(), err)
	}
	set, err = runtime.Query(values.QuerySpec{Kind: "custom.kind"})
	if err != nil || set.Len() != 1 || runtime.SyncCount() != 1 {
		t.Fatalf("custom kind lost: %d rows, %v", set.Len(), err)
	}
}
