package ui

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestDedupeUsesTheSameProjectionForEachSource(t *testing.T) {
	g, _, loader, _ := setup(t)
	g.add("sample", "alpha", values.Map{"label": " A ", "title": "Alpha"})
	g.add("sample", "beta", values.Map{"label": "a", "title": "Beta"})
	subject := values.Ref{Kind: "task", ID: "t1"}
	g.edges[subject] = []values.Ref{{Kind: "sample", ID: "alpha"}, {Kind: "sample", ID: "beta"}}
	for _, enabled := range []bool{true, false} {
		for _, source := range []string{"items", "query", "related", "prioritized"} {
			cfg := values.PageConfig{
				Regions: []values.RegionConfig{{ID: "rows", Kind: values.RegionList, Source: values.SourceConfig{
					From: source, Kind: "sample", DedupeBy: "label", PageSize: 1,
					Items: []values.Map{{"id": "alpha", "label": " A "}, {"id": "beta", "label": "a"}},
				}}},
			}
			route := values.Route{View: "sample", Ref: &subject}
			if source == "prioritized" {
				cfg.Regions[0].Source.From = "items"
				route.Params = values.Map{"items": values.PrioritizedItems{
					Query: values.QuerySpec{Kind: "sample", Page: values.NewPagination(1, 1)}, Field: "label",
					Exact: []string{" A "}, Label: "Priority", OtherLabel: "Other",
				}}
			}
			loader.settings = mapSettings{"collection.collapseDuplicates": enabled}
			page, err := loader.build(cfg, route, false)
			if err != nil {
				t.Fatal(err)
			}
			_, region := page.FocusedLeaf()
			row, ok := region.Selected()
			if !ok || (row.VariantCount() == 2) != enabled {
				t.Errorf("%s enabled=%t: missing source projection: %v", source, enabled, row.Raw())
			}
			if enabled && region.Nav().Items().TotalItems() != 1 {
				t.Errorf("%s: collapsed source retains %d rows", source, region.Nav().Items().Len())
			}
		}
	}
}
