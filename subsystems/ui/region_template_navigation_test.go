package ui

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestTemplateRegionNavigationDeclarations(t *testing.T) {
	graph := newFakeGraph()
	graph.add("template", "navigation", values.Map{
		"root":     values.Map{"leaf": values.Map{"viewKey": "table"}},
		"viewKeys": []string{"tree", "sections"},
		"scopes": []values.Map{
			{"id": "links", "label": "Template links", "kind": "links"},
			{"id": "sections", "label": "Template sections", "kind": "sections"},
		},
	})
	graph.add("view", "navigation", values.Map{
		"templateRef": "navigation",
		"viewKeys":    []string{"cards", "sections"},
		"scopes":      []values.Map{{"id": "sections", "label": "View sections", "kind": "sections"}},
	})
	u := New(graph, mapSettings{"region.universalViews": false, "region.universalScopes": false})
	page, err := u.loader.OpenConfig(values.PageConfig{ID: "test", Regions: []values.RegionConfig{{
		ID: "rows", Kind: values.RegionList, ViewRef: "navigation", ViewKeys: []string{"table", "cards"},
		Scopes: []values.ScopeConfig{
			{ID: "items", Label: "Rows", Kind: "items"},
			{ID: "links", Label: "Region links", Kind: "links", Fields: []string{"notes"}},
		},
		Source: values.SourceConfig{From: "query", Kind: "task"},
	}}}, values.Route{View: "test"})
	if err != nil {
		t.Fatal(err)
	}
	region := page.Regions()[0]
	if got, want := region.AvailableViews(), []string{"table", "cards", "sections", "tree", "composition"}; !slices.Equal(got, want) {
		t.Fatalf("views = %v, want %v", got, want)
	}
	scopes := region.AvailableScopes()
	var labels []string
	for _, scope := range scopes {
		labels = append(labels, scope.Label)
	}
	if want := []string{"Rows", "Region links", "View sections"}; !slices.Equal(labels, want) {
		t.Fatalf("scope labels = %v, want %v", labels, want)
	}
	if !slices.Equal(scopes[1].Fields, []string{"notes"}) {
		t.Fatalf("explicit link fields were overwritten: %v", scopes[1].Fields)
	}
}

func TestActiveTemplateVariantSuppliesNavigation(t *testing.T) {
	graph := newFakeGraph()
	graph.add("template", "base", values.Map{
		"root":     values.Map{"leaf": values.Map{"viewKey": "table"}},
		"viewKeys": []string{"sections"},
		"scopes":   []values.Map{{"id": "sections", "label": "Base sections", "kind": "sections"}},
	})
	graph.add("template", "variant", values.Map{
		"root":     values.Map{"leaf": values.Map{"viewKey": "cards"}},
		"viewKeys": []string{"cards"},
		"scopes":   []values.Map{{"id": "links", "label": "Variant links", "kind": "links"}},
	})
	graph.add("view", "navigation", values.Map{
		"templateRef": "base",
		"variants":    []values.Map{{"forKind": "task", "when": "title == \"Write ui\"", "templateRef": "variant"}},
	})
	u := New(graph, mapSettings{"region.universalViews": false, "region.universalScopes": false})
	cfg := values.PageConfig{ID: "test", Regions: []values.RegionConfig{{
		ID: "rows", Kind: values.RegionList, ViewRef: "navigation", Source: values.SourceConfig{From: "items"},
	}}}
	rows := []values.Record{load(t, graph, "task", "t1"), load(t, graph, "task", "t2")}
	page, err := u.loader.OpenConfig(cfg, values.Route{View: "test", Params: values.Map{"items": rows}})
	if err != nil {
		t.Fatal(err)
	}
	wantNavigation := func(region values.Region, view, label string) {
		t.Helper()
		if got, want := region.AvailableViews(), []string{view, "composition"}; !slices.Equal(got, want) {
			t.Fatalf("views = %v, want %v", got, want)
		}
		if !slices.ContainsFunc(region.AvailableScopes(), func(scope values.ScopeConfig) bool { return scope.Label == label }) {
			t.Fatalf("scopes = %+v; want %s", region.AvailableScopes(), label)
		}
	}
	region := page.Regions()[0]
	wantNavigation(region, "cards", "Variant links")
	region = region.Move(values.Motion{Direction: values.DirDown, Unit: values.UnitItem})
	wantNavigation(region, "sections", "Base sections")
	region = region.Move(values.Motion{Direction: values.DirUp, Unit: values.UnitItem})
	wantNavigation(region, "cards", "Variant links")
}
